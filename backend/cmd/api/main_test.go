package main

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"lms-poc/internal/authn"
)

func TestWarnUnresolvedReturnsForExpiredContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() {
		warnUnresolved(ctx, nil, nil)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("warnUnresolved did not return for expired context")
	}
}

func TestSessionSweepErrorClass(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{context.DeadlineExceeded, "context deadline"},
		{errors.New("record not found: private-id"), "not found"},
		{errors.New("forbidden for private-name"), "forbidden"},
		{errors.New("service unavailable"), "unavailable"},
		{&net.OpError{Op: "read", Net: "tcp", Err: errors.New("reset")}, "other"},
	} {
		if got := sessionSweepErrorClass(tc.err); got != tc.want {
			t.Errorf("sessionSweepErrorClass(%T) = %q, want %q", tc.err, got, tc.want)
		}
	}
}

func TestStartupRequiresAuditDSN(t *testing.T) {
	t.Setenv("LMS_AUDIT_DSN", "")
	if err := run(); err == nil || err.Error() != "LMS_AUDIT_DSN is required" {
		t.Fatalf("empty DSN error = %v", err)
	}

	dsn := "postgres://lms_runtime:secret-sentinel@127.0.0.1:1/lms?connect_timeout=1"
	t.Setenv("LMS_AUDIT_DSN", dsn)
	t.Setenv("LMS_SIGNING_KEY", authn.GenerateSeed())
	t.Setenv("KUBECONFIG", "/path/that/must/not/be/read")
	if err := run(); err == nil || err.Error() != "LMS_AUDIT_DSN could not connect to the audit database: network refused or unreachable" || strings.Contains(err.Error(), "127.0.0.1") || strings.Contains(err.Error(), "secret-sentinel") {
		t.Fatalf("unreachable DSN error = %v", err)
	}
}

func TestSanitizeOwnerAuditEnvironment(t *testing.T) {
	for _, name := range []string{"LMS_AUDIT_MIGRATE_DSN", "LMS_AUDIT_OWNER_PASSWORD", "LMS_AUDIT_RUNTIME_PASSWORD"} {
		t.Setenv(name, "sentinel")
	}
	t.Setenv("LMS_AUDIT_DSN", "runtime")
	if sanitizeOwnerAuditEnvironment() {
		t.Fatal("expected warning condition for owner credentials")
	}
	for _, name := range []string{"LMS_AUDIT_MIGRATE_DSN", "LMS_AUDIT_OWNER_PASSWORD", "LMS_AUDIT_RUNTIME_PASSWORD"} {
		if _, ok := os.LookupEnv(name); ok {
			t.Errorf("%s remains in API environment", name)
		}
	}
	if os.Getenv("LMS_AUDIT_DSN") != "runtime" {
		t.Fatal("runtime DSN was removed")
	}
}
