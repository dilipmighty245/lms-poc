//go:build integration

package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"testing"

	"lms-poc/internal/audit"
	"lms-poc/internal/authn"
	"lms-poc/internal/authz"
	"lms-poc/internal/graph"
)

func TestLaterGraphWriteFailuresAreAuditedPartial(t *testing.T) {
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
	assertPartial := func(action string) {
		t.Helper()
		events, _, err := store.List(e.ctx, e.tenant, audit.Filter{Action: action, Limit: 20})
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			if event.Phase == "outcome" && event.Result != nil && *event.Result == "partial" && event.ReasonCode == "partial_write" {
				return
			}
		}
		t.Fatalf("%s events lack partial outcome: %#v", action, events)
	}
	create := func(title string) (string, string) {
		t.Helper()
		var course struct {
			ID string `json:"id"`
		}
		in := map[string]any{"title": title, "modules": []any{map[string]any{"title": "module", "lessons": []any{map[string]any{"title": "lesson", "kind": "text", "body": "body", "minutes": 1}}}}}
		if code := e.call(e.token, http.MethodPost, "/api/courses", in, &course); code != http.StatusCreated {
			t.Fatalf("create status=%d", code)
		}
		version, err := e.g.Tenant(e.ctx, e.tenant)
		if err != nil {
			t.Fatal(err)
		}
		v, err := version.GetVersion(e.ctx, course.ID, 1)
		if err != nil {
			t.Fatal(err)
		}
		return course.ID, v.Modules[0].Lessons[0].ID
	}

	editID, _ := create("partial edit")
	e.g.FailNextVersionWriteForTest(errors.New("injected second write failure"))
	edit := map[string]any{"title": "changed", "modules": []any{map[string]any{"title": "replacement", "lessons": []any{map[string]any{"title": "lesson", "kind": "text", "body": "body", "minutes": 1}}}}}
	if code := e.call(e.token, http.MethodPut, "/api/courses/"+editID+"/draft", edit, nil); code != http.StatusInternalServerError {
		t.Fatalf("edit status=%d", code)
	}
	assertPartial("course.edit")

	publishID, _ := create("partial publish")
	e.g.FailNextVersionWriteForTest(errors.New("injected second write failure"))
	if code := e.call(e.token, http.MethodPost, "/api/courses/"+publishID+"/publish", nil, nil); code != http.StatusInternalServerError {
		t.Fatalf("publish status=%d", code)
	}
	assertPartial("course.publish")

	completeID, lessonID := create("partial completion")
	if code := e.call(e.token, http.MethodPost, "/api/courses/"+completeID+"/publish", nil, nil); code != http.StatusOK {
		t.Fatalf("publish completion course status=%d", code)
	}
	var enrol struct {
		ID string `json:"id"`
	}
	if code := e.call(e.token, http.MethodPost, "/api/courses/"+completeID+"/enrolments", nil, &enrol); code != http.StatusCreated {
		t.Fatalf("enrol status=%d", code)
	}
	e.g.FailNextVersionWriteForTest(errors.New("injected second write failure"))
	if code := e.call(e.token, http.MethodPut, "/api/enrolments/"+enrol.ID+"/lessons/"+lessonID+"/completion", nil, nil); code != http.StatusInternalServerError {
		t.Fatalf("complete status=%d", code)
	}
	assertPartial("progress.complete")
	tenant, err := e.g.Tenant(e.ctx, e.tenant)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tenant.GetEnrolment(e.ctx, enrol.ID); err != nil {
		t.Fatalf("partial completion lost enrolment: %v", err)
	}
	completions, err := tenant.Completions(e.ctx, enrol.ID)
	if err != nil || len(completions) != 1 || completions[lessonID] == 0 {
		t.Fatal("partial completion lost recorded progress")
	}
	var retry struct {
		Progress         int
		CompletedLessons int
		TotalLessons     int
	}
	if code := e.call(e.token, http.MethodPut, "/api/enrolments/"+enrol.ID+"/lessons/"+lessonID+"/completion", nil, &retry); code != http.StatusOK {
		t.Fatalf("completion retry status=%d", code)
	}
	if retry.Progress != 100 || retry.CompletedLessons != 1 || retry.TotalLessons != 1 {
		t.Fatalf("retry progress=%+v", retry)
	}
	after, err := tenant.Completions(e.ctx, enrol.ID)
	if err != nil || len(after) != 1 || after[lessonID] != completions[lessonID] {
		t.Fatal("completion retry changed original progress")
	}
}

func TestScopedCourseEditDenialHasOutcomeOnlyAudit(t *testing.T) {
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
	create := func(title string) string {
		t.Helper()
		var course struct {
			ID string `json:"id"`
		}
		in := map[string]any{"title": title, "modules": []any{map[string]any{"title": "module", "lessons": []any{map[string]any{"title": "lesson", "kind": "text", "body": "body", "minutes": 1}}}}}
		if code := e.call(e.token, http.MethodPost, "/api/courses", in, &course); code != http.StatusCreated {
			t.Fatalf("create status=%d", code)
		}
		return course.ID
	}
	courseA, courseB := create("scope A"), create("scope B")
	tenant, err := e.g.Tenant(e.ctx, e.tenant)
	if err != nil {
		t.Fatal(err)
	}
	userID, email := graph.NewID("scope-user"), graph.NewID("scope")+"@example.test"
	password := "Scoped-editor-password-743!"
	hash, err := authn.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if err := tenant.CreateUser(e.ctx, graph.User{ID: userID, Email: email, DisplayName: "Scoped editor", Status: "active", PwHash: hash}); err != nil {
		t.Fatal(err)
	}
	if err := e.g.PutEmail(e.ctx, email, graph.EmailEntry{TenantID: e.tenant, UserID: userID}); err != nil {
		t.Fatal(err)
	}
	roleName := graph.NewID("course-editor")
	if err := tenant.CreateRole(e.ctx, graph.Role{Name: roleName, Permissions: []string{authz.CourseEdit}}); err != nil {
		t.Fatal(err)
	}
	if err := tenant.AddBinding(e.ctx, graph.Binding{ID: graph.NewID("binding"), UserID: userID, Role: roleName, ScopeKind: authz.ScopeCourse, ScopeID: courseA}); err != nil {
		t.Fatal(err)
	}
	token := e.login(email, password)
	in := map[string]any{"title": "forbidden edit", "modules": []any{map[string]any{"title": "module", "lessons": []any{map[string]any{"title": "lesson", "kind": "text", "body": "body", "minutes": 1}}}}}
	if code := e.call(token, http.MethodPut, "/api/courses/"+courseB+"/draft", in, nil); code != http.StatusForbidden {
		t.Fatalf("edit status=%d", code)
	}
	events, _, err := store.List(e.ctx, e.tenant, audit.Filter{Action: "course.edit", Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	var match []audit.Event
	for _, event := range events {
		match = append(match, event)
	}
	if len(match) != 1 || match[0].Phase != "outcome" || match[0].Result == nil || *match[0].Result != "denied" || match[0].ReasonCode != "permission_denied" {
		t.Fatalf("course B denial events = %#v", match)
	}
}

func TestUnknownLessonReadIsNotAudited(t *testing.T) {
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
	var course struct {
		ID string `json:"id"`
	}
	in := map[string]any{"title": "lesson privacy", "modules": []any{map[string]any{"title": "module", "lessons": []any{map[string]any{"title": "lesson", "kind": "text", "body": "body", "minutes": 1}}}}}
	if code := e.call(e.token, http.MethodPost, "/api/courses", in, &course); code != http.StatusCreated {
		t.Fatalf("create status=%d", code)
	}
	if code := e.call(e.token, http.MethodPost, "/api/courses/"+course.ID+"/publish", nil, nil); code != http.StatusOK {
		t.Fatalf("publish status=%d", code)
	}
	var enrol struct {
		ID string `json:"id"`
	}
	if code := e.call(e.token, http.MethodPost, "/api/courses/"+course.ID+"/enrolments", nil, &enrol); code != http.StatusCreated {
		t.Fatalf("enrol status=%d", code)
	}
	tenant, err := e.g.Tenant(e.ctx, e.tenant)
	if err != nil {
		t.Fatal(err)
	}
	staffID, staffEmail := graph.NewID("lesson-reader"), graph.NewID("lesson-reader")+"@example.test"
	password := "Lesson-reader-password-754!"
	hash, err := authn.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if err := tenant.CreateUser(e.ctx, graph.User{ID: staffID, Email: staffEmail, DisplayName: "Lesson reader", Status: "active", PwHash: hash}); err != nil {
		t.Fatal(err)
	}
	if err := e.g.PutEmail(e.ctx, staffEmail, graph.EmailEntry{TenantID: e.tenant, UserID: staffID}); err != nil {
		t.Fatal(err)
	}
	roleName := graph.NewID("lesson-reader-role")
	if err := tenant.CreateRole(e.ctx, graph.Role{Name: roleName, Permissions: []string{authz.EnrolmentRead, authz.LessonRead}}); err != nil {
		t.Fatal(err)
	}
	if err := tenant.AddBinding(e.ctx, graph.Binding{ID: graph.NewID("lesson-reader-binding"), UserID: staffID, Role: roleName, ScopeKind: authz.ScopeTenant}); err != nil {
		t.Fatal(err)
	}
	staffToken := e.login(staffEmail, password)
	nonsense := "lesson_privacy_unknown_identifier_927"
	if code := e.call(staffToken, http.MethodGet, "/api/enrolments/"+enrol.ID+"/lessons/"+nonsense, nil, nil); code != http.StatusNotFound {
		t.Fatalf("lesson status=%d", code)
	}
	events, _, err := store.List(e.ctx, e.tenant, audit.Filter{Action: "lesson.read", Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.ObjectID != nil && *event.ObjectID == nonsense {
			t.Fatalf("unknown lesson id was audited: %#v", event)
		}
	}
}
