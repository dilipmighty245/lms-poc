//go:build integration

// Command e2e-admin creates/deletes only random graph fixtures for real UI tests.
// Credentials travel through a private file, never command arguments or stdout.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"lms-poc/internal/authn"
	"lms-poc/internal/graph"
)

type fixture struct {
	ID       string `json:"id"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "e2e admin fixture failed:", err)
		os.Exit(1)
	}
}
func run() error {
	if len(os.Args) != 3 {
		return errors.New("usage: e2e-admin create|create-flagged|delete private-fixture-path")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	kc := os.Getenv("KUBECONFIG")
	if kc == "" {
		kc = ".kubeconfig"
	}
	g, err := graph.Connect(ctx, kc)
	if err != nil {
		return errors.New("connect graph failed")
	}
	defer g.Close()
	command, path := os.Args[1], os.Args[2]
	if command == "delete" {
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var f fixture
		if err := json.Unmarshal(b, &f); err != nil {
			return err
		}
		if !strings.HasPrefix(f.ID, "e2e-admin_") || f.Email != f.ID+"@example.test" {
			return errors.New("refusing a non-fixture admin")
		}
		if err := g.DeletePlatformAdmin(ctx, f.ID); err != nil && err != graph.ErrNotFound {
			return errors.New("delete fixture admin failed")
		}
		if err := g.DeleteEmail(ctx, f.Email); err != nil && err != graph.ErrNotFound {
			return errors.New("delete fixture email failed")
		}
		return nil
	}
	if command != "create" && command != "create-flagged" {
		return errors.New("unknown command")
	}
	f := fixture{ID: graph.NewID("e2e-admin"), Password: os.Getenv("E2E_PLATFORM_PASSWORD")}
	f.Email = f.ID + "@example.test"
	if f.Password == "" || command == "create-flagged" {
		f.Password = graph.NewID("E2e-password") + "!"
	}
	if err := authn.CheckPolicy(f.Password); err != nil {
		return errors.New("fixture password does not meet policy")
	}
	hash, err := authn.HashPassword(f.Password)
	if err != nil {
		return errors.New("hash fixture password failed")
	}
	if err := g.CreatePlatformAdmin(ctx, graph.PlatformAdmin{ID: f.ID, Email: f.Email, DisplayName: "E2E Admin", Status: "active", PwHash: hash, MustChangePassword: command == "create-flagged"}); err != nil {
		return errors.New("create fixture admin failed")
	}
	committed := false
	defer func() {
		if !committed {
			cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_ = g.DeletePlatformAdmin(cleanup, f.ID)
			_ = g.DeleteEmail(cleanup, f.Email)
		}
	}()
	if err := g.PutEmail(ctx, f.Email, graph.EmailEntry{TenantID: graph.PlatformTenant, UserID: f.ID}); err != nil {
		return errors.New("create fixture email failed")
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(file).Encode(f)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	committed = true
	return nil
}
