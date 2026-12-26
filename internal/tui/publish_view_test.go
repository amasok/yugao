package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
)

// The confirmation screen to publish as a view (#153 e), alone and on a Model of the fakes
// (fake_test.go).

// pubOf is the confirmation screen on m's stack (nil: none).
func pubOf(m *Model) *pubView { return viewOf[*pubView](m) }

// fakePublisher is Options.Publish with only the confirmation screen (anything else
// panics): it records the again of each reading and what was approved.
type fakePublisher struct {
	Publisher
	mu       sync.Mutex
	again    []bool
	approved []app.ApproveInput
	fail     error // what the approvals give back
	diffs    int
}

func (f *fakePublisher) Prepare(_ context.Context, _ actor.Actor, id string, again bool) (readmodel.PublishPreview, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.again = append(f.again, again)
	return pubPV(id), nil
}

func (f *fakePublisher) ApproveLayers(_ context.Context, _ actor.Actor, in app.ApproveInput) ([]outbox.Op, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.approved = append(f.approved, in)
	return nil, f.fail
}

func (f *fakePublisher) UnreviewedDiff(context.Context, string, string) (readmodel.Diff, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.diffs++
	return readmodel.Diff{BaseOID: "3333333333", HeadOID: "1111111111", // (pubPV's)
		Files: []readmodel.DiffFile{{Path: "new.go", Status: "added"}}}, nil
}

func (f *fakePublisher) approvals() []app.ApproveInput {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]app.ApproveInput(nil), f.approved...)
}

func pubPV(id string) readmodel.PublishPreview {
	return readmodel.PublishPreview{ChangeID: id, Repo: "octo/hello", Viewer: "me", PushURL: "https://github.com/octo/hello.git",
		Base: "main", BaseOID: "2222222222", BaseRef: "origin/main", Head: "feat/x", HeadOID: "1111111111",
		Title: "題です", Body: "本文です", Unreviewed: 1, UnreviewedOf: "3333333333",
		Commits:  []readmodel.PublishCommit{{OID: "1111111111", Subject: "足した", Unreviewed: true}},
		TaskLink: "https://app.asana.com/0/1/2", BodyWithTask: "本文です\n\nhttps://app.asana.com/0/1/2"}
}

// The screen alone: its heading, its keys as its state goes, its lines, its help and
// whether it draws Markdown.
func TestPubViewLines(t *testing.T) {
	t.Parallel()
	m, _ := viewModel(t, nil)
	v := &pubView{pv: pubPV("c1")}
	if got := v.title(m); got != "PR を出す ─ octo/hello" {
		t.Errorf("title = %q", got)
	}
	if got := v.keys(m); got != "y 承認して送る  e 直す  c 本文に書く  d 未レビュー  esc やめる" {
		t.Errorf("keys = %q", got)
	}
	all := strings.Join(v.lines(m, 100, 100), "\n")
	for _, want := range []string{"@me として作る", "base", "main @ 2222222", "[ ] draft", "題です", "[x] https://app.asana.com/0/1/2",
		"push するコミット (1)", "← 最後に頼まれたあとのコミット (未レビュー)", "本文 (全文)", "注意"} {
		if !strings.Contains(all, want) {
			t.Errorf("lines lack %q:\n%s", want, all)
		}
	}
	if !v.showsMD(m) {
		t.Error("the body is not asked to be drawn")
	}
	if h := strings.Join(v.help(m), "\n"); !strings.Contains(h, "確認の画面 y 承認して送る") {
		t.Errorf("help = %q", h)
	}

	// The other states: the reviewers' section, the + line, the unreviewed diff.
	v.revOn = true
	if got := v.keys(m); got != "space 入れる/外す  a 足す  r 段から出る" {
		t.Errorf("keys in the reviewers = %q", got)
	}
	v.revOn, v.add = false, &nameInput{}
	if got := v.keys(m); got != tAddNameKeys.In(m.lang) {
		t.Errorf("keys on + = %q", got)
	}
	v.add, v.showDiff = nil, true
	if got := v.keys(m); got != "d 本文に戻る  esc やめる" {
		t.Errorf("keys on the diff = %q", got)
	}
	if v.showsMD(m) {
		t.Error("the diff asks for Markdown")
	}
	if all := strings.Join(v.lines(m, 100, 100), "\n"); !strings.Contains(all, "未レビューの差分 (3333333 から)") || strings.Contains(all, "本文 (全文)") {
		t.Errorf("diff lines:\n%s", all)
	}

	// No task's link and nothing unreviewed: their keys go; approving again says so.
	v = &pubView{pv: readmodel.PublishPreview{ChangeID: "c1", Repo: "octo/hello", Reapprove: true}}
	if got := v.keys(m); got != "y 承認して送る  e 題と本文を直す  c 本文に書く  r レビュアー  esc やめる" {
		t.Errorf("keys = %q", got)
	}
	if got := v.title(m); got != "承認し直す ─ octo/hello" {
		t.Errorf("title again = %q", got)
	}

	// The scroll is kept within the lines.
	v = &pubView{pv: pubPV("c1"), confirmBase: confirmBase{off: 1000}}
	n := len(v.all(m, 100)) - len(v.sendSection(m.lang, 100)) // (what is sent is kept at the foot)
	if got := v.lines(m, 100, 5); len(got) != 5 || v.off != n-4 {
		t.Errorf("scrolled past the end: %d lines, off %d of %d", len(got), v.off, n)
	}
}

// The screen on a Model: its reading opens it, its keys change what y approves, d reads
// the unreviewed diff once, y approves once and closes it, esc closes it.
func TestPubViewOnModel(t *testing.T) {
	t.Parallel()
	p := &fakePublisher{}
	m, c := viewModel(t, func(o *Options) { o.Publish = p })
	m.update(pubPrep(c.ov.ID, pubPV(c.ov.ID), nil))
	if !onTop[*pubView](m) || !strings.Contains(m.render(), "PR を出す ─ octo/hello") {
		t.Fatalf("not opened: %v\n%s", m.stack, m.render())
	}
	if !strings.Contains(strings.Join(helpLines(m, m.top(), "A"), "\n"), "確認の画面 y 承認して送る") {
		t.Error("the help lacks the screen's keys")
	}
	if !m.showsMD() {
		t.Error("the Model asks for no Markdown")
	}

	keyCmd(m, "D")
	keyCmd(m, "t")
	keyCmd(m, "j")
	if ps := pubOf(m); !ps.draft || !ps.taskOff || ps.off != 1 {
		t.Fatalf("D t j: %+v", ps)
	}
	cmd := keyCmd(m, "d")
	if cmd == nil || !pubOf(m).showDiff || m.showsMD() {
		t.Fatal("d: no diff asked for")
	}
	m.update(cmd())
	if ps := pubOf(m); ps.diff == nil || !strings.Contains(m.render(), "new.go") {
		t.Fatalf("the diff read is not shown:\n%s", m.render())
	}
	if keyCmd(m, "d"); keyCmd(m, "d") != nil || p.diffs != 1 {
		t.Errorf("the diff read %d times", p.diffs)
	}
	keyCmd(m, "d")

	// The reviewers' section takes the keys until r.
	keyCmd(m, "r")
	keyCmd(m, "D")
	if !pubOf(m).draft {
		t.Fatal("D went past the reviewers' section")
	}
	keyCmd(m, "r")

	approve := keyCmd(m, "y")
	if approve == nil || !m.sendingNow() {
		t.Fatalf("y: nothing approved (status %q)", m.status)
	}
	if keyCmd(m, "y") != nil || keyCmd(m, "esc") != nil || !onTop[*pubView](m) {
		t.Fatal("a key went through while approving")
	}
	m.update(approve())
	got := p.approvals()
	if len(got) != 1 || !got[0].Draft || got[0].TaskLink != "" || got[0].Title != "題です" {
		t.Fatalf("approved %+v", got)
	}
	if !onTop[*overviewView](m) || pubOf(m) != nil || m.status != "承認しました。送っています…" {
		t.Fatalf("approved: screen %T status %q", m.top(), m.status)
	}

	m.update(pubPrep(c.ov.ID, pubPV(c.ov.ID), nil))
	keyCmd(m, "esc")
	if !onTop[*overviewView](m) || pubOf(m) != nil || m.status != "やめました" {
		t.Fatalf("esc: screen %T status %q", m.top(), m.status)
	}

	// A reading that fails closes the screen it would read again.
	m.update(pubPrep(c.ov.ID, pubPV(c.ov.ID), nil))
	m.update(pubPrep(c.ov.ID, readmodel.PublishPreview{}, errors.New("読めません")))
	if pubOf(m) != nil || !onTop[*overviewView](m) || !m.isErr || m.status != "読めません" {
		t.Fatalf("failed reading: %v status %q", m.stack, m.status)
	}
}

// An approval that ends while another screen opened on top closes the screen all the same;
// one refused for a change seen reads it again in its place, under the other one (#299): y
// goes through on it once the other is closed, and a second passed.
func TestPubViewDoneUnderAnother(t *testing.T) {
	t.Parallel()
	p := &fakePublisher{}
	m, c := viewModel(t, func(o *Options) { o.Publish = p })
	m.update(pubPrep(c.ov.ID, pubPV(c.ov.ID), nil))
	approve := keyCmd(m, "y")
	m.update(mergePrep(c.ov.ID, mergePreview(c.ov.ID), nil))
	m.update(approve())
	if pubOf(m) != nil || !onTop[*mergeView](m) || len(m.stack) != 3 {
		t.Fatalf("approved: %v", m.stack)
	}
	keyCmd(m, "esc")

	p.fail = app.ErrChanged
	m.update(pubPrep(c.ov.ID, pubPV(c.ov.ID), nil))
	keyCmd(m, "D")
	approve = keyCmd(m, "y")
	m.update(mergePrep(c.ov.ID, mergePreview(c.ov.ID), nil))
	_, read := m.update(approve())
	if read == nil || pubOf(m).reads != 1 {
		t.Fatalf("refused for a change: not read again (%v)", m.stack)
	}
	m.update(read())
	var pubs int
	for _, v := range m.stack {
		if _, ok := v.(*pubView); ok {
			pubs++
		}
	}
	if pubs != 1 || !onTop[*mergeView](m) || len(m.stack) != 4 || pubOf(m).reads != 0 || !pubOf(m).draft {
		t.Fatalf("read again under the merge: %v %+v", m.stack, pubOf(m))
	}
	p.fail = nil
	keyCmd(m, "esc")
	if approve = keyCmd(m, "y"); approve != nil {
		t.Fatal("y as the screen read again came on show was taken")
	}
	yWaited(m)
	if approve = keyCmd(m, "y"); approve == nil {
		t.Fatalf("y on the screen read again: status %q", m.status)
	}
	m.update(approve())
	if pubOf(m) != nil || !onTop[*overviewView](m) {
		t.Fatalf("approved again: %v", m.stack)
	}
}
