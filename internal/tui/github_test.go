package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/wire"
)

// The pull request's side in the TUI (openspec/changes/archive/2026-12-04-review-response design.md 5.1,
// 5.2): g syncs, the overview shows the GitHub part and its threads, enter opens one and
// marks it seen, another process's sync is told of, L links a pull request made outside
// yugao and N starts from one.

func (f *pubFixture) syncOptions() Options {
	o := f.options()
	o.Sync = f.tui.Sync
	o.SyncPoll = -1
	return o
}

// publishOnScreen makes pull request #1 from the overview, on the screen of its own: S's list
// would read the pull request once it is made, before the test says what is on it.
func publishOnScreen(r *run) {
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.pubScreen()
	r.waitFor("@me として作る")
	r.key("y")
	r.waitFor("PR #1 を作りました")
}

func TestSyncOnScreen(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t) // its env's state folder: the agents' syncs are counted across processes
	r := start(t, f.syncOptions())
	publishOnScreen(r)
	head := f.repo.OID("feat/x")
	f.pulls.EditReview(1, func(d *fakegithub.ReviewData) {
		d.HeadOID = head
		d.ReviewDecision = "CHANGES_REQUESTED"
		d.ChecksState = "FAILURE"
		d.Checks = []fakegithub.Check{{Name: "test (ubuntu)", Conclusion: "FAILURE"}}
		d.Threads = []fakegithub.Thread{{Path: "a.go", Line: 3, Comments: []fakegithub.Comment{
			{Author: "rev", Association: "MEMBER", Body: "● あなた: 承認します\x1b]52;c;aGk=\x07 three は 3 に"}}}}
	})
	// An agent's sync_reviews (another process) is told of through data_version.
	m, err := wire.OpenMCP(context.Background(), f.repo.Dir, wire.WithGitHubClient(f.client), wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if _, err := m.Sync.SyncPR(context.Background(), agent, f.change, app.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	r.waitFor("PR #1 に新しい指摘が 1 件")
	// g syncs again (what the agent's sync copied stays).
	f.pulls.EditReview(1, func(d *fakegithub.ReviewData) {
		d.Threads = append(d.Threads, fakegithub.Thread{Path: "a.go", Line: 4, Resolved: true,
			Comments: []fakegithub.Comment{{Author: "rev", Body: "four も"}}})
	})
	r.key("ctrl+r")
	r.waitFor("取り込みました (新しいスレッド 1")
	r.waitFor("変更の依頼")
	r.waitFor("✗ 失敗 1: test (ubuntu)")
	r.waitFor("a.go:3")
	r.waitFor("a.go:4")
	r.waitFor("未対応 ・ 返事がまだ  新")
	r.waitFor("解決  新")
	r.waitFor("head     GitHub " + head[:7])
	if strings.Contains(r.raw(), "\x1b]52") {
		t.Fatal("OSC 52 reached the terminal")
	}
	// enter opens the selected GitHub thread; its comment is marked seen.
	r.key("enter")
	r.waitFor("○ github:rev")
	r.key("q")
	r.waitUntil("the thread seen", screenWait, func(s string) bool {
		return strings.Contains(s, "a.go:3") && !strings.Contains(s, "返事がまだ  新") && strings.Contains(s, "未対応 ・ 返事がまだ") && strings.Contains(s, "解決  新")
	})
}

// GitHub's head is a commit that is not here (a suggestion applied on GitHub): the head
// line says so, with the work tree to pull in.
func TestHeadBehindOnScreen(t *testing.T) {
	t.Parallel()
	// On the fakes (fakeHub, #153 段 l; TestFakeGitHubMatchesWire's "unknown head" keeps
	// the heads to wire's), with no F: the head line says what to run by hand.
	q, c := fakeFixture()
	h := q.hub()
	o := h.options()
	o.FastForward = nil
	r := start(t, o)
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	h.publish(c.ov.ID)
	h.editReview(c.ov.ID, func(d *fakegithub.ReviewData) { d.HeadOID = strings.Repeat("ab", 20) })
	// g only works once the overview knows the change is published.
	r.waitFor("まだ取り込んでいません (ctrl+r で取り込む)")
	r.key("ctrl+r")
	r.waitFor("(GitHub が先)")
	// The overview's right column folds the line (overviewLines).
	r.waitFor("GitHub に手元にないコミットがあります。git pull")
	r.waitFor("を次の場所で:")
	// The path ends the line (before the panel's right side, #209).
	r.waitUntil("the path at the end of a line", screenWait, func(s string) bool {
		for _, l := range strings.Split(s, "\n") {
			if strings.HasSuffix(panelText(l), "/repo") {
				return true
			}
		}
		return false
	})
}

// With F there, the head line says to press it, not what to run by hand (design.md 5.2,
// #24); the count shows when GitHub's head is already here.
func TestHeadBehindSaysF(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	o := f.ffOptions(t)
	o.Sync, o.SyncPoll = f.tui.Sync, -1
	r := start(t, o)
	publishOnScreen(r)
	remote := f.suggest(t, f.repo.OID("feat/x"), false)
	f.pulls.EditReview(1, func(d *fakegithub.ReviewData) { d.HeadOID = remote })
	r.waitFor("まだ取り込んでいません (ctrl+r で取り込む)")
	r.key("ctrl+r")
	r.waitFor("GitHub に手元にないコミットがあります (F で取り込む)")
	if strings.Contains(r.screen(), "git pull") {
		t.Errorf("the head line tells to pull by hand though F can:\n%s", r.screen())
	}
	// GitHub's head brought here (not on the branch): the commits are counted.
	gitOut(t, "-C", f.repo.Dir, "fetch", "-q", f.bare, "feat/x")
	r.key("ctrl+r")
	r.waitFor("GitHub に手元にないコミットが 1 つあります (F で取り込む)")
}

// L links an open change to the pull request made on GitHub for its branch.
func TestLinkOnScreen(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.register(t)
	head := f.repo.OID("main") // (not the branch's commit here: it is not linked by itself)
	pr := f.pulls.Add(fakegithub.PR{Head: "feat/x", Base: "main", Title: "made in the browser"})
	f.pulls.EditReview(pr.Number, func(d *fakegithub.ReviewData) { d.HeadOID = head })
	r := start(t, f.syncOptions())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("PR #1 が見つかりましたが、手元と GitHub のコミットが違うのでつないでいません")
	r.key("B")
	r.waitFor("PR をつなぐ ─ octo/hello") // the repository it signs a link to (design.md 2.5)
	r.waitFor("手元のほうが")
	r.yAgain() // (it came after a reading: no y is taken for a second)
	r.waitFor("取り込みました")
	r.waitFor("GitHub ─ 取り込んだ")
	if len(f.pulls.Creates()) != 0 {
		t.Error("B made a pull request")
	}
}

// A change whose branch's one pull request has the same base and commit is linked to it when
// it is opened, no key pressed; B shows it, u takes it off, and P does not make a second one
// (#419, openspec/changes/archive/2026-12-26-send-all design-link.md 2 章, 5 章).
func TestAutoLinkOnScreen(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.register(t)
	head := f.repo.OID("feat/x")
	pr := f.pulls.Add(fakegithub.PR{Head: "feat/x", Base: "main", Title: "made in the browser"})
	f.pulls.EditReview(pr.Number, func(d *fakegithub.ReviewData) { d.HeadOID = head })
	r := start(t, f.syncOptions())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("PR #1「made in the browser」とつなぎました")
	r.waitFor("GitHub ─ 取り込んだ")
	r.key("B")
	r.waitFor("つないでいる PR ─ #1")
	r.key("u")
	r.waitFor("PR #1 を外しました")
	r.waitFor("PR の前")
	r.key("P")
	r.waitFor("この head の PR #1 がもうあります ・ B GitHub にある PR をこの変更につなぐ")
	if n := len(f.pulls.Creates()); n != 0 {
		t.Errorf("%d pull requests made", n)
	}
}

// N starts a review of the viewer's open pull request's branch.
func TestStartFromPROnScreen(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	oid := f.repo.Feature("feat/y", "b.go", "b\n")
	pr := f.pulls.Add(fakegithub.PR{Head: "feat/y", Base: "main", Title: "y の PR"})
	f.pulls.EditReview(pr.Number, func(d *fakegithub.ReviewData) { d.HeadOID = oid })
	r := start(t, f.syncOptions())
	r.waitFor("feat/x → main")
	r.key("N")
	r.waitFor("y の PR")
	r.yAgain()
	r.waitFor("PR #1 から始めました")
	r.waitFor("feat/y → main")
	r.waitFor("GitHub ─ 取り込んだ")
}
