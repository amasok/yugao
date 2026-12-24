package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The screens of a pull request as the design draws them (#362).

// The response screen's heading on one's own pull request: the place, whose thread, where it
// is among GitHub's, and its state (pr-followup design-respond.md 3.2).
func TestResponseHeading(t *testing.T) {
	t.Parallel()
	picked := func(on bool) *readmodel.ReplyDraft {
		return &readmodel.ReplyDraft{ID: "r1", Body: "直しました", WrittenBy: "user:tui", AuthorKind: "user", Version: 1, Picked: on}
	}
	thread := func(edit func(th *readmodel.Thread)) func(*fakeQuery, *fakeChange) {
		return func(_ *fakeQuery, c *fakeChange) { edit(&c.ov.Threads[0]) }
	}
	for _, tc := range []struct {
		name string
		r    *readmodel.ReplyDraft
		edit func(*fakeQuery, *fakeChange)
		want string
	}{
		{"nothing written", nil, nil, "#61 › 対応 a.go:3   octocat のスレッド ・ GitHub 1/2 ・ 未対応"},
		{"a draft not put in", picked(false), nil, "octocat のスレッド ・ GitHub 1/2 ・ 未対応"},
		{"put in to send", picked(true), nil, "octocat のスレッド ・ GitHub 1/2 ・ 送る"},
		{"resolved", nil, thread(func(th *readmodel.Thread) { th.State = "resolved" }), "octocat のスレッド ・ GitHub 1/2 ・ 解決"},
		{"moved", nil, thread(func(th *readmodel.Thread) {
			th.Anchor.Current = &readmodel.Position{Path: "pkg/b.go", StartLine: 8, Line: 9}
		}), "対応 b.go:8-9   "},
		{"one's own", nil, thread(func(th *readmodel.Thread) { th.Comments[0].GitHub = &readmodel.CommentGitHub{Mine: true} }), "a.go:3   あなたのスレッド ・ GitHub 1/2"},
	} {
		m, _, rv := respPropModel(t, 120, tc.r, nil, tc.edit)
		if got := ansi.Strip(rv.title(m)); !strings.Contains(got, tc.want) {
			t.Errorf("%s: %q, want %q in it", tc.name, got, tc.want)
		}
	}
	m, _, rv := respPropModel(t, 120, nil, nil, nil)
	m.lang = i18n.En
	if got, want := ansi.Strip(rv.title(m)), "#61 › respond a.go:3   octocat's thread · GitHub 1/2 · open"; got != want {
		t.Errorf("English: %q, want %q", got, want)
	}
	// Another person's pull request keeps its own.
	m.lang = i18n.Ja
	m.ov.Role = "theirs"
	if got := ansi.Strip(rv.title(m)); !strings.HasPrefix(got, "PR #61 ○ octocat ・ a.go:3 (RIGHT)") {
		t.Errorf("theirs: %q", got)
	}
}

// Without room, the state and the talk's stay: whose thread goes first, then its number,
// and the place is cut last. The crumb's room is left.
func TestResponseHeadingNarrow(t *testing.T) {
	t.Parallel()
	for _, w := range []int{80, 120, 170} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			m, _, rv := respPropModel(t, w, nil, nil, func(_ *fakeQuery, c *fakeChange) {
				c.ov.Threads[0].AskedAt = respPropNow.Add(-20 * time.Second)
				c.ov.Threads[0].Anchor.Current = &readmodel.Position{Path: termsafe.PathText(strings.Repeat("long", 8) + ".go"), StartLine: 3, Line: 3}
			})
			m.lang, m.opt.Crumb = l, "tasknote ›"
			got := ansi.Strip(rv.title(m))
			if n := cellWidth(got) + cellWidth(m.opt.Crumb) + 1; n >= w {
				t.Errorf("width %d: %d cells: %q", w, n, got)
			}
			if !strings.HasSuffix(got, map[i18n.Lang]string{i18n.Ja: "未対応 ・ … agent の返事待ち 20 秒", i18n.En: "open · … awaiting the agent 20 s"}[l]) {
				t.Errorf("width %d: the state is cut: %q", w, got)
			}
			if has := strings.Contains(got, "octocat"); has != (w > 120) {
				t.Errorf("width %d: whose thread shown %v: %q", w, has, got)
			}
		}
	}
}

// A reply not put in to send does not read as if it were.
func TestResponseReplyBox(t *testing.T) {
	t.Parallel()
	for _, on := range []bool{false, true} {
		r := &readmodel.ReplyDraft{ID: "r1", Body: "直しました", WrittenBy: "user:tui", AuthorKind: "user", Version: 1, Picked: on}
		m, _, _ := respPropModel(t, 120, r, nil, nil)
		s := screenOf(m)
		if want := map[bool]string{false: "[ ] 送る", true: "[✓] 送る"}[on]; !strings.Contains(s, want) || strings.Contains(s, "送るに入れた") {
			t.Errorf("picked %v: no %q:\n%s", on, want, s)
		}
	}
}

// The preview of one's own pull request says how it is on GitHub and what is new.
func TestDashPreviewGitHub(t *testing.T) {
	t.Parallel()
	on := true
	for _, sz := range []int{80, 120, 170} {
		c := autoModel(t, sz, 40, &on)
		r := c.dashRows()[0]
		row := *r.Change
		r.Change = &row
		row.ReviewDecision, row.Checks, row.Heads = "CHANGES_REQUESTED", "SUCCESS", readmodel.HeadsSame
		row.ChangesBy = []termsafe.Text{"octocat"}
		row.NewBy, row.NewAt = "octocat", reposNow.Add(-4*time.Minute)
		draw := func(w int) string { return ansi.Strip(strings.Join(c.dashPreview(r, w, reposNow), "\n")) }
		s := draw(60)
		for _, want := range []string{"\n GitHub 変更の依頼 (octocat) ・ CI ✓ ・ head 同じ\n", "\n 新しい ● 2 件 octocat ・ 4 分前\n agent "} {
			if !strings.Contains(s, want) {
				t.Errorf("no %q:\n%s", want, s)
			}
		}
		if n := strings.Count(s, "CI ✓"); n != 1 {
			t.Errorf("the checks are told %d times:\n%s", n, s)
		}
		// Without room, the name stays rather than that the heads are the same.
		if s := draw(42); !strings.Contains(s, "\n GitHub 変更の依頼 (octocat) ・ CI ✓\n") {
			t.Errorf("42 cells:\n%s", s)
		}
		// Long names are cut, not what follows.
		row.ChangesBy = []termsafe.Text{termsafe.Text(strings.Repeat("a", 39)), termsafe.Text(strings.Repeat("b", 39))}
		row.Heads = readmodel.HeadsDiffer
		for _, line := range strings.Split(draw(45), "\n") {
			if cellWidth(line) > 45 {
				t.Errorf("%d cells: %q", cellWidth(line), line)
			}
			if strings.HasPrefix(line, " GitHub") && !strings.HasSuffix(line, "… ・ CI ✓ ・ head 違う") {
				t.Errorf("cut: %q", line)
			}
		}
		// Nothing asked for, nothing new; not synced yet, nothing is said of GitHub.
		row.ReviewDecision, row.ChangesBy, row.Checks, row.Heads = "", nil, "", readmodel.HeadsUnknown
		r.States.New = 0
		if s := draw(60); !strings.Contains(s, "\n GitHub 開いている\n") || strings.Contains(s, "新しい ●") {
			t.Errorf("nothing asked for:\n%s", s)
		}
		row.PRState = ""
		if s := draw(60); strings.Contains(s, "\n GitHub ") {
			t.Errorf("not synced:\n%s", s)
		}
	}
	c := autoModel(t, 120, 40, &on)
	c.lang = i18n.En
	r := c.dashRows()[0]
	r.Change.ChangesBy, r.Change.Checks, r.Change.Heads = []termsafe.Text{"octocat"}, "FAILURE", readmodel.HeadsSame
	r.Change.NewBy, r.Change.NewAt = "octocat", reposNow.Add(-4*time.Minute)
	s := ansi.Strip(strings.Join(c.dashPreview(r, 60, reposNow), "\n"))
	for _, want := range []string{"\n GitHub changes requested (octocat) · CI ✗ · same head\n", "\n new    ● 2 octocat · 4m ago\n"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
}

// The people of the pull request have their parts whoever's thread they wrote on.
func TestCommentsPeopleParts(t *testing.T) {
	t.Parallel()
	at := time.Now().Add(-time.Hour)
	th := ghThread("th_people00001", 3, "x")
	th.Comments = []readmodel.Comment{
		ghComment("c1", "you", "小文字に", at, readmodel.CommentGitHub{AuthorType: "User", Mine: true}),
		ghComment("c2", "octocat", "直しました", at, readmodel.CommentGitHub{AuthorType: "User"}),
		ghComment("c3", "hubot", "ok", at, readmodel.CommentGitHub{AuthorType: "Bot"}),
		ghComment("c4", "rev", "私も", at, readmodel.CommentGitHub{AuthorType: "User"}),
		{ID: "c5", Author: "user:tui", AuthorKind: "user", Body: "メモ", CreatedAt: at.UTC().Format(time.RFC3339)},
		{ID: "c6", Author: "agent:cli", AuthorKind: "agent", Body: "見ました", CreatedAt: at.UTC().Format(time.RFC3339)},
	}
	th.Role = "you"
	parts := func(m *Model) string {
		side := (&commentsTab{}).sideLines(m, nil, comSide+1)
		var out []string
		for _, l := range side[1:] {
			if l = strings.TrimRight(ansi.Strip(l), " "); l == "" {
				break
			}
			out = append(out, l)
		}
		return strings.Join(out, "\n")
	}
	m, _, _ := comModel(t, 120, 40, th)
	m.ov.Role = "theirs"
	m.ov.PR = &readmodel.PRState{Number: 42, State: "OPEN", ViewerLogin: "you", Author: &readmodel.PRAuthor{Login: "octocat"}}
	want := "  you        あなた\n  octocat    作成者\n  hubot      bot\n  rev        レビュアー\n  agent:cli  agent"
	if got := parts(m); got != want {
		t.Errorf("people:\n%s\nwant:\n%s", got, want)
	}
	m.lang = i18n.En
	if got := parts(m); !strings.HasPrefix(got, "  you        you\n  octocat    author\n") {
		t.Errorf("English:\n%s", got)
	}
	// A long name is cut for its part.
	m.lang = i18n.Ja
	th.Comments = []readmodel.Comment{ghComment("c1", strings.Repeat("a", 39), "x", at, readmodel.CommentGitHub{AuthorType: "User"})}
	m.ov.Threads = []readmodel.Thread{th}
	if got := parts(m); !strings.HasSuffix(got, "…  レビュアー") || cellWidth(got) > comSide {
		t.Errorf("a long name: %q", got)
	}
	// On one's own pull request nobody else is its author; the user's login may not be known.
	th.Comments = []readmodel.Comment{
		ghComment("c1", "octocat", "x", at, readmodel.CommentGitHub{AuthorType: "User"}),
		{ID: "c5", Author: "user:tui", AuthorKind: "user", Body: "メモ", CreatedAt: at.UTC().Format(time.RFC3339)},
	}
	m.ov.Role, m.ov.PR, m.ov.Threads = "mine", nil, []readmodel.Thread{th}
	if got, want := parts(m), fmt.Sprintf("  octocat  レビュアー\n  %s   あなた", "あなた"); got != want {
		t.Errorf("one's own:\n%s\nwant:\n%s", got, want)
	}
}
