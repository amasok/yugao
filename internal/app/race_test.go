//go:build race

package app

// raceSlow is how many times longer the stores' waits (store.SlowForTests, set in
// app_test.go's init) and the cross-repo view's waits (Cross.WithWaitsForTests) are when the tests
// run with -race: beside the rest of go test -race ./... on a loaded machine, a store's
// reading ran out of its 2 seconds and a write of 40 at once out of its 5 (#127). 2 keeps
// the store's reading (4 s) inside the view's own wait for it (5 s), as in the program.
const raceSlow = 2
