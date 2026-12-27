//go:build integration

package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"lms-poc/internal/audit"
	"lms-poc/internal/authn"
	"lms-poc/internal/graph"
	"lms-poc/internal/httpapi"
)

// Runs against a real Nexus graph (kind cluster). Set KUBECONFIG to enable.
// Fixtures are created through the public API, never imported from app code.
type env struct {
	t   *testing.T
	srv *httptest.Server
}

func (e *env) call(token, method, path string, in any, out any) int {
	e.t.Helper()
	var body *bytes.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	} else {
		body = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, body)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		_ = json.NewDecoder(resp.Body).Decode(out)
	}
	return resp.StatusCode
}

func (e *env) login(email, pw string) string {
	var s struct{ AccessToken string }
	if code := e.call("", "POST", "/api/auth/login", map[string]string{"email": email, "password": pw}, &s); code != 200 {
		e.t.Fatalf("login %s: %d", email, code)
	}
	return s.AccessToken
}

func TestRBACAndTenantIsolation(t *testing.T) {
	kc := os.Getenv("KUBECONFIG")
	if kc == "" {
		t.Skip("KUBECONFIG not set; needs a cluster with the Nexus CRDs")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	g, err := graph.Connect(ctx, kc)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	store, err := audit.Open(ctx, os.Getenv("LMS_AUDIT_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	signer, _ := authn.NewSigner(authn.GenerateSeed())
	boot := graph.NewID("boot")
	srv := httptest.NewServer(httpapi.New(g, signer, store, httpapi.Config{BootstrapToken: boot}).Handler())
	defer srv.Close()
	e := &env{t, srv}

	pw := "correct-horse-battery"
	sfx := strings.ToLower(graph.NewID("x"))[2:10]
	// Platform may already be bootstrapped by a previous run or the demo; only
	// proceed with a platform login if we created it here.
	code := e.call("", "POST", "/api/platform/bootstrap", map[string]string{"token": boot, "email": "p-" + sfx + "@t.example", "displayName": "P", "password": pw}, nil)
	var plat string
	if code == 201 {
		plat = e.login("p-"+sfx+"@t.example", pw)
	} else {
		t.Skipf("platform already bootstrapped in this graph (status %d); run on a clean cluster", code)
	}

	// Default admin: seeded from config, idempotent, never overwritten.
	dh, _ := authn.HashPassword("default-admin-password-1")
	if ok, err := g.EnsureDefaultAdmin(ctx, "default-"+sfx+"@t.example", "Default Admin", dh); err != nil || !ok {
		t.Fatalf("ensure default admin: created=%v err=%v", ok, err)
	}
	dh2, _ := authn.HashPassword("a-different-password-2")
	if ok, err := g.EnsureDefaultAdmin(ctx, "default-"+sfx+"@t.example", "Default Admin", dh2); err != nil || ok {
		t.Fatalf("second ensure must be a no-op: created=%v err=%v", ok, err)
	}
	defTok := e.login("default-"+sfx+"@t.example", "default-admin-password-1")
	if c := e.call(defTok, "GET", "/api/platform/tenants", nil, nil); c != 200 {
		t.Errorf("default admin must hold platform permissions: %d", c)
	}

	mk := func(slug string) (adminTok string) {
		em := "admin-" + slug + "-" + sfx + "@t.example"
		if c := e.call(plat, "POST", "/api/platform/tenants", map[string]string{"name": slug, "slug": slug + sfx, "country": "GB",
			"adminEmail": em, "adminName": "Admin", "adminPassword": pw}, nil); c != 201 {
			t.Fatalf("provision %s: %d", slug, c)
		}
		return e.login(em, pw)
	}
	adminA, adminB := mk("a"), mk("b")

	var uA struct{ ID string }
	e.call(adminA, "POST", "/api/users", map[string]any{"email": "s-a-" + sfx + "@t.example", "displayName": "SA", "password": pw, "role": map[string]string{"role": "student"}}, &uA)
	e.call(adminA, "POST", "/api/users", map[string]any{"email": "au-a-" + sfx + "@t.example", "displayName": "AU", "password": pw, "role": map[string]string{"role": "content_author"}}, nil)
	e.call(adminB, "POST", "/api/users", map[string]any{"email": "s-b-" + sfx + "@t.example", "displayName": "SB", "password": pw, "role": map[string]string{"role": "student"}}, nil)
	studentA, authorA, studentB := e.login("s-a-"+sfx+"@t.example", pw), e.login("au-a-"+sfx+"@t.example", pw), e.login("s-b-"+sfx+"@t.example", pw)

	// Uniqueness regressions: Nexus Add* is idempotent, so these are enforced in graph.
	if c := e.call("", "POST", "/api/platform/bootstrap", map[string]string{"token": boot, "email": "p-" + sfx + "@t.example", "displayName": "P", "password": pw}, nil); c != 409 {
		t.Errorf("second bootstrap (same email): got %d want 409", c)
	}
	if c := e.call("", "POST", "/api/platform/bootstrap", map[string]string{"token": boot, "email": "other-" + sfx + "@t.example", "displayName": "P", "password": pw}, nil); c != 409 {
		t.Errorf("second bootstrap (new email): got %d want 409", c)
	}
	e.login("p-"+sfx+"@t.example", pw) // founder must still be able to sign in
	if c := e.call(adminA, "POST", "/api/users", map[string]any{"email": "s-a-" + sfx + "@t.example", "displayName": "Dup", "password": pw, "role": map[string]string{"role": "student"}}, nil); c != 409 {
		t.Errorf("duplicate email in same tenant: got %d want 409", c)
	}
	if c := e.call(adminB, "POST", "/api/users", map[string]any{"email": "s-a-" + sfx + "@t.example", "displayName": "Dup", "password": pw, "role": map[string]string{"role": "student"}}, nil); c != 409 {
		t.Errorf("duplicate email across tenants: got %d want 409", c)
	}

	var course struct{ ID string }
	if c := e.call(authorA, "POST", "/api/courses", map[string]any{"title": "T", "modules": []map[string]any{{"title": "M", "lessons": []map[string]any{{"title": "L", "kind": "text", "body": "x", "minutes": 1}}}}}, &course); c != 201 {
		t.Fatalf("create course: %d", c)
	}
	// Draft is invisible to a learner until published.
	if c := e.call(studentA, "GET", "/api/courses/"+course.ID, nil, nil); c != 404 {
		t.Errorf("learner saw unpublished course: %d", c)
	}
	if c := e.call(authorA, "POST", "/api/courses/"+course.ID+"/publish", nil, nil); c != 200 {
		t.Fatalf("publish: %d", c)
	}
	var en struct{ ID string }
	if c := e.call(studentA, "POST", "/api/courses/"+course.ID+"/enrolments", nil, &en); c != 201 {
		t.Fatalf("enrol: %d", c)
	}
	if c := e.call(studentA, "POST", "/api/courses/"+course.ID+"/enrolments", nil, nil); c != 200 {
		t.Errorf("enrol must be idempotent, got %d", c)
	}

	deny := []struct {
		name, tok, method, path string
		want                    int
	}{
		{"student cannot create course", studentA, "POST", "/api/courses", 403},
		{"student cannot list users", studentA, "GET", "/api/users", 403},
		{"student cannot provision tenants", studentA, "POST", "/api/platform/tenants", 403},
		{"tenant admin cannot provision tenants", adminA, "POST", "/api/platform/tenants", 403},
		{"author cannot list users", authorA, "GET", "/api/users", 403},
		{"platform principal has no learner data", plat, "GET", "/api/courses", 403},
		{"other tenant cannot see course", studentB, "GET", "/api/courses/" + course.ID, 404},
		{"other tenant cannot read enrolment", studentB, "GET", "/api/enrolments/" + en.ID + "/outline", 404},
		{"other tenant admin cannot read enrolment", adminB, "GET", "/api/enrolments/" + en.ID + "/outline", 404},
		{"other tenant cannot enrol", studentB, "POST", "/api/courses/" + course.ID + "/enrolments", 404},
		{"no token", "", "GET", "/api/me", 401},
		{"garbage token", "abc.def.ghi", "GET", "/api/me", 401},
	}
	for _, tc := range deny {
		if c := e.call(tc.tok, tc.method, tc.path, nil, nil); c != tc.want {
			t.Errorf("%s: got %d want %d", tc.name, c, tc.want)
		}
	}
	// Owner can read their own enrolment and complete the lesson.
	var o struct {
		Modules []struct{ Lessons []struct{ ID string } }
	}
	if c := e.call(studentA, "GET", "/api/enrolments/"+en.ID+"/outline", nil, &o); c != 200 {
		t.Fatalf("own outline: %d", c)
	}
	lid := o.Modules[0].Lessons[0].ID
	var prog struct{ Progress int }
	if c := e.call(studentA, "PUT", "/api/enrolments/"+en.ID+"/lessons/"+lid+"/completion", nil, &prog); c != 200 || prog.Progress != 100 {
		t.Errorf("complete: status %d progress %d", c, prog.Progress)
	}
	// Admin must not be able to mark another user's lesson complete.
	if c := e.call(adminA, "PUT", "/api/enrolments/"+en.ID+"/lessons/"+lid+"/completion", nil, nil); c != 404 {
		t.Errorf("admin wrote another user's progress: %d", c)
	}
	// No escalation: an author cannot assign the admin role (and lacks role:assign anyway).
	if c := e.call(authorA, "POST", "/api/users/"+uA.ID+"/roles", map[string]string{"role": "institution_admin"}, nil); c != 403 {
		t.Errorf("escalation: %d", c)
	}
	// The last institution admin cannot be removed.
	var me struct{ ID string }
	e.call(adminA, "GET", "/api/me", nil, &me)
	var users []struct {
		ID    string
		Roles []struct{ ID, Role string }
	}
	e.call(adminA, "GET", "/api/users", nil, &users)
	for _, u := range users {
		if u.ID == me.ID {
			if c := e.call(adminA, "DELETE", "/api/users/"+u.ID+"/roles/"+u.Roles[0].ID, nil, nil); c != 409 {
				t.Errorf("last admin removal: %d", c)
			}
		}
	}
	// Tenant deletion: platform only, confirmed by slug, cascades, frees emails.
	var tl []struct{ ID, Slug string }
	e.call(plat, "GET", "/api/platform/tenants", nil, &tl)
	var tidB string
	for _, x := range tl {
		if x.Slug == "b"+sfx {
			tidB = x.ID
		}
	}
	if tidB == "" {
		t.Fatal("tenant b not listed")
	}
	for _, tok := range []string{adminB, studentB, authorA, ""} {
		if c := e.call(tok, "DELETE", "/api/platform/tenants/"+tidB, map[string]string{"confirmSlug": "b" + sfx}, nil); c != 403 && c != 401 {
			t.Errorf("non-platform principal deleted a tenant: %d", c)
		}
	}
	if c := e.call(plat, "DELETE", "/api/platform/tenants/"+tidB, map[string]string{"confirmSlug": "wrong"}, nil); c != 400 {
		t.Errorf("delete without matching confirmation: %d", c)
	}
	if c := e.call(plat, "DELETE", "/api/platform/tenants/"+tidB, map[string]string{"confirmSlug": "b" + sfx}, nil); c != 204 {
		t.Fatalf("platform delete: %d", c)
	}
	if c := e.call(adminB, "GET", "/api/me", nil, nil); c != 401 {
		t.Errorf("deleted tenant's session still valid: %d", c)
	}
	if c := e.call("", "POST", "/api/auth/login", map[string]string{"email": "s-b-" + sfx + "@t.example", "password": pw}, nil); c != 401 {
		t.Errorf("deleted tenant's user can still sign in: %d", c)
	}
	if c := e.call(studentA, "GET", "/api/courses/"+course.ID, nil, nil); c != 200 {
		t.Errorf("deleting tenant b affected tenant a: %d", c)
	}
	if c := e.call(plat, "DELETE", "/api/platform/tenants/"+tidB, map[string]string{"confirmSlug": "b" + sfx}, nil); c != 404 {
		t.Errorf("second delete: %d", c)
	}
	// Login lockout after repeated failures.
	for i := 0; i < 5; i++ {
		e.call("", "POST", "/api/auth/login", map[string]string{"email": "s-a-" + sfx + "@t.example", "password": "wrong-password-1"}, nil)
	}
	if c := e.call("", "POST", "/api/auth/login", map[string]string{"email": "s-a-" + sfx + "@t.example", "password": pw}, nil); c != 401 {
		t.Errorf("account should be locked after repeated failures, got %d", c)
	}
}
