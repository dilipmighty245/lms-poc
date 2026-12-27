package httpapi

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lms-poc/internal/audit"
	"lms-poc/internal/authz"
)

// CI gate: every route must declare a policy, and permissions must be defined.
func TestEveryRouteHasPolicy(t *testing.T) {
	s := New(nil, nil, nil, Config{})
	if len(s.Routes()) == 0 {
		t.Fatal("no routes registered")
	}
	for _, r := range s.Routes() {
		if r.Policy == "" {
			t.Errorf("%s %s has no policy", r.Method, r.Pattern)
		}
		if !strings.HasPrefix(r.Policy, "@") && !authz.ValidPermission(r.Policy) {
			t.Errorf("%s %s uses undefined permission %q", r.Method, r.Pattern, r.Policy)
		}
	}
}

func TestAuditedRoutesUseDesignActionsAndNoLegacyAudit(t *testing.T) {
	want := map[string]string{
		"POST /api/auth/login": "auth.attempt", "POST /api/auth/refresh": "auth.attempt",
		"POST /api/auth/password/change": "auth.password.change",
		"POST /api/auth/logout":          "auth.logout", "POST /api/platform/bootstrap": "auth.attempt",
		"POST /api/platform/tenants": "tenant.provision", "GET /api/platform/tenants": "tenant.list",
		"DELETE /api/platform/tenants/{id}": "tenant.delete", "GET /api/users": "user.list",
		"POST /api/users": "user.create", "POST /api/users/{id}/roles": "role.assign",
		"DELETE /api/users/{id}/roles/{binding}": "role.remove", "POST /api/courses": "course.create",
		"PUT /api/courses/{id}/draft": "course.edit", "POST /api/courses/{id}/publish": "course.publish",
		"POST /api/courses/{id}/enrolments": "enrolment.create", "GET /api/enrolments/{id}/outline": "enrolment.read",
		"GET /api/enrolments/{id}/lessons/{lesson}":            "lesson.read",
		"PUT /api/enrolments/{id}/lessons/{lesson}/completion": "progress.complete",
	}
	for _, r := range New(nil, nil, nil, Config{}).Routes() {
		key := r.Method + " " + r.Pattern
		if action, ok := want[key]; ok {
			if r.Audit.Action != action {
				t.Errorf("%s action = %q, want %q", key, r.Audit.Action, action)
			}
			delete(want, key)
		}
	}
	for key := range want {
		t.Errorf("missing audited route %s", key)
	}

	path := filepath.Join("server.go")
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := parser.ParseFile(token.NewFileSet(), path, contents, parser.AllErrors); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(contents), "func (c *Call) Audit(") {
		t.Fatal("deprecated Call.Audit method remains")
	}
}

func TestEveryRouteHasAuditDeclaration(t *testing.T) {
	noAudit := map[string]bool{
		"GET /healthz": true, "GET /api/me": true, "GET /api/me/dashboard": true,
		"GET /api/me/enrolments": true, "GET /api/roles": true,
		"GET /api/courses": true, "GET /api/courses/{id}": true, "GET /api/courses/{id}/draft": true,
	}
	gotNoAudit := map[string]bool{}
	for _, r := range New(nil, nil, nil, Config{}).Routes() {
		field := reflect.ValueOf(r).FieldByName("Audit")
		if !field.IsValid() {
			t.Fatalf("RouteInfo has no Audit declaration")
		}
		decl := field.Interface()
		v := reflect.ValueOf(decl)
		action := v.FieldByName("Action").String()
		skipped := v.FieldByName("NoAudit").Bool()
		key := r.Method + " " + r.Pattern
		if skipped {
			gotNoAudit[key] = true
			if !noAudit[key] {
				t.Errorf("unexpected NoAudit route %s", key)
			}
			if r.Method != "GET" {
				t.Errorf("mutating route %s uses NoAudit", key)
			}
		} else if action == "" {
			t.Errorf("%s has no audit action or NoAudit", key)
		} else if !audit.ValidAction(action) {
			t.Errorf("%s uses invalid audit action %q", key, action)
		}
	}
	if !reflect.DeepEqual(gotNoAudit, noAudit) {
		t.Errorf("NoAudit routes = %v, want %v", gotNoAudit, noAudit)
	}
}

// Only the sign-in family may be public.
func TestPublicRoutesAllowList(t *testing.T) {
	allowed := map[string]bool{"/healthz": true, "/api/auth/login": true, "/api/auth/refresh": true, "/api/platform/bootstrap": true}
	for _, r := range New(nil, nil, nil, Config{}).Routes() {
		if r.Policy == Public && !allowed[r.Pattern] {
			t.Errorf("unexpected public route %s %s", r.Method, r.Pattern)
		}
	}
}
