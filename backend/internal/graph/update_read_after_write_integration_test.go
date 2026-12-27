//go:build integration

package graph

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestUpdatesAreVisibleImmediately(t *testing.T) {
	if os.Getenv("KUBECONFIG") == "" {
		t.Skip("KUBECONFIG is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	g, err := Connect(ctx, os.Getenv("KUBECONFIG"))
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	tenantID := NewID("rw-tenant")
	if err := g.CreateInstitution(ctx, Institution{ID: tenantID, Name: "Read write", Slug: tenantID, Country: "GB", Status: "active"}); err != nil {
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
	userID := NewID("rw-user")
	user := User{ID: userID, Email: userID + "@example.test", DisplayName: "User", Status: "active", PwHash: "pw"}
	if err := tenant.CreateUser(ctx, user); err != nil {
		t.Fatal(err)
	}
	adminID := NewID("rw-admin")
	admin := PlatformAdmin{ID: adminID, Email: adminID + "@example.test", DisplayName: "Admin", Status: "active", PwHash: "pw"}
	if err := g.CreatePlatformAdmin(ctx, admin); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		_ = g.DeletePlatformAdmin(cleanup, adminID)
	})
	sessionID := NewID("rw-session")
	session := Session{ID: sessionID, SubjectID: adminID, TenantID: PlatformTenant, RefreshHash: "initial", ExpiresAt: time.Now().Add(time.Hour).Unix()}
	if err := g.PutSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		p, e := g.platform(cleanup)
		if e == nil {
			_ = p.DeleteSessions(cleanup, sessionID)
		}
	})
	for i := 0; i < 40; i++ {
		user.PwHash = NewID("pw")
		user.Failed = i + 1
		if err := tenant.UpdateUser(ctx, user); err != nil {
			t.Fatal(err)
		}
		got, err := tenant.GetUser(ctx, userID)
		if err != nil || got.PwHash != user.PwHash || got.Failed != user.Failed {
			t.Fatalf("user iteration %d: got=%+v err=%v", i, got, err)
		}
		admin.PwHash = NewID("pw")
		admin.Failed = i + 1
		if err := g.UpdatePlatformAdmin(ctx, admin); err != nil {
			t.Fatal(err)
		}
		gotAdmin, err := g.GetPlatformAdmin(ctx, adminID)
		if err != nil || gotAdmin.PwHash != admin.PwHash || gotAdmin.Failed != admin.Failed {
			t.Fatalf("admin iteration %d: got=%+v err=%v", i, gotAdmin, err)
		}
		session.RefreshHash = NewID("hash")
		session.Revoked = i%2 == 1
		if err := g.UpdateSession(ctx, session); err != nil {
			t.Fatal(err)
		}
		gotSession, err := g.GetSession(ctx, sessionID)
		if err != nil || gotSession.RefreshHash != session.RefreshHash || gotSession.Revoked != session.Revoked {
			t.Fatalf("session iteration %d: got=%+v err=%v", i, gotSession, err)
		}
	}
}
