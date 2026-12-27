//go:build integration

package httpapi_test

import (
	"context"
	"net/http"
	"os"
	"testing"

	"lms-poc/internal/audit"
	"lms-poc/internal/authn"
	"lms-poc/internal/graph"
)

func TestRouteAuditCoverageLearning(t *testing.T) {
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
	e := newCrashEnv(t, store)

	checkPair := func(action, objectType, objectID, result string, actorID string) (audit.Event, audit.Event) {
		t.Helper()
		events, _, err := store.List(e.ctx, e.tenant, audit.Filter{Action: action, Limit: 500})
		if err != nil {
			t.Fatal(err)
		}
		var intent, outcome *audit.Event
		for i := range events {
			v := &events[i]
			if v.Phase == "intent" && action == "course.create" && v.ObjectID == nil {
				intent = v
				continue
			}
			if v.ObjectID == nil || *v.ObjectID != objectID {
				continue
			}
			if v.Phase == "intent" && intent == nil {
				intent = v
			}
			if v.Phase == "outcome" && outcome == nil {
				outcome = v
			}
		}
		if intent == nil || outcome == nil {
			t.Fatalf("%s object %s missing intent/outcome: %#v", action, objectID, events)
		}
		if intent.ObjectType != objectType || outcome.ObjectType != objectType || outcome.ObjectID == nil || *outcome.ObjectID != objectID || intent.ActorType != "user" || intent.ActorID == nil || *intent.ActorID != actorID || outcome.Result == nil || *outcome.Result != result || intent.ReasonCode != "none" || outcome.ReasonCode != "none" || intent.OperationID != outcome.OperationID || intent.RequestID != outcome.RequestID || intent.IPClass != "loopback" || outcome.IPClass != "loopback" {
			t.Fatalf("%s pair mismatch: want object=%s/%s actor=%s result=%s; intent type=%s actor=%v op=%s req=%s ip=%s; outcome type=%s id=%v result=%v op=%s req=%s ip=%s", action, objectType, objectID, actorID, result, intent.ObjectType, intent.ActorID, intent.OperationID, intent.RequestID, intent.IPClass, outcome.ObjectType, outcome.ObjectID, outcome.Result, outcome.OperationID, outcome.RequestID, outcome.IPClass)
		}
		return *intent, *outcome
	}
	verify := func() {
		t.Helper()
		v, err := store.Verify(e.ctx, e.tenant)
		if err != nil || !v.OK {
			t.Fatalf("tenant audit verify = %#v, %v", v, err)
		}
	}

	var course struct {
		ID string `json:"id"`
	}
	if code := e.call(e.token, http.MethodPost, "/api/courses", map[string]any{"title": "coverage", "modules": []any{map[string]any{"title": "module", "lessons": []any{map[string]any{"title": "lesson", "kind": "text", "body": "body", "minutes": 1}}}}}, &course); code != http.StatusCreated {
		t.Fatalf("course.create status=%d", code)
	}
	signer, err := authn.NewSigner(e.seed)
	if err != nil {
		t.Fatal(err)
	}
	adminClaims, err := signer.Verify(e.token)
	if err != nil {
		t.Fatal(err)
	}
	checkPair("course.create", "course", course.ID, "success", adminClaims.Subject)
	edit := map[string]any{"title": "coverage edited", "modules": []any{map[string]any{"title": "module", "lessons": []any{map[string]any{"title": "lesson", "kind": "text", "body": "body", "minutes": 1}}}}}
	if code := e.call(e.token, http.MethodPut, "/api/courses/"+course.ID+"/draft", edit, nil); code != http.StatusOK {
		t.Fatalf("course.edit status=%d", code)
	}
	checkPair("course.edit", "course", course.ID, "success", adminClaims.Subject)
	if code := e.call(e.token, http.MethodPost, "/api/courses/"+course.ID+"/publish", nil, nil); code != http.StatusOK {
		t.Fatalf("course.publish status=%d", code)
	}
	checkPair("course.publish", "course", course.ID, "success", adminClaims.Subject)

	studentID := graph.NewID("learning-student")
	studentEmail := studentID + "@example.test"
	tenant, err := e.g.Tenant(e.ctx, e.tenant)
	if err != nil {
		t.Fatal(err)
	}
	pwHash, err := authn.HashPassword(e.adminPW)
	if err != nil {
		t.Fatal(err)
	}
	if err := tenant.CreateUser(e.ctx, graph.User{ID: studentID, Email: studentEmail, DisplayName: "Learning Student", Status: "active", PwHash: pwHash}); err != nil {
		t.Fatal(err)
	}
	if err := e.g.PutEmail(e.ctx, studentEmail, graph.EmailEntry{TenantID: e.tenant, UserID: studentID}); err != nil {
		t.Fatal(err)
	}
	if err := tenant.AddBinding(e.ctx, graph.Binding{ID: graph.NewID("b"), UserID: studentID, Role: "student", ScopeKind: "tenant", ScopeID: e.tenant}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = e.g.DeleteEmail(context.Background(), studentEmail)
		_, _ = e.g.DeleteSessionsBySubject(context.Background(), studentID)
	})
	studentToken := e.login(studentEmail, e.adminPW)
	var enrollment struct {
		ID string `json:"id"`
	}
	path := "/api/courses/" + course.ID + "/enrolments"
	if code := e.call(studentToken, http.MethodPost, path, nil, &enrollment); code != http.StatusCreated {
		t.Fatalf("enrolment.create status=%d", code)
	}
	checkPair("enrolment.create", "enrolment", enrollment.ID, "success", studentID)
	var again struct {
		ID string `json:"id"`
	}
	if code := e.call(studentToken, http.MethodPost, path, nil, &again); code != http.StatusOK || again.ID != enrollment.ID {
		t.Fatalf("duplicate enrolment status=%d id=%q", code, again.ID)
	}
	checkPair("enrolment.create", "enrolment", enrollment.ID, "no_op", studentID)

	before, _, err := store.List(e.ctx, e.tenant, audit.Filter{Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	if code := e.call(studentToken, http.MethodGet, "/api/enrolments/"+enrollment.ID+"/outline", nil, nil); code != http.StatusOK {
		t.Fatalf("owner outline status=%d", code)
	}
	if code := e.call(studentToken, http.MethodGet, "/api/enrolments/"+enrollment.ID+"/lessons/"+lessonID(t, tenant, e.ctx, course.ID), nil, nil); code != http.StatusOK {
		t.Fatalf("owner lesson status=%d", code)
	}
	after, _, err := store.List(e.ctx, e.tenant, audit.Filter{Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	if len(before) != len(after) {
		t.Fatalf("owner reads wrote audit rows: before=%d after=%d", len(before), len(after))
	}
	lesson := lessonID(t, tenant, e.ctx, course.ID)
	if code := e.call(studentToken, http.MethodPut, "/api/enrolments/"+enrollment.ID+"/lessons/"+lesson+"/completion", nil, nil); code != http.StatusOK {
		t.Fatalf("progress.complete status=%d", code)
	}
	checkPair("progress.complete", "lesson", lesson, "success", studentID)
	if code := e.call(studentToken, http.MethodPut, "/api/enrolments/"+enrollment.ID+"/lessons/"+lesson+"/completion", nil, nil); code != http.StatusOK {
		t.Fatalf("repeat progress.complete status=%d", code)
	}
	checkPair("progress.complete", "lesson", lesson, "no_op", studentID)

	staffID := graph.NewID("learning-staff")
	staffEmail := staffID + "@example.test"
	if err := tenant.CreateUser(e.ctx, graph.User{ID: staffID, Email: staffEmail, DisplayName: "Learning Teacher", Status: "active", PwHash: pwHash}); err != nil {
		t.Fatal(err)
	}
	if err := e.g.PutEmail(e.ctx, staffEmail, graph.EmailEntry{TenantID: e.tenant, UserID: staffID}); err != nil {
		t.Fatal(err)
	}
	if err := tenant.AddBinding(e.ctx, graph.Binding{ID: graph.NewID("b"), UserID: staffID, Role: "teacher", ScopeKind: "course", ScopeID: course.ID}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = e.g.DeleteEmail(context.Background(), staffEmail)
		_, _ = e.g.DeleteSessionsBySubject(context.Background(), staffID)
	})
	staffToken := e.login(staffEmail, e.adminPW)
	if code := e.call(staffToken, http.MethodGet, "/api/enrolments/"+enrollment.ID+"/outline", nil, nil); code != http.StatusOK {
		t.Fatalf("non-owner outline status=%d", code)
	}
	checkPair("enrolment.read", "enrolment", enrollment.ID, "success", staffID)
	if code := e.call(staffToken, http.MethodGet, "/api/enrolments/"+enrollment.ID+"/lessons/"+lesson, nil, nil); code != http.StatusOK {
		t.Fatalf("non-owner lesson status=%d", code)
	}
	checkPair("lesson.read", "lesson", lesson, "success", staffID)

	for _, tc := range []struct{ method, path string }{{http.MethodPut, "/api/courses/" + course.ID + "/draft"}, {http.MethodPost, "/api/courses/" + course.ID + "/publish"}} {
		before, _, err = store.List(e.ctx, e.tenant, audit.Filter{Limit: 500})
		if err != nil {
			t.Fatal(err)
		}
		if code := e.call(studentToken, tc.method, tc.path, edit, nil); code != http.StatusForbidden {
			t.Fatalf("denied %s %s status=%d", tc.method, tc.path, code)
		}
		after, _, err = store.List(e.ctx, e.tenant, audit.Filter{Limit: 500})
		if err != nil {
			t.Fatal(err)
		}
		if len(after) != len(before)+1 {
			t.Fatalf("denied %s %s rows=%d, want one outcome-only row", tc.method, tc.path, len(after)-len(before))
		}
		last := after[0]
		if last.Phase != "outcome" || last.Action != map[string]string{http.MethodPut: "course.edit", http.MethodPost: "course.publish"}[tc.method] || last.ActorID == nil || *last.ActorID != studentID || last.Result == nil || *last.Result != "denied" || last.ReasonCode != "permission_denied" {
			t.Fatalf("denied event = %#v", last)
		}
	}
	var emptyCourse struct {
		ID string `json:"id"`
	}
	if code := e.call(e.token, http.MethodPost, "/api/courses", map[string]any{"title": "empty", "modules": []any{}}, &emptyCourse); code != http.StatusCreated {
		t.Fatalf("empty course.create status=%d", code)
	}
	before, _, err = store.List(e.ctx, e.tenant, audit.Filter{Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	if code := e.call(e.token, http.MethodPost, "/api/courses/"+emptyCourse.ID+"/publish", nil, nil); code != http.StatusUnprocessableEntity {
		t.Fatalf("empty course.publish status=%d", code)
	}
	after, _, err = store.List(e.ctx, e.tenant, audit.Filter{Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatal("validation failure wrote audit rows")
	}
	verify()
	unresolved, _, err := store.List(e.ctx, e.tenant, audit.Filter{Unresolved: true, Limit: 500})
	if err != nil || len(unresolved) != 0 {
		t.Fatalf("unresolved tenant audit intents = %d, err=%v", len(unresolved), err)
	}
}

func lessonID(t *testing.T, tenant *graph.Tenant, ctx context.Context, courseID string) string {
	t.Helper()
	k, err := tenant.GetCourse(ctx, courseID)
	if err != nil {
		t.Fatal(err)
	}
	v, err := tenant.GetVersion(ctx, courseID, k.LatestVersion)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Modules) == 0 || len(v.Modules[0].Lessons) == 0 {
		t.Fatal("course has no lesson")
	}
	return v.Modules[0].Lessons[0].ID
}
