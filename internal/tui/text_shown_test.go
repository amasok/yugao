package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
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

// The one-line fields of readmodel keep a line break (the JSON is as before); the rows of the
// cross-repo view fold it, so a branch or a title never draws a second line.
func TestOneLineFieldsFoldBreaks(t *testing.T) {
	t.Parallel()
	evil := "a\x1b[2J‮b\nforged\r\nline"
	c := &CrossModel{width: 120, height: 30}
	now := time.Now()
	row := readmodel.CrossRow{Repo: "r", Head: termsafe.VisibleText(evil), Title: termsafe.VisibleText(evil)}
	other := readmodel.OtherPR{Repo: "r", Number: 1, Title: termsafe.VisibleText(evil), Author: termsafe.VisibleText(evil)}
	for name, line := range map[string]string{
		"changeLine": c.changeLine(row, now, 10, 200, nil, nil),
		"otherLine":  c.otherLine(other, now, 10, 200, false, nil, nil),
	} {
		if strings.ContainsAny(line, "\n\r\x1b‮") || !strings.Contains(line, "forged") {
			t.Errorf("%s = %q", name, line)
		}
	}
}

// The rows of the reviewers and the label of someone else's pull request take a Text or a
// string; neither lets a terminal escape through.
func TestReviewerTextAndTheirsLabelAreSafe(t *testing.T) {
	t.Parallel()
	const evil = "a\x1b]0;x\x07\x1b[2Jb‮c"
	bad := func(name, s string) {
		t.Helper()
		if strings.ContainsAny(s, "\x1b\x07‮") {
			t.Errorf("%s = %q", name, s)
		}
	}
	bad("reviewerText(string)", reviewerText(evil, "agent", false, true, false, evil))
	bad("reviewerText(Text)", reviewerText(termsafe.VisibleText(evil), "agent", true, false, true, termsafe.TextOf(evil).String()))
	bad("theirsLabel(string)", theirsLabel(1, evil, evil))
	bad("theirsLabel(Text)", theirsLabel(2, termsafe.VisibleText(evil), termsafe.VisibleText(evil)))
	if got := theirsLabel(3, termsafe.VisibleText("o‮b"), termsafe.TextOf("t")); !strings.Contains(got, "⟨U+202E⟩") {
		t.Errorf("theirsLabel shows no direction control: %q", got)
	}
}
