package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// #204: the comments' tab draws every line of every comment, each in a frame headed by its
// writer and time; n/p go from comment to comment, through a long one half a room at a time.

// ghComment is a GitHub comment by login at, with its GitHub's part.
func ghComment(id, login, body string, at time.Time, g readmodel.CommentGitHub) readmodel.Comment {
	return readmodel.Comment{ID: id, Author: termsafe.TextOf("github:" + login), AuthorKind: "github",
		Body: termsafe.TextOf(body), CreatedAt: at.UTC().Format(time.RFC3339), External: true, GitHub: &g}
}

func TestCommentsTabDrawsEveryLineInFrames(t *testing.T) {
	t.Parallel()
	at := time.Now().Add(-3 * time.Hour)
	th := comThread("th_multi000001", 3, actor.Actor("agent:cli"), "first line\nSECOND line\n- third item", at)
	th.Comments = append(th.Comments,
		ghComment("cm_bot", "ci-bot", "bot says", at, readmodel.CommentGitHub{AuthorType: "Bot"}),
		ghComment("cm_mine", "viewer", "mine says", at, readmodel.CommentGitHub{Mine: true}),
		ghComment("cm_evil", "mallory\x1b[2J", "evil\x1b]8;;https://x\x07 says", at, readmodel.CommentGitHub{}))
	for _, sz := range comSizes {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m, _, _ := comModel(t, sz[0], 200, th)
			m.raw = true
			s := comScreen(m)
			for _, want := range []string{"first line", "SECOND line", "- third item", "bot says", "mine says",
				"○ @ci-bot (bot)", "○ @viewer (あなた)", "○ @mallory", "3 時間前 " + at.Local().Format("2006-01-02 15:04")} {
				if !strings.Contains(s, want) {
					t.Errorf("no %q:\n%s", want, s)
				}
			}
			// Each comment in its own frame: the selected (the first) heavy, the rest rounded.
			if n := strings.Count(s, "┏━ ◆ agent:cli"); n != 1 {
				t.Errorf("heavy frames of the first comment: %d\n%s", n, s)
			}
			if n := strings.Count(s, "╭─ ○ @"); n != 3 {
				t.Errorf("rounded frames: %d\n%s", n, s)
			}
			if raw := m.render(); strings.Contains(raw, "\x1b[2J") || strings.Contains(raw, "\x1b]8;") {
				t.Error("an escape of GitHub's text reached the screen")
			}
			for _, l := range strings.Split(s, "\n") {
				if w := ansi.StringWidth(l); w > sz[0] {
					t.Errorf("line of %d cells: %q", w, l)
				}
			}
		})
	}
}

// The pull request's author is told apart in the heading.
func TestCommentBoxAuthorRole(t *testing.T) {
	t.Parallel()
	at := time.Now()
	th := comThread("th_auth0000001", 3, actor.Actor("agent:cli"), "x", at)
	th.Comments = append(th.Comments, ghComment("cm_a", "Octo", "from the author", at, readmodel.CommentGitHub{}))
	m, _, _ := comModel(t, 100, 60, th)
	m.ov.PR = &readmodel.PRState{Author: &readmodel.PRAuthor{Login: "octo"}}
	if s := comScreen(m); !strings.Contains(s, "○ @Octo (作成者)") {
		t.Errorf("no author's part:\n%s", s)
	}
}

// Narrower than a frame, the heading goes on its own line and the body under it.
func TestCommentBoxNarrow(t *testing.T) {
	t.Parallel()
	m, _, _ := comModel(t, 80, 30, comThread("th_narw0000001", 3, me, "one\ntwo", time.Now()))
	m.raw = true
	th := *m.findThread("th_narw0000001")
	out, spans := m.boxLinesUpTo(th, boxMin-1, 0, commentCount(th))
	all := ansi.Strip(strings.Join(out, "\n"))
	if strings.ContainsAny(all, "╭┏│┃") || !strings.Contains(all, "one") || !strings.Contains(all, "two") || len(spans) != 1 {
		t.Errorf("narrow:\n%s", all)
	}
	for _, l := range out {
		if w := ansi.StringWidth(l); w > boxMin-1 {
			t.Errorf("line of %d cells: %q", w, l)
		}
	}
	out, _ = m.boxLinesUpTo(th, boxMin, 0, commentCount(th))
	if !strings.HasPrefix(ansi.Strip(out[0]), "┏━") {
		t.Errorf("at boxMin: %q", ansi.Strip(out[0]))
	}
}

// n/p move from comment to comment across the threads; a comment taller than the room is
// paged through before n leaves it, and every line of it comes into sight.
func TestCommentsTabStepComments(t *testing.T) {
	t.Parallel()
	var long []string
	for i := range 80 {
		long = append(long, fmt.Sprintf("LINE%02d", i))
	}
	at := time.Now()
	a := comThread("th_aaaa0000001", 3, me, "short a", at, "unreplied")
	a.Comments = append(a.Comments, ghComment("cm_long", "bob", strings.Join(long, "\n\n"), at, readmodel.CommentGitHub{}))
	b := comThread("th_bbbb0000002", 4, me, "short b", at, "unreplied")
	m, _, _ := comModel(t, 100, 30, a, b)
	m.raw = true
	v := viewOf[*commentsTab](m)
	_ = comScreen(m)
	if v.sel != "th_aaaa0000001" || v.ccur != 0 {
		t.Fatalf("start: %s %d", v.sel, v.ccur)
	}
	press(m, "n")
	if v.sel != "th_aaaa0000001" || v.ccur != 1 {
		t.Fatalf("n: %s %d", v.sel, v.ccur)
	}
	seen := map[string]bool{}
	for i := 0; i < 100 && v.sel == "th_aaaa0000001"; i++ {
		for _, l := range strings.Split(comScreen(m), "\n") {
			if j := strings.Index(l, "LINE"); j >= 0 {
				seen[l[j:j+6]] = true
			}
		}
		press(m, "n")
	}
	if v.sel != "th_bbbb0000002" || v.ccur != 0 {
		t.Fatalf("n through the long one: %s %d", v.sel, v.ccur)
	}
	if len(seen) != len(long) {
		t.Errorf("lines seen while paging: %d of %d", len(seen), len(long))
	}
	press(m, "n")
	if m.status != tComNoNext.In(m.lang) {
		t.Errorf("n at the end: %q", m.status)
	}
	_ = comScreen(m)
	press(m, "p")
	if v.sel != "th_aaaa0000001" || v.ccur != 1 {
		t.Errorf("p back to the last comment of the thread before: %s %d", v.sel, v.ccur)
	}
	// j/k still go thread by thread, to the first comment.
	press(m, "j")
	if v.sel != "th_bbbb0000002" || v.ccur != 0 {
		t.Errorf("j: %s %d", v.sel, v.ccur)
	}
	if s := comScreen(m); !strings.Contains(s, "▌") || !strings.Contains(s, "short b") {
		t.Errorf("the cursor's thread is not in sight:\n%s", s)
	}
}

// The thread screen: the comments framed, n/p select one and scroll to it.
func TestThreadViewStepComments(t *testing.T) {
	t.Parallel()
	m := localThreadModel()
	m.raw = true
	m.openThread("th_first000001")
	v := m.top().(*threadView)
	s := screenOf(m)
	if !strings.Contains(s, "┏━ ● あなた") || strings.Count(s, "╭─ ● あなた") != 2 {
		t.Fatalf("frames:\n%s", s)
	}
	keyCmd(m, "n")
	if v.sel != 1 || v.off != v.spans[1][0] {
		t.Errorf("n: sel %d off %d spans %v", v.sel, v.off, v.spans)
	}
	if s := screenOf(m); !strings.Contains(s, "┏━ ● あなた") || strings.Count(s, "╭─ ● あなた") > 2 {
		t.Errorf("n: the second comment not selected:\n%s", s)
	}
	keyCmd(m, "n")
	keyCmd(m, "n")
	if v.sel != 2 || m.status != tComNoNext.In(m.lang) {
		t.Errorf("n past the last: sel %d %q", v.sel, m.status)
	}
	keyCmd(m, "p")
	if v.sel != 1 {
		t.Errorf("p: sel %d", v.sel)
	}
}

// The tab draws a thread's first comments up to tabThreadBytes and a line for the rest
// (the thread screen draws them all); n goes past the last one drawn to the next thread.
func TestCommentsTabCapsAThread(t *testing.T) {
	t.Parallel()
	at := time.Now()
	big := comThread("th_bigs0000001", 3, me, "start", at, "unreplied")
	for i := range 10 {
		big.Comments = append(big.Comments, ghComment(fmt.Sprintf("cm_%d", i), "bob", fmt.Sprintf("BODY%d ", i)+strings.Repeat("x ", 40<<10), at, readmodel.CommentGitHub{}))
	}
	next := comThread("th_next0000002", 4, me, "next", at, "unreplied")
	m, _, _ := comModel(t, 100, 30, big, next)
	m.raw = true
	v := viewOf[*commentsTab](m)
	th := *m.findThread(big.ID)
	n := tabCommentCount(th)
	if n < 2 || n >= len(th.Comments) {
		t.Fatalf("tabCommentCount = %d of %d", n, len(th.Comments))
	}
	ls, _ := v.entryLines(m, comEntry{th: &th}, 100, false)
	all := ansi.Strip(strings.Join(ls, "\n"))
	rest := len(th.Comments) - n
	if !strings.Contains(all, fmt.Sprintf("ほか %d 件", rest)) || strings.Contains(all, fmt.Sprintf("BODY%d", n-1)) {
		t.Errorf("the rest: %d drawn, note %v", n, strings.Contains(all, fmt.Sprintf("ほか %d 件", rest)))
	}
	_ = comScreen(m)
	for i := 0; i < 2000 && v.sel == big.ID; i++ {
		press(m, "n")
		_ = comScreen(m)
	}
	if v.sel != next.ID {
		t.Errorf("n did not leave the capped thread: %s %d", v.sel, v.ccur)
	}
	// The thread screen has them all.
	if all := ansi.Strip(strings.Join(m.threadLines(th, 100), "\n")); !strings.Contains(all, "BODY9") {
		t.Error("the thread screen does not draw every comment")
	}
}
