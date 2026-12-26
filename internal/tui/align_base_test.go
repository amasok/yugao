package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The screen align_base (#367, openspec/changes/archive/2026-12-25-stacked-prs design-tui.md 8 章), on the
// fakes: b opens it on GitHub's reading when the base moved, y aligns, c copies the
// commands, and b says there is nothing to do otherwise.

// fakeAlign is a change whose base GitHub changed, as the screen align_base reads it.
type fakeAlign struct {
	pv  readmodel.AlignBasePreview
	err error // the screen does not open
	// moved: GitHub changed between the screen and y (y says ErrChanged).
	moved bool
}

func (p *fakePublish) PrepareAlignBase(_ context.Context, by actor.Actor, id string) (readmodel.AlignBasePreview, error) {
	if err := actor.Check(by, actor.OpPrepare); err != nil {
		return readmodel.AlignBasePreview{}, err
	}
	p.h.q.mu.Lock()
	defer p.h.q.mu.Unlock()
	a := p.h.aligns[id]
	switch {
	case a == nil:
		return readmodel.AlignBasePreview{}, app.ErrAlignSame
	case a.err != nil:
		return readmodel.AlignBasePreview{}, a.err
	}
	return a.pv, nil
}

// ApproveAlignBase aligns the base as wire's does when GitHub is still what the screen
// showed: the base written, nothing moved any more.
func (p *fakePublish) ApproveAlignBase(_ context.Context, by actor.Actor, pv readmodel.AlignBasePreview) (readmodel.SyncResult, error) {
	if err := actor.Check(by, actor.OpApproveInTUI); err != nil {
		return readmodel.SyncResult{}, err
	}
	p.h.q.mu.Lock()
	a := p.h.aligns[pv.ChangeID]
	if a == nil || a.moved || a.pv.Fingerprint != pv.Fingerprint {
		p.h.q.mu.Unlock()
		return readmodel.SyncResult{}, app.ErrChanged
	}
	delete(p.h.aligns, pv.ChangeID)
	p.h.q.mu.Unlock()
	p.h.q.write(pv.ChangeID, func(c *fakeChange) {
		c.ov.Base, c.ov.BaseMoved = pv.To, nil
	})
	return readmodel.SyncResult{Fresh: true, Complete: true}, nil
}

// moveBase is GitHub changing the base of change id's pull request to main.
func (h *fakeHub) moveBase(id string) *fakeAlign {
	a := &fakeAlign{pv: readmodel.AlignBasePreview{ChangeID: id, Repo: fakeRepo, Number: 1, PRNodeID: "PR_n", Head: "feat/x",
		From: "feat/lower", To: "main", LocalOID: fakeHeadOID, GitHubOID: fakeHeadOID, Viewer: "me", ViewerID: "U_me",
		Additions: 31, Deletions: 6, WasAdditions: 31, WasDeletions: 6, Fingerprint: strings.Repeat("b", 64)}}
	h.q.write(id, func(c *fakeChange) {
		if h.aligns == nil {
			h.aligns = map[string]*fakeAlign{}
		}
		h.aligns[id] = a
		c.ov.BaseMoved = &readmodel.BaseMoved{From: "feat/lower", To: "main"}
	})
	return a
}

// movedOnScreen is a published change whose base GitHub changed, its overview open.
func movedOnScreen(t *testing.T) (*run, *fakeHub, string, *fakeAlign) {
	t.Helper()
	q, c := fakeFixture()
	h := q.hub()
	id := c.ov.ID
	r := start(t, h.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	h.publish(id)
	r.waitFor("S 送るもの")
	a := h.moveBase(id)
	r.waitFor("b base を合わせる  X 閉じる")
	return r, h, id, a
}

func TestAlignBaseOnScreen(t *testing.T) {
	t.Parallel()
	r, h, id, _ := movedOnScreen(t)
	r.waitFor("base が変わったので送れません。b で合わせます")
	r.key("b")
	r.waitFor("base を合わせる ─ octo/hello PR #1")
	r.waitFor("feat/lower → main")
	r.waitFor("GitHub で変えられた")
	r.waitFor("✓ 差分 +31 −6 (前と同じ)")
	r.waitFor("y 合わせる  @ agent に頼む  d 差分  esc やめる")
	if s := r.screen(); strings.Contains(s, "手元のブランチ") || strings.Contains(s, "c コマンドを写す") {
		t.Fatalf("the local branch's frame with a head that did not move:\n%s", s)
	}
	r.key("y")
	r.waitFor("base を main に合わせて、取り込みました")
	h.q.mu.Lock()
	defer h.q.mu.Unlock()
	c, _ := h.q.find(id)
	if c.ov.BaseMoved != nil || c.ov.Base != "main" || len(h.aligns) != 0 {
		t.Fatalf("after y: base %q, moved %+v", c.ov.Base, c.ov.BaseMoved)
	}
}

// GitHub changed after the screen opened: y aligns nothing and says to open it again.
func TestAlignBaseChanged(t *testing.T) {
	t.Parallel()
	r, h, id, a := movedOnScreen(t)
	r.key("b")
	r.waitFor("y 合わせる")
	h.q.mu.Lock()
	a.moved = true
	h.q.mu.Unlock()
	r.key("y")
	r.waitFor("PR が画面を開いた後に変わりました。b で開き直してください")
	h.q.mu.Lock()
	defer h.q.mu.Unlock()
	if c, _ := h.q.find(id); c.ov.BaseMoved == nil {
		t.Fatal("aligned by a refused y")
	}
}

// The screen does not open: why is said, and nothing is on top of the overview.
func TestAlignBaseDoesNotOpen(t *testing.T) {
	t.Parallel()
	r, h, _, a := movedOnScreen(t)
	h.q.mu.Lock()
	a.err = app.ErrAlignUnverified
	h.q.mu.Unlock()
	r.key("b")
	r.waitFor("どの PR の変更かを確かめられないので、base を合わせられません")
	if s := r.screen(); strings.Contains(s, "y 合わせる") {
		t.Fatalf("a screen opened:\n%s", s)
	}
}

// b on a change whose base did not move: one line, no screen and GitHub not read.
func TestAlignBaseNothingToDo(t *testing.T) {
	t.Parallel()
	var opened []string
	m := publishedModel(t, "", &opened)
	m.opt.Publish = &anyPrep{err: errors.New("read")}
	if cmd := m.key(keyMsg("b")); cmd != nil || !strings.Contains(m.status, "b: することはありません") || m.isErr {
		t.Fatalf("b = %v, status %q", cmd != nil, m.status)
	}
	if _, ok := m.top().(*alignView); ok {
		t.Fatal("a screen opened")
	}
}

// alignShown is the screen of pv at width w, as lines.
func alignShown(pv readmodel.AlignBasePreview, l i18n.Lang, w int) string {
	m := &Model{lang: l}
	return ansi.Strip(strings.Join((&alignView{pv: pv}).all(m, w), "\n"))
}

// What the screen says of what aligning does: the head gone apart and its commands (beside
// the rest from width 100, under it below), the diff's size, the commits that get in, the
// threads that go out of date and the approvals thrown away; every line within the width.
func TestAlignBaseLines(t *testing.T) {
	t.Parallel()
	pv := readmodel.AlignBasePreview{ChangeID: "chg_1", Repo: "acme/tasknote", Number: 368, Head: "feat/due-list",
		From: "feat/due-sort", To: "main", LocalOID: strings.Repeat("5e0c2aa", 6)[:40], GitHubOID: strings.Repeat("b21f0aa", 6)[:40],
		HeadMoved: true, HeadRel: readmodel.AlignApart, Additions: 80, Deletions: 17, WasAdditions: 31, WasDeletions: 6, Mixed: true, Threads: 3,
		Outdated: []readmodel.AlignThread{{ID: "th_1", Path: "sort.go", Line: 7, By: "github:octocat"}}, MoreOutdated: 1,
		Dropped:  []string{readmodel.ScreenRespond},
		Commands: []string{"git fetch 'origin' 'feat/due-list'", "git rebase --onto 'b21f0aa' '5e0c2aa' 'feat/due-list'"}}
	// (Each column apart, its wrapped lines joined: beside each other they are interleaved.)
	words := func(lines []string) string {
		return strings.Join(strings.Fields(ansi.Strip(strings.Join(lines, "\n"))), " ")
	}
	m, av := &Model{lang: i18n.Ja}, &alignView{pv: pv}
	for _, w := range []int{66, 51, 80} {
		left, right := words(av.left(m, w)), words(av.right(m, w))
		for _, want := range []string{"feat/due-sort → main", "5e0c2aa → b21f0aa", "分かれています)", "GitHub で変えられた", "+80 −17 (今は +31 −6)",
			"スレッド 3 件の位置を読み直す うち 2 件は古くなる", "承認 1 件は使わない (返事を送る", "github:octocat sort.go:7", "ほか 1 件"} {
			if !strings.Contains(left, want) {
				t.Errorf("width %d: no %q in\n%s", w, want, left)
			}
		}
		for _, want := range []string{"手元のブランチ", "git fetch 'origin'", "c コマンドを写す", "# feat/due-list の worktree で"} {
			if !strings.Contains(right, want) {
				t.Errorf("width %d: no %q in\n%s", w, want, right)
			}
		}
	}
	for _, w := range []int{120, 80, 40} {
		s := alignShown(pv, i18n.Ja, w)
		for _, line := range strings.Split(s, "\n") {
			if cellWidth(line) > w {
				t.Errorf("width %d: a line of %d cells: %q", w, cellWidth(line), line)
			}
		}
		// Beside the rest when there is room: the frame's head is on the first line.
		if first, _, _ := strings.Cut(s, "\n"); strings.Contains(first, "手元のブランチ") != (w >= alignTwoCols) {
			t.Errorf("width %d: the first line is %q", w, first)
		}
	}
	// The whole command is on the screen whatever the width (it is what c copies).
	if s := strings.Join(strings.Fields(alignShown(pv, i18n.Ja, 60)), ""); !strings.Contains(s, "gitrebase--onto'b21f0aa''5e0c2aa''feat/due-list'") {
		t.Errorf("the command is cut:\n%s", s)
	}
	// How the two heads stand is said as it is: only what went apart is called so, and
	// the frame is there for it even with no commands to offer (it says why there are none).
	for rel, want := range map[string]string{readmodel.AlignAhead: "まだ push していないコミットがあります", readmodel.AlignBehind: "GitHub の方が進んでいます",
		"": "手元と GitHub で違います"} {
		p := pv
		p.HeadRel, p.Commands = rel, nil
		if s := alignShown(p, i18n.Ja, 120); !strings.Contains(s, want) || strings.Contains(s, "分かれています") || strings.Contains(s, "手元のブランチ") {
			t.Errorf("head %q:\n%s", rel, s)
		}
	}
	apart := pv
	apart.Commands = nil
	if s := strings.Join(strings.Fields(alignShown(apart, i18n.Ja, 80)), " "); !strings.Contains(s, "手元のブランチ") ||
		!strings.Contains(s, "載せ直すコマンドは出せません") || strings.Contains(s, "c コマンドを写す") {
		t.Errorf("apart with no commands:\n%s", s)
	}
	theirs := apart
	theirs.Theirs = true
	if s := alignShown(theirs, i18n.Ja, 120); strings.Contains(s, "手元のブランチ") {
		t.Errorf("another person's pull request has a local branch's frame:\n%s", s)
	}
	if s := alignShown(pv, i18n.En, 120); i18n.HasJapanese(s) || !strings.Contains(s, "changed on GitHub") {
		t.Errorf("in English:\n%s", s)
	}
	// Another person's pull request, the size not known yet, nothing else to say.
	s := alignShown(readmodel.AlignBasePreview{Theirs: true, From: "a", To: "b", Additions: -1, Deletions: -1, WasAdditions: -1,
		WasDeletions: -1}, i18n.Ja, 120)
	if !strings.Contains(s, "差分の大きさは、まだ分かりません") || strings.Contains(s, "手元のブランチ") || strings.Contains(s, "スレッド") ||
		strings.Contains(s, "head ") {
		t.Errorf("the size not known:\n%s", s)
	}
}

// c copies the commands, each on its line; without commands it does nothing.
func TestAlignBaseCopiesCommands(t *testing.T) {
	t.Parallel()
	var opened []string
	m := publishedModel(t, "", &opened)
	av := &alignView{pv: readmodel.AlignBasePreview{ChangeID: "chg_1", Commands: []string{"git fetch 'origin'", "git rebase 'x'"}}}
	m.stack = append(m.stack, av)
	if got := m.top().keys(m); !strings.Contains(got, "c コマンドを写す") {
		t.Errorf("keys = %q", got)
	}
	cmd := av.key(m, "c")
	if cmd == nil || !strings.Contains(m.status, "コマンドを写しました") {
		t.Fatalf("c = %v, status %q", cmd != nil, m.status)
	}
	av.pv.Commands = nil
	m.status = ""
	if cmd := av.key(m, "c"); cmd != nil || m.status != "" || strings.Contains(av.keys(m), "写す") {
		t.Errorf("c without commands = %v, status %q, keys %q", cmd != nil, m.status, av.keys(m))
	}
}

// @ and d leave the screen with nothing aligned: @ for the screen of asking an agent, d for
// the diff.
func TestAlignBaseAskAndDiff(t *testing.T) {
	t.Parallel()
	r, h, _, _ := movedOnScreen(t)
	r.key("b")
	r.waitFor("y 合わせる  @ agent に頼む  d 差分  esc やめる")
	r.key("@")
	r.waitFor("▶ (●) a 一言で頼む")
	r.key("esc")
	r.key("b")
	r.waitFor("y 合わせる")
	r.key("d")
	r.waitUntil("the screen left", screenWait, func(s string) bool { return !strings.Contains(s, "y 合わせる") })
	h.q.mu.Lock()
	defer h.q.mu.Unlock()
	if len(h.aligns) != 1 { // (y takes the entry away)
		t.Errorf("aligned by a key that is not y: %v", h.aligns)
	}
}
