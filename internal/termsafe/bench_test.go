package termsafe

import (
	"strings"
	"testing"
)

// The lines FromDiff passes through Marked and Visible: plain ASCII code, and the same with
// one non-ASCII character at the end (which takes the rune by rune way).
var (
	benchASCII = strings.Repeat("\tfunc f(a, b int) int { return a + b } // <&>\n", 700)
	benchMixed = benchASCII + "é"
)

func BenchmarkMarkedVisibleASCII(b *testing.B) {
	b.SetBytes(int64(len(benchASCII)))
	for b.Loop() {
		_ = Marked(benchASCII)
		_ = Visible(benchASCII)
	}
}

func BenchmarkMarkedVisibleMixed(b *testing.B) {
	b.SetBytes(int64(len(benchMixed)))
	for b.Loop() {
		_ = Marked(benchMixed)
		_ = Visible(benchMixed)
	}
}
