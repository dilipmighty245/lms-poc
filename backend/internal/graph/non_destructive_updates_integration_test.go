//go:build integration

package graph

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestCancelledUpdatesPreserveObjects(t *testing.T) {
	if os.Getenv("KUBECONFIG") == "" {
		t.Fatal("KUBECONFIG is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	g, err := Connect(ctx, os.Getenv("KUBECONFIG"))
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	tenantID := NewID("update-test")
	if err := g.CreateInstitution(ctx, Institution{ID: tenantID, Name: "Update test", Slug: tenantID, Country: "GB", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		_ = g.DeleteInstitution(cleanup, tenantID)
	})
	tenant, err := g.Tenant(ctx, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	userID := NewID("update-user")
	originalUser := User{ID: userID, Email: userID + "@example.test", DisplayName: "Original", Status: "active", PwHash: "old", Failed: 2, LockedUntil: 123}
	if err := tenant.CreateUser(ctx, originalUser); err != nil {
		t.Fatal(err)
	}

	adminID := NewID("update-admin")
	originalAdmin := PlatformAdmin{ID: adminID, Email: adminID + "@example.test", DisplayName: "Admin", Status: "active", PwHash: "old", Failed: 2, LockedUntil: 123}
	if err := g.CreatePlatformAdmin(ctx, originalAdmin); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		_ = g.DeletePlatformAdmin(cleanup, adminID)
	})

	sessionID := NewID("update-session")
	originalSession := Session{ID: sessionID, SubjectID: adminID, TenantID: PlatformTenant, RefreshHash: "old", ExpiresAt: 456, Revoked: false}
	if err := g.PutSession(ctx, originalSession); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		p, err := g.platform(cleanup)
		if err == nil {
			_ = p.DeleteSessions(cleanup, sessionID)
		}
	})

	cancelled, stop := context.WithCancel(ctx)
	stop()
	changedUser := originalUser
	changedUser.Failed = 9
	changedAdmin := originalAdmin
	changedAdmin.Failed = 9
	changedSession := originalSession
	changedSession.RefreshHash = "new"
	for name, update := range map[string]func() error{
		"user":           func() error { return tenant.UpdateUser(cancelled, changedUser) },
		"platform admin": func() error { return g.UpdatePlatformAdmin(cancelled, changedAdmin) },
		"session":        func() error { return g.UpdateSession(cancelled, changedSession) },
	} {
		t.Run(name, func(t *testing.T) {
			if err := update(); !errors.Is(err, context.Canceled) {
				t.Fatalf("update error = %v, want context.Canceled", err)
			}
		})
	}
	gotUser, err := tenant.GetUser(ctx, userID)
	if err != nil {
		t.Fatalf("user missing after failed update: %v", err)
	}
	if *gotUser != originalUser {
		t.Fatalf("user changed after failed update: got %+v want %+v", *gotUser, originalUser)
	}
	gotAdmin, err := g.GetPlatformAdmin(ctx, adminID)
	if err != nil {
		t.Fatalf("admin missing after failed update: %v", err)
	}
	if *gotAdmin != originalAdmin {
		t.Fatalf("admin changed after failed update: got %+v want %+v", *gotAdmin, originalAdmin)
	}
	gotSession, err := g.GetSession(ctx, sessionID)
	if err != nil {
		t.Fatalf("session missing after failed update: %v", err)
	}
	if *gotSession != originalSession {
		t.Fatalf("session changed after failed update: got %+v want %+v", *gotSession, originalSession)
	}
	if err := tenant.UpdateUser(ctx, changedUser); err != nil {
		t.Fatal(err)
	}
	wantUser := originalUser
	wantUser.Failed = 9
	userNode, err := tenant.inst.GetUsers(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	storedUser, err := g.typed.DirectoryLmsV1().Users().Get(ctx, userNode.GetName(), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if userFrom(storedUser.Spec) != wantUser {
		t.Fatalf("user patch changed unexpected fields: got %+v want %+v", userFrom(storedUser.Spec), wantUser)
	}
	if err := g.UpdatePlatformAdmin(ctx, changedAdmin); err != nil {
		t.Fatal(err)
	}
	wantAdmin := originalAdmin
	wantAdmin.Failed = 9
	platform, err := g.platform(ctx)
	if err != nil {
		t.Fatal(err)
	}
	adminNode, err := platform.GetAdmins(ctx, adminID)
	if err != nil {
		t.Fatal(err)
	}
	storedAdmin, err := g.typed.PlatformLmsV1().PlatformAdmins().Get(ctx, adminNode.GetName(), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	gotAdmin = &PlatformAdmin{ID: adminID, Email: storedAdmin.Spec.Email, DisplayName: storedAdmin.Spec.DisplayName, Status: storedAdmin.Spec.Status, PwHash: storedAdmin.Spec.PwHash, Failed: storedAdmin.Spec.Failed, LockedUntil: storedAdmin.Spec.LockedUntil}
	if *gotAdmin != wantAdmin {
		t.Fatalf("admin patch changed unexpected fields: got %+v want %+v", *gotAdmin, wantAdmin)
	}
	if err := g.UpdateSession(ctx, changedSession); err != nil {
		t.Fatal(err)
	}
	wantSession := originalSession
	wantSession.RefreshHash = "new"
	sessionNode, err := platform.GetSessions(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	storedSession, err := g.typed.PlatformLmsV1().Sessions().Get(ctx, sessionNode.GetName(), metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	gotSession = &Session{ID: sessionID, SubjectID: storedSession.Spec.SubjectID, TenantID: storedSession.Spec.TenantID, RefreshHash: storedSession.Spec.RefreshHash, ExpiresAt: storedSession.Spec.ExpiresAt, Revoked: storedSession.Spec.Revoked}
	if *gotSession != wantSession {
		t.Fatalf("session patch changed unexpected fields: got %+v want %+v", *gotSession, wantSession)
	}
}
