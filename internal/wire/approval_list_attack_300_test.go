package wire

import "testing"

// Reproduction (not committed): 300 changes in each of three stores. Under -race one store
// takes longer than the store's 2 second deadline, so every row is "unreadable" and
// repos[].more is 0 instead of 100. Without -race it passes.
func TestAttackListThreeStoresOf300(t *testing.T) {
	t.Parallel()
	distrustStores(t, 300)
}
