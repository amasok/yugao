package tui

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// The screen link_pr (#169, openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 1 章), on the fakes:
// the overview's line of an agent's proposal, P sending nothing while it waits, L opening the
// screen on GitHub's reading, y linking, d discarding, and the screen that does not open.

// proposedOnScreen is an open change with an agent's proposal of linking it to PR #42, its
// overview open.
func proposedOnScreen(t *testing.T) (*run, *fakeHub, string, *fakeLink) {
	t.Helper()
	q, c := fakeFixture()
	h := q.hub()
	id := c.ov.ID
	r := start(t, h.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	l := h.propose(id, 42)
	r.waitFor("取り込みの案: PR #42 (feat/x → main・agent:mcp:claude-code")
	r.waitFor("B で確かめる")
	return r, h, id, l
}

func TestLinkProposalClosesP(t *testing.T) {
	t.Parallel()
	r, _, _, _ := proposedOnScreen(t)
	r.key("P")
	r.waitFor("送るもの ─")
	r.waitFor("取り込みの承認待ちです。TUI の B か")
}

func TestLinkApproveOnScreen(t *testing.T) {
	t.Parallel()
	r, h, id, _ := proposedOnScreen(t)
	r.key("B")
	r.waitFor("PR をつなぐ (link_pr) ─ octo/hello #42")
	r.waitFor("#42「Fix cache eviction」")
	r.waitFor("feat/x → main")
	r.waitFor("GitHub には何も送りません。この変更と PR #42 をつなぎ (署名)、すぐ取り込みます。")
	r.waitFor("y 承認してつなぐ  d 案を捨てる")
	r.key("y")
	r.waitFor("取り込みました")
	h.q.mu.Lock()
	defer h.q.mu.Unlock()
	c, _ := h.q.find(id)
	if c.ov.State != "published" || c.ov.PRNumber != 42 || c.ov.LinkProposal != nil {
		t.Fatalf("after y: state %s, PR #%d, proposal %v", c.ov.State, c.ov.PRNumber, c.ov.LinkProposal)
	}
}

// The head pushed since the proposal: the screen opens and says so.
func TestLinkScreenSaysPushed(t *testing.T) {
	t.Parallel()
	r, h, _, l := proposedOnScreen(t)
	h.q.mu.Lock()
	l.pv.ProposedOID, l.pv.Pushed = "1111111111111111111111111111111111111111", true
	h.q.mu.Unlock()
	r.key("B")
	r.waitFor("! 案の後に push されています (案 1111111)")
}

// GitHub changed after the screen opened: y links nothing and says to open it again.
func TestLinkApproveChanged(t *testing.T) {
	t.Parallel()
	r, h, id, l := proposedOnScreen(t)
	r.key("B")
	r.waitFor("y 承認してつなぐ")
	h.q.mu.Lock()
	l.moved = true
	h.q.mu.Unlock()
	r.key("y")
	r.waitFor("PR が画面を開いた後に変わりました。B で開き直してください")
	h.q.mu.Lock()
	defer h.q.mu.Unlock()
	c, _ := h.q.find(id)
	if c.ov.State != "open" || c.ov.LinkProposal == nil {
		t.Fatalf("after a refused y: state %s, proposal %v", c.ov.State, c.ov.LinkProposal)
	}
}

// The screen does not open: why, and d discards the proposal (the way out of a send held
// or failed); P opens again afterwards.
func TestLinkBlockedDiscards(t *testing.T) {
	t.Parallel()
	r, h, id, l := proposedOnScreen(t)
	h.q.mu.Lock()
	l.why = []string{"送り出しの途中の操作があります", "PR の作者があなたではありません"}
	h.q.mu.Unlock()
	r.key("B")
	r.waitFor("PR をつなげません (link_pr) ─ PR #42")
	r.waitFor("・送り出しの途中の操作があります")
	r.waitFor("・PR の作者があなたではありません")
	r.waitFor("d で案を捨てると、この変更は開いたまま残り")
	r.key("y") // nothing to approve
	r.key("d")
	r.waitFor("取り込みの案を捨てます。変更は開いたまま残ります (y/N)")
	r.key("y")
	r.waitFor("取り込みの案を捨てました")
	r.waitFor("P PR を出す")
	h.q.mu.Lock()
	c, _ := h.q.find(id)
	open, proposal := c.ov.State, c.ov.LinkProposal
	h.q.mu.Unlock()
	if open != "open" || proposal != nil {
		t.Fatalf("after d: state %s, proposal %v", open, proposal)
	}
	r.waitUntil("the proposal's line gone", slow(5*time.Second), func(s string) bool { return !strings.Contains(s, "取り込みの案: PR #42") })
}

// GitHub not read (offline): said on the status only, no screen that offers to discard a
// proposal that may be right.
func TestLinkPrepareTransientSaysOnly(t *testing.T) {
	t.Parallel()
	r, h, _, l := proposedOnScreen(t)
	h.q.mu.Lock()
	l.err = errors.New("GitHub に届きません")
	h.q.mu.Unlock()
	r.key("B")
	r.waitFor("GitHub に届きません")
	r.waitFor("B で確かめる")
	if s := r.screen(); strings.Contains(s, "PR を取り込めません") || strings.Contains(s, "d で案を捨てる") {
		t.Fatalf("a transient failure opened the blocked screen:\n%s", s)
	}
}

// Esc goes back to the overview, the proposal kept.
func TestLinkScreenEsc(t *testing.T) {
	t.Parallel()
	r, _, _, _ := proposedOnScreen(t)
	r.key("B")
	r.waitFor("y 承認してつなぐ")
	r.key("esc")
	r.waitFor("B で確かめる")
}
