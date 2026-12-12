package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
)

// The screens as views (#153): a screenView is tested on its own (its lines, its keys)
// and on a Model of the fakes (fake_test.go), with no wire, no git and no GitHub.

// runFF is Options.FastForward: it records what y ran.
type runFF struct {
	mu  sync.Mutex
	ran []readmodel.FFPreview
	by  []actor.Actor
	res readmodel.FFResult
}

func (f *runFF) PrepareFastForward(context.Context, actor.Actor, string) (readmodel.FFPreview, error) {
	panic("not asked in these tests")
}

func (f *runFF) RunFastForward(_ context.Context, by actor.Actor, p readmodel.FFPreview) (readmodel.FFResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ran, f.by = append(f.ran, p), append(f.by, by)
	return f.res, nil
}

// fakeMerger is Options.Publish with only ApproveMerge (anything else panics).
type fakeMerger struct {
	Publisher
	mu       sync.Mutex
	approved []readmodel.MergePreview
}

func (f *fakeMerger) ApproveMerge(_ context.Context, _ actor.Actor, pv readmodel.MergePreview) ([]outbox.Op, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.approved = append(f.approved, pv)
	return nil, nil
}

// viewModel is a Model on the fakes with c's overview open.
func viewModel(t *testing.T, edit func(*Options)) (*Model, *fakeChange) {
	t.Helper()
	q, c := fakeFixture()
	opt := q.options()
	opt.Poll, opt.SyncPoll = -1, -1
	if edit != nil {
		edit(&opt)
	}
	m := New(context.Background(), opt)
	m.width, m.height = 100, 30
	m.changeID = c.ov.ID
	ov, _ := q.Overview(context.Background(), me, c.ov.ID)
	m.ov = &ov
	m.push(scrOverview)
	return m, c
}

// keyCmd presses s and gives back the command the key returned.
func keyCmd(m *Model, s string) tea.Cmd {
	_, cmd := m.update(keyMsg(s))
	return cmd
}

func ffPreview(id string) readmodel.FFPreview {
	return readmodel.FFPreview{ChangeID: id, Repo: "octo/hello", PRNumber: 7, Branch: "feat/x",
		LocalOID: "1111111111", RemoteOID: "2222222222", URL: "https://github.com/octo/hello.git",
		Commits: []readmodel.FFCommit{{OID: "2222222222", Headline: "Apply suggestions", Author: "octocat"}},
		Runs:    []readmodel.FFRun{{Name: "core.hooksPath", Value: ".githooks", Origin: "local", InRepo: true}}}
}

// The fast-forward's view alone: its lines, its keys with and without a guide, and its
// scrolling kept within the lines.
func TestFFViewLines(t *testing.T) {
	t.Parallel()
	v := &ffView{pv: ffPreview("chg_x")}
	if got := v.title(nil); got != "GitHub のコミットを取り込む (早送り) ─ feat/x (octo/hello PR #7)" {
		t.Errorf("title = %q", got)
	}
	all := strings.Join(v.lines(nil, 100, 100), "\n")
	for _, want := range []string{"取り込むコミット (1)", "Apply suggestions", "○ github:octocat", "取り込み先", "feat/x",
		"⚠ リポジトリの中  core.hooksPath = .githooks  (local)", "フックは動かしません"} {
		if !strings.Contains(all, want) {
			t.Errorf("lines lack %q:\n%s", want, all)
		}
	}
	if v.keys(nil) != "y 取り込む  j/k スクロール  esc やめる" {
		t.Errorf("keys = %q", v.keys(nil))
	}
	n := len(v.lines(nil, 100, 100))
	v.off = 1000
	if got := v.lines(nil, 100, 3); len(got) != 3 || v.off != n-3 {
		t.Errorf("scrolled past the end: %d lines from %d (of %d)", len(got), v.off, n)
	}
	v.pv.Guide = &readmodel.FFGuide{Text: "手で取り込んでください"}
	if v.keys(nil) != "j/k スクロール  esc 戻る" {
		t.Errorf("keys with a guide = %q", v.keys(nil))
	}
	if !strings.Contains(v.lines(nil, 100, 100)[0], "早送りできません") || !strings.Contains(strings.Join(v.lines(nil, 100, 100), "\n"), "手で取り込んでください") {
		t.Errorf("the guide is not on top: %q", v.lines(nil, 100, 100)[:2])
	}
}

// The fast-forward's view on a Model: it opens on top of the overview, y runs it once
// with what the screen showed (busy: no key until it ends), and its end closes it.
func TestFFViewOnModel(t *testing.T) {
	t.Parallel()
	ff := &runFF{res: readmodel.FFResult{Done: true}}
	m, c := viewModel(t, func(o *Options) { o.FastForward = ff })
	m.update(ffPrepMsg{id: c.ov.ID, pv: ffPreview(c.ov.ID)})
	if m.cur() != scrFastForward || len(m.stack) != 3 {
		t.Fatalf("not opened: %v", m.stack)
	}
	if out := m.render(); !strings.Contains(out, "(早送り) ─ feat/x") || !strings.Contains(out, "y 取り込む") {
		t.Fatalf("screen:\n%s", out)
	}
	m.help = true
	if out := m.render(); !strings.Contains(out, " 早送り     y 取り込む  j/k スクロール  esc やめる") {
		t.Errorf("help:\n%s", out)
	}
	m.help = false
	cmd := keyCmd(m, "y")
	if cmd == nil || !m.sendingNow() || m.status != "GitHub のコミットを取り込んでいます…" {
		t.Fatalf("y: cmd %v, sending %v, status %q", cmd != nil, m.sendingNow(), m.status)
	}
	if keyCmd(m, "esc"); m.cur() != scrFastForward {
		t.Fatal("esc closed the screen while taking the commits in")
	}
	msg := cmd()
	if len(ff.ran) != 1 || ff.ran[0].ChangeID != c.ov.ID || ff.by[0] != me {
		t.Fatalf("ran %+v by %v", ff.ran, ff.by)
	}
	m.update(msg)
	if m.cur() != scrOverview || m.status != "GitHub のコミットを 1 つ取り込みました" || m.sendingNow() {
		t.Fatalf("after: screen %d, status %q", m.cur(), m.status)
	}
}

// esc closes the fast-forward's view without running it; a preview read again replaces
// the screen on show instead of stacking another.
func TestFFViewEscAndReopen(t *testing.T) {
	t.Parallel()
	ff := &runFF{}
	m, c := viewModel(t, func(o *Options) { o.FastForward = ff })
	m.update(ffPrepMsg{id: c.ov.ID, pv: ffPreview(c.ov.ID)})
	keyCmd(m, "j")
	m.update(ffPrepMsg{id: c.ov.ID, pv: ffPreview(c.ov.ID), note: "設定が変わりました"})
	if len(m.stack) != 3 || viewOf[*ffView](m).off != 0 || m.status != "設定が変わりました" || !m.isErr {
		t.Fatalf("reopened: %v off %d status %q", m.stack, viewOf[*ffView](m).off, m.status)
	}
	keyCmd(m, "esc")
	if m.cur() != scrOverview || len(ff.ran) != 0 || viewOf[*ffView](m) != nil {
		t.Fatalf("esc: screen %d, ran %d", m.cur(), len(ff.ran))
	}
}

func mergePreview(id string) readmodel.MergePreview {
	return readmodel.MergePreview{ChangeID: id, Repo: "octo/hello", Number: 7, Viewer: "me", Head: "feat/x",
		HeadOID: "2222222222", Base: "main", BaseRepo: "octo/hello", Approvers: []string{"octocat"},
		ReviewDecision: "APPROVED", ChecksState: "SUCCESS", MergeState: "CLEAN",
		Methods: []string{outbox.MethodMerge, outbox.MethodSquash}, Method: outbox.MethodSquash}
}

// The merge's view alone: its heading (again when approving again) and its lines.
func TestMergeViewLines(t *testing.T) {
	t.Parallel()
	v := &mergeView{pv: mergePreview("chg_x")}
	if got := v.title(nil); got != "merge ─ octo/hello PR #7  feat/x → main" {
		t.Errorf("title = %q", got)
	}
	all := strings.Join(v.lines(nil, 100, 100), "\n")
	for _, want := range []string{"@me として merge する", "承認済み (○ github:octocat)", "merge できる (CLEAN)",
		"( ) merge commit   (●) squash"} {
		if !strings.Contains(all, want) {
			t.Errorf("lines lack %q:\n%s", want, all)
		}
	}
	if strings.Contains(all, "rebase") {
		t.Errorf("a method not allowed is shown:\n%s", all)
	}
	v.pv.Reapprove = true
	if got := v.title(nil); got != "merge (承認し直す) ─ octo/hello PR #7  feat/x → main" {
		t.Errorf("title = %q", got)
	}
}

// The merge's view on a Model: 1/2/3 choose among the methods allowed, esc closes it
// saying so, y approves what the screen showed once.
func TestMergeViewOnModel(t *testing.T) {
	t.Parallel()
	p := &fakeMerger{}
	m, c := viewModel(t, func(o *Options) { o.Publish = p })
	m.update(mergePrepMsg{id: c.ov.ID, pv: mergePreview(c.ov.ID)})
	if m.cur() != scrMerge || !strings.Contains(m.render(), "y 承認して merge する  1/2/3 方法  esc やめる") {
		t.Fatalf("not opened: %v\n%s", m.stack, m.render())
	}
	keyCmd(m, "3")
	if m.status != "rebase はこのリポジトリで許されていません" {
		t.Errorf("3: status %q", m.status)
	}
	keyCmd(m, "1")
	if got := viewOf[*mergeView](m).pv.Method; got != outbox.MethodMerge {
		t.Errorf("1: method %q", got)
	}
	cmd := keyCmd(m, "y")
	if cmd == nil || !m.sendingNow() {
		t.Fatal("y: nothing approved")
	}
	msg := cmd()
	if len(p.approved) != 1 || p.approved[0].Method != outbox.MethodMerge {
		t.Fatalf("approved %+v", p.approved)
	}
	m.update(msg)
	if m.cur() != scrOverview || m.status != "承認しました。merge しています…" {
		t.Fatalf("after: screen %d status %q", m.cur(), m.status)
	}

	m.update(mergePrepMsg{id: c.ov.ID, pv: mergePreview(c.ov.ID)})
	keyCmd(m, "esc")
	if m.cur() != scrOverview || m.status != "やめました" || len(p.approved) != 1 {
		t.Fatalf("esc: screen %d status %q approved %d", m.cur(), m.status, len(p.approved))
	}
}

// While approving, the merge's view takes no key; a preview that fails closes it.
func TestMergeViewBusyAndFailed(t *testing.T) {
	t.Parallel()
	p := &fakeMerger{}
	m, c := viewModel(t, func(o *Options) { o.Publish = p })
	m.update(mergePrepMsg{id: c.ov.ID, pv: mergePreview(c.ov.ID)})
	if keyCmd(m, "y") == nil {
		t.Fatal("y: nothing approved")
	}
	if keyCmd(m, "esc"); m.cur() != scrMerge {
		t.Fatal("esc closed the screen while approving")
	}
	if keyCmd(m, "y") != nil {
		t.Fatal("y approved twice")
	}
	m.update(mergePrepMsg{id: c.ov.ID, err: errors.New("読めません")})
	if m.cur() != scrOverview || m.status != "読めません" || !m.isErr {
		t.Fatalf("failed: screen %d status %q", m.cur(), m.status)
	}
}

// A merge approved or a fast-forward done while another screen opened on top of it closes
// it all the same: going back does not show it again, ready to approve once more.
func TestViewsDoneUnderAnother(t *testing.T) {
	t.Parallel()
	ff, p := &runFF{res: readmodel.FFResult{Done: true}}, &fakeMerger{}
	m, c := viewModel(t, func(o *Options) { o.FastForward, o.Publish = ff, p })

	m.update(mergePrepMsg{id: c.ov.ID, pv: mergePreview(c.ov.ID)})
	approve := keyCmd(m, "y")
	m.update(ffPrepMsg{id: c.ov.ID, pv: ffPreview(c.ov.ID)})
	m.update(approve())
	if viewOf[*mergeView](m) != nil || m.cur() != scrFastForward {
		t.Fatalf("approved: %v", m.stack)
	}
	keyCmd(m, "esc")
	if m.cur() != scrOverview {
		t.Fatalf("esc: %v", m.stack)
	}
	keyCmd(m, "y")
	if len(p.approved) != 1 {
		t.Fatalf("approved %d times", len(p.approved))
	}

	m.update(ffPrepMsg{id: c.ov.ID, pv: ffPreview(c.ov.ID)})
	run := keyCmd(m, "y")
	m.update(mergePrepMsg{id: c.ov.ID, pv: mergePreview(c.ov.ID)})
	m.update(run())
	if viewOf[*ffView](m) != nil || m.cur() != scrMerge {
		t.Fatalf("done: %v", m.stack)
	}
	keyCmd(m, "esc")
	if m.cur() != scrOverview || len(m.stack) != 2 {
		t.Fatalf("esc: %v", m.stack)
	}
}
