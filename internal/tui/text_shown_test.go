package tui

import (
	"testing"

	"github.com/amasok/yugao/internal/termsafe"
)

// A termsafe.Text is drawn as it is (it went through termsafe in readmodel, #155 段 b);
// any other string still goes through termsafe.
func TestShownTrustsTextOnly(t *testing.T) {
	t.Parallel()
	const evil = "a\x1b[31mb‮c"
	// A Text made in a test may hold anything: what it holds is drawn as it is, so that the
	// TUI does not pass a readmodel Text through termsafe a second time.
	if got := shown(termsafe.Text("x‮y")); got != "x‮y" {
		t.Errorf("shown(Text) = %q, want it as it is", got)
	}
	if got := shownVisible(termsafe.Text("x‮y")); got != "x‮y" {
		t.Errorf("shownVisible(Text) = %q, want it as it is", got)
	}
	if got, want := shown(evil), termsafe.String(evil); got != want {
		t.Errorf("shown(string) = %q, want %q", got, want)
	}
	if got, want := shownVisible(evil), termsafe.Visible(evil); got != want {
		t.Errorf("shownVisible(string) = %q, want %q", got, want)
	}
	// A named string type other than Text is a string too.
	type name string
	if got, want := shown(name(evil)), termsafe.String(evil); got != want {
		t.Errorf("shown(name) = %q, want %q", got, want)
	}
}

// The drawing helpers take a Text as they take a string.
func TestDrawHelpersTakeText(t *testing.T) {
	t.Parallel()
	x := termsafe.TextOf("a\tb\nc")
	if got := oneLine(x); got != "a b c" {
		t.Errorf("oneLine = %q", got)
	}
	if got := fit(x, 7); got != "a b c  " {
		t.Errorf("fit = %q", got)
	}
	if got := cut(x, 3); got != "a …" {
		t.Errorf("cut = %q", got)
	}
	if got := expandTabs(termsafe.TextOf("a\tb")); got != "a   b" {
		t.Errorf("expandTabs = %q", got)
	}
	if got := wrap(termsafe.TextOf("a\nb"), "> ", 20); len(got) != 2 || got[0] != "> a" || got[1] != "> b" {
		t.Errorf("wrap = %q", got)
	}
	if got := spread(x, termsafe.TextOf("r"), 9); got != "a b c   r" {
		t.Errorf("spread = %q", got)
	}
	if !isMarkdown(termsafe.PathText("docs/x.MD")) || isMarkdown(termsafe.PathText("x.go")) {
		t.Error("isMarkdown")
	}
}
