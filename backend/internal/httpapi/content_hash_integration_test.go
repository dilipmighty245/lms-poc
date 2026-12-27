//go:build integration

package httpapi_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"lms-poc/internal/audit"
	"lms-poc/internal/graph"
)

func TestPublishedContentHash(t *testing.T) {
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
	tenant, err := e.g.Tenant(e.ctx, e.tenant)
	if err != nil {
		t.Fatal(err)
	}
	mods := []graph.Module{{ID: graph.NewID("m"), Title: "Module", Lessons: []graph.Lesson{{ID: graph.NewID("l"), Title: "Lesson", Kind: "text", Body: "original", Minutes: 5}}}}
	create := func() string {
		t.Helper()
		id := graph.NewID("hash-course")
		if err := tenant.CreateCourse(e.ctx, graph.Course{ID: id, Title: "Hash", LatestVersion: 1}, graph.Version{Number: 1, State: "draft", Outcomes: []string{"Outcome"}, Modules: mods}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	first, second := create(), create() // Same content and identities; different courses.
	detail := func(id string) map[string]any {
		t.Helper()
		var out map[string]any
		if code := e.call(e.token, "GET", "/api/courses/"+id, nil, &out); code != 200 {
			t.Fatalf("detail status=%d", code)
		}
		return out
	}
	if _, ok := detail(first)["contentHash"]; ok {
		t.Fatal("draft exposes hash")
	}
	publish := func(id string) {
		t.Helper()
		if code := e.call(e.token, "POST", "/api/courses/"+id+"/publish", nil, nil); code != 200 {
			t.Fatalf("publish status=%d", code)
		}
	}
	publish(first)
	publish(second)
	hash, ok := detail(first)["contentHash"].(string)
	if !ok || len(hash) != 64 {
		t.Fatal("published hash missing")
	}
	if detail(second)["contentHash"] != hash {
		t.Fatal("identical version trees differ across courses")
	}
	var enrol struct{ ID string }
	if code := e.call(e.token, "POST", "/api/courses/"+first+"/enrolments", nil, &enrol); code != 201 {
		t.Fatalf("enrol status=%d", code)
	}
	if err := tenant.ReplaceDraft(e.ctx, first, 1, graph.Course{}, nil, nil); !errors.Is(err, graph.ErrImmutableVersion) {
		t.Fatalf("published edit error=%v", err)
	}
	if err := tenant.Publish(e.ctx, first, 1, time.Now().Unix()); !errors.Is(err, graph.ErrImmutableVersion) {
		t.Fatalf("republish error=%v", err)
	}
	if err := tenant.AddDraftVersion(e.ctx, first, graph.Version{Number: 1, State: "draft", Modules: mods}); !errors.Is(err, graph.ErrExists) {
		t.Fatalf("existing version overwrite error=%v", err)
	}
	mods[0].Lessons[0].Body = "edited"
	if err := tenant.AddDraftVersion(e.ctx, first, graph.Version{Number: 2, State: "draft", Outcomes: []string{"Outcome"}, Modules: mods}); err != nil {
		t.Fatal(err)
	}
	v, err := tenant.GetVersion(e.ctx, first, 2)
	if err != nil || v.ContentHash != "" {
		t.Fatal("successor draft has hash or cannot read")
	}
	if detail(first)["contentHash"] != hash {
		t.Fatal("draft changed live hash")
	}
	publish(first)
	if detail(first)["contentHash"] == hash {
		t.Fatal("lesson edit did not change hash")
	}
	old, err := tenant.GetVersion(e.ctx, first, 1)
	if err != nil || old.ContentHash != hash {
		t.Fatal("old hash changed")
	}
	if err := tenant.ReplaceDraft(e.ctx, first, 1, graph.Course{}, nil, nil); !errors.Is(err, graph.ErrImmutableVersion) {
		t.Fatalf("retired edit error=%v", err)
	}
	var outline map[string]any
	if code := e.call(e.token, "GET", "/api/enrolments/"+enrol.ID+"/outline", nil, &outline); code != 200 {
		t.Fatalf("outline status=%d", code)
	}
	if outline["contentHash"] != hash {
		t.Fatal("outline lost pinned version hash")
	}
	events, _, err := store.List(e.ctx, e.tenant, audit.Filter{Action: "course.publish", Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	successes := 0
	for _, event := range events {
		if event.Phase == "outcome" && event.Result != nil && *event.Result == "success" {
			successes++
		}
	}
	if successes != 3 {
		t.Fatalf("successful publish outcomes=%d want 3", successes)
	}
}
