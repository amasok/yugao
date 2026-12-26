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

// The screen to send (sendall.go) as a view (#153 d), alone and on a Model of the fakes
// (fake_test.go): of one's own pull request (the replies) and of another person's (the
// review).

// sendOf and reviewSendOf are the screen to send on m's stack (nil: none), of one's own
// pull request and of another person's.
func sendOf(m *Model) *sendAllView {
	if v := viewOf[*sendAllView](m); v != nil && v.resp != nil {
		return v
	}
	return nil
}

func reviewSendOf(m *Model) *sendAllView {
	if v := viewOf[*sendAllView](m); v != nil && v.rev != nil {
		return v
	}
	return nil
}

func respSend(pv readmodel.RespondPreview) *sendAllView  { return &sendAllView{resp: &pv} }
func reviewSend(pv readmodel.ReviewPreview) *sendAllView { return &sendAllView{rev: &pv} }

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

func (f *fakeSender) SendTogether(ctx context.Context, by actor.Actor, id, _ string) (readmodel.SendTogether, error) {
	pv, err := f.PrepareRespond(ctx, by, id, false)
	return alone(repliesList(id, pv), err)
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
	return reviewPVOf(id), nil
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

// reviewPVOf is reviewPV of change id.
func reviewPVOf(id string) readmodel.ReviewPreview {
	pv := reviewPV()
	pv.ChangeID = id
	return pv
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
	v := respSend(respPV("chg_x"))
	if got := v.title(m); got != "送る前の確認 ─ octo/hello PR #7" {
		t.Errorf("title = %q", got)
	}
	if got := v.keys(m); got != "y 承認して送る  space 入れる/外す  p 送り方  e 直す  esc やめる" {
		t.Errorf("keys = %q", got)
	}
	// The raw text's marks are grey (rawStyle): the words are compared without the colors.
	all := ansiStrip(strings.Join(v.lines(m, 100, 30), "\n"))
	for _, want := range []string{"@me として送る", "[✓] スレッドへの返事  a.go:3", "**直しました**", "原文 (m で整形)", "送るもの (1/1)", "送らないもの"} {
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
	v.resp.Unreviewed, v.showDiff = 1, true
	if v.showsMD(m) || v.keys(m) != "d 戻る  esc やめる" {
		t.Errorf("the unreviewed diff: showsMD %v keys %q", v.showsMD(m), v.keys(m))
	}
	v.showDiff, v.add = false, &nameInput{}
	if v.keys(m) != tAddNameKeys.In(m.lang) {
		t.Errorf("a: keys %q", v.keys(m))
	}
	v.resp.Reapprove = true
	if got := v.title(m); got != "承認し直す ─ octo/hello PR #7" {
		t.Errorf("title again = %q", got)
	}
	if h := strings.Join(v.help(m), "\n"); !strings.Contains(h, "送る前の確認 y 承認して送る") {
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
	m.update(respPrep(c.ov.ID, respPV(c.ov.ID), nil))
	if !onTop[*sendAllView](m) || !strings.Contains(m.render(), "送る前の確認 ─ octo/hello PR #7") {
		t.Fatalf("not opened: %v\n%s", m.stack, m.render())
	}
	if !strings.Contains(strings.Join(helpLines(m, m.top(), "A"), "\n"), "送る前の確認 y 承認して送る") {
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
	m.update(respPrep(c.ov.ID, respPV(c.ov.ID), nil))
	if ss := sendOf(m); ss == nil || ss.loading || !ss.drawn || len(m.stack) != 3 {
		t.Fatalf("read again: %v %+v", m.stack, ss)
	}

	// drafted reads it again as the screen was asked (again when approving again).
	dv, ok := m.top().(draftView)
	if !ok {
		t.Fatal("the screen to send is no draftView")
	}
	m.update(dv.drafted(m)())
	sendOf(m).resp.Reapprove = true
	m.update(m.top().(draftView).drafted(m)())
	if got := p.agains(); len(got) != 2 || got[0] || !got[1] {
		t.Errorf("read again with again %v", got)
	}

	yWaited(m)
	cmd := keyCmd(m, "y")
	if cmd == nil || !m.sendingNow() {
		t.Fatalf("y: nothing approved (status %q)", m.status)
	}
	if keyCmd(m, "y") != nil || keyCmd(m, "esc") != nil || !onTop[*sendAllView](m) {
		t.Fatal("a key went through while approving")
	}
	m.update(cmd())
	if len(p.replies) != 1 || !onTop[*overviewView](m) || m.status != "承認しました。送っています…" || sendOf(m) != nil {
		t.Fatalf("approved %d: screen %T status %q", len(p.replies), m.top(), m.status)
	}

	m.update(respPrep(c.ov.ID, respPV(c.ov.ID), nil))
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
	v := reviewSend(pv)
	if got := v.title(m); !strings.HasPrefix(got, "送る前の確認 ─ octo/hello ") || !strings.Contains(got, "#2") {
		t.Errorf("title = %q", got)
	}
	if got := v.keys(m); got != "y 承認して送る  space 入れる/外す  p 送り方  v 種類  esc やめる" {
		t.Errorf("keys = %q", got)
	}
	all := ansiStrip(strings.Join(v.lines(m, 100, 30), "\n"))
	for _, want := range []string{"◉ コメント (Comment)", "送るもの (1/1)", "[✓] 行のコメント  b.go:1 (RIGHT)", "GitHub では行の review comment"} {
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
	v.rev.Reapprove = true
	if got := v.title(m); !strings.HasPrefix(got, "承認し直す ─ octo/hello ") {
		t.Errorf("title again = %q", got)
	}
	if h := strings.Join(v.help(m), "\n"); !strings.Contains(h, "送る前の確認 y 承認して送る (積む)") {
		t.Errorf("help = %q", h)
	}
}

// The screen to send the review on a Model: read again from its input, it keeps the kind
// and m; y approves once and closes it; esc closes it.
func TestReviewSendViewOnModel(t *testing.T) {
	t.Parallel()
	p, rv := &fakeSender{}, &draftsSaved{}
	m, c := viewModel(t, func(o *Options) { o.Publish, o.Review = p, rv })
	m.update(reviewPrep(c.ov.ID, reviewPVOf(c.ov.ID), nil))
	if !onTop[*sendAllView](m) || !strings.Contains(m.render(), "送る前の確認 ─ octo/hello") {
		t.Fatalf("not opened: %v\n%s", m.stack, m.render())
	}
	keyCmd(m, "v")
	keyCmd(m, "m")
	if !m.showsMD() || reviewSendOf(m).rev.Event != readmodel.ReviewApprove {
		t.Fatalf("v m: showsMD %v event %q", m.showsMD(), reviewSendOf(m).rev.Event)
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
	m.update(reviewPrep(c.ov.ID, reviewPVOf(c.ov.ID), nil))
	if rs := reviewSendOf(m); rs == nil || rs.loading || !rs.drawn || rs.rev.Event != readmodel.ReviewApprove || len(m.stack) != 3 {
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

	m.update(reviewPrep(c.ov.ID, reviewPVOf(c.ov.ID), nil))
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
	m.update(respPrep(c.ov.ID, respPV(c.ov.ID), nil))
	approve := keyCmd(m, "y")
	m.update(mergePrep(c.ov.ID, mergePreview(c.ov.ID), nil))
	m.update(approve())
	if sendOf(m) != nil || !onTop[*mergeView](m) || len(m.stack) != 3 {
		t.Fatalf("replies approved: %v", m.stack)
	}
	keyCmd(m, "esc")

	m.update(reviewPrep(c.ov.ID, reviewPVOf(c.ov.ID), nil))
	approve = keyCmd(m, "y")
	m.update(mergePrep(c.ov.ID, mergePreview(c.ov.ID), nil))
	m.update(approve())
	if reviewSendOf(m) != nil || !onTop[*mergeView](m) || len(m.stack) != 3 {
		t.Fatalf("review approved: %v", m.stack)
	}
	keyCmd(m, "esc")

	// An approval that fails (not for a change seen) closes the screen too, saying why.
	p.fail = errors.New("送れません")
	m.update(respPrep(c.ov.ID, respPV(c.ov.ID), nil))
	approve = keyCmd(m, "y")
	m.update(mergePrep(c.ov.ID, mergePreview(c.ov.ID), nil))
	m.update(approve())
	if sendOf(m) != nil || !onTop[*mergeView](m) || len(m.stack) != 3 || !m.isErr || m.status != "送れません" {
		t.Fatalf("replies failed: %v status %q", m.stack, m.status)
	}
	keyCmd(m, "esc")
	m.update(reviewPrep(c.ov.ID, reviewPVOf(c.ov.ID), nil))
	approve = keyCmd(m, "y")
	m.update(approve())
	if reviewSendOf(m) != nil || !onTop[*overviewView](m) || !m.isErr || m.status != "送れません" {
		t.Fatalf("review failed: %v status %q", m.stack, m.status)
	}
}

// An approval refused for a change seen while another screen opened on top reads the
// screen to send again in its place, under the other one (#299): y approves on it once back
// there, a second later.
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

	m.update(respPrep(c.ov.ID, respPV(c.ov.ID), nil))
	approve := keyCmd(m, "y")
	m.update(mergePrep(c.ov.ID, mergePreview(c.ov.ID), nil))
	_, read := m.update(approve())
	if read == nil {
		t.Fatal("replies refused for a change: not read again")
	}
	m.update(read())
	sends := count(m, func(v view) bool { _, ok := v.(*sendAllView); return ok })
	if sends != 1 || !onTop[*mergeView](m) || sendOf(m).loading || len(m.stack) != 4 {
		t.Fatalf("replies read again under the merge: %v (%d screens to send)", m.stack, sends)
	}
	p.fail = nil
	keyCmd(m, "esc")
	if keyCmd(m, "y") != nil {
		t.Fatal("y as the replies read again came on show was taken")
	}
	yWaited(m)
	if approve = keyCmd(m, "y"); approve == nil {
		t.Fatalf("y on the screen read again: status %q", m.status)
	}
	m.update(approve())
	if !onTop[*overviewView](m) || sendOf(m) != nil {
		t.Fatalf("back from the merge: %v", m.stack)
	}

	p.fail = app.ErrChanged
	m.update(reviewPrep(c.ov.ID, reviewPVOf(c.ov.ID), nil))
	approve = keyCmd(m, "y")
	m.update(mergePrep(c.ov.ID, mergePreview(c.ov.ID), nil))
	_, read = m.update(approve())
	if read == nil {
		t.Fatal("review refused for a change: not read again")
	}
	m.update(read())
	reviews := count(m, func(v view) bool { _, ok := v.(*sendAllView); return ok })
	if reviews != 1 || !onTop[*mergeView](m) || reviewSendOf(m).loading || len(m.stack) != 4 {
		t.Fatalf("review read again under the merge: %v (%d screens to send)", m.stack, reviews)
	}
	p.fail = nil
	keyCmd(m, "esc")
	if keyCmd(m, "y") != nil {
		t.Fatal("y as the review read again came on show was taken")
	}
	yWaited(m)
	if approve = keyCmd(m, "y"); approve == nil {
		t.Fatalf("y on the review read again: status %q", m.status)
	}
	m.update(approve())
	if !onTop[*overviewView](m) || reviewSendOf(m) != nil {
		t.Fatalf("back from the merge: %v", m.stack)
	}
}

// A screen to send read again while another screen opened on top carries over, to the new
// one in its place, the reads again still on their way (two asked, one in: still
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

	m.update(respPrep(c.ov.ID, respPV(c.ov.ID), nil))
	old := sendOf(m)
	if old == nil || respPV(c.ov.ID).SendMode == readmodel.SendPending {
		t.Fatalf("replies: %v", m.stack)
	}
	old.resp.SendMode, old.reads = readmodel.SendPending, 2
	m.update(mergePrep(c.ov.ID, mergePreview(c.ov.ID), nil))
	m.update(respPrep(c.ov.ID, respPV(c.ov.ID), nil))
	ss := sendOf(m)
	if ss == nil || !gone(old) || len(m.stack) != 4 || !onTop[*mergeView](m) {
		t.Fatalf("replies read again: %v", m.stack)
	}
	if ss.reads != 1 || !ss.loading || ss.resp.SendMode != readmodel.SendPending {
		t.Fatalf("replies carried reads %d loading %v mode %q", ss.reads, ss.loading, ss.resp.SendMode)
	}
	m.stack = m.stack[:2]

	m.update(reviewPrep(c.ov.ID, reviewPVOf(c.ov.ID), nil))
	rold := reviewSendOf(m)
	if rold == nil || reviewPV().SendMode == readmodel.SendPending {
		t.Fatalf("review: %v", m.stack)
	}
	rold.rev.SendMode, rold.reads = readmodel.SendPending, 3
	m.update(mergePrep(c.ov.ID, mergePreview(c.ov.ID), nil))
	m.update(reviewPrep(c.ov.ID, reviewPVOf(c.ov.ID), nil))
	rs := reviewSendOf(m)
	if rs == nil || !gone(rold) || len(m.stack) != 4 || !onTop[*mergeView](m) {
		t.Fatalf("review read again: %v", m.stack)
	}
	if rs.reads != 2 || !rs.loading || rs.rev.SendMode != readmodel.SendPending {
		t.Fatalf("review carried reads %d loading %v mode %q", rs.reads, rs.loading, rs.rev.SendMode)
	}
}
