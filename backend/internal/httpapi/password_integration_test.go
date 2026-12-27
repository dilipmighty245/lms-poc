//go:build integration

package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"lms-poc/internal/audit"
	"lms-poc/internal/authn"
	"lms-poc/internal/graph"
)

func passwordEnv(t *testing.T) *crashEnv {
	t.Helper()
	for _, name := range []string{"KUBECONFIG", "LMS_AUDIT_DSN", "LMS_AUDIT_MIGRATE_DSN", "LMS_AUDIT_RUNTIME_PASSWORD"} {
		if os.Getenv(name) == "" {
			t.Skip(name + " is required")
		}
	}
	store, err := audit.Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	return newCrashEnv(t, store)
}

func seededPasswordAdmin(t *testing.T, e *crashEnv) (string, string) {
	t.Helper()
	id := graph.NewID("password-seed")
	email := id + "@example.test"
	hash, err := authn.HashPassword(e.adminPW)
	if err != nil {
		t.Fatal(err)
	}
	created, err := e.g.EnsureSeededAdmin(e.ctx, id, email, "Password Seed", hash)
	if err != nil || !created {
		t.Fatalf("seed created=%v err=%v", created, err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := e.g.DeletePlatformAdmin(ctx, id); err != nil {
			t.Errorf("seed admin cleanup: %v", err)
		}
		if err := e.g.DeleteEmail(ctx, email); err != nil {
			t.Errorf("seed email cleanup: %v", err)
		}
	})
	return id, email
}

func TestRequiredPasswordChange(t *testing.T) {
	e := passwordEnv(t)
	id, email := seededPasswordAdmin(t, e)
	token := e.login(email, e.adminPW)
	// Capture the other session's refresh cookie to prove it cannot be refreshed.
	body, _ := json.Marshal(map[string]string{"email": email, "password": e.adminPW})
	resp, err := http.Post(e.srv.URL+"/api/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	var other struct{ AccessToken string }
	err = json.NewDecoder(resp.Body).Decode(&other)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 || len(resp.Cookies()) == 0 {
		t.Fatal("second login failed")
	}
	otherCookie := resp.Cookies()[0]
	var me struct{ MustChangePassword bool }
	if code := e.call(token, "GET", "/api/me", nil, &me); code != 200 || !me.MustChangePassword {
		t.Fatalf("flagged me status=%d flag=%v", code, me.MustChangePassword)
	}
	for _, path := range []string{"/api/platform/tenants", "/api/me/dashboard", "/api/courses", "/api/users"} {
		var denied struct{ Code string }
		if code := e.call(token, "GET", path, nil, &denied); code != 403 || denied.Code != "password_change_required" {
			t.Fatalf("flag gate %s status=%d code=%s", path, code, denied.Code)
		}
	}
	logoutToken := e.login(email, e.adminPW)
	if code := e.call(logoutToken, "POST", "/api/auth/logout", nil, nil); code != 204 {
		t.Fatalf("flagged logout status=%d", code)
	}
	change := func(current, next string, want int) {
		t.Helper()
		if code := e.call(token, "POST", "/api/auth/password/change", map[string]string{"currentPassword": current, "newPassword": next}, nil); code != want {
			t.Fatalf("change status=%d want %d", code, want)
		}
	}
	next := "New-password-for-test-593!"
	change("wrong-current-password", next, 401)
	a, err := e.g.GetPlatformAdmin(e.ctx, id)
	if err != nil || a.Failed != 1 || !a.MustChangePassword {
		t.Fatal("wrong password did not count toward lockout")
	}
	change(e.adminPW, e.adminPW, 400)
	change(e.adminPW, "short", 400)
	change(e.adminPW, next, 204)
	if code := e.call(token, "GET", "/api/me", nil, &me); code != 200 || me.MustChangePassword {
		t.Fatal("change did not clear flag or retain current session")
	}
	if code := e.call(token, "GET", "/api/platform/tenants", nil, nil); code != 200 {
		t.Fatalf("changed admin blocked: %d", code)
	}
	if code := e.call(other.AccessToken, "GET", "/api/me", nil, nil); code != 401 {
		t.Fatalf("other access session survived: %d", code)
	}
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/auth/refresh", nil)
	req.AddCookie(otherCookie)
	refreshed, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	refreshed.Body.Close()
	if refreshed.StatusCode != 401 {
		t.Fatal("other refresh session survived")
	}
	if code := e.call(e.adminTK, "GET", "/api/me", nil, nil); code != 200 {
		t.Fatal("other subject's session was revoked")
	}
	if code := e.call("", "POST", "/api/auth/login", map[string]string{"email": email, "password": e.adminPW}, nil); code != 401 {
		t.Fatalf("old password login status=%d", code)
	}
	e.login(email, next)
	// Re-seeding never resets a changed password or sets the flag again.
	hash, _ := authn.HashPassword(e.adminPW)
	if created, err := e.g.EnsureSeededAdmin(e.ctx, id, email, "Ignored", hash); err != nil || created {
		t.Fatal("existing seed overwritten")
	}
	a, err = e.g.GetPlatformAdmin(e.ctx, id)
	if err != nil || a.MustChangePassword || !authn.VerifyPassword(next, a.PwHash) {
		t.Fatal("existing seed changed credentials or flag")
	}
	events, _, err := e.store.List(e.ctx, audit.PlatformChain, audit.Filter{Action: "auth.password.change", Actor: id, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	success, denied := false, false
	for _, event := range events {
		raw, _ := json.Marshal(event)
		for _, secret := range []string{e.adminPW, next, "wrong-current-password", a.PwHash, email} {
			if strings.Contains(string(raw), secret) {
				t.Fatal("password audit contains credential material")
			}
		}
		if event.ObjectType != "session" || event.ActorID == nil || *event.ActorID != id {
			t.Fatal("password audit attribution incorrect")
		}
		if event.Phase == "outcome" && event.Result != nil {
			success = success || *event.Result == "success"
			denied = denied || (*event.Result == "denied" && event.ReasonCode == "bad_credentials")
		}
	}
	if !success || !denied {
		t.Fatal("password change audit missing success or denial")
	}
	verified, err := e.store.Verify(e.ctx, audit.PlatformChain)
	if err != nil || !verified.OK {
		t.Fatal("password audit chain failed verification")
	}
}

func TestPasswordChangeLockoutAndRateLimit(t *testing.T) {
	e := passwordEnv(t)
	id, email := seededPasswordAdmin(t, e)
	token := e.login(email, e.adminPW)
	for i := 0; i < 5; i++ {
		if code := e.call(token, "POST", "/api/auth/password/change", map[string]string{"currentPassword": "wrong-password", "newPassword": "Another-password-946!"}, nil); code != 401 {
			t.Fatalf("wrong current password status=%d", code)
		}
	}
	a, err := e.g.GetPlatformAdmin(e.ctx, id)
	if err != nil || a.LockedUntil <= time.Now().Unix() || a.Failed != 0 {
		t.Fatal("password change did not lock account")
	}
	if code := e.call(token, "POST", "/api/auth/password/change", map[string]string{"currentPassword": e.adminPW, "newPassword": "Another-password-946!"}, nil); code != 401 {
		t.Fatalf("locked change status=%d", code)
	}
	if code := e.call("", "POST", "/api/auth/login", map[string]string{"email": email, "password": e.adminPW}, nil); code != 401 {
		t.Fatalf("locked login status=%d", code)
	}
	limited := false
	for i := 0; i < 21; i++ {
		code := e.call(token, "POST", "/api/auth/password/change", map[string]string{"currentPassword": e.adminPW, "newPassword": "Another-password-946!"}, nil)
		if code == 429 {
			limited = true
			break
		}
		if code != 401 {
			t.Fatalf("unexpected lockout status=%d", code)
		}
	}
	if !limited {
		t.Fatal("password change was not rate limited")
	}
}

func TestTenantPasswordChange(t *testing.T) {
	e := passwordEnv(t)
	other := e.login("tenant-"+e.slug+"@example.test", e.adminPW)
	if code := e.call(e.token, "POST", "/api/auth/password/change", map[string]string{"currentPassword": e.adminPW, "newPassword": "Tenant-new-password-947!"}, nil); code != 204 {
		t.Fatalf("tenant change status=%d", code)
	}
	if code := e.call(other, "GET", "/api/me", nil, nil); code != 401 {
		t.Fatal("tenant other session survived")
	}
	var me struct{ MustChangePassword bool }
	if code := e.call(e.token, "GET", "/api/me", nil, &me); code != 200 || me.MustChangePassword {
		t.Fatal("provisioned admin flag/current session incorrect")
	}
	a, err := e.g.GetPlatformAdmin(e.ctx, e.adminID)
	if err != nil || a.MustChangePassword {
		t.Fatal("non-seeded platform admin was flagged")
	}
	e.login("tenant-"+e.slug+"@example.test", "Tenant-new-password-947!")
}
