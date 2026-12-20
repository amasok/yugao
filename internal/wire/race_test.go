//go:build race

package wire

// raceSlow is how many times longer the stores' waits are (store.SlowForTests, set in
// wire_test.go's init) when the tests run with -race: beside the rest of go test -race
// ./... on a loaded machine, a store's reading ran out of its 2 seconds (#127). The views'
// own waits for a store (the cross view's 5 s) are not grown here, so the store's opening
// and reading (1 + 4 s) leave them less room than in the program; the tests that read
// through a view read again when either ran out (crossRowFinished).
const raceSlow = 2
