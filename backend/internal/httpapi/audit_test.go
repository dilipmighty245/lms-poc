package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"lms-poc/internal/audit"
)

func TestAuditObjectTypeForEveryAction(t *testing.T) {
	for _, action := range audit.Actions() {
		objectType := auditObjectType(action)
		if objectType == "" {
			t.Errorf("action %q has no object type", action)
			continue
		}
		result := "denied"
		e := audit.Event{OperationID: "op-test", Phase: "outcome", ChainID: audit.PlatformChain,
			ActorType: "anonymous", Action: action, ObjectType: objectType, Result: &result,
			ReasonCode: "permission_denied", RequestID: "req-test", IPClass: "unknown"}
		if err := audit.Validate(e); err != nil {
			t.Errorf("action %q object type %q: %v", action, objectType, err)
		}
	}
}

func TestAuditFilterValidation(t *testing.T) {
	for _, raw := range []string{"limit=0", "limit=201", "limit=no", "from=yesterday", "to=2026-01-01", "unresolved=maybe"} {
		r := httptest.NewRequest(http.MethodGet, "/api/audit/events?"+raw, nil)
		if _, ok := auditFilter(r); ok {
			t.Errorf("auditFilter(%q) accepted invalid query", raw)
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/api/audit/events?limit=200&from=2026-12-27T12:00:00%2B05:30&unresolved=true", nil)
	f, ok := auditFilter(r)
	if !ok || f.Limit != 200 || !f.Unresolved || f.From.Location() != time.UTC {
		t.Fatalf("auditFilter(valid) = %#v, %v", f, ok)
	}
}

func TestIPClassUsesRemoteAddrOnly(t *testing.T) {
	cases := map[string]string{
		"127.0.0.1:8090": "loopback", "[::1]:8090": "loopback",
		"10.1.2.3:8090": "private", "172.31.1.2:8090": "private", "192.168.1.2:8090": "private",
		"fc00::1:8090": "unknown", "[fd00::1]:8090": "private", "[fe80::1]:8090": "private",
		"8.8.8.8:8090": "public", "[2606:4700:4700::1111]:443": "public", "garbage": "unknown",
	}
	for remote, want := range cases {
		if got := ipClass(remote); got != want {
			t.Errorf("ipClass(%q) = %q, want %q", remote, got, want)
		}
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "8.8.8.8:8090"
	r.Header.Set("X-Forwarded-For", "127.0.0.1")
	if got := ipClass(r.RemoteAddr); got != "public" {
		t.Fatalf("forwarded header affected ip class: %q", got)
	}
}

func TestOutcomeMapping(t *testing.T) {
	cases := map[string][2]string{
		"success": {"success", "none"}, "denied:permission_denied": {"denied", "permission_denied"},
		"error:validation_failed": {"error", "validation_failed"}, "partial": {"partial", "partial_write"},
		"unknown": {"unknown", "unknown_state"}, "no_op": {"no_op", "none"},
	}
	for report, want := range cases {
		got := outcomeMapping(report)
		if got != want {
			t.Errorf("outcomeMapping(%q) = %v, want %v", report, got, want)
		}
	}
}

func TestBeginAuditOnNoAuditRouteFailsClosed(t *testing.T) {
	s := New(nil, nil, nil, Config{})
	s.route("POST", "/t/no-audit", Public, noAudit("test route"), func(c *Call) {
		if c.BeginAudit("course", "") {
			t.Fatal("BeginAudit unexpectedly succeeded for a NoAudit route")
		}
	})
	r := httptest.NewRequest("POST", "/t/no-audit", nil)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 500 {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	if got := w.Body.String(); got != "{\"error\":\"internal error\"}\n" {
		t.Fatalf("body = %q, want internal error JSON", got)
	}
}
