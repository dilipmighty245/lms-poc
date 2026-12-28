package devadmin

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"lms-poc/internal/audit"
	"lms-poc/internal/authn"
	"lms-poc/internal/graph"
)

type fakeGraph struct {
	admin           *graph.PlatformAdmin
	entry           *graph.EmailEntry
	writes, revokes int
	sessionErr      error
}

func (g *fakeGraph) GetPlatformAdmin(context.Context, string) (*graph.PlatformAdmin, error) {
	if g.admin == nil {
		return nil, graph.ErrNotFound
	}
	a := *g.admin
	return &a, nil
}
func (g *fakeGraph) LookupEmail(context.Context, string) (*graph.EmailEntry, error) {
	if g.entry == nil {
		return nil, graph.ErrNotFound
	}
	return g.entry, nil
}
func (g *fakeGraph) EnsureSeededAdmin(_ context.Context, id, email, name, hash string) (bool, error) {
	g.admin = &graph.PlatformAdmin{ID: id, Email: email, DisplayName: name, Status: "active", PwHash: hash, MustChangePassword: true}
	g.entry = &graph.EmailEntry{TenantID: graph.PlatformTenant, UserID: id}
	g.writes++
	return true, nil
}
func (g *fakeGraph) UpdatePlatformAdmin(_ context.Context, a graph.PlatformAdmin) error {
	g.admin = &a
	g.writes++
	return nil
}
func (g *fakeGraph) DeleteOtherSessions(_ context.Context, id, tenant, keep string) (int, error) {
	if id != "dev-admin" || tenant != graph.PlatformTenant || keep != "" {
		panic("unexpected session scope")
	}
	g.revokes++
	return 0, g.sessionErr
}

type fakeStore struct {
	audit.Store
	events []audit.Event
	fail   bool
}

func (s *fakeStore) Append(_ context.Context, e audit.Event) (audit.Event, error) {
	if s.fail {
		return audit.Event{}, errors.New("unavailable")
	}
	if err := audit.Validate(e); err != nil {
		return audit.Event{}, err
	}
	s.events = append(s.events, e)
	return e, nil
}

func config() Config {
	return Config{"dev-admin", "admin@example.test", "Dev Admin", "Generated-dev-password-42!"}
}

func TestFreshDevCredentialsAndRestart(t *testing.T) {
	g, s := &fakeGraph{}, &fakeStore{}
	cfg := config()
	changed, err := Sync(context.Background(), g, s, cfg)
	if err != nil || !changed || g.admin.MustChangePassword || !authn.VerifyPassword(cfg.Password, g.admin.PwHash) {
		t.Fatalf("fresh sync: changed=%v err=%v", changed, err)
	}
	if len(s.events) != 2 || s.events[0].Phase != "intent" || s.events[1].Result == nil || *s.events[1].Result != "success" {
		t.Fatal("missing audit intent/success pair")
	}
	for _, e := range s.events {
		b, _ := json.Marshal(e)
		if strings.Contains(string(b), cfg.Password) || strings.Contains(string(b), cfg.Email) || strings.Contains(string(b), g.admin.PwHash) {
			t.Fatal("audit event contains credentials or email")
		}
	}
	hash, writes, revokes := g.admin.PwHash, g.writes, g.revokes
	changed, err = Sync(context.Background(), g, s, cfg)
	if err != nil || changed || g.admin.PwHash != hash || g.writes != writes || g.revokes != revokes || len(s.events) != 2 {
		t.Fatal("restart changed matching credentials or revoked sessions")
	}
}

func TestRegeneratedEnvReplacesOnlyDevPassword(t *testing.T) {
	g, s := &fakeGraph{}, &fakeStore{}
	cfg := config()
	if _, err := Sync(context.Background(), g, s, cfg); err != nil {
		t.Fatal(err)
	}
	old := cfg.Password
	cfg.Password = "New-generated-password-84!"
	g.admin.MustChangePassword, g.admin.Failed, g.admin.LockedUntil = true, 4, 9999999999
	changed, err := Sync(context.Background(), g, s, cfg)
	if err != nil || !changed || g.admin.MustChangePassword || g.admin.Failed != 0 || g.admin.LockedUntil != 0 ||
		!authn.VerifyPassword(cfg.Password, g.admin.PwHash) || authn.VerifyPassword(old, g.admin.PwHash) {
		t.Fatal("regenerated env did not synchronize the development account")
	}
	if g.revokes != 2 {
		t.Fatal("credential changes must revoke only the scoped admin sessions")
	}
}

func TestAuditFailurePreventsCreation(t *testing.T) {
	g, s := &fakeGraph{}, &fakeStore{fail: true}
	if _, err := Sync(context.Background(), g, s, config()); err == nil || g.writes != 0 || g.revokes != 0 {
		t.Fatal("admin changed without a persisted audit intent")
	}
}

func TestSessionFailurePreventsPasswordUpdate(t *testing.T) {
	g, s := &fakeGraph{}, &fakeStore{}
	cfg := config()
	if _, err := Sync(context.Background(), g, s, cfg); err != nil {
		t.Fatal(err)
	}
	hash, writes := g.admin.PwHash, g.writes
	g.sessionErr = errors.New("session deletion failed")
	cfg.Password = "Another-generated-password-85!"
	if _, err := Sync(context.Background(), g, s, cfg); err == nil || g.writes != writes || g.admin.PwHash != hash {
		t.Fatal("password changed despite failed session revocation")
	}
}

func TestIdentityCollisionPreventsWrites(t *testing.T) {
	g, s := &fakeGraph{entry: &graph.EmailEntry{TenantID: "other-tenant", UserID: "another-user"}}, &fakeStore{}
	if _, err := Sync(context.Background(), g, s, config()); err == nil || g.writes != 0 || len(s.events) != 0 {
		t.Fatal("development sync replaced another identity")
	}
}
