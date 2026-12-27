// Command api serves the LMS REST API on top of the Nexus graph.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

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

	if err := ensureDefaultAdmin(ctx, g); err != nil {
		return err
	}

	h := httpapi.New(g, signer, httpapi.Config{
		BootstrapToken: os.Getenv("LMS_BOOTSTRAP_TOKEN"),
		CookieSecure:   os.Getenv("LMS_COOKIE_SECURE") != "false",
	}).Handler()

	addr := os.Getenv("LMS_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8090"
	}
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	slog.Info("listening", "addr", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// ensureDefaultAdmin seeds the default platform admin from the environment. The
// password comes only from LMS_DEFAULT_ADMIN_PASSWORD; there is no built-in one.
func ensureDefaultAdmin(ctx context.Context, g *graph.Graph) error {
	email := strings.ToLower(strings.TrimSpace(os.Getenv("LMS_DEFAULT_ADMIN_EMAIL")))
	if email == "" {
		return nil
	}
	name := strings.TrimSpace(os.Getenv("LMS_DEFAULT_ADMIN_NAME"))
	pw := os.Getenv("LMS_DEFAULT_ADMIN_PASSWORD")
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
	created, err := g.EnsureDefaultAdmin(ctx, email, name, hash)
	if err != nil {
		return fmt.Errorf("default admin: %w", err)
	}
	if created {
		slog.Info("default platform admin created", "email", email)
	}
	return nil
}
