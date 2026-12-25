package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/await"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/wire"
)

// The reviewers' section of the two confirmation screens (openspec/changes/archive/2026-12-05-request-reviewers
// design.md 9 章): the rows, space, the + line, and what the approval hands on.

// newRevFixture is newPubFixture whose TUI offers the settings' names too.
func newRevFixture(t *testing.T, settings ...string) *pubFixture {
	t.Helper()
	f := newPubFixture(t)
	s, err := wire.Open(context.Background(), f.repo.Dir, wire.WithGitHubClient(f.client), wire.WithWriteGap(time.Millisecond),
		wire.WithReviewers(settings), wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.tui = s
	return f
}

func (f *pubFixture) propose(t *testing.T, names ...string) {
	t.Helper()
	if _, err := f.other.Review.ProposeReviewers(context.Background(), agent, f.change, names); err != nil {
		t.Fatal(err)
	}
}

// openPublish opens the confirmation screen to publish an item of the agent's group.
func openPublish(r *run) {
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.groupKey("P")
	r.waitFor("レビューを頼む (")
}

// section is the rows of the reviewers' section of the screen (their lines, without the
// trailing blanks), and the index of the one that has the cursor (-1 when none).
func section(screen string) (rows []string, cur int) {
	cur = -1
	in := false
	for _, l := range strings.Split(screen, "\n") {
		t := panelText(l) // the screen is in a panel (#209)
		if strings.Contains(t, "レビューを頼む (") {
			in = true
			continue
		}
		if !in {
			continue
		}
		if t == "" || !(strings.HasPrefix(t, " ") || strings.HasPrefix(t, "▌")) || strings.HasPrefix(t, "   (") || strings.HasPrefix(t, " +") {
			break
		}
		if strings.HasPrefix(t, "▌") {
			cur = len(rows)
		}
		rows = append(rows, t)
	}
	return rows, cur
}

// rowName is the name a row of the section shows.
func rowName(l string) string {
	t := strings.TrimLeft(l, " ▌")
	t = strings.TrimPrefix(strings.TrimPrefix(t, "[✓]"), "[ ]")
	f := strings.Fields(t)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

// rowOf is the line of the section for name ("" when none).
func rowOf(screen, name string) string {
	rows, _ := section(screen)
	for _, l := range rows {
		if rowName(l) == name {
			return l
		}
	}
	return ""
}

func picked(screen, name string) bool { return strings.Contains(rowOf(screen, name), "[✓]") }

// goTo moves the cursor of the section (entered with r) onto the row of name.
func goTo(t *testing.T, r *run, name string) {
	t.Helper()
	rows, cur := section(r.screen())
	if cur < 0 {
		t.Fatalf("no cursor in the section:\n%s", r.screen())
	}
	to := slices.IndexFunc(rows, func(l string) bool { return rowName(l) == name })
	if to < 0 {
		t.Fatalf("no row %q:\n%s", name, r.screen())
	}
	for ; cur < to; cur++ {
		r.key("j")
	}
	for ; cur > to; cur-- {
		r.key("k")
	}
	r.waitUntil("cursor on "+name, screenWait, func(s string) bool {
		rows, c := section(s)
		return c >= 0 && rowName(rows[c]) == name
	})
}

func (f *pubFixture) reviewWrites() []fakegithub.Write {
	var out []fakegithub.Write
	for _, w := range f.pulls.Writes() {
		if w.Op == "RequestReviews" {
			out = append(out, w)
		}
	}
	return out
}

func (f *pubFixture) waitWrites(t *testing.T, n int) []fakegithub.Write {
	t.Helper()
	await.PollFor(screenWait, func() bool { return len(f.reviewWrites()) >= n })
	return f.reviewWrites()
}

// On S's list the agent's reviewer is asked once the pull request is made, with one y, and
// not when it is made a draft; the settings' name is not in by itself.
func TestToSendReviewersOnRealStore(t *testing.T) {
	t.Parallel()
	for _, draft := range []bool{false, true} {
		f := newRevFixture(t, "carol")
		users(f)
		f.propose(t, "alice", "ghost")
		r := start(t, f.options())
		r.waitFor("feat/x → main")
		r.key("enter")
		r.waitFor("P PR を出す")
		r.key("P")
		r.waitFor("[✓] 依頼       @alice")
		r.waitFor("[ ] 依頼       @carol")
		r.waitFor(" ·  依頼       @ghost")
		if draft {
			r.key("D")
			r.waitFor("[ ] 依頼       @alice")
		}
		r.readAll()
		r.yAgain()
		r.waitFor("PR #1 を作りました")
		var asked []string
		if !draft {
			for _, w := range f.waitWrites(t, 1) {
				asked = append(asked, w.Users...)
			}
		}
		r.settle()
		if want := map[bool][]string{false: {"U_alice"}, true: nil}[draft]; !slices.Equal(asked, want) || len(f.reviewWrites()) != len(want) {
			t.Errorf("draft %v: asked %+v", draft, f.reviewWrites())
		}
		if cs := f.pulls.Creates(); len(cs) != 1 || cs[0].Draft != draft {
			t.Errorf("draft %v: creates %+v", draft, cs)
		}
	}
}

func users(f *pubFixture) {
	for _, u := range []string{"alice", "bob", "carol", "dave", "erin"} {
		f.pulls.AddUser(u)
	}
	f.pulls.AddTeam("core")
	f.pulls.AddTeam("infra")
}

// Only the rows picked are asked: the agent's proposals are picked, the settings' names are
// not, one dropped is not asked, and the ones GitHub does not know cannot be picked.
func TestPublishReviewersOnlyPickedAreAsked(t *testing.T) {
	t.Parallel()
	f := newRevFixture(t, "carol")
	users(f)
	f.propose(t, "alice", "bob", "ghost", "octo/core")
	r := start(t, f.options())
	openPublish(r)
	r.waitFor("レビューを頼む (3)")
	s := r.screen()
	for _, n := range []string{"alice", "bob", "octo/core"} {
		if !picked(s, n) {
			t.Errorf("%s is not picked to begin with:\n%s", n, s)
		}
	}
	if picked(s, "carol") || rowOf(s, "carol") == "" {
		t.Errorf("carol (settings) is wrong:\n%s", s)
	}
	if l := rowOf(s, "ghost"); l == "" || strings.Contains(l, "[") {
		t.Errorf("ghost has no box: %q", l)
	}
	r.key("r")
	r.waitFor("r 段から出る")
	goTo(t, r, "bob")
	r.key("space") // bob out
	r.waitUntil("bob out", slow(5*time.Second), func(s string) bool { return !picked(s, "bob") && rowOf(s, "bob") != "" })
	goTo(t, r, "carol")
	r.key("space") // carol in
	r.waitUntil("carol in", screenWait, func(s string) bool { return picked(s, "carol") })
	goTo(t, r, "ghost")
	r.key("space") // cannot
	r.waitFor("この行は選べません")
	if l := rowOf(r.screen(), "ghost"); strings.Contains(l, "[✓]") {
		t.Errorf("ghost was picked: %q", l)
	}
	r.waitFor("レビューを頼む (3)")
	r.key("esc") // out of the section: the screen stays
	r.waitUntil("out of the section", slow(5*time.Second), func(s string) bool { return !strings.Contains(s, "r 段から出る") })
	r.waitFor("レビューを頼む (3)")
	r.key("y")
	r.waitFor("PR #1 を作りました")
	ws := f.waitWrites(t, 1)
	if len(ws) != 1 {
		t.Fatalf("requests = %+v", ws)
	}
	got := append([]string(nil), ws[0].Users...)
	slices.Sort(got)
	if !slices.Equal(got, []string{"U_alice", "U_carol"}) || !slices.Equal(ws[0].Teams, []string{"T_core"}) {
		t.Errorf("asked users %v teams %v", got, ws[0].Teams)
	}
}

// esc in the section leaves the section, not the screen.
func TestPublishReviewersEscLeavesSectionOnly(t *testing.T) {
	t.Parallel()
	f := newRevFixture(t)
	users(f)
	f.propose(t, "alice")
	r := start(t, f.options())
	openPublish(r)
	r.key("r")
	r.waitFor("r 段から出る")
	r.key("esc")
	r.waitUntil("keys of the screen", slow(5*time.Second), func(s string) bool { return !strings.Contains(s, "r 段から出る") })
	if !strings.Contains(r.screen(), "PR を出す ─ octo/hello") {
		t.Fatalf("the screen was closed:\n%s", r.screen())
	}
	r.key("r")
	r.waitFor("r 段から出る")
	r.key("r")
	r.waitUntil("out by r", slow(5*time.Second), func(s string) bool { return !strings.Contains(s, "r 段から出る") })
}

// None picked: nothing is asked.
func TestPublishReviewersNonePickedAsksNobody(t *testing.T) {
	t.Parallel()
	f := newRevFixture(t)
	users(f)
	f.propose(t, "alice", "bob")
	r := start(t, f.options())
	openPublish(r)
	r.waitFor("レビューを頼む (2)")
	r.key("r")
	r.waitFor("r 段から出る")
	goTo(t, r, "alice")
	r.key("space")
	r.waitFor("レビューを頼む (1)")
	goTo(t, r, "bob")
	r.key("space")
	r.waitFor("レビューを頼む (0)")
	r.key("r")
	r.key("y")
	r.waitFor("PR #1 を作りました")
	r.waitFor("PR の作成 ✓")
	r.settle()
	if ws := f.reviewWrites(); len(ws) != 0 {
		t.Errorf("asked %+v with none picked", ws)
	}
	for _, w := range f.pulls.Writes() {
		if w.Op == "RequestReviews" {
			t.Errorf("write %+v", w)
		}
	}
}

// The + line: the key q is a character, esc closes the line only, a name of the wrong form
// gives a reason and is not looked up, a name already a row is picked without a lookup, and
// the second lookup within a second is refused.
func TestPublishReviewersPlusLine(t *testing.T) {
	t.Parallel()
	f := newRevFixture(t, "carol")
	users(f)
	f.propose(t, "alice", "ghost")
	r := start(t, f.options())
	openPublish(r)
	r.key("a")
	r.waitFor("名前 (octocat か org/team)")
	r.typeText("q")
	r.waitFor("名前 (octocat か org/team): q▏")
	r.key("esc")
	r.waitUntil("line closed", slow(5*time.Second), func(s string) bool { return !strings.Contains(s, "名前 (octocat か org/team)") })
	if !strings.Contains(r.screen(), "PR を出す ─ octo/hello") {
		t.Fatalf("esc closed the screen:\n%s", r.screen())
	}
	// A wrong form: the reason, no lookup (the next lookup is not "too soon").
	r.key("a")
	r.typeText("a/b/c")
	r.key("enter")
	r.waitUntil("a reason", screenWait, func(s string) bool {
		return strings.Contains(s, "名前 (octocat か org/team): a/b/c") && !strings.Contains(s, "問い合わせています") &&
			strings.Contains(s, "a/b/c") && strings.Count(s, "a/b/c") >= 2
	})
	r.key("backspace", "backspace", "backspace", "backspace", "backspace")
	r.typeText("other/team")
	r.key("enter")
	r.waitUntil("another org", screenWait, func(s string) bool { return strings.Count(s, "other/team") >= 2 })
	r.key("esc")
	// A name already a row (any case): picked, no lookup.
	r.key("a")
	r.typeText("CAROL")
	r.key("enter")
	r.waitFor("選びました: carol")
	r.waitUntil("carol picked", screenWait, func(s string) bool { return picked(s, "carol") })
	// A gray row: said, not picked.
	r.key("a")
	r.typeText("ghost")
	r.key("enter")
	r.waitFor("選べない名前です")
	r.key("esc")
	if picked(r.screen(), "ghost") {
		t.Error("ghost was picked by a")
	}
	// A lookup: dave becomes a row, picked; erin right after is too soon.
	r.key("a")
	r.typeText("dave")
	r.key("enter")
	r.waitFor("足しました: dave")
	r.waitUntil("dave", screenWait, func(s string) bool { return picked(s, "dave") })
	r.key("a")
	r.typeText("erin")
	r.key("enter")
	r.waitFor("1 秒に 1 回まで")
	if rowOf(r.screen(), "erin") != "" {
		t.Error("erin was added within a second")
	}
	r.key("esc")
	r.key("y")
	r.waitFor("PR #1 を作りました")
	ws := f.waitWrites(t, 1)
	if len(ws) != 1 {
		t.Fatalf("requests = %+v", ws)
	}
	got := append([]string(nil), ws[0].Users...)
	slices.Sort(got)
	if !slices.Equal(got, []string{"U_alice", "U_carol", "U_dave"}) {
		t.Errorf("asked %v", got)
	}
}

// A name GitHub does not know becomes a gray row that cannot be picked or asked.
func TestPublishReviewersUnknownTypedName(t *testing.T) {
	t.Parallel()
	f := newRevFixture(t)
	users(f)
	r := start(t, f.options())
	openPublish(r)
	r.key("a")
	r.typeText("nobody")
	r.key("enter")
	r.waitUntil("a gray row", screenWait, func(s string) bool { return rowOf(s, "nobody") != "" })
	if strings.Contains(rowOf(r.screen(), "nobody"), "[") {
		t.Error("a box on a name GitHub does not know")
	}
	r.key("y")
	r.waitFor("PR #1 を作りました")
	r.settle()
	if ws := f.reviewWrites(); len(ws) != 0 {
		t.Errorf("asked %+v", ws)
	}
}

// The longest names a row can have do not make a line wider than the screen.
func TestPublishReviewersLongNamesFit(t *testing.T) {
	t.Parallel()
	f := newRevFixture(t)
	users(f)
	login := strings.Repeat("x", 39)
	slug := strings.Repeat("y", 100)
	f.pulls.AddUser(login)
	f.pulls.AddTeam(slug)
	f.propose(t, login, "octo/"+slug)
	r := start(t, f.options())
	openPublish(r)
	r.waitFor("レビューを頼む (1)")
	for _, l := range strings.Split(r.screen(), "\n") {
		if w := ansi.StringWidth(l); w > 120 {
			t.Errorf("a line of %d cells: %q", w, l)
		}
	}
}

// reviewerLine does not let a name, a reason or a source draw outside the cells given.
func TestReviewerLineSafeAndNarrow(t *testing.T) {
	t.Parallel()
	evil := "a\x1b[31mb\x1b]8;;http://x\x07c\u202ed\u2067e\u200ef\u0085g"
	for _, w := range []int{20, 40, 80, 120} {
		for _, cur := range []bool{false, true} {
			for _, canPick := range []bool{false, true} {
				l := reviewerLine(i18n.Ja, evil+strings.Repeat("n", 200), readmodel.SourceAgent, true, true, canPick, evil+strings.Repeat("w", 200), cur, w)
				plain := ansi.Strip(l)
				if got := ansi.StringWidth(plain); got > w {
					t.Errorf("w=%d cur=%v pick=%v: %d cells", w, cur, canPick, got)
				}
				if strings.ContainsAny(plain, "\x1b\x07\u202e\u2067\u200e\u0085") {
					t.Errorf("w=%d cur=%v pick=%v: control in %q", w, cur, canPick, plain)
				}
			}
		}
	}
}

// --- the screen to send the replies ---

// askedAndReviewed is the screen to send, after a published change with the agent's
// proposals and a pull request whose reviewers are asked already.
func respondWithReviewers(t *testing.T, f *pubFixture, r *run, proposals ...string) {
	t.Helper()
	draftedOnScreen(t, f, r)
	f.propose(t, proposals...)
	f.pulls.EditReview(1, func(d *fakegithub.ReviewData) {
		d.Latest = []fakegithub.Review{{Author: "rev", Association: "MEMBER", State: "CHANGES_REQUESTED"}}
		d.Requested = []string{"bob"}
	})
	r.key("S")
	r.waitFor("送るもの ─ octo/hello #1")
	r.waitFor("依頼      @")
}

// sendRowOf is the row that asks name on the list of what to send, and the line under it
// ("": there is none).
func sendRowOf(screen, name string) string {
	lines := strings.Split(screen, "\n")
	for i, l := range lines {
		l, _, _ = strings.Cut(strings.TrimPrefix(l, "│"), "│")
		if _, who, ok := strings.Cut(l, "依頼      @"); ok && strings.HasPrefix(who+" ", name+" ") {
			under, _, _ := strings.Cut(strings.TrimPrefix(lines[min(i+1, len(lines)-1)], "│"), "│")
			return l + "\n" + under
		}
	}
	return ""
}

// A row asked already cannot be picked, by space or by +; a team added with + is asked as a
// team id, and only what is picked is asked.
func TestSendReviewersRequestedAndTyped(t *testing.T) {
	t.Parallel()
	f := newRevFixture(t, "carol")
	users(f)
	r := start(t, f.syncOptions())
	respondWithReviewers(t, f, r, "alice", "bob")
	s := r.screen()
	if l := sendRowOf(s, "bob"); !strings.Contains(l, "頼み済み") || strings.Contains(l, "[") {
		t.Errorf("bob (asked already): %q\n%s", l, s)
	}
	if l := sendRowOf(s, "alice"); !strings.Contains(l, "[✓]") {
		t.Errorf("alice (the agent's): %q\n%s", l, s)
	}
	if l := sendRowOf(s, "carol"); !strings.Contains(l, "[ ]") {
		t.Errorf("carol (settings): %q\n%s", l, s)
	}
	// Onto bob, space: nothing changes.
	// The cursor starts on the first row of the screen: go down to bob, a row at a time
	// (each j once the screen shows the one before: a busy machine draws late).
	for i := 0; ; i++ {
		s := r.screen()
		if strings.HasPrefix(sendRowOf(s, "bob"), "▌") {
			break
		}
		if i == 40 {
			t.Fatalf("the cursor did not reach bob:\n%s", s)
		}
		r.key("j")
		r.waitUntil("the cursor moved", screenWait, func(now string) bool { return now != s })
	}
	r.key("space")
	r.settle() // (bob's row says it before the key too)
	r.waitFor("頼み済みです")
	if strings.Contains(sendRowOf(r.screen(), "bob"), "[✓]") {
		t.Error("bob was picked")
	}
	// a bob: said, not picked.
	r.key("a")
	r.typeText("bob")
	r.key("enter")
	r.settle()
	r.waitUntil("said under the input", screenWait, func(s string) bool { return strings.Contains(s, "\n   頼み済みです") })
	r.key("esc")
	r.settle()
	if strings.Contains(sendRowOf(r.screen(), "bob"), "[✓]") {
		t.Error("bob was picked by a")
	}
	// a, a team.
	r.key("a")
	r.typeText("octo/core")
	r.key("enter")
	r.waitFor("足しました: octo/core")
	r.waitUntil("team row", screenWait, func(s string) bool {
		return strings.Contains(sendRowOf(s, "octo/core"), "[✓]")
	})
	r.yAgain()
	r.waitFor("件を送りました")
	ws := f.waitWrites(t, 1)
	if len(ws) != 1 {
		t.Fatalf("requests = %+v (writes %+v)", ws, f.pulls.Writes())
	}
	// alice (agent's) and rev (earlier) are picked, carol and bob are not.
	got := append([]string(nil), ws[0].Users...)
	slices.Sort(got)
	if slices.Contains(got, "U_bob") || slices.Contains(got, "U_carol") || !slices.Contains(got, "U_alice") {
		t.Errorf("asked users %v", got)
	}
	if !slices.Equal(ws[0].Teams, []string{"T_core"}) {
		t.Errorf("asked teams %v", ws[0].Teams)
	}
}

// Nothing picked and nothing to send: y says so and queues nothing.
func TestSendReviewersNothingToSend(t *testing.T) {
	t.Parallel()
	f := newRevFixture(t)
	users(f)
	r := start(t, f.syncOptions())
	publishOnScreen(r)
	f.propose(t, "alice")
	head := f.repo.OID("feat/x")
	f.pulls.EditReview(1, func(d *fakegithub.ReviewData) {
		d.HeadOID = head
		d.Latest = []fakegithub.Review{{Author: "rev", Association: "MEMBER", State: "COMMENTED"}}
	})
	r.waitFor("まだ取り込んでいません")
	r.key("ctrl+r")
	r.waitFor("取り込みました")
	r.key("S")
	r.waitFor("送るもの ─ octo/hello #1")
	r.waitFor("y 2 件を承認して送る")
	r.key("-") // every row out
	r.waitFor("y 0 件を承認して送る")
	r.yAgain()
	r.waitFor("選んだものがありません")
	if ws := f.pulls.Writes(); len(ws) != 0 {
		t.Errorf("writes = %+v", ws)
	}
}

// The overview's progress names the people asked.
func TestOpNameRequestReviews(t *testing.T) {
	t.Parallel()
	got := opName(i18n.Ja, readmodel.PublishOp{Kind: "request_reviews", Reviewers: []termsafe.Text{"alice", "octo/core"}}, 1, 1)
	if got != "レビューの依頼 (alice, octo/core)" {
		t.Errorf("got %q", got)
	}
	if got := opName(i18n.Ja, readmodel.PublishOp{Kind: "request_reviews"}, 1, 1); got != "レビューの依頼" {
		t.Errorf("got %q", got)
	}
}

var _ = app.ErrLookupTooSoon
