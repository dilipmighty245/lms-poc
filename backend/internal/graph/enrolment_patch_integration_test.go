//go:build integration

package graph

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

func TestEnrolmentActivityPatchPreservesProgress(t *testing.T) {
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
	tenantID := NewID("enrolment-patch")
	if err := g.CreateInstitution(ctx, Institution{ID: tenantID, Name: "Enrolment patch test", Slug: tenantID, Country: "GB", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, done := context.WithTimeout(context.Background(), 20*time.Second)
		defer done()
		if err := g.DeleteInstitution(cleanup, tenantID); err != nil {
			t.Errorf("fixture cleanup: %v", err)
		}
	})
	tenant, err := g.Tenant(ctx, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	userID, courseID := NewID("user"), NewID("course")
	if err := tenant.CreateUser(ctx, User{ID: userID, Email: userID + "@example.test", DisplayName: "Learner", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	firstLesson, secondLesson := NewID("lesson"), NewID("lesson")
	if err := tenant.CreateCourse(ctx, Course{ID: courseID, Title: "Course", LatestVersion: 1}, Version{Number: 1, State: "draft", Modules: []Module{{ID: NewID("module"), Title: "Module", Lessons: []Lesson{{ID: firstLesson, Title: "First", Kind: "text", Body: "First lesson"}, {ID: secondLesson, Title: "Second", Kind: "text", Body: "Second lesson"}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := tenant.Publish(ctx, courseID, 1, 100); err != nil {
		t.Fatal(err)
	}
	want := Enrolment{ID: NewID("enrolment"), UserID: userID, CourseID: courseID, Version: 1, Status: "active", EnrolledAt: 100, LastActivity: 100}
	if err := tenant.CreateEnrolment(ctx, want); err != nil {
		t.Fatal(err)
	}
	if err := tenant.Complete(ctx, want.ID, firstLesson, 200); err != nil {
		t.Fatal(err)
	}
	want.LastActivity = 200
	node, err := tenant.inst.GetEnrolments(ctx, want.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Keep a genuine old version to provoke a server-side conflict after a metadata update.
	snapshot := *node
	snapshot.Enrolment = node.Enrolment.DeepCopy()
	assertProgress := func(t *testing.T, completions int) {
		t.Helper()
		stored, err := g.typed.DirectoryLmsV1().Enrolments().Get(ctx, node.GetName(), metav1.GetOptions{})
		if err != nil {
			t.Fatalf("enrolment lost: %v", err)
		}
		if got := enrolmentFrom(stored.Spec); got != want {
			t.Fatalf("unexpected enrolment change: got=%+v want=%+v", got, want)
		}
		cached, err := tenant.GetEnrolment(ctx, want.ID)
		if err != nil || *cached != want {
			t.Fatalf("immediate cached read mismatch: got=%+v err=%v", cached, err)
		}
		done, err := tenant.Completions(ctx, want.ID)
		if err != nil || len(done) != completions || done[firstLesson] != 200 {
			t.Fatalf("completion lost or changed: count=%d first=%d err=%v", len(done), done[firstLesson], err)
		}
	}
	assertProgress(t, 1)
	t.Run("cancelled patch", func(t *testing.T) {
		cancelled, stop := context.WithCancel(ctx)
		stop()
		if err := tenant.patchEnrolmentActivity(cancelled, &snapshot, 999); !errors.Is(err, context.Canceled) {
			t.Fatalf("patch error=%v want cancellation", err)
		}
		assertProgress(t, 1)
	})
	t.Run("server rejected stale patch", func(t *testing.T) {
		_, err := g.typed.DirectoryLmsV1().Enrolments().Patch(ctx, node.GetName(), types.MergePatchType, []byte(`{"metadata":{"annotations":{"test-note":"keep"}}}`), metav1.PatchOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if err := tenant.patchEnrolmentActivity(ctx, &snapshot, 999); !apierrors.IsConflict(err) {
			t.Fatalf("patch error=%v want real Kubernetes conflict", err)
		}
		assertProgress(t, 1)
	})
	// Re-completing an existing lesson remains idempotent, including its timestamp.
	if err := tenant.Complete(ctx, want.ID, firstLesson, 300); err != nil {
		t.Fatal(err)
	}
	assertProgress(t, 1)
	if err := tenant.Complete(ctx, want.ID, secondLesson, 400); err != nil {
		t.Fatal(err)
	}
	want.LastActivity = 400
	assertProgress(t, 2)
	stored, err := g.typed.DirectoryLmsV1().Enrolments().Get(ctx, node.GetName(), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if stored.Annotations["test-note"] != "keep" {
		t.Fatal("activity patch changed unrelated metadata")
	}
	done, err := tenant.Completions(ctx, want.ID)
	if err != nil || done[secondLesson] != 400 {
		t.Fatal("second completion timestamp changed")
	}
}
