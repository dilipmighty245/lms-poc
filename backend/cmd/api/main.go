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
