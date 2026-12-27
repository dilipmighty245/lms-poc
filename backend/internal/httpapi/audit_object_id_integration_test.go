//go:build integration

package httpapi_test

import (
	"context"
	"net/http"
	"os"
	"testing"

	"lms-poc/internal/audit"
)

func TestCourseOutcomeFailureKeepsObjectIDOnIntent(t *testing.T) {
	for _, name := range []string{"KUBECONFIG", "LMS_AUDIT_DSN", "LMS_AUDIT_MIGRATE_DSN", "LMS_AUDIT_RUNTIME_PASSWORD"} {
		if os.Getenv(name) == "" {
			t.Skip(name + " is required")
		}
	}
	base, err := audit.Open(context.Background(), os.Getenv("LMS_AUDIT_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(base.Close)
	store := &crashStore{Store: base, failPhase: "outcome"}
	e := newCrashEnv(t, store)
	if code := e.createCourse("unresolved object id"); code != http.StatusCreated {
		t.Fatalf("create status=%d", code)
	}
	unresolved, err := store.Unresolved(e.ctx, e.tenant, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range unresolved {
		if event.Action == "course.create" && event.ObjectType == "course" && event.ObjectID != nil && *event.ObjectID != "" {
			return
		}
	}
	t.Fatalf("course.create unresolved intent has no object id: %#v", unresolved)
}
