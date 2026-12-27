//go:build integration

package graph

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestSessionCleanup(t *testing.T) {
	if os.Getenv("KUBECONFIG") == "" {
		t.Fatal("KUBECONFIG is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	g, err := Connect(ctx, os.Getenv("KUBECONFIG"))
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()

	tenantID := NewID("session-cleanup")
	if err := g.CreateInstitution(ctx, Institution{ID: tenantID, Name: "Session cleanup", Slug: tenantID, Country: "GB", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		_ = g.DeleteInstitution(cleanupCtx, tenantID)
	})
	tenant, err := g.Tenant(ctx, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	userID := NewID("session-user")
	if err := tenant.CreateUser(ctx, User{ID: userID, Email: userID + "@example.test", DisplayName: "Session user", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	adminID := NewID("session-admin")
	if err := g.CreatePlatformAdmin(ctx, PlatformAdmin{ID: adminID, Email: adminID + "@example.test", DisplayName: "Session admin", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		_ = g.DeletePlatformAdmin(cleanupCtx, adminID)
	})

	put := func(id, subject, tenant string, expires int64) {
		t.Helper()
		if err := g.PutSession(ctx, Session{ID: id, SubjectID: subject, TenantID: tenant, ExpiresAt: expires}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cleanupCancel()
			p, err := g.platform(cleanupCtx)
			if err == nil {
				_ = p.DeleteSessions(cleanupCtx, id)
			}
		})
	}
	now := time.Now().Unix()
	subjectA, subjectB, subjectOther := NewID("cleanup-subject"), NewID("cleanup-subject"), NewID("cleanup-subject")
	put(subjectA, userID, tenantID, now+3600)
	put(subjectB, userID, tenantID, now+3600)
	put(subjectOther, adminID, PlatformTenant, now+3600)
	_, err = g.DeleteSessionsBySubject(ctx, userID)
	if err != nil {
		t.Fatalf("DeleteSessionsBySubject() error: %v", err)
	}
	for _, id := range []string{subjectA, subjectB} {
		assertSessionAbsent(t, ctx, g, id)
	}
	if _, err := g.GetSession(ctx, subjectOther); err != nil {
		t.Fatalf("other subject session was removed: %v", err)
	}

	tenantA, tenantB, tenantOther := NewID("cleanup-tenant"), NewID("cleanup-tenant"), NewID("cleanup-tenant")
	put(tenantA, userID, tenantID, now+3600)
	put(tenantB, NewID("missing-user"), tenantID, now+3600)
	put(tenantOther, adminID, PlatformTenant, now+3600)
	_, err = g.DeleteSessionsByTenant(ctx, tenantID)
	if err != nil {
		t.Fatalf("DeleteSessionsByTenant() error: %v", err)
	}
	for _, id := range []string{tenantA, tenantB} {
		assertSessionAbsent(t, ctx, g, id)
	}
	if _, err := g.GetSession(ctx, tenantOther); err != nil {
		t.Fatalf("other tenant session was removed: %v", err)
	}

	expiredID, orphanID, liveID := NewID("cleanup-expired"), NewID("cleanup-orphan"), NewID("cleanup-live")
	put(expiredID, userID, tenantID, now-1)
	put(orphanID, NewID("missing-subject"), tenantID, now+3600)
	put(liveID, userID, tenantID, now+3600)
	orphanNodeID := sessionNodeID(t, ctx, g, orphanID)
	sweep := func(ctx context.Context, previous OrphanCandidates) (SweepResult, OrphanCandidates, error) {
		return g.sweepSessions(ctx, time.Unix(now, 0), previous, func(subject, tenant string) bool {
			return tenant == tenantID || (tenant == PlatformTenant && subject == adminID)
		})
	}
	result, candidates, err := sweep(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := candidates[orphanNodeID]; !ok {
		t.Fatalf("SweepSessions() = %+v; own orphan node %s was not recorded as candidate", result, orphanNodeID)
	}
	assertSessionAbsent(t, ctx, g, expiredID)
	if _, err := g.GetSession(ctx, orphanID); err != nil {
		t.Fatalf("orphan candidate was deleted on first sighting: %v", err)
	}
	for _, id := range []string{liveID, subjectOther, tenantOther} {
		if _, err := g.GetSession(ctx, id); err != nil {
			t.Fatalf("live session %s was removed: %v", id, err)
		}
	}
	_, candidates, err = sweep(ctx, candidates)
	if err != nil {
		t.Fatalf("second SweepSessions() error: %v", err)
	}
	assertSessionAbsent(t, ctx, g, orphanID)
	if _, err := g.GetSession(ctx, liveID); err != nil {
		t.Fatalf("own live session was removed on second sweep: %v", err)
	}
	for i := 0; i < 3; i++ {
		_, candidates, err = sweep(ctx, candidates)
		if err != nil {
			t.Fatalf("live-session sweep %d error: %v", i+1, err)
		}
		if _, err := g.GetSession(ctx, liveID); err != nil {
			t.Fatalf("own live session was removed on sweep %d: %v", i+1, err)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	result, _, err = sweep(cancelled, nil)
	if err == nil || result.Deleted != 0 {
		t.Fatalf("cancelled SweepSessions() = %+v, %v; want error and no deletion", result, err)
	}
}

func assertSessionAbsent(t *testing.T, ctx context.Context, g *Graph, id string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := g.GetSession(ctx, id); err == ErrNotFound {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("session %s remains after deletion", id)
}

func sessionNodeID(t *testing.T, ctx context.Context, g *Graph, id string) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		p, err := g.platform(ctx)
		if err == nil {
			if sessions, err := p.GetAllSessions(ctx); err == nil {
				for _, session := range sessions {
					if session.Labels["nexus/display_name"] == id {
						return session.Name
					}
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("session node for %s did not appear", id)
	return ""
}
