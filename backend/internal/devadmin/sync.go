// Package devadmin keeps the explicitly selected local development admin in
// sync with its persisted .env credentials. Production startup does not use it.
package devadmin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"lms-poc/internal/audit"
	"lms-poc/internal/authn"
	"lms-poc/internal/graph"
)

type Graph interface {
	GetPlatformAdmin(context.Context, string) (*graph.PlatformAdmin, error)
	LookupEmail(context.Context, string) (*graph.EmailEntry, error)
	EnsureSeededAdmin(context.Context, string, string, string, string) (bool, error)
	UpdatePlatformAdmin(context.Context, graph.PlatformAdmin) error
	DeleteOtherSessions(context.Context, string, string, string) (int, error)
}

type Config struct{ ID, Email, Name, Password string }

// Sync uses the env password as the development source of truth. It cannot
// recover plaintext from a stored password hash. A mismatch revokes this admin's
// sessions and resets only this account, with an audit intent/outcome pair.
func Sync(ctx context.Context, g Graph, store audit.Store, cfg Config) (changed bool, err error) {
	cfg.Email = strings.ToLower(strings.TrimSpace(cfg.Email))
	if cfg.ID == "" || cfg.Email == "" || strings.TrimSpace(cfg.Name) == "" {
		return false, errors.New("development admin ID, email and name are required")
	}
	if err := authn.CheckPolicy(cfg.Password); err != nil {
		return false, err
	}
	a, err := g.GetPlatformAdmin(ctx, cfg.ID)
	missing := errors.Is(err, graph.ErrNotFound)
	if err != nil && !missing {
		return false, err
	}
	if !missing && (a.Email != cfg.Email || a.Status != "active") {
		return false, errors.New("development admin email or status differs; refusing to replace another identity")
	}
	entry, lookupErr := g.LookupEmail(ctx, cfg.Email)
	if lookupErr != nil && !errors.Is(lookupErr, graph.ErrNotFound) {
		return false, lookupErr
	}
	if lookupErr == nil && (entry.UserID != cfg.ID || entry.TenantID != graph.PlatformTenant) {
		return false, errors.New("development admin email belongs to another account")
	}
	if !missing && lookupErr != nil {
		return false, errors.New("development admin email index is missing")
	}
	if !missing && authn.VerifyPassword(cfg.Password, a.PwHash) && !a.MustChangePassword && a.Failed == 0 && a.LockedUntil == 0 {
		return false, nil
	}
	hash, err := authn.HashPassword(cfg.Password)
	if err != nil {
		return false, err
	}
	actor, id := "dev-startup", cfg.ID
	e := audit.Event{OperationID: uuid.NewString(), RequestID: uuid.NewString(), Phase: "intent",
		ChainID: audit.PlatformChain, ActorType: "system", ActorID: &actor,
		Action: "admin.seed", ObjectType: "user", ObjectID: &id, SubjectID: &id,
		ReasonCode: "none", IPClass: "loopback"}
	if _, err := store.Append(ctx, e); err != nil {
		return false, errors.New("development admin audit intent failed")
	}
	result, reason := "partial", "partial_write"
	defer func() {
		e.Phase, e.Result, e.ReasonCode = "outcome", &result, reason
		outCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if _, appendErr := store.Append(outCtx, e); appendErr != nil {
			err = errors.Join(err, errors.New("development admin audit outcome failed"))
		}
	}()
	if missing {
		if _, err := g.EnsureSeededAdmin(ctx, cfg.ID, cfg.Email, cfg.Name, hash); err != nil {
			return false, fmt.Errorf("create development admin: %w", err)
		}
		a, err = g.GetPlatformAdmin(ctx, cfg.ID)
		if err != nil {
			return false, err
		}
	}
	if _, err := g.DeleteOtherSessions(ctx, cfg.ID, graph.PlatformTenant, ""); err != nil {
		return false, fmt.Errorf("revoke development admin sessions: %w", err)
	}
	a.PwHash, a.MustChangePassword, a.Failed, a.LockedUntil = hash, false, 0, 0
	if err := g.UpdatePlatformAdmin(ctx, *a); err != nil {
		return false, err
	}
	result, reason = "success", "none"
	return true, nil
}
