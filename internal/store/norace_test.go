//go:build !race

package store

// raceEnabled is true when the tests run with -race, which makes SQLite (Go code here)
// tens of times slower.
const raceEnabled = false
