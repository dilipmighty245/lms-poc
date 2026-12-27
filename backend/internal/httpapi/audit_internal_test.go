//go:build integration

package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"lms-poc/internal/audit"
	"lms-poc/internal/authn"
)

func TestAuditCrashBoundaries(t *testing.T) {
	dsn := os.Getenv("LMS_AUDIT_DSN")
	if dsn == "" || os.Getenv("LMS_AUDIT_MIGRATE_DSN") == "" {
		t.Skip("audit DSNs are required")
	}
	ctx := context.Background()
	store, err := audit.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	signer, err := authn.NewSigner(authn.GenerateSeed())
	if err != nil {
		t.Fatal(err)
	}
	t.Run("unreported_outcome_recorded_as_unknown", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			panic bool
		}{{"return_without_outcome", false}, {"panic_after_intent", true}} {
			t.Run(tc.name, func(t *testing.T) {
				s := New(nil, signer, store, Config{})
				s.route("POST", "/t/noreport", Public, audited("course.create"), func(c *Call) {
					if !c.BeginAudit("course", "") {
						return
					}
					if tc.panic {
						panic("test panic")
					}
				})
				r := httptest.NewRequest(http.MethodPost, "/t/noreport", nil)
				w := httptest.NewRecorder()
				s.Handler().ServeHTTP(w, r)
				if tc.panic && w.Code != http.StatusInternalServerError {
					t.Fatalf("panic status = %d, want 500", w.Code)
				}
				events, _, err := store.List(ctx, audit.PlatformChain, audit.Filter{Action: "course.create", Limit: 10})
				if err != nil {
					t.Fatal(err)
				}
				if len(events) < 2 {
					t.Fatalf("got %d events, want intent/outcome pair", len(events))
				}
				intent, outcome := events[1], events[0]
				if intent.Phase != "intent" || outcome.Phase != "outcome" || intent.OperationID != outcome.OperationID {
					t.Fatalf("events are not a linked intent/outcome pair: %#v %#v", intent, outcome)
				}
				if outcome.Result == nil || *outcome.Result != "unknown" || outcome.ReasonCode != "unknown_state" || outcome.ChainID != audit.PlatformChain || outcome.ActorType != "anonymous" {
					t.Fatalf("unexpected outcome: %#v", outcome)
				}
			})
		}
	})
}
