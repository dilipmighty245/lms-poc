// Command dev-admin-sync is called only by the local development launcher.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"lms-poc/internal/audit"
	"lms-poc/internal/devadmin"
	"lms-poc/internal/graph"
)

func run() error {
	if os.Getenv("LMS_DEV_ADMIN_SYNC") != "1" {
		return errors.New("local development only: use make dev")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	store, err := audit.Open(ctx, os.Getenv("LMS_AUDIT_DSN"))
	if err != nil {
		return errors.New("development audit database unavailable")
	}
	defer store.Close()
	g, err := graph.Connect(ctx, os.Getenv("KUBECONFIG"))
	if err != nil {
		return err
	}
	defer g.Close()
	changed, err := devadmin.Sync(ctx, g, store, devadmin.Config{ID: graph.DefaultAdminID,
		Email: os.Getenv("LMS_DEFAULT_ADMIN_EMAIL"), Name: os.Getenv("LMS_DEFAULT_ADMIN_NAME"),
		Password: os.Getenv("LMS_DEFAULT_ADMIN_PASSWORD")})
	if err != nil {
		return err
	}
	if changed {
		fmt.Println("Development administrator synchronized with .env")
	} else {
		fmt.Println("Development administrator credentials unchanged")
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "development admin:", err)
		os.Exit(1)
	}
}
