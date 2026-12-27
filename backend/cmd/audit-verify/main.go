package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"lms-poc/internal/audit"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "audit-verify: verification failed")
		os.Exit(1)
	}
}

func auditDSN(getenv func(string) string) string {
	if dsn := getenv("LMS_AUDIT_VERIFY_DSN"); dsn != "" {
		return dsn
	}
	return getenv("LMS_AUDIT_DSN")
}

func run() error {
	dsn := auditDSN(os.Getenv)
	if dsn == "" {
		return fmt.Errorf("audit DSN is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	store, err := audit.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer store.Close()
	chains, err := store.Chains(ctx)
	if err != nil {
		return err
	}
	ok, bad, unresolved := 0, 0, 0
	badChains := []string{}
	for _, chain := range chains {
		result, err := store.Verify(ctx, chain)
		if err != nil {
			return err
		}
		if result.OK {
			ok++
		} else {
			bad++
			badChains = append(badChains, chain)
		}
		intents, err := store.Unresolved(ctx, chain, 5*time.Minute)
		if err != nil {
			return err
		}
		unresolved += len(intents)
	}
	fmt.Printf("chains=%d ok=%d bad=%d unresolved_intents_over_5m=%d\n", len(chains), ok, bad, unresolved)
	if len(badChains) > 0 {
		fmt.Printf("bad_chain_ids=%s\n", strings.Join(badChains, ","))
		return fmt.Errorf("one or more chains failed verification")
	}
	return nil
}
