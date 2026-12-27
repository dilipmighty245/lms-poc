//go:build integration

package graph

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

func TestVersionHashPersistence(t *testing.T) {
	if os.Getenv("KUBECONFIG") == "" {
		t.Skip("KUBECONFIG is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	g, err := Connect(ctx, os.Getenv("KUBECONFIG"))
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	id := NewID("hash-test")
	if err := g.CreateInstitution(ctx, Institution{ID: id, Name: "Hash test", Slug: id, Country: "GB", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, done := context.WithTimeout(context.Background(), 20*time.Second)
		defer done()
		if err := g.DeleteInstitution(ctx, id); err != nil {
			t.Errorf("fixture cleanup failed: %v", err)
		}
	})
	tenant, err := g.Tenant(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	original := Version{Number: 1, State: "draft", Outcomes: []string{"Outcome"}, Modules: []Module{{ID: NewID("m"), Title: "Module", Lessons: []Lesson{{ID: NewID("l"), Title: "Lesson", Kind: "text", Body: "original", Minutes: 5}}}}}
	first, second := NewID("course"), NewID("course")
	for _, cid := range []string{first, second} {
		if err := tenant.CreateCourse(ctx, Course{ID: cid, Title: "Course", LatestVersion: 1}, original); err != nil {
			t.Fatal(err)
		}
		v, err := tenant.GetVersion(ctx, cid, 1)
		if err != nil || v.ContentHash != "" {
			t.Fatal("draft hash must be empty")
		}
		if err := tenant.Publish(ctx, cid, 1, 123); err != nil {
			t.Fatal(err)
		}
	}
	a, err := tenant.GetVersion(ctx, first, 1)
	if err != nil {
		t.Fatal(err)
	}
	b, err := tenant.GetVersion(ctx, second, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.ContentHash) != 64 || a.ContentHash != b.ContentHash {
		t.Fatal("identical trees did not persist equal hashes")
	}
	oldHash := a.ContentHash
	for name, write := range map[string]func() error{
		"replace published": func() error { return tenant.ReplaceDraft(ctx, first, 1, Course{}, nil, nil) },
		"republish":         func() error { return tenant.Publish(ctx, first, 1, 456) },
	} {
		if err := write(); !errors.Is(err, ErrImmutableVersion) {
			t.Fatalf("%s error=%v", name, err)
		}
	}
	if err := tenant.CreateCourse(ctx, Course{ID: first, LatestVersion: 1}, original); !errors.Is(err, ErrExists) {
		t.Fatalf("recreate error=%v", err)
	}
	if err := tenant.AddDraftVersion(ctx, first, original); !errors.Is(err, ErrExists) {
		t.Fatalf("overwrite error=%v", err)
	}
	original.Number = 2
	original.Modules[0].Lessons[0].Body = "edited"
	if err := tenant.AddDraftVersion(ctx, first, original); err != nil {
		t.Fatal(err)
	}
	if err := tenant.Publish(ctx, first, 2, 456); err != nil {
		t.Fatal(err)
	}
	old, err := tenant.GetVersion(ctx, first, 1)
	if err != nil || old.ContentHash != oldHash {
		t.Fatal("old hash changed")
	}
	next, err := tenant.GetVersion(ctx, first, 2)
	if err != nil || next.ContentHash == oldHash {
		t.Fatal("edit did not change next hash")
	}
	if err := tenant.ReplaceDraft(ctx, first, 1, Course{}, nil, nil); !errors.Is(err, ErrImmutableVersion) {
		t.Fatalf("edit retired error=%v", err)
	}
}
