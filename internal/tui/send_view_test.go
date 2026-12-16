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
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The screens to send the replies and the review as views (#153 d), alone and on a Model
// of the fakes (fake_test.go).

// sendOf and reviewSendOf are the screens to send on m's stack (nil: none).
func sendOf(m *Model) *sendView             { return viewOf[*sendView](m) }
func reviewSendOf(m *Model) *reviewSendView { return viewOf[*reviewSendView](m) }

// fakeSender is Options.Publish with only the screens to send (anything else panics): it
// records the again of each reading and what was approved.
type fakeSender struct {
	Publisher
	mu      sync.Mutex
	again   []bool
	replies []readmodel.RespondPreview
	reviews []readmodel.ReviewPreview
	fail    error // what the approvals give back
}

func (f *fakeSender) PrepareRespond(_ context.Context, _ actor.Actor, id string, again bool) (readmodel.RespondPreview, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.again = append(f.again, again)
	return respPV(id), nil
}

func (f *fakeSender) ApproveRespond(_ context.Context, _ actor.Actor, pv readmodel.RespondPreview) ([]outbox.Op, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replies = append(f.replies, pv)
	return nil, f.fail
}

func (f *fakeSender) PrepareReview(_ context.Context, _ actor.Actor, id string, again bool) (readmodel.ReviewPreview, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.again = append(f.again, again)
	return reviewPV(), nil
}

func (f *fakeSender) ApproveReview(_ context.Context, _ actor.Actor, pv readmodel.ReviewPreview) ([]outbox.Op, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reviews = append(f.reviews, pv)
	return nil, f.fail
}

func (f *fakeSender) agains() []bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]bool(nil), f.again...)
}

// draftsSaved is Options.Review that saves GitHub replies' drafts only.
type draftsSaved struct {
	noWrites
	mu     sync.Mutex
	bodies []string
}

func (d *draftsSaved) DraftReply(_ context.Context, _ actor.Actor, _, body string) (review.GHReply, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.bodies = append(d.bodies, body)
	return review.GHReply{}, nil
}

func respPV(id string) readmodel.RespondPreview {
	return readmodel.RespondPreview{ChangeID: id, Repo: "octo/hello", Number: 7, Viewer: "me", Head: "feat/x",
		LocalOID: "1111111111", GitHubOID: "1111111111",
		Replies: []readmodel.RespondItem{{ThreadID: "t1", Label: "a.go:3", Body: "**直しました**", Kind: string(outbox.KindReply),
			CanSend: true, Selected: true}}}
}

// The screen to send the replies alone: its heading, its keys as its state goes, its lines
// and whether it draws Markdown.
func TestSendViewLines(t *testing.T) {
	t.Parallel()
	m, _ := viewModel(t, nil)
	v := &sendView{pv: respPV("chg_x")}
	if got := v.title(m); got != "返信を送る ─ octo/hello PR #7" {
		t.Errorf("title = %q", got)
	}
	if got := v.keys(m); got != "y 承認して送る  p 送り方  space 入れる / 外す  + レビュアーを足す  e 本文を直す  m 整形 / 生  j/k  esc やめる" {
		t.Errorf("keys = %q", got)
	}
	// The raw text's marks are grey (rawStyle): the words are compared without the colors.
	all := ansiStrip(strings.Join(v.lines(m, 100, 100), "\n"))
	for _, want := range []string{"@me として送る", "[✓] a.go:3", "**直しました**", "生の文字で表示 (m で整形)", "レビューを頼む (0)"} {
		if !strings.Contains(all, want) {
			t.Errorf("lines lack %q:\n%s", want, all)
		}
	}
	if v.showsMD(m) {
		t.Error("draws Markdown before m")
	}
	v.drawn = true
	if !v.showsMD(m) {
		t.Error("m: no Markdown drawn")
	}
	v.pv.Unreviewed, v.showDiff = 1, true
	if v.showsMD(m) || v.keys(m) != "d 戻る  j/k スクロール  esc やめる" {
		t.Errorf("the unreviewed diff: showsMD %v keys %q", v.showsMD(m), v.keys(m))
	}
	v.showDiff, v.add = false, &nameInput{}
	if v.keys(m) != addNameKeys {
		t.Errorf("+: keys %q", v.keys(m))
	}
	v.pv.Reapprove = true
	if got := v.title(m); got != "承認し直す ─ octo/hello PR #7" {
		t.Errorf("title again = %q", got)
	}
	if h := strings.Join(v.help(m), "\n"); !strings.Contains(h, "返信を送る y 承認して送る") {
		t.Errorf("help = %q", h)
	}
}

// The screen to send the replies on a Model: its reading opens it, m and the help are its,
// a draft saved from its input reads it again (keeping m), y approves once and closes it,
// esc closes it saying so.
func TestSendViewOnModel(t *testing.T) {
	t.Parallel()
	p, rv := &fakeSender{}, &draftsSaved{}
	m, c := viewModel(t, func(o *Options) { o.Publish, o.Review = p, rv })
	m.update(respPrepMsg{id: c.ov.ID, pv: respPV(c.ov.ID)})
	if !onTop[*sendView](m) || !strings.Contains(m.render(), "返信を送る ─ octo/hello PR #7") {
		t.Fatalf("not opened: %v\n%s", m.stack, m.render())
	}
	if !strings.Contains(strings.Join(helpLines(m, m.top(), "A"), "\n"), "返信を送る y 承認して送る") {
		t.Error("the help lacks the screen's keys")
	}
	keyCmd(m, "m")
	if !m.showsMD() {
		t.Error("m: the Model asks for no Markdown")
	}

	// e on the reply, a body, ctrl+s: the draft saved reads the screen again.
	keyCmd(m, "e")
	if m.input == nil {
		t.Fatal("e: no input")
	}
	keyCmd(m, "x")
	save := keyCmd(m, "ctrl+s")
	if save == nil {
		t.Fatalf("ctrl+s: nothing saved (status %q)", m.status)
	}
	m.update(save())
	if len(rv.bodies) != 1 || m.input != nil {
		t.Fatalf("saved %q, input %v", rv.bodies, m.input)
	}
	if ss := sendOf(m); ss == nil || !ss.loading || ss.reads != 1 {
		t.Fatalf("the screen is not read again: %+v", ss)
	}
	m.update(respPrepMsg{id: c.ov.ID, pv: respPV(c.ov.ID)})
	if ss := sendOf(m); ss == nil || ss.loading || !ss.drawn || len(m.stack) != 3 {
		t.Fatalf("read again: %v %+v", m.stack, ss)
	}

	// drafted reads it again as the screen was asked (again when approving again).
	dv, ok := m.top().(draftView)
	if !ok {
		t.Fatal("the screen to send is no draftView")
	}
	m.update(dv.drafted(m)())
	sendOf(m).pv.Reapprove = true
	m.update(m.top().(draftView).drafted(m)())
	if got := p.agains(); len(got) != 2 || got[0] || !got[1] {
		t.Errorf("read again with again %v", got)
	}

	cmd := keyCmd(m, "y")
	if cmd == nil || !m.sendingNow() {
		t.Fatalf("y: nothing approved (status %q)", m.status)
	}
	if keyCmd(m, "y") != nil || keyCmd(m, "esc") != nil || !onTop[*sendView](m) {
		t.Fatal("a key went through while approving")
	}
	m.update(cmd())
	if len(p.replies) != 1 || !onTop[*overviewView](m) || m.status != "承認しました。送っています…" || sendOf(m) != nil {
		t.Fatalf("approved %d: screen %T status %q", len(p.replies), m.top(), m.status)
	}

	m.update(respPrepMsg{id: c.ov.ID, pv: respPV(c.ov.ID)})
	keyCmd(m, "esc")
	if !onTop[*overviewView](m) || m.status != "やめました" || sendOf(m) != nil {
		t.Fatalf("esc: screen %T status %q", m.top(), m.status)
	}
}

// The screen to send the review alone: its heading, its keys, its lines and m.
func TestReviewSendViewLines(t *testing.T) {
	t.Parallel()
	m, _ := viewModel(t, nil)
	pv := reviewPV()
	pv.Author, pv.Title = "octocat", "題"
	v := &reviewSendView{pv: pv}
	if got := v.title(m); !strings.HasPrefix(got, "レビューを送る ─ octo/hello ") || !strings.Contains(got, "#2") {
		t.Errorf("title = %q", got)
	}
	if got := v.keys(m); got != "y 承認して送る  p 送り方  v 種類  space 入れる / 外す  e 本文を直す  m 整形 / 生  j/k  esc やめる" {
		t.Errorf("keys = %q", got)
	}
	all := strings.Join(v.lines(m, 100, 100), "\n")
	for _, want := range []string{"PR         #2 (octocat)", "◉ コメント (Comment)", "行のコメント (1/1)", "[✓] b.go:1 (RIGHT)"} {
		if !strings.Contains(all, want) {
			t.Errorf("lines lack %q:\n%s", want, all)
		}
	}
	if v.showsMD(m) {
		t.Error("draws Markdown before m")
	}
	v.drawn = true
	if !v.showsMD(m) {
		t.Error("m: no Markdown drawn")
	}
	v.pv.Reapprove = true
	if got := v.title(m); !strings.HasPrefix(got, "承認し直す ─ octo/hello ") {
		t.Errorf("title again = %q", got)
	}
	if h := strings.Join(v.help(m), "\n"); !strings.Contains(h, "レビューを送る y 承認して送る (積む)") {
		t.Errorf("help = %q", h)
	}
}

// The screen to send the review on a Model: read again from its input, it keeps the kind
// and m; y approves once and closes it; esc closes it.
func TestReviewSendViewOnModel(t *testing.T) {
	t.Parallel()
	p, rv := &fakeSender{}, &draftsSaved{}
	m, c := viewModel(t, func(o *Options) { o.Publish, o.Review = p, rv })
	m.update(reviewPrepMsg{id: c.ov.ID, pv: reviewPV()})
	if !onTop[*reviewSendView](m) || !strings.Contains(m.render(), "レビューを送る ─ octo/hello") {
		t.Fatalf("not opened: %v\n%s", m.stack, m.render())
	}
	keyCmd(m, "v")
	keyCmd(m, "m")
	if !m.showsMD() || reviewSendOf(m).pv.Event != readmodel.ReviewApprove {
		t.Fatalf("v m: showsMD %v event %q", m.showsMD(), reviewSendOf(m).pv.Event)
	}
	keyCmd(m, "e")
	keyCmd(m, "x")
	save := keyCmd(m, "ctrl+s")
	if save == nil {
		t.Fatalf("ctrl+s: nothing saved (status %q)", m.status)
	}
	m.update(save())
	if rs := reviewSendOf(m); len(rv.bodies) != 1 || rs == nil || !rs.loading {
		t.Fatalf("not read again: saved %q, %+v", rv.bodies, rs)
	}
	m.update(reviewPrepMsg{id: c.ov.ID, pv: reviewPV()})
	if rs := reviewSendOf(m); rs == nil || rs.loading || !rs.drawn || rs.pv.Event != readmodel.ReviewApprove || len(m.stack) != 3 {
		t.Fatalf("read again: %v %+v", m.stack, rs)
	}

	cmd := keyCmd(m, "y")
	if cmd == nil || !m.sendingNow() {
		t.Fatalf("y: nothing approved (status %q)", m.status)
	}
	m.update(cmd())
	if len(p.reviews) != 1 || p.reviews[0].Event != readmodel.ReviewApprove || !onTop[*overviewView](m) || reviewSendOf(m) != nil {
		t.Fatalf("approved %+v: screen %T", p.reviews, m.top())
	}

	m.update(reviewPrepMsg{id: c.ov.ID, pv: reviewPV()})
	keyCmd(m, "esc")
	if !onTop[*overviewView](m) || m.status != "やめました" || reviewSendOf(m) != nil {
		t.Fatalf("esc: screen %T status %q", m.top(), m.status)
	}
}

// An approval that ends while another screen opened on top closes the screen to send all
// the same: going back does not show it again, ready to approve once more.
func TestSendViewsDoneUnderAnother(t *testing.T) {
	t.Parallel()
	p := &fakeSender{}
	m, c := viewModel(t, func(o *Options) { o.Publish = p })
	m.update(respPrepMsg{id: c.ov.ID, pv: respPV(c.ov.ID)})
	approve := keyCmd(m, "y")
	m.update(mergePrepMsg{id: c.ov.ID, pv: mergePreview(c.ov.ID)})
	m.update(approve())
	if sendOf(m) != nil || !onTop[*mergeView](m) || len(m.stack) != 3 {
		t.Fatalf("replies approved: %v", m.stack)
	}
	keyCmd(m, "esc")

	m.update(reviewPrepMsg{id: c.ov.ID, pv: reviewPV()})
	approve = keyCmd(m, "y")
	m.update(mergePrepMsg{id: c.ov.ID, pv: mergePreview(c.ov.ID)})
	m.update(approve())
	if reviewSendOf(m) != nil || !onTop[*mergeView](m) || len(m.stack) != 3 {
		t.Fatalf("review approved: %v", m.stack)
	}
	keyCmd(m, "esc")

	// An approval that fails (not for a change seen) closes the screen too, saying why.
	p.fail = errors.New("送れません")
	m.update(respPrepMsg{id: c.ov.ID, pv: respPV(c.ov.ID)})
	approve = keyCmd(m, "y")
	m.update(mergePrepMsg{id: c.ov.ID, pv: mergePreview(c.ov.ID)})
	m.update(approve())
	if sendOf(m) != nil || !onTop[*mergeView](m) || len(m.stack) != 3 || !m.isErr || m.status != "送れません" {
		t.Fatalf("replies failed: %v status %q", m.stack, m.status)
	}
	keyCmd(m, "esc")
	m.update(reviewPrepMsg{id: c.ov.ID, pv: reviewPV()})
	approve = keyCmd(m, "y")
	m.update(approve())
	if reviewSendOf(m) != nil || !onTop[*overviewView](m) || !m.isErr || m.status != "送れません" {
		t.Fatalf("review failed: %v status %q", m.stack, m.status)
	}
}

// An approval refused for a change seen while another screen opened on top reads the
// screen to send again: the new one opens on top and the old one, left under the other
// screen waiting for a read already in, goes. Going back does not find it, and y on the
// new one approves.
func TestSendViewsReadAgainUnderAnother(t *testing.T) {
	t.Parallel()
	count := func(m *Model, of func(view) bool) int {
		n := 0
		for _, v := range m.stack {
			if of(v) {
				n++
			}
		}
		return n
	}
	p := &fakeSender{fail: app.ErrChanged}
	m, c := viewModel(t, func(o *Options) { o.Publish = p })

	m.update(respPrepMsg{id: c.ov.ID, pv: respPV(c.ov.ID)})
	approve := keyCmd(m, "y")
	m.update(mergePrepMsg{id: c.ov.ID, pv: mergePreview(c.ov.ID)})
	_, read := m.update(approve())
	if read == nil {
		t.Fatal("replies refused for a change: not read again")
	}
	m.update(read())
	sends := count(m, func(v view) bool { _, ok := v.(*sendView); return ok })
	if sends != 1 || !onTop[*sendView](m) || sendOf(m).loading || len(m.stack) != 4 {
		t.Fatalf("replies read again under the merge: %v (%d screens to send)", m.stack, sends)
	}
	p.fail = nil
	if approve = keyCmd(m, "y"); approve == nil {
		t.Fatalf("y on the screen read again: status %q", m.status)
	}
	m.update(approve())
	keyCmd(m, "esc")
	if !onTop[*overviewView](m) || sendOf(m) != nil {
		t.Fatalf("back from the merge: %v", m.stack)
	}

	p.fail = app.ErrChanged
	m.update(reviewPrepMsg{id: c.ov.ID, pv: reviewPV()})
	approve = keyCmd(m, "y")
	m.update(mergePrepMsg{id: c.ov.ID, pv: mergePreview(c.ov.ID)})
	_, read = m.update(approve())
	if read == nil {
		t.Fatal("review refused for a change: not read again")
	}
	m.update(read())
	reviews := count(m, func(v view) bool { _, ok := v.(*reviewSendView); return ok })
	if reviews != 1 || !onTop[*reviewSendView](m) || reviewSendOf(m).loading || len(m.stack) != 4 {
		t.Fatalf("review read again under the merge: %v (%d screens to send)", m.stack, reviews)
	}
	p.fail = nil
	if approve = keyCmd(m, "y"); approve == nil {
		t.Fatalf("y on the review read again: status %q", m.status)
	}
	m.update(approve())
	keyCmd(m, "esc")
	if !onTop[*overviewView](m) || reviewSendOf(m) != nil {
		t.Fatalf("back from the merge: %v", m.stack)
	}
}

// A screen to send read again while another screen opened on top carries over, to the new
// one opened on top, the reads again still on their way (two asked, one in: still
// loading, and one left) and the way to send chosen with p (#153 e).
func TestSendViewsReopenUnderAnotherCarry(t *testing.T) {
	t.Parallel()
	p := &fakeSender{}
	m, c := viewModel(t, func(o *Options) { o.Publish = p })
	gone := func(old view) bool {
		for _, v := range m.stack {
			if v == old {
				return false
			}
		}
		return true
	}

	m.update(respPrepMsg{id: c.ov.ID, pv: respPV(c.ov.ID)})
	old := sendOf(m)
	if old == nil || respPV(c.ov.ID).SendMode == readmodel.SendPending {
		t.Fatalf("replies: %v", m.stack)
	}
	old.pv.SendMode, old.reads = readmodel.SendPending, 2
	m.update(mergePrepMsg{id: c.ov.ID, pv: mergePreview(c.ov.ID)})
	m.update(respPrepMsg{id: c.ov.ID, pv: respPV(c.ov.ID)})
	ss, ok := m.top().(*sendView)
	if !ok || !gone(old) || len(m.stack) != 4 || viewOf[*mergeView](m) == nil {
		t.Fatalf("replies read again: %v", m.stack)
	}
	if ss.reads != 1 || !ss.loading || ss.pv.SendMode != readmodel.SendPending {
		t.Fatalf("replies carried reads %d loading %v mode %q", ss.reads, ss.loading, ss.pv.SendMode)
	}
	m.stack = m.stack[:2]

	m.update(reviewPrepMsg{id: c.ov.ID, pv: reviewPV()})
	rold := reviewSendOf(m)
	if rold == nil || reviewPV().SendMode == readmodel.SendPending {
		t.Fatalf("review: %v", m.stack)
	}
	rold.pv.SendMode, rold.reads = readmodel.SendPending, 3
	m.update(mergePrepMsg{id: c.ov.ID, pv: mergePreview(c.ov.ID)})
	m.update(reviewPrepMsg{id: c.ov.ID, pv: reviewPV()})
	rs, ok := m.top().(*reviewSendView)
	if !ok || !gone(rold) || len(m.stack) != 4 || viewOf[*mergeView](m) == nil {
		t.Fatalf("review read again: %v", m.stack)
	}
	if rs.reads != 2 || !rs.loading || rs.pv.SendMode != readmodel.SendPending {
		t.Fatalf("review carried reads %d loading %v mode %q", rs.reads, rs.loading, rs.pv.SendMode)
	}
}
