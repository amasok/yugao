package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/wire"
)

// The screens of linking the user's own pull request without asking (#419,
// openspec/changes/archive/2026-12-26-send-all design-link.md 2 章, 5 章). The whole way is
// TestAutoLinkOnScreen.

// Taking a pull request off asks first when it discards something, and N keeps it.
func TestUnlinkAsksWhatItDiscards(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.register(t)
	pr := f.pulls.Add(fakegithub.PR{Head: "feat/x", Base: "main", Title: "made in the browser"})
	f.pulls.EditReview(pr.Number, func(d *fakegithub.ReviewData) { d.HeadOID = f.repo.OID("feat/x") })
	r := start(t, f.syncOptions())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("GitHub ─ 取り込んだ")
	title := "別の題"
	if _, err := f.other.Review.UpdateDescription(context.Background(), agent, "", f.change, &title, nil); err != nil {
		t.Fatal(err)
	}
	r.key("B")
	r.waitFor("つないでいる PR ─ #1")
	r.key("u")
	r.waitFor("題と本文の案も捨てます。外しますか (y/N)")
	r.key("n")
	r.key("u")
	r.waitFor("題と本文の案も捨てます。外しますか (y/N)")
	r.yAgain()
	r.waitFor("PR #1 を外しました")
	r.waitFor("PR の前")
}

// A base changed takes away why nothing was linked, and is looked at anew.
func TestAutoLinkBase(t *testing.T) {
	t.Parallel()
	m := lateReadModel(false)
	m.opt.Sync = &lateSync{}
	m.ov.State, m.ov.Role, m.ov.Base, m.ov.PRNumber = "open", "mine", "main", 0
	m.changeID = m.ov.ID
	if m.autoDue() == nil {
		t.Fatal("not looked at when it is opened")
	}
	m.gotAutoLink(autoLinkMsg{id: m.ov.ID, auto: true, res: app.AutoLinkResult{Number: 3, Misses: []review.AutoLinkMiss{review.MissBase}}})
	if len(m.autoLinkLines(100)) == 0 || m.autoDue() != nil {
		t.Fatal("the reason is not told, or it is looked at again")
	}
	m.ov.Base = "dev"
	if m.autoDue() == nil || len(m.autoLinkLines(100)) != 0 {
		t.Error("another base is not looked at, or its old reason stays")
	}
}

// The dashboard links the changes the reading of the viewer's pull requests has a candidate
// for, once a reading, and counts them.
func TestCrossAutoLink(t *testing.T) {
	t.Parallel()
	e := newMineEnv(t, "repo", "octo", "hello", true)
	e.register(t, "repo", "octo/hello")
	e.others.Repo("octo", "hello", fakegithub.OtherPR{
		Number: 2, Title: "Opened in the browser", Head: "feat/x", Base: "main", Author: "me", UpdatedAt: time.Now().UTC(),
	})
	e.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/x", Base: "main", Title: "Opened in the browser"})
	e.pulls.EditReview(2, func(d *fakegithub.ReviewData) { d.HeadOID, d.BaseOID = e.repo.OID("feat/x"), e.repo.OID("main") })
	o := e.mineOptions()
	asked := make(chan []string, 10)
	o.AutoLink = func(ctx context.Context, by actor.Actor, name string, ids []string) int {
		asked <- ids
		dir, common, err := e.cs.Repo(name)
		if err != nil {
			t.Error(err)
			return 0
		}
		s, err := wire.Open(ctx, dir, wire.WithEnv(e.env), wire.WithCommonDir(common), wire.WithoutMigrate(), wire.WithGitHubClient(e.client))
		if err != nil {
			t.Error(err)
			return 0
		}
		defer s.Close()
		n := 0
		for _, id := range ids {
			res, err := s.Sync.AutoLink(ctx, by, id, false)
			if err != nil {
				t.Error(err)
			}
			if res.Linked {
				n++
			}
		}
		return n
	}
	r := startDash(t, o)
	r.waitFor("yugao ─ ダッシュボード")
	r.key("g")
	r.waitFor("PR 1 件とつなぎました")
	r.key("2") // section 2: my pull requests
	r.waitFor("#2")
	if n := len(asked); n != 1 {
		t.Errorf("looked %d times", n)
	}
	if ids := <-asked; len(ids) != 1 {
		t.Errorf("looked at %v", ids)
	}
	for _, q := range e.fake.Queries() {
		if strings.HasPrefix(strings.TrimSpace(q.Query), "mutation") {
			t.Errorf("a mutation: %s", q.Operation)
		}
	}
}

// The choice of the pull request says of each why it cannot be linked, or what the user is
// to know before, within the width; y links nothing that cannot be.
func TestLinkPickView(t *testing.T) {
	t.Parallel()
	pr := func(n int, base, title string) app.LinkCandidate {
		return app.LinkCandidate{ChangeID: "chg_x", Repo: "acme/api", PR: review.OpenPR{Number: n, Title: title, Head: "search-case", Base: base, ByViewer: true}}
	}
	got := app.LinkChoices{ChangeID: "chg_x", Repo: "acme/api", Head: "search-case", Base: "main", LocalOID: strings.Repeat("a", 40),
		Why: []review.AutoLinkMiss{review.MissCommit, review.MissMany}, Choices: []app.LinkChoice{
			{Candidate: pr(51, "main", "検索を大文字と小文字で分けない\x1b[31m"), HeadOID: strings.Repeat("c", 40), CommitDiffers: true, Counted: true, Behind: 1, Proposed: true},
			{Candidate: pr(48, "develop", "検索の試し"), HeadOID: strings.Repeat("a", 40), Blocked: review.MissBase, Undone: true},
		}}
	m := lateReadModel(false)
	m.opt.Sync = &lateSync{}
	v := &linkPickView{got: got}
	m.pushView(v)
	for _, w := range []int{100, 60} {
		raw := strings.Join(v.lines(m, w, 40), "\n")
		s := ansi.Strip(raw)
		for _, want := range []string{"自動ではつなぎませんでした", "#51", "#48", "GitHub のほうが 1 コミット先です", "agent が勧めています", "base が違うのでつなげません",
			"前に外した PR です", "GitHub には何も送りません"} {
			if !strings.Contains(strings.ReplaceAll(strings.ReplaceAll(s, "\n", ""), " ", ""), strings.ReplaceAll(want, " ", "")) {
				t.Errorf("width %d has no %q:\n%s", w, want, s)
			}
		}
		if strings.Contains(raw, "\x1b[31m") {
			t.Errorf("a title's escape reached the screen: %q", raw)
		}
		for _, l := range strings.Split(s, "\n") {
			if cellWidth(l) > w {
				t.Errorf("width %d: %q is %d wide", w, l, cellWidth(l))
			}
		}
	}
	if k := v.keys(m); !strings.Contains(k, "y #51") {
		t.Errorf("keys %q", k)
	}
	v.cur = 1
	if k := v.keys(m); strings.Contains(k, "y #") {
		t.Errorf("y offered for one that cannot be linked: %q", k)
	}
	if cmd := v.key(m, "y"); cmd != nil || !m.isErr || !strings.Contains(m.status, "つなげません") {
		t.Errorf("y on one that cannot be linked: %q", m.status)
	}
}

// The notes under a pull request to link, and the table of the one linked, are indented once:
// a long one goes on under its own text.
func TestLinkIndent(t *testing.T) {
	t.Parallel()
	m := lateReadModel(false)
	at := func(lines []string, i int) (first, next int) {
		t.Helper()
		if len(lines) < i+2 {
			t.Fatalf("not broken into lines: %q", lines)
		}
		in := func(s string) int { s = ansi.Strip(s); return len(s) - len(strings.TrimLeft(s, " ")) }
		return in(lines[i]), in(lines[i+1])
	}
	pick := &linkPickView{got: app.LinkChoices{Base: "main"}}
	if a, b := at(pick.notes(m, app.LinkChoice{Blocked: review.MissBase}, 40), 0); a != 6 || b != 8 {
		t.Errorf("the note begins at %d and goes on at %d", a, b)
	}
	linked := &linkedView{scr: app.LinkedPRScreen{Number: 42, Title: termsafe.TextOf(strings.Repeat("検索", 30))}}
	if a, b := at(linked.lines(m, 60, 40), 0); a != 1 || b != 14 {
		t.Errorf("the table begins at %d and goes on at %d", a, b)
	}
}
