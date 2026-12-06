package main

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// Attack tests of `yugao review ask` (Issue #35 stage 1, design-entry.md 7・10 章).

func askRepo(t *testing.T) {
	t.Helper()
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n4\n5\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "1\n2\nthree\n4\n5\n")
	t.Chdir(r.Dir)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if _, err := askCLI("", "review", "start", "--title", "三を漢字に"); err != nil {
		t.Fatal(err)
	}
}

// A question of the most characters, whatever they weigh in bytes, with the line break
// that a shell adds, is taken on the standard input; one more character is not.
func TestCLIAskAttackQuestionLimitInCharacters(t *testing.T) {
	askRepo(t)
	for _, ch := range []string{"a", "あ", "😀"} {
		q := strings.Repeat(ch, app.MaxAskQuestion)
		text, err := askCLI(q+"\n", "review", "ask")
		if err != nil {
			t.Errorf("%d x %q (+ a line break) on the standard input: %v", app.MaxAskQuestion, ch, err)
			continue
		}
		if !strings.Contains(text, "## 質問\n"+q+"\n") {
			t.Errorf("%q: the question is not whole", ch)
		}
		if _, err := askCLI(q+ch, "review", "ask"); err == nil {
			t.Errorf("%d + 1 x %q was taken", app.MaxAskQuestion, ch)
		}
		// The same with -q.
		if _, err := askCLI("", "review", "ask", "-q", q); err != nil {
			t.Errorf("-q %d x %q: %v", app.MaxAskQuestion, ch, err)
		}
	}
}

// Whitespace and control characters around a question of the most characters do not count
// against it (they are not in the question), the same as with -q.
func TestCLIAskAttackPaddingOfQuestion(t *testing.T) {
	askRepo(t)
	q := strings.Repeat("あ", app.MaxAskQuestion)
	padded := "\n\n  " + q + "  \n\x1b\x1b\n"
	if _, err := askCLI(padded, "review", "ask"); err != nil {
		t.Errorf("padded on the standard input: %v", err)
	}
	if _, err := askCLI("", "review", "ask", "-q", padded); err != nil {
		t.Errorf("padded with -q: %v", err)
	}
}

// Wrong input: bytes that are not UTF-8 and a NUL on the standard input do not reach the
// text; an empty --path, and lines at the edges, are refused without a trace.
func TestCLIAskAttackBadInput(t *testing.T) {
	askRepo(t)
	text, err := askCLI("質問\xff\xfe\x00です", "review", "ask")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "\x00") || strings.Contains(text, "\xff") || strings.Contains(text, "\xfe") {
		t.Errorf("bytes of the input are in the text: %q", text[strings.Index(text, "## 質問"):])
	}
	for _, args := range [][]string{
		{"review", "ask", "--path", "", "--line", "3", "-q", "q"},
		{"review", "ask", "--path", "a.go", "-q", "q"},
		{"review", "ask", "--path", "a.go", "--line", "-1", "-q", "q"},
		{"review", "ask", "--path", "a.go", "--line", "3", "--start-line", "4", "-q", "q"},
		{"review", "ask", "--path", "a.go", "--line", "3", "--side", "left", "-q", "q"},
		{"review", "ask", "--path", "../a.go", "--line", "3", "-q", "q"},
		{"review", "ask", "--path", "a.go", "--line", "99999999999999999999", "-q", "q"},
		{"review", "ask", "--thread", "nosuch", "-q", "q"},
		{"review", "ask", "pr:99", "-q", "q"},
		{"review", "ask", "a", "b", "-q", "q"},
		{"review", "ask", "--start-line", "1", "-q", "q"},
		{"review", "ask", "--side", "RIGHT", "-q", "q"},
	} {
		if text, err := askCLI("", args...); err == nil {
			t.Errorf("%v was taken: %s", args, text)
		}
	}
}

// Asked as the agent: text of a range given with a side LEFT and a start line is the
// lines of the old side.
func TestCLIAskAttackLeftSide(t *testing.T) {
	askRepo(t)
	text, err := askCLI("", "review", "ask", "--path", "a.go", "--line", "3", "--side", "LEFT", "-q", "左は？")
	if err != nil || !strings.Contains(text, "> -3") || !strings.Contains(text, "側: LEFT") {
		t.Errorf("left: %v\n%s", err, text)
	}
	text, err = askCLI("", "review", "ask", "--path", "a.go", "--start-line", "2", "--line", "4", "-q", "範囲")
	if err != nil || !strings.Contains(text, "行: 2〜4") {
		t.Errorf("start-line: %v\n%s", err, text)
	}
}
