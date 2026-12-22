package wire

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
)

// The text that asks an agent (Issue #35, openspec/changes/archive/2026-12-06-ask-agent design.md 3 章), read
// through the services of a repository made for the test.

var askMarker = regexp.MustCompile(`<<<YUGAO-MATERIAL-([0-9a-f]{16})\n`)

// askText is the text the TUI's user would hand over.
func askText(t *testing.T, s *Services, in app.AskInput) string {
	t.Helper()
	out, err := s.Query.AskText(ctx, user, in)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// checkFenced: the question is in the text, and the material is between one marker's
// opening and closing, at the end.
func checkFenced(t *testing.T, text, question string) string {
	t.Helper()
	m := askMarker.FindStringSubmatch(text)
	if m == nil {
		t.Fatalf("no marker in %q", text)
	}
	if !strings.Contains(text, "## 質問\n"+question+"\n") {
		t.Fatalf("no question in %q", text)
	}
	if !strings.HasSuffix(text, "YUGAO-MATERIAL-"+m[1]+">>>\n") {
		t.Fatalf("the material is not closed at the end: %q", text[max(len(text)-200, 0):])
	}
	return m[1]
}

func TestAskWholeChange(t *testing.T) {
	t.Parallel()
	_, s := setup(t)
	c := start(t, s)
	comment(t, s, user, c, "スレッドの本文")
	text := askText(t, s, app.AskInput{Target: app.AskTarget{Change: string(c.ID)}, Question: "何を変えた？"})
	n1 := checkFenced(t, text, "何を変えた？")
	for _, want := range []string{"題: X を足す", "a.go", "+changed 10", "-line 10", "あなたは、GitHub の PR のレビューについての質問に答えます"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in %s", want, text)
		}
	}
	if strings.Contains(text, "スレッドの本文") {
		t.Error("the whole change has a thread in it")
	}
	if strings.Contains(text, "[外部: github") {
		t.Error("one's own change is marked external")
	}
	again := askText(t, s, app.AskInput{Target: app.AskTarget{Change: string(c.ID)}, Question: "何を変えた？"})
	if n2 := checkFenced(t, again, "何を変えた？"); n1 == n2 {
		t.Error("the marker is the same for two questions")
	}
}

func TestAskThread(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	c := start(t, s)
	th := comment(t, s, user, c, "境界が違う")
	// another change, on another branch: a thread of c given with it is not found
	r.Branch("feat/y")
	r.Write("y.txt", "y\n")
	r.Commit("y")
	other := start(t, s)
	if other.ID == c.ID {
		t.Fatal("the second change is the first")
	}
	if _, err := s.Query.AskText(ctx, user, app.AskInput{Target: app.AskTarget{Change: string(other.ID), Thread: string(th.ID)}, Question: "q"}); !errors.Is(err, app.ErrThreadNotFound) {
		t.Errorf("a thread of another change was taken: %v", err)
	}
	if _, err := s.Query.AskText(ctx, user, app.AskInput{Target: app.AskTarget{Change: string(c.ID), Thread: string(th.ID)}, Question: "q"}); err != nil {
		t.Errorf("the thread with its own change: %v", err)
	}
	text := askText(t, s, app.AskInput{Target: app.AskTarget{Thread: string(th.ID)}, Question: "返し方の案は？"})
	checkFenced(t, text, "返し方の案は？")
	for _, want := range []string{"### スレッド " + string(th.ID), "境界が違う", "user:tui", "> 10: changed 10", "題: X を足す"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in %s", want, text)
		}
	}
	// A change that is not there.
	if _, err := s.Query.AskText(ctx, user, app.AskInput{Target: app.AskTarget{Change: "nosuch", Thread: string(th.ID)}, Question: "q"}); err == nil {
		t.Error("a change that is not there was taken")
	}
}

// A thread about the title or the body is asked on with its part, lines and text (#253).
func TestAskThreadAboutTheBody(t *testing.T) {
	t.Parallel()
	_, s := setup(t)
	c, err := s.Review.StartReview(ctx, agent, app.StartInput{Title: "X を足す", Body: "一行目\n二行目\n三行目"})
	if err != nil {
		t.Fatal(err)
	}
	about := func(part review.BodyPart, from, to int) string {
		t.Helper()
		ov, err := s.Query.Overview(ctx, user, string(c.ID))
		if err != nil {
			t.Fatal(err)
		}
		th, _, err := s.Review.StartThread(ctx, user, app.CommentInput{Change: string(c.ID), Body: "長い", About: part, StartLine: from, Line: to, Base: ov.TextBase})
		if err != nil {
			t.Fatal(err)
		}
		return string(th.ID)
	}
	want := func(id string, words ...string) {
		t.Helper()
		text := askText(t, s, app.AskInput{Target: app.AskTarget{Thread: id}, Question: "短くすると？"})
		checkFenced(t, text, "短くすると？")
		for _, w := range words {
			if !strings.Contains(text, w) {
				t.Errorf("no %q in %s", w, text)
			}
		}
	}
	lines, title := about(review.PartBody, 2, 3), about(review.PartTitle, 0, 0)
	want(lines, "位置: PR の本文 / 行: 2〜3\n", "> 二行目\n> 三行目\n")
	want(title, "位置: PR の題\n", "> X を足す\n")
	other := "別の本文"
	if _, err := s.Review.UpdateDescription(ctx, agent, "", string(c.ID), nil, &other); err != nil {
		t.Fatal(err)
	}
	want(lines, "元の文は書き換わった", "> 二行目\n> 三行目\n")
}

// The CLI reads only what has been handed to the agents (design.md 3 章).
func TestAskCLIReadsWhatIsHandedOff(t *testing.T) {
	t.Parallel()
	_, s := setup(t)
	c := start(t, s)
	th := comment(t, s, user, c, "渡した")
	in := app.AskInput{Target: app.AskTarget{Thread: string(th.ID)}, Question: "q"}
	if _, err := s.Query.AskText(ctx, agent, in); !errors.Is(err, app.ErrThreadNotFound) {
		t.Fatalf("a thread not handed off: %v", err)
	}
	if _, err := s.Query.AskText(ctx, user, in); err != nil {
		t.Fatalf("the TUI reads it: %v", err)
	}
	if _, err := s.Review.HandOff(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review.Reply(ctx, user, string(th.ID), "まだ渡していない"); err != nil {
		t.Fatal(err)
	}
	text, err := s.Query.AskText(ctx, agent, in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "渡した") || strings.Contains(text, "まだ渡していない") {
		t.Errorf("the CLI's text = %s", text)
	}
}

func TestAskRange(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	c := start(t, s)
	rng := &app.AskRange{Path: "a.go", Side: "RIGHT", Line: 10, HeadOID: c.HeadOID}
	text := askText(t, s, app.AskInput{Target: app.AskTarget{Change: string(c.ID), Range: rng}, Question: "この行は？"})
	if !strings.Contains(text, "> +changed 10") || !strings.Contains(text, "  -line 10") && !strings.Contains(text, "> -line 10") {
		t.Errorf("the hunk = %s", text)
	}
	if strings.Contains(text, "### 差分\n") {
		t.Error("a range has the whole diff in it")
	}
	left := &app.AskRange{Path: "a.go", Side: "LEFT", Line: 10}
	if text := askText(t, s, app.AskInput{Target: app.AskTarget{Change: string(c.ID), Range: left}, Question: "q"}); !strings.Contains(text, "> -line 10") {
		t.Errorf("LEFT = %s", text)
	}
	for _, bad := range []*app.AskRange{
		{Path: "a.go", Line: 1},                  // not in a hunk
		{Path: "b.go", Line: 10},                 // not in the diff
		{Path: "a.go", Line: 10, Side: "MIDDLE"}, // no such side
		{Path: "a.go", Line: 10, StartLine: 11},  // backwards
		{Path: "a.go", Line: 10, Mode: "thread"}, // not a range shown
		{Path: "a.go", Line: 0},                  // no line
	} {
		if _, err := s.Query.AskText(ctx, user, app.AskInput{Target: app.AskTarget{Change: string(c.ID), Range: bad}, Question: "q"}); err == nil {
			t.Errorf("%+v was taken", bad)
		}
	}
	// The head moved since the range was picked.
	r.Write("a.go", lines(30, map[int]string{10: "fixed 10"}))
	r.Commit("fix")
	comment(t, s, user, c, "直して")
	if _, err := s.Review.HandOff(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Review.RequestReview(ctx, agent, "", string(c.ID), "直しました"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Query.AskText(ctx, user, app.AskInput{Target: app.AskTarget{Change: string(c.ID), Range: rng}, Question: "q"}); !errors.Is(err, app.ErrAskHeadMoved) {
		t.Errorf("an old head: %v", err)
	}
	// Both a thread and a range: refused.
	if _, err := s.Query.AskText(ctx, user, app.AskInput{Target: app.AskTarget{Thread: "x", Range: rng}, Question: "q"}); !errors.Is(err, app.ErrAskBothTargets) {
		t.Errorf("both: %v", err)
	}
}

func TestAskQuestionCleaned(t *testing.T) {
	t.Parallel()
	_, s := setup(t)
	c := start(t, s)
	text := askText(t, s, app.AskInput{Target: app.AskTarget{Change: string(c.ID)}, Question: "  a\x1b[31mb\x07\tc\nd‮  "})
	checkFenced(t, text, "a[31mb\tc\nd")
	for _, q := range []string{"", " \n\t ", "\x1b\x07", strings.Repeat("あ", app.MaxAskQuestion+1)} {
		if _, err := s.Query.AskText(ctx, user, app.AskInput{Target: app.AskTarget{Change: string(c.ID)}, Question: q}); err == nil {
			t.Errorf("question %q was taken", q)
		}
	}
	if _, err := app.AskQuestion(strings.Repeat("あ", app.MaxAskQuestion)); err != nil {
		t.Errorf("%d characters: %v", app.MaxAskQuestion, err)
	}
}

// Over MaxAskText: the last files' diffs become their names, the question and the
// markers stay.
func TestAskTooLarge(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	for i := range 6 {
		var b strings.Builder
		for j := range 1500 {
			fmt.Fprintf(&b, "file %d line %d %s\n", i, j, strings.Repeat("x", 40))
		}
		r.Write(fmt.Sprintf("big%d.txt", i), b.String())
	}
	r.Commit("big")
	c := start(t, s)
	text := askText(t, s, app.AskInput{Target: app.AskTarget{Change: string(c.ID)}, Question: "大きい？"})
	if len(text) > app.MaxAskText {
		t.Fatalf("len = %d", len(text))
	}
	checkFenced(t, text, "大きい？")
	if !strings.Contains(text, "差分は省きました") || !strings.Contains(text, "ファイルの差分を省きました") {
		t.Errorf("no note of what was left out")
	}
	if !strings.Contains(text, "+file 0 line 0 ") {
		t.Error("the first file's diff was left out")
	}
}

// Another person's pull request: its title, body, commits and diff and GitHub's comments
// are marked external; the body's hidden HTML stays, marked.
func TestAskTheirs(t *testing.T) {
	t.Parallel()
	w := newThreadsFixture(t)
	text, err := w.s.Query.AskText(ctx, user, app.AskInput{Target: app.AskTarget{Change: w.id}, Question: "q"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"[外部: github:octocat]\n題: Fix parser", "[外部: github:octocat]\n[見えない HTML", "<!-- 秘密 -->", "PR: #2 (作者: octocat)"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in %s", want, text)
		}
	}
	th := w.thread(t, "PRRT_alice")
	text, err = w.s.Query.AskText(ctx, user, app.AskInput{Target: app.AskTarget{Thread: string(th.ID)}, Question: "q"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"[外部: github:alice]\nここも", "[外部: github:octocat]\nはい"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in %s", want, text)
		}
	}
	noMutation(t, w.fake)
}
