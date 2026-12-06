//go:build !race

package mdrender

// raceEnabled is true when the tests run with -race, which slows drawing several times.
const raceEnabled = false
