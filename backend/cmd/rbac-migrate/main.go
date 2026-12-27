package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"lms-poc/internal/authz"
	"lms-poc/internal/graph"
)

func run() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	g, err := graph.Connect(ctx, os.Getenv("KUBECONFIG"))
	if err != nil {
		return fmt.Errorf("connect to Nexus graph: %w", err)
	}
	defer g.Close()
	ids, err := g.TenantIDs(ctx)
	if err != nil {
		return fmt.Errorf("list tenants: %w", err)
	}
	updated, current := 0, 0
	for _, id := range ids {
		tenant, err := g.Tenant(ctx, id)
		if err != nil {
			return fmt.Errorf("load tenant role: %w", err)
		}
		changed, err := tenant.EnsureSystemRolePermission(ctx, "institution_admin", authz.AuditRead)
		if err != nil {
			return fmt.Errorf("update institution administrator role: %w", err)
		}
		if changed {
			updated++
		} else {
			current++
		}
	}
	fmt.Printf("tenants seen: %d, roles updated: %d, already current: %d\n", len(ids), updated, current)
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "RBAC migration failed:", err)
		os.Exit(1)
	}
}
