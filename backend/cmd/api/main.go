// Command api serves the LMS REST API on top of the Nexus graph.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"lms-poc/internal/audit"
	"lms-poc/internal/authn"
	"lms-poc/internal/graph"
	"lms-poc/internal/httpapi"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "keygen" {
		fmt.Println(authn.GenerateSeed())
		return
	}
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	if !sanitizeOwnerAuditEnvironment() {
		slog.Warn("removed owner audit credentials from API environment")
	}
	dsn := os.Getenv("LMS_AUDIT_DSN")
	if dsn == "" {
		return errors.New("LMS_AUDIT_DSN is required")
	}
	auditCtx, auditCancel := context.WithTimeout(context.Background(), 3*time.Second)
	store, err := audit.Open(auditCtx, dsn)
	auditCancel()
	if err != nil {
		return fmt.Errorf("LMS_AUDIT_DSN could not connect to the audit database: %s", strings.TrimPrefix(err.Error(), "open audit store: "))
	}
	defer store.Close()
	signer, err := authn.NewSigner(os.Getenv("LMS_SIGNING_KEY"))
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	g, err := graph.Connect(ctx, os.Getenv("KUBECONFIG"))
	if err != nil {
		return fmt.Errorf("connect to Nexus graph: %w", err)
	}
	defer g.Close()

	if err := seedAdmin(ctx, g, store, graph.DefaultAdminID, os.Getenv("LMS_DEFAULT_ADMIN_EMAIL"), os.Getenv("LMS_DEFAULT_ADMIN_NAME"), os.Getenv("LMS_DEFAULT_ADMIN_PASSWORD")); err != nil {
		return err
	}
	warnUnresolved(ctx, g, store)
	h := httpapi.New(g, signer, store, httpapi.Config{
		BootstrapToken: os.Getenv("LMS_BOOTSTRAP_TOKEN"),
		CookieSecure:   os.Getenv("LMS_COOKIE_SECURE") != "false",
	}).Handler()

	addr := os.Getenv("LMS_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8090"
	}
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	go sweepSessionsHourly(ctx, g)
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	slog.Info("listening", "addr", addr)
	if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func sweepSessions(ctx context.Context, g *graph.Graph, previous graph.OrphanCandidates) graph.OrphanCandidates {
	sweepCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	result, candidates, err := g.SweepSessions(sweepCtx, time.Now(), previous)
	attrs := []any{"seen", result.Seen, "expired", result.Expired, "orphaned", result.Orphaned, "candidates", result.Candidates, "deleted", result.Deleted, "failed", err != nil}
	if err != nil {
		attrs = append(attrs, "error_class", sessionSweepErrorClass(err))
	}
	slog.Info("session sweep", attrs...)
	return candidates
}

func sessionSweepErrorClass(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "context deadline"
	}
	switch {
	case strings.Contains(err.Error(), "not found"):
		return "not found"
	case strings.Contains(err.Error(), "forbidden"), strings.Contains(err.Error(), "permission denied"):
		return "forbidden"
	case strings.Contains(err.Error(), "unavailable"):
		return "unavailable"
	default:
		return "other"
	}
}

func sweepSessionsHourly(ctx context.Context, g *graph.Graph) {
	candidates := sweepSessions(ctx, g, nil)
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			candidates = sweepSessions(ctx, g, candidates)
		}
	}
}

func warnUnresolved(ctx context.Context, g *graph.Graph, store audit.Store) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		slog.Warn("could not check unresolved audit intents", "err", ctx.Err())
		return
	}
	chains := []string{audit.PlatformChain}
	tenantIDs, err := g.TenantIDs(ctx)
	if err != nil {
		slog.Warn("could not list audit chains for startup check", "err", err)
		return
	}
	chains = append(chains, tenantIDs...)
	for _, chain := range chains {
		if ctx.Err() != nil {
			slog.Warn("stopped unresolved audit intent scan", "err", ctx.Err())
			return
		}
		events, err := store.Unresolved(ctx, chain, 5*time.Minute)
		if err != nil {
			slog.Warn("could not check unresolved audit intents", "chain", chain, "err", err)
			continue
		}
		if len(events) > 0 {
			slog.Warn("unresolved audit intents", "chain", chain, "count", len(events))
		}
	}
}

// seedAdmin records and applies one startup admin seed. The password is not stored
// in the audit event and comes only from the environment in main.
func seedAdmin(ctx context.Context, g *graph.Graph, store audit.Store, id, email, name, pw string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return nil
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("LMS_DEFAULT_ADMIN_NAME is required when LMS_DEFAULT_ADMIN_EMAIL is set")
	}
	if err := authn.CheckPolicy(pw); err != nil {
		return fmt.Errorf("LMS_DEFAULT_ADMIN_PASSWORD: %w", err)
	}
	hash, err := authn.HashPassword(pw)
	if err != nil {
		return err
	}
	op, request := uuid.NewString(), uuid.NewString()
	if _, err := store.Append(ctx, audit.Event{OperationID: op, Phase: "intent", ChainID: audit.PlatformChain,
		ActorType: "system", ActorID: strptr("startup"), Action: "admin.seed", ObjectType: "platform",
		ReasonCode: "none", RequestID: request, IPClass: "unknown"}); err != nil {
		return errors.New("audit admin seed intent failed")
	}
	created, err := g.EnsureSeededAdmin(ctx, id, email, name, hash)
	if err != nil {
		result, reason := "error", "internal_error"
		outcomeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		_, appendErr := store.Append(outcomeCtx, audit.Event{OperationID: op, Phase: "outcome", ChainID: audit.PlatformChain,
			ActorType: "system", ActorID: strptr("startup"), Action: "admin.seed", ObjectType: "platform",
			Result: &result, ReasonCode: reason, RequestID: request, IPClass: "unknown"})
		cancel()
		if appendErr != nil {
			slog.Error("audit admin seed failure outcome failed", "err", appendErr)
		}
		return fmt.Errorf("admin seed: %w", err)
	}
	result := "no_op"
	if created {
		result = "success"
		slog.Info("default platform admin created")
	}
	outcomeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if _, err := store.Append(outcomeCtx, audit.Event{OperationID: op, Phase: "outcome", ChainID: audit.PlatformChain,
		ActorType: "system", ActorID: strptr("startup"), Action: "admin.seed", ObjectType: "platform",
		Result: &result, ReasonCode: "none", RequestID: request, IPClass: "unknown"}); err != nil {
		return errors.New("audit admin seed outcome failed")
	}
	return nil
}

func strptr(s string) *string { return &s }

func sanitizeOwnerAuditEnvironment() bool {
	clean := true
	for _, name := range []string{"LMS_AUDIT_MIGRATE_DSN", "LMS_AUDIT_OWNER_PASSWORD", "LMS_AUDIT_RUNTIME_PASSWORD"} {
		if _, ok := os.LookupEnv(name); ok {
			clean = false
			_ = os.Unsetenv(name)
		}
	}
	return clean
}
