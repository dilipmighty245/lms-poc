//go:build integration

package audit

import (
	"context"
	"slices"
	"testing"
)

func TestChainsIncludesEveryStoredChain(t *testing.T) {
	store, _, pool := integrationStores(t)
	chain := chainID()
	defer cleanupChain(t, pool, chain)
	if _, err := store.Append(context.Background(), intent(chain, "chains-test")); err != nil {
		t.Fatal(err)
	}
	chains, err := store.Chains(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(chains, chain) {
		t.Fatalf("Chains() omitted stored chain %q", chain)
	}
}
