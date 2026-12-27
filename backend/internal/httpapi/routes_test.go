package httpapi

import (
	"strings"
	"testing"

	"lms-poc/internal/authz"
)

// CI gate: every route must declare a policy, and permissions must be defined.
func TestEveryRouteHasPolicy(t *testing.T) {
	s := New(nil, nil, Config{})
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

// Only the sign-in family may be public.
func TestPublicRoutesAllowList(t *testing.T) {
	allowed := map[string]bool{"/healthz": true, "/api/auth/login": true, "/api/auth/refresh": true, "/api/platform/bootstrap": true}
	for _, r := range New(nil, nil, Config{}).Routes() {
		if r.Policy == Public && !allowed[r.Pattern] {
			t.Errorf("unexpected public route %s %s", r.Method, r.Pattern)
		}
	}
}
