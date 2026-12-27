package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"lms-poc/internal/audit"
)

func run() error {
	dsn := os.Getenv("LMS_AUDIT_MIGRATE_DSN")
	password := os.Getenv("LMS_AUDIT_RUNTIME_PASSWORD")
	if dsn == "" {
		return fmt.Errorf("LMS_AUDIT_MIGRATE_DSN is required")
	}
	if password == "" {
		return fmt.Errorf("LMS_AUDIT_RUNTIME_PASSWORD is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return audit.Migrate(ctx, dsn, password)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "audit migration failed:", err)
		os.Exit(1)
	}
}
