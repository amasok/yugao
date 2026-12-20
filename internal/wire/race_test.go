//go:build race

package wire

// raceSlow is how many times longer the stores' waits are (store.SlowForTests, set by
// TestMain) when the tests run with -race: beside the rest of go test -race ./... on a
// loaded machine, a store's reading ran out of its 2 seconds (#127). 2 keeps the store's
// reading (4 s) inside the views' own waits for it (5 and 6 s), as in the program.
const raceSlow = 2
