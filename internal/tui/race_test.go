//go:build race

package tui

// raceSlow is how many times longer the tests wait when they run with -race: the race
// detector makes the store (SQLite in Go), git's output and drawing several times slower,
// and the whole package's run then has every test busy at once (#202).
const raceSlow = 4
