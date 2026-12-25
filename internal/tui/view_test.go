package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The screens as views (#153): a view is tested on its own (its lines, its keys)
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
	m.pushView(m.oview)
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
	if got := v.title(&Model{}); got != "GitHub のコミットを取り込む (早送り) ─ feat/x (octo/hello PR #7)" {
		t.Errorf("title = %q", got)
	}
	all := strings.Join(v.lines(&Model{}, 100, 100), "\n")
	for _, want := range []string{"取り込むコミット (1)", "Apply suggestions", "○ github:octocat", "取り込み先", "feat/x",
		"⚠ リポジトリの中  core.hooksPath = .githooks  (local)", "フックは動かしません"} {
		if !strings.Contains(all, want) {
			t.Errorf("lines lack %q:\n%s", want, all)
		}
	}
	if v.keys(&Model{}) != "y 取り込む  esc やめる" {
		t.Errorf("keys = %q", v.keys(&Model{}))
	}
	n := len(v.lines(&Model{}, 100, 100))
	v.off = 1000
	if got := v.lines(&Model{}, 100, 3); len(got) != 3 || v.off != n-3 {
		t.Errorf("scrolled past the end: %d lines from %d (of %d)", len(got), v.off, n)
	}
	v.pv.Guide = &readmodel.FFGuide{Text: "手で取り込んでください"}
	if v.keys(&Model{}) != "" { // (only K3's: "? all keys" alone)
		t.Errorf("keys with a guide = %q", v.keys(&Model{}))
	}
	if !strings.Contains(v.lines(&Model{}, 100, 100)[0], "早送りできません") || !strings.Contains(strings.Join(v.lines(&Model{}, 100, 100), "\n"), "手で取り込んでください") {
		t.Errorf("the guide is not on top: %q", v.lines(&Model{}, 100, 100)[:2])
	}
}

// The fast-forward's view on a Model: it opens on top of the overview, y runs it once
// with what the screen showed (busy: no key until it ends), and its end closes it.
func TestFFViewOnModel(t *testing.T) {
	t.Parallel()
	ff := &runFF{res: readmodel.FFResult{Done: true}}
	m, c := viewModel(t, func(o *Options) { o.FastForward = ff })
	m.update(ffPrep(c.ov.ID, ffPreview(c.ov.ID), nil))
	if !onTop[*ffView](m) || len(m.stack) != 3 {
		t.Fatalf("not opened: %v", m.stack)
	}
	if out := ansi.Strip(m.render()); !strings.Contains(out, "(早送り) ─ feat/x") || !strings.Contains(out, "y 取り込む") {
		t.Fatalf("screen:\n%s", out)
	}
	m.help = true
	if out := m.render(); !strings.Contains(out, " 早送り     y 取り込む  esc やめる") {
		t.Errorf("help:\n%s", out)
	}
	m.help = false
	cmd := keyCmd(m, "y")
	if cmd == nil || !m.sendingNow() || m.status != "GitHub のコミットを取り込んでいます…" {
		t.Fatalf("y: cmd %v, sending %v, status %q", cmd != nil, m.sendingNow(), m.status)
	}
	if keyCmd(m, "esc"); !onTop[*ffView](m) {
		t.Fatal("esc closed the screen while taking the commits in")
	}
	msg := cmd()
	if len(ff.ran) != 1 || ff.ran[0].ChangeID != c.ov.ID || ff.by[0] != me {
		t.Fatalf("ran %+v by %v", ff.ran, ff.by)
	}
	m.update(msg)
	if !onTop[*overviewView](m) || m.status != "GitHub のコミットを 1 つ取り込みました" || m.sendingNow() {
		t.Fatalf("after: screen %T, status %q", m.top(), m.status)
	}
}

// esc closes the fast-forward's view without running it; a preview read again replaces
// the screen on show instead of stacking another.
func TestFFViewEscAndReopen(t *testing.T) {
	t.Parallel()
	ff := &runFF{}
	m, c := viewModel(t, func(o *Options) { o.FastForward = ff })
	m.update(ffPrep(c.ov.ID, ffPreview(c.ov.ID), nil))
	keyCmd(m, "j")
	msg := ffPrep(c.ov.ID, ffPreview(c.ov.ID), nil)
	msg.note, msg.reread, msg.again = "設定が変わりました", true, viewOf[*ffView](m)
	m.update(msg)
	if len(m.stack) != 3 || viewOf[*ffView](m).off != 0 || m.status != "設定が変わりました" || !m.isErr {
		t.Fatalf("reopened: %v off %d status %q", m.stack, viewOf[*ffView](m).off, m.status)
	}
	keyCmd(m, "esc")
	if !onTop[*overviewView](m) || len(ff.ran) != 0 || viewOf[*ffView](m) != nil {
		t.Fatalf("esc: screen %T, ran %d", m.top(), len(ff.ran))
	}
}

func mergePreview(id string) readmodel.MergePreview {
	return readmodel.MergePreview{ChangeID: id, Repo: "octo/hello", Number: 7, Viewer: "me", Head: "feat/x",
		HeadOID: "2222222222", Base: "main", BaseRepo: "octo/hello", Approvers: []termsafe.Text{"octocat"},
		ReviewDecision: "APPROVED", ChecksState: "SUCCESS", MergeState: "CLEAN",
		Methods: []string{outbox.MethodMerge, outbox.MethodSquash}, Method: outbox.MethodSquash}
}

// The merge's view alone: its heading (again when approving again) and its lines.
func TestMergeViewLines(t *testing.T) {
	t.Parallel()
	v := &mergeView{pv: mergePreview("chg_x")}
	if got := ansi.Strip(v.title(&Model{})); got != "merge ─ octo/hello PR #7  feat/x → main" {
		t.Errorf("title = %q", got)
	}
	all := ansi.Strip(strings.Join(v.lines(&Model{}, 100, 100), "\n"))
	for _, want := range []string{"@me として merge する", "承認済み (✓ github:octocat)", "merge できる (CLEAN)",
		"( ) merge commit   (●) squash"} {
		if !strings.Contains(all, want) {
			t.Errorf("lines lack %q:\n%s", want, all)
		}
	}
	if strings.Contains(all, "rebase") {
		t.Errorf("a method not allowed is shown:\n%s", all)
	}
	v.pv.Reapprove = true
	if got := ansi.Strip(v.title(&Model{})); got != "merge (承認し直す) ─ octo/hello PR #7  feat/x → main" {
		t.Errorf("title = %q", got)
	}
}

// The merge's view on a Model: 1/2/3 choose among the methods allowed, esc closes it
// saying so, y approves what the screen showed once.
func TestMergeViewOnModel(t *testing.T) {
	t.Parallel()
	p := &fakeMerger{}
	m, c := viewModel(t, func(o *Options) { o.Publish = p })
	m.update(mergePrep(c.ov.ID, mergePreview(c.ov.ID), nil))
	if !onTop[*mergeView](m) || !strings.Contains(ansi.Strip(m.render()), "y 承認して merge  1-3 方法  esc やめる") {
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
	if !onTop[*overviewView](m) || m.status != "承認しました。merge しています…" {
		t.Fatalf("after: screen %T status %q", m.top(), m.status)
	}

	m.update(mergePrep(c.ov.ID, mergePreview(c.ov.ID), nil))
	keyCmd(m, "esc")
	if !onTop[*overviewView](m) || m.status != "やめました" || len(p.approved) != 1 {
		t.Fatalf("esc: screen %T status %q approved %d", m.top(), m.status, len(p.approved))
	}
}

// While approving, the merge's view takes no key; another preview that fails (M pressed
// twice) is said, and leaves it.
func TestMergeViewBusyAndFailed(t *testing.T) {
	t.Parallel()
	p := &fakeMerger{}
	m, c := viewModel(t, func(o *Options) { o.Publish = p })
	m.update(mergePrep(c.ov.ID, mergePreview(c.ov.ID), nil))
	if keyCmd(m, "y") == nil {
		t.Fatal("y: nothing approved")
	}
	if keyCmd(m, "esc"); !onTop[*mergeView](m) {
		t.Fatal("esc closed the screen while approving")
	}
	if keyCmd(m, "y") != nil {
		t.Fatal("y approved twice")
	}
	m.update(mergePrep(c.ov.ID, readmodel.MergePreview{}, errors.New("読めません")))
	if !onTop[*mergeView](m) || !m.sendingNow() || m.status != "読めません" || !m.isErr {
		t.Fatalf("failed: screen %T status %q", m.top(), m.status)
	}
}

// A merge approved or a fast-forward done while another screen opened on top of it closes
// it all the same: going back does not show it again, ready to approve once more.
func TestViewsDoneUnderAnother(t *testing.T) {
	t.Parallel()
	ff, p := &runFF{res: readmodel.FFResult{Done: true}}, &fakeMerger{}
	m, c := viewModel(t, func(o *Options) { o.FastForward, o.Publish = ff, p })

	m.update(mergePrep(c.ov.ID, mergePreview(c.ov.ID), nil))
	approve := keyCmd(m, "y")
	m.update(ffPrep(c.ov.ID, ffPreview(c.ov.ID), nil))
	m.update(approve())
	if viewOf[*mergeView](m) != nil || !onTop[*ffView](m) {
		t.Fatalf("approved: %v", m.stack)
	}
	keyCmd(m, "esc")
	if !onTop[*overviewView](m) {
		t.Fatalf("esc: %v", m.stack)
	}
	keyCmd(m, "y")
	if len(p.approved) != 1 {
		t.Fatalf("approved %d times", len(p.approved))
	}

	m.update(ffPrep(c.ov.ID, ffPreview(c.ov.ID), nil))
	run := keyCmd(m, "y")
	m.update(mergePrep(c.ov.ID, mergePreview(c.ov.ID), nil))
	m.update(run())
	if viewOf[*ffView](m) != nil || !onTop[*mergeView](m) {
		t.Fatalf("done: %v", m.stack)
	}
	keyCmd(m, "esc")
	if !onTop[*overviewView](m) || len(m.stack) != 2 {
		t.Fatalf("esc: %v", m.stack)
	}
}

// filesModel is viewModel with three files read and the diff on top.
func filesModel(t *testing.T) *Model {
	t.Helper()
	m, _ := viewModel(t, nil)
	m.diff = &readmodel.Diff{Files: []readmodel.DiffFile{
		sampleFile(),
		{Path: "new.go", OldPath: "old.go", Status: "renamed"},
		{Path: "logo.png", Status: "added", Binary: true},
	}}
	m.pushView(m.dview)
	m.dview.clamp(m)
	return m
}

// The diff screen as a view (#153 f): its heading with the file, its rows in the room, its
// keys and help, the rows it leaves under an input, and d opening it again where q left it.
func TestDiffViewLines(t *testing.T) {
	t.Parallel()
	m := filesModel(t)
	v := m.dview
	if m.top() != view(v) {
		t.Fatalf("top = %v", m.top())
	}
	var sv view = v
	var uv underView = v
	if got := sv.title(m); !strings.Contains(got, "a.go (1/3)") || !strings.Contains(got, "範囲: 全体 (") {
		t.Errorf("title = %q", got)
	}
	if got := sv.keys(m); got != "}/{ スレッド  n/N ファイル" { // (on the hunk's heading: design-screens.md 1.1)
		t.Errorf("keys = %q", got)
	}
	ls := sv.lines(m, 80, 3)
	if len(ls) != 3 || !strings.Contains(ls[0], "@@ -1,5 +1,5 @@") || !strings.Contains(ls[0], "▌") {
		t.Errorf("lines:\n%s", strings.Join(ls, "\n"))
	}
	if ls := uv.under(m, 80, 2); len(ls) != 2 || !strings.Contains(ls[0], "@@ -1,5 +1,5 @@") {
		t.Errorf("under:\n%s", strings.Join(ls, "\n"))
	}
	help := strings.Join(helpLines(m, v, "A 相談"), "\n")
	if !strings.Contains(help, " 差分       V 範囲") || !strings.Contains(help, " 相談       A 相談") {
		t.Errorf("help:\n%s", help)
	}

	// Nothing read: the lines say so, and nothing is left under an input.
	none := newDiffView()
	diff := m.diff
	m.diff = nil
	m.dview = none
	if ls := none.lines(m, 80, 3); len(ls) != 1 || ls[0] != " 差分を読み込み中…" {
		t.Errorf("loading: %q", ls)
	}
	if ls := none.under(m, 80, 3); ls != nil {
		t.Errorf("under while loading: %q", ls)
	}
	m.diff, m.dview = diff, v

	// q, then d: the same screen, on the line left.
	keyCmd(m, "j")
	keyCmd(m, "j")
	keyCmd(m, "q")
	if !onTop[*overviewView](m) {
		t.Fatalf("q: %v", m.stack)
	}
	keyCmd(m, "d")
	if m.top() != view(v) || v.cursor != 2 {
		t.Fatalf("d: top %v cursor %d", m.top(), v.cursor)
	}

	// An input opened on it keeps its rows in sight above the textarea.
	keyCmd(m, "C")
	if m.input == nil {
		t.Fatalf("C: no input (%q)", m.status)
	}
	if s := screenOf(m); !strings.Contains(s, "@@ -1,5 +1,5 @@") {
		t.Errorf("the diff is not under the input:\n%s", s)
	}
}

// Another change opened over a diff screen (a start ended while the diff was open) clears
// that screen in place: going back finds the open change's diff screen, which q leaves,
// not the fix commits' diff of the change before with no way out.
func TestDiffViewClearedInPlaceOnOpen(t *testing.T) {
	t.Parallel()
	m := filesModel(t)
	v := m.dview
	v.rng = rangeState{mode: app.RangeThread, thread: "th_x", diff: &readmodel.Diff{}}
	m.open("chg_other")
	m.pop()
	if m.top() != view(m.dview) || m.dview != v || v.rng.mode != "" || v.anchor != -1 {
		t.Fatalf("back on %v (dview %p, rng %+v)", m.top(), m.dview, v.rng)
	}
	keyCmd(m, "q")
	if !onTop[*overviewView](m) {
		t.Fatalf("q: %v", m.stack)
	}
}

// The file list's view alone: its heading, a line a file with the cursor's, and the
// cursor kept on show in a short room.
func TestFilesViewLines(t *testing.T) {
	t.Parallel()
	m := filesModel(t)
	v := &filesView{cur: 1}
	if got := v.title(m); got != "ファイル (3)" {
		t.Errorf("title = %q", got)
	}
	if got := v.keys(m); got != "enter そのファイルへ" {
		t.Errorf("keys = %q", got)
	}
	// Room for 4 files of 2 lines: a file's path, then its counts (#206).
	ls := v.lines(m, 80, 10)
	if len(ls) != 6 || !strings.Contains(ls[0], "M a.go") || !strings.Contains(ls[1], "+2 -2") ||
		!strings.Contains(ansiStrip(ls[2]), "▌ R old.go → new.go") || !strings.HasPrefix(ansiStrip(ls[3]), "▌") ||
		!strings.Contains(ls[5], "バイナリ") {
		t.Errorf("lines:\n%s", strings.Join(ls, "\n"))
	}
	// Less room: a file a line.
	ls = v.lines(m, 80, 7)
	if len(ls) != 3 || !strings.Contains(ls[0], "M a.go") || !strings.Contains(ls[0], "+2 -2") ||
		!strings.Contains(ansiStrip(ls[1]), "▌ R old.go → new.go") || !strings.Contains(ls[2], "バイナリ") {
		t.Errorf("lines in 7:\n%s", strings.Join(ls, "\n"))
	}
	v.cur = 2
	if ls := v.lines(m, 80, 1); len(ls) != 1 || !strings.Contains(ls[0], "logo.png") {
		t.Errorf("room 1 at the last file: %q", ls)
	}
	m.diff = nil
	if v.title(m) != "ファイル" || strings.Join(v.lines(m, 80, 10), "") != " 読み込み中…" {
		t.Errorf("not read: %q %q", v.title(m), v.lines(m, 80, 10))
	}
}

// The file list on a Model: f opens it at the diff's file, j/k/g/G move within the files,
// enter goes to the file under the cursor and esc goes back without moving.
func TestFilesViewOnModel(t *testing.T) {
	t.Parallel()
	m := filesModel(t)
	m.gotoFile(1)
	keyCmd(m, "f")
	v := viewOf[*filesView](m)
	if !onTop[*filesView](m) || v == nil || v.cur != 1 {
		t.Fatalf("f: %v", m.stack)
	}
	if out := screenOf(m); !strings.Contains(out, "ファイル (3)") || !strings.Contains(out, "▌ R old.go → new.go") {
		t.Fatalf("screen:\n%s", out)
	}
	m.help = true
	if out := m.render(); !strings.Contains(out, " ファイル   enter そのファイルの差分へ") {
		t.Errorf("help:\n%s", out)
	}
	m.help = false
	for _, step := range []struct {
		key  string
		want int
	}{{"j", 2}, {"j", 2}, {"home", 0}, {"k", 0}, {"G", 2}, {"k", 1}, {"home", 0}} {
		keyCmd(m, step.key)
		if v.cur != step.want {
			t.Fatalf("%s: cursor %d, want %d", step.key, v.cur, step.want)
		}
	}
	keyCmd(m, "esc")
	if !onTop[*diffView](m) || m.dview.file != 1 {
		t.Fatalf("esc: screen %T file %d", m.top(), m.dview.file)
	}
	keyCmd(m, "f")
	keyCmd(m, "G")
	keyCmd(m, "enter")
	if !onTop[*diffView](m) || m.dview.file != 2 || viewOf[*filesView](m) != nil {
		t.Fatalf("enter: screen %T file %d", m.top(), m.dview.file)
	}
}

// threadsModel is viewModel with two local threads in the overview.
func threadsModel(t *testing.T) *Model {
	t.Helper()
	m, _ := viewModel(t, nil)
	at := &readmodel.Anchor{Path: "a.go", Side: "RIGHT", StartLine: 3, Line: 3}
	m.ov.Threads = []readmodel.Thread{
		{ID: "th_first000001", State: "open", Anchor: at},
		{ID: "th_second00002", State: "open", Anchor: at,
			GitHub: &readmodel.ThreadGitHub{Theirs: true, Awaiting: true}},
	}
	return m
}

// The thread list's view alone: its heading, a line a thread (one answered on GitHub) and
// none.
func TestThreadsViewLines(t *testing.T) {
	t.Parallel()
	m := threadsModel(t)
	m.ov.Threads[1].Status = []string{"unreplied"}
	v := &commentsTab{cur: 1}
	if got := v.title(m); got != "feat/x → main  スレッド (2)" {
		t.Errorf("title = %q", got)
	}
	ls := v.lines(m, 100, 10)
	// The filter's line, the group of the thread awaiting the user first, then the rest; a
	// thread (with no comment to frame here) is its row of 2 lines (#206) and a blank line.
	if len(ls) != 9 || !strings.Contains(ls[1], "!自分の返事待ち (1)") || strings.Contains(ls[2], "▌") ||
		!strings.Contains(ls[2], "!") || ls[4] != "" || !strings.Contains(ls[5], "そのほか (1)") || !strings.Contains(ls[6], "▌") ||
		!strings.Contains(ls[6], "a.go:3") || !strings.Contains(ls[7], "▌") {
		t.Errorf("lines:\n%s", strings.Join(ls, "\n"))
	}
	// Less room: a thread's row is 1 line.
	ls = v.lines(m, 100, 8)
	if len(ls) != 7 || strings.Contains(ls[2], "▌") || ls[3] != "" || !strings.Contains(ls[5], "▌") || !strings.Contains(ls[5], "a.go:3") {
		t.Errorf("lines in 8:\n%s", strings.Join(ls, "\n"))
	}
	m.ov.Threads = nil
	if ls := v.lines(m, 100, 10); len(ls) != 2 || !strings.Contains(ls[1], "コメントはありません") {
		t.Errorf("no thread: %q", ls)
	}
	m.ov = nil
	if v.title(m) != "スレッド" || strings.Join(v.lines(m, 100, 10), "") != "    読み込み中…" {
		t.Errorf("not read: %q %q", v.title(m), v.lines(m, 100, 10))
	}
}

// The thread list on a Model: t opens it at the first thread each time, j/k move, enter
// opens the thread under the cursor, C writes a comment on the whole and q goes back.
func TestThreadsViewOnModel(t *testing.T) {
	t.Parallel()
	m := threadsModel(t)
	keyCmd(m, "t")
	v := viewOf[*commentsTab](m)
	if !onTop[*commentsTab](m) || v == nil || v.cur != 0 {
		t.Fatalf("t: %v", m.stack)
	}
	if out := screenOf(m); !strings.Contains(out, "feat/x → main  スレッド (2)") || !strings.Contains(out, "enter 開く  r 返事  X 解決  d 差分へ  f 絞る  ? すべて") {
		t.Fatalf("screen:\n%s", out)
	}
	m.help = true
	if out := m.render(); !strings.Contains(out, " コメント   enter 開く") {
		t.Errorf("help:\n%s", out)
	}
	m.help = false
	keyCmd(m, "j")
	keyCmd(m, "j")
	if v.cur != 1 {
		t.Fatalf("j j: cursor %d", v.cur)
	}
	keyCmd(m, "q")
	keyCmd(m, "t")
	if v = viewOf[*commentsTab](m); v == nil || v.cur != 0 {
		t.Fatalf("t again: %v", m.stack)
	}
	m.ov.Threads[1].GitHub = nil // a local thread: enter opens the thread's screen
	keyCmd(m, "G")
	keyCmd(m, "enter")
	if tv, ok := m.top().(*threadView); !ok || tv.thread != "th_second00002" {
		t.Fatalf("enter: screen %T top %#v", m.top(), m.top())
	}
	keyCmd(m, "q")
	if !onTop[*commentsTab](m) || viewOf[*commentsTab](m).cur != 1 {
		t.Fatalf("back: %v", m.stack)
	}
	keyCmd(m, "C")
	if m.input == nil {
		t.Fatal("C opened no input")
	}
}

// An empty list keeps its cursor on the first line: j on no thread and then enter does not
// put the cursor at -1 (it panicked indexing the threads), and j on no file leaves the
// cursor at 0 for the files read later.
func TestListViewsEmpty(t *testing.T) {
	t.Parallel()
	m := threadsModel(t)
	m.ov.Threads = nil
	keyCmd(m, "t")
	keyCmd(m, "j")
	keyCmd(m, "enter")
	if v := viewOf[*commentsTab](m); !onTop[*commentsTab](m) || v == nil || v.cur != 0 {
		t.Fatalf("threads j enter: screen %T %v", m.top(), m.stack)
	}

	m = filesModel(t)
	files := m.diff.Files
	m.diff.Files = nil
	keyCmd(m, "f")
	keyCmd(m, "j")
	keyCmd(m, "enter")
	v := viewOf[*filesView](m)
	if !onTop[*filesView](m) || v == nil || v.cur != 0 {
		t.Fatalf("files j enter: screen %T %v", m.top(), m.stack)
	}
	m.diff.Files = files
	if ls := v.lines(m, 80, 10); len(ls) != 6 || !strings.Contains(ls[0], "▌") || !strings.Contains(ls[1], "▌") {
		t.Errorf("files read later:\n%s", strings.Join(ls, "\n"))
	}
}
