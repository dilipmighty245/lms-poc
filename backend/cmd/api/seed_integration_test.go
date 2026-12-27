//go:build integration

package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"lms-poc/internal/audit"
	"lms-poc/internal/graph"
)

func TestSeedAdminAudit(t *testing.T) {
	for _, name := range []string{"LMS_AUDIT_DSN", "KUBECONFIG"} {
		if os.Getenv(name) == "" {
			t.Skip(name + " is required")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	g, err := graph.Connect(ctx, os.Getenv("KUBECONFIG"))
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	store, err := audit.Open(ctx, os.Getenv("LMS_AUDIT_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	id := graph.NewID("seed-audit")
	email := strings.ToLower(id) + "@example.test"
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cleanupCancel()
		if err := g.DeletePlatformAdmin(cleanupCtx, id); err != nil {
			t.Errorf("delete test admin: %v", err)
		}
		if err := g.DeleteEmail(cleanupCtx, email); err != nil {
			t.Errorf("delete test email: %v", err)
		}
	})
	before, _, err := store.List(ctx, audit.PlatformChain, audit.Filter{Action: "admin.seed", Limit: 5000})
	if err != nil {
		t.Fatal(err)
	}
	if err := seedAdmin(ctx, g, store, id, email, "Seed Integration", "Seed-test-password-742!"); err != nil {
		t.Fatal(err)
	}
	seeded, err := g.GetPlatformAdmin(ctx, id)
	if err != nil || !seeded.MustChangePassword {
		t.Fatal("new environment-seeded admin must change its password")
	}
	seeded.MustChangePassword = false
	if err := g.UpdatePlatformAdmin(ctx, *seeded); err != nil {
		t.Fatal(err)
	}

	if err := seedAdmin(ctx, g, store, id, email, "Seed Integration", "Seed-test-password-742!"); err != nil {
		t.Fatal(err)
	}
	unchanged, err := g.GetPlatformAdmin(ctx, id)
	if err != nil || unchanged.MustChangePassword || unchanged.PwHash != seeded.PwHash {
		t.Fatal("existing seed was overwritten")
	}
	after, _, err := store.List(ctx, audit.PlatformChain, audit.Filter{Action: "admin.seed", Limit: 5000})
	if err != nil {
		t.Fatal(err)
	}
	fresh := newerSeedEvents(after, before)
	if len(fresh) != 4 {
		t.Fatalf("seed events = %#v", fresh)
	}
	for i, result := range []string{"success", "no_op"} {
		intent, outcome := fresh[3-i*2], fresh[2-i*2]
		if intent.Phase != "intent" || outcome.Phase != "outcome" || outcome.Result == nil || *outcome.Result != result || intent.OperationID != outcome.OperationID || intent.RequestID != outcome.RequestID {
			t.Fatalf("seed %s pair = %#v %#v", result, intent, outcome)
		}
		for _, event := range []audit.Event{intent, outcome} {
			if event.ChainID != audit.PlatformChain || event.ActorType != "system" || event.ActorID == nil || *event.ActorID != "startup" || event.ObjectType != "platform" {
				t.Fatalf("seed event attribution = %#v", event)
			}
			encoded, _ := json.Marshal(event)
			if strings.Contains(strings.ToLower(string(encoded)), strings.ToLower(email)) {
				t.Fatalf("seed event contains email: %s", encoded)
			}
		}
	}
	verified, err := store.Verify(ctx, audit.PlatformChain)
	if err != nil || !verified.OK {
		t.Fatalf("platform chain verify = %#v, %v", verified, err)
	}
}

func newerSeedEvents(after, before []audit.Event) []audit.Event {
	var max int64
	for _, event := range before {
		if event.Seq > max {
			max = event.Seq
		}
	}
	var fresh []audit.Event
	for _, event := range after {
		if event.Seq > max {
			fresh = append(fresh, event)
		}
	}
	return fresh
}
