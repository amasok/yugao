package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The title and body's screen from the confirmation screens of P and E (#253,
// openspec/changes/archive/2026-12-23-body-threads design-screens.md 4・5・7 章).

// sendRec is Options.Publish of both screens: each reading gives pub and edit as they are
// then, and what was approved is kept.
type sendRec struct {
	Publisher
	pub   readmodel.PublishPreview
	edit  readmodel.EditPreview
	err   error // what the readings give back
	reads int
	sent  []app.ApproveInput
	wrote []readmodel.EditPreview
}

func (p *sendRec) Prepare(context.Context, actor.Actor, string, bool) (readmodel.PublishPreview, error) {
	p.reads++
	pv := p.pub
	pv.Reviewers = append([]readmodel.PublishReviewer(nil), pv.Reviewers...)
	return pv, p.err
}

func (p *sendRec) Approve(_ context.Context, _ actor.Actor, in app.ApproveInput) ([]outbox.Op, error) {
	p.sent = append(p.sent, in)
	return nil, nil
}

func (p *sendRec) PrepareEdit(context.Context, actor.Actor, string) (readmodel.EditPreview, error) {
	p.reads++
	return p.edit, p.err
}

// SendList is the rewrite alone.
func (p *sendRec) SendList(_ context.Context, by actor.Actor, id string) (readmodel.SendList, error) {
	p.reads++
	pv := p.edit
	row := sendRowAs(readmodel.SendRowEdit, sendEditKey, "", string(by), -1)
	row.Threads = pv.BodyThreads
	return readmodel.SendList{ChangeID: id, Repo: pv.Repo, Number: pv.Number, Edit: &pv, Rows: []readmodel.SendRow{row}}, p.err
}

func (p *sendRec) ApproveEdit(_ context.Context, _ actor.Actor, pv readmodel.EditPreview) ([]outbox.Op, error) {
	p.wrote = append(p.wrote, pv)
	return nil, nil
}

// readings runs cmd and gives back the readings of the confirmation screens it had.
func readings(cmd tea.Cmd) []tea.Msg {
	var out []tea.Msg
	for _, msg := range msgsOf(cmd) {
		switch msg.(type) {
		case confirmReadMsg, sendListMsg:
			out = append(out, msg)
		}
	}
	return out
}

// pressing presses keys as the program does and gives back the readings they began, not yet
// handed to the model.
func pressing(m *Model, keys ...string) []tea.Msg {
	var out []tea.Msg
	for _, k := range keys {
		_, cmd := m.Update(keyMsg(k))
		out = append(out, readings(cmd)...)
	}
	return out
}

func hand(m *Model, msgs []tea.Msg) {
	for _, msg := range msgs {
		m.Update(msg)
	}
}

const longSentence = "今の一覧は期限の順に並びますが"

// pubConfirm is P's confirmation screen on the design's own example.
func pubConfirm(t *testing.T, w, h int, unresolved int) (*Model, *sendRec) {
	t.Helper()
	m, _ := bodyModel(t, w, h, bodyExample)
	pv := canvasPV(m.ov.ID)
	pv.Body, pv.BodyThreads = bodyExample, unresolved
	pv.Local, pv.Unresolved = 3, 1
	rec := &sendRec{pub: pv}
	m.opt.Publish = rec
	m.gotConfirmRead(pubPrep(m.ov.ID, pv, nil))
	if pubOf(m) == nil {
		t.Fatalf("no confirmation screen: %q", m.status)
	}
	return m, rec
}

// editConfirm is E's screen on the same example, the rewrite accepted.
func editConfirm(t *testing.T, w, h int, unresolved int) (*Model, *sendRec) {
	t.Helper()
	m, _ := bodyModel(t, w, h, bodyShorter)
	m.ov.State, m.ov.PRNumber = "published", 13
	lines, added, removed := app.EditDiff(bodyExample, bodyShorter)
	title := "期限のないタスクを最後に並べる"
	pv := readmodel.EditPreview{ChangeID: m.ov.ID, Repo: "acme/tasknote", Owner: "acme", Name: "tasknote", Number: 13, PRNodeID: "PR_1",
		Viewer: "you", ViewerID: "U_1", ReadAt: canvasNow, HasProposal: true, ProposedBy: termsafe.TextOf(string(me)), ProposerKind: "user",
		ProposedAt: canvasNow, BeforeTitle: termsafe.TextOf(title), AfterTitle: termsafe.TextOf(title), SetBody: true,
		BeforeBody: termsafe.TextOf(bodyExample), AfterBody: termsafe.TextOf(bodyShorter), BodyDiff: lines, Added: added, Removed: removed,
		Warnings: []termsafe.Text{}, BodyThreads: unresolved}
	rec := &sendRec{edit: pv}
	m.opt.Publish = rec
	m.ov.PREdit = &readmodel.PREditState{SetBody: true, Author: pv.ProposedBy, AuthorKind: "user", UpdatedAt: canvasNow}
	m.gotConfirmRead(editPrep(m.ov.ID, pv, nil))
	if editOf(m) == nil {
		t.Fatalf("no screen of the rewrite: %q", m.status)
	}
	return m, rec
}

// The screen as the design draws it, the question of y, and N that sends nothing, in both
// widths and languages.
func TestBodyConfirmPublishAsks(t *testing.T) {
	t.Parallel()
	for _, w := range []int{120, 80} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			m, rec := pubConfirm(t, w, 60, 1)
			m.lang = l
			out := screenOf(m)
			t.Logf("\n%s", out)
			ask := "題・本文に未解決のスレッドが 1 件あります。このまま送りますか? (y/N)"
			if l == i18n.Ja {
				wantLines(t, out, "   題・本文に未解決のスレッドが 1 件あります (c で開く)", "   ローカルのスレッド 3 件", "  c 本文に書く  r レビュアー  esc やめる  ? すべて")
			} else {
				ask = "1 thread on the title or body is not resolved. Send anyway? (y/N)"
				wantLines(t, out, "(c opens it)", "  c comment  r reviewers  esc cancel")
			}
			if strings.Index(out, "c で開く") > strings.Index(out, "本文 (全文)") && l == i18n.Ja {
				t.Error("the note is after the body")
			}
			for _, no := range []string{"N", "n", "esc"} {
				pressing(m, "y")
				if m.confirm == nil || !strings.Contains(screenOf(m), ask) {
					t.Fatalf("y did not ask:\n%s", screenOf(m))
				}
				pressing(m, no)
				if m.confirm != nil || pubOf(m) == nil || pubOf(m).busy || len(rec.sent) != 0 {
					t.Fatalf("%s: confirm %v, sent %v", no, m.confirm != nil, rec.sent)
				}
			}
			pressing(m, "y")
			t.Logf("\n%s", screenOf(m))
			pressing(m, "y")
			if len(rec.sent) != 1 || rec.sent[0].Body != bodyExample {
				t.Fatalf("y y approved %+v", rec.sent)
			}
		}
	}
	m, rec := pubConfirm(t, 100, 40, 0)
	if strings.Contains(screenOf(m), "題・本文に未解決") {
		t.Error("a note without a thread")
	}
	if pressing(m, "y"); len(rec.sent) != 1 || m.confirm != nil {
		t.Errorf("without a thread y asked, or did not send: %v", rec.sent)
	}
}

// c, back, and the screen is read again with the choices made on it kept; what y sends is
// what it shows then, and nothing is taken while it is read.
func TestBodyConfirmPublishReadAgain(t *testing.T) {
	t.Parallel()
	m, rec := pubConfirm(t, 120, 60, 0)
	pressing(m, "D", "r", " ", "r")
	if ps := pubOf(m); !ps.draft || ps.pv.Reviewers[0].Selected {
		t.Fatalf("not chosen: draft %v, %+v", ps.draft, ps.pv.Reviewers)
	}
	pressing(m, "c")
	theBody(t, m)
	rec.pub.Body, rec.pub.BodyThreads = bodyShorter, 1
	got := pressing(m, "esc")
	if len(got) != 1 || rec.reads != 1 || !onTop[*pubView](m) {
		t.Fatalf("back: %d readings, on %T", len(got), m.top())
	}
	for _, k := range []string{"c", "e", "y"} {
		pressing(m, k)
		if !onTop[*pubView](m) || m.input != nil || m.confirm != nil || len(rec.sent) != 0 {
			t.Fatalf("%s was taken while the screen is read again (on %T)", k, m.top())
		}
	}
	if c, ok := pubOf(m).chosen(); !ok || c.screen != nil || c.again.keep == nil {
		t.Error("a group would take the screen that is read again")
	}
	hand(m, got)
	out := screenOf(m)
	wantLines(t, out, "題・本文に未解決のスレッドが 1 件あります (c で開く)", "期限のないタスクが一覧の先頭に来るのを直します。")
	if ps := pubOf(m); strings.Contains(out, longSentence) || !ps.draft || ps.pv.Reviewers[0].Selected {
		t.Fatalf("draft %v, reviewers %+v:\n%s", ps.draft, ps.pv.Reviewers, out)
	}
	// Resolved there: not asked.
	pressing(m, "c")
	rec.pub.BodyThreads = 0
	hand(m, pressing(m, "esc"))
	if pressing(m, "y"); len(rec.sent) != 0 {
		t.Fatalf("y as the screen changed was taken: %+v", rec.sent)
	}
	yWaited(m)
	pressing(m, "y")
	if len(rec.sent) != 1 || m.confirm != nil || rec.sent[0].Body != bodyShorter || !rec.sent[0].Draft {
		t.Fatalf("approved %+v (asked %v)", rec.sent, m.confirm != nil)
	}
}

// Back while the rewrite accepted is still being written: read only once it is in.
func TestBodyConfirmWaitsForTheWrite(t *testing.T) {
	t.Parallel()
	for name, open := range map[string]func(*testing.T, int, int, int) (*Model, *sendRec){"publish": pubConfirm, "edit": editConfirm} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, rec := open(t, 100, 40, 1)
			pressing(m, "c")
			write := m.track(func() tea.Msg { return doneMsg{err: errors.New("書けませんでした")} })
			if got := pressing(m, "esc"); len(got) != 0 || rec.reads != 0 {
				t.Fatal("read before the write was in")
			}
			pressing(m, "y")
			if m.confirm != nil || len(rec.sent)+len(rec.wrote) != 0 {
				t.Fatal("y was taken before the write was in")
			}
			_, cmd := m.Update(write())
			got := readings(cmd)
			if len(got) != 1 {
				t.Fatalf("%d readings once it was in", len(got))
			}
			hand(m, got)
			if !m.isErr || !strings.Contains(m.status, "書けませんでした") {
				t.Errorf("why the write failed was lost: %q", m.status)
			}
			yWaited(m)
			if pressing(m, "y"); m.confirm == nil {
				t.Errorf("y after the reading did not ask: %q", m.status)
			}
		})
	}
}

// Closed while it is read again: it does not come up over the title and body's screen.
func TestBodyConfirmClosedWhileRead(t *testing.T) {
	t.Parallel()
	for name, open := range map[string]func(*testing.T, int, int, int) (*Model, *sendRec){"publish": pubConfirm, "edit": editConfirm} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, _ := open(t, 100, 40, 1)
			got := pressing(m, "c", "esc")
			pressing(m, "esc")
			m.openBody("")
			theBody(t, m)
			hand(m, got)
			theBody(t, m)
			if pubOf(m) != nil || editOf(m) != nil {
				t.Error("the screen closed came back")
			}
		})
	}
}

// c while the unreviewed diff is on show works and comes back to the body; in the
// reviewers' section it is not taken.
func TestBodyConfirmFromTheParts(t *testing.T) {
	t.Parallel()
	m, _ := pubConfirm(t, 100, 40, 1)
	pubOf(m).showDiff = true
	hand(m, pressing(m, "c", "esc"))
	if ps := pubOf(m); ps == nil || ps.showDiff {
		t.Errorf("not the body: %+v", ps)
	}
	pressing(m, "r", "c")
	if !onTop[*pubView](m) || pubOf(m).stale {
		t.Error("c was taken in the reviewers' section")
	}
}

// E: the rewrite accepted is shown as a diff and sent by y alone, which asks as P's does.
func TestBodyConfirmEdit(t *testing.T) {
	t.Parallel()
	for _, w := range []int{120, 80} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			m, rec := editConfirm(t, w, 44, 1)
			m.lang = l
			out := screenOf(m)
			t.Logf("\n%s", out)
			if l == i18n.Ja {
				wantLines(t, out, "題・本文に未解決のスレッドが 1 件あります (c で開く)", "+1 −3", "\n y 承認して送る  e 直す  c 本文に書く  d 差分/全文  x 案を捨てる  ? すべて")
				if strings.Index(out, "c で開く") > strings.Index(out, "本文 (置き換える)") {
					t.Error("the note is after the body")
				}
			} else {
				wantLines(t, out, "(c opens it)", "\n y approve and send  e edit  c comment  d diff/whole  x drop it")
			}
			pressing(m, "y")
			if m.confirm == nil || len(rec.wrote) != 0 {
				t.Fatal("y did not ask")
			}
			pressing(m, "N")
			if len(rec.wrote) != 0 || editOf(m).busy {
				t.Fatal("N sent it")
			}
			pressing(m, "c")
			theBody(t, m)
			rec.edit.BodyThreads = 0
			got := pressing(m, "esc")
			for _, k := range []string{"c", "e", "x", "y"} {
				pressing(m, k)
				if !onTop[*editView](m) || m.input != nil || m.confirm != nil || len(rec.wrote) != 0 {
					t.Fatalf("%s was taken while the screen is read again", k)
				}
			}
			hand(m, got)
			yWaited(m)
			pressing(m, "y")
			if len(rec.wrote) != 1 || m.confirm != nil || rec.wrote[0].AfterBody.String() != bodyShorter {
				t.Fatalf("approved %+v", rec.wrote)
			}
		}
	}

	// Not open: c does nothing. Nothing to change: said, not asked.
	m, rec := editConfirm(t, 100, 40, 1)
	editOf(m).blocked = &app.EditBlockedError{Moved: true}
	pressing(m, "c")
	if !onTop[*editView](m) || editOf(m).stale {
		t.Error("c was taken on a screen that did not open")
	}
	editOf(m).blocked = nil
	editOf(m).pv.Unchanged = true
	pressing(m, "y")
	if m.confirm != nil || !m.isErr || len(rec.wrote) != 0 {
		t.Errorf("nothing to change: asked %v, %q", m.confirm != nil, m.status)
	}
}

// Accepting on the title and body's screen from E writes the proposal only; back, the screen
// is read again.
func TestBodyConfirmAcceptSendsNothing(t *testing.T) {
	t.Parallel()
	m, rec := editConfirm(t, 120, 50, 1)
	rw := &rewriteRec{}
	m.opt.Review, m.opt.Lane = rw, "work"
	m.ov.Threads = []readmodel.Thread{withRewrite(m, aboutThread("th_K7W2QX", review.PartBody, 3, 3, "もっと短く"), 1, "短くした", nil, strPtr("一行"))}
	m.ovGen++
	pressing(m, "c")
	theBody(t, m)
	for _, msg := range msgsOf(keyCmd(m, "a")) {
		m.Update(msg)
	}
	if len(rw.calls) != 1 || len(rec.wrote)+len(rec.sent) != 0 {
		t.Fatalf("a wrote %q, sent %v", rw.calls, rec.wrote)
	}
	hand(m, pressing(m, "esc"))
	if rec.reads == 0 || !onTop[*editView](m) || editOf(m).rereading() || len(rec.wrote) != 0 {
		t.Errorf("back: %d readings, on %T, sent %v", rec.reads, m.top(), rec.wrote)
	}
}

// What the group's line before the last y tells has the count.
func TestBodyConfirmGroupGist(t *testing.T) {
	t.Parallel()
	m, rec := pubConfirm(t, 100, 40, 2)
	e, _ := editConfirm(t, 100, 40, 2)
	ev := editOf(e).pv
	for pre, pv := range map[string]readmodel.Screen{"[1] 題・本文に未解決 2 ・ PR「": rec.pub, "[1] #13 題・本文に未解決 2 ・ 「": ev} {
		if got := groupGist(m.lang, 1, pv); !strings.HasPrefix(got, pre) {
			t.Errorf("%q, want %q first", got, pre)
		}
	}
	ev.BodyThreads = 0
	if got := groupGist(m.lang, 1, ev); strings.Contains(got, "未解決") {
		t.Errorf("without one: %q", got)
	}
}

// The keys' line keeps the same keys at every width a terminal usually has, in both
// languages, and never runs over it.
func TestBodyConfirmKeysFit(t *testing.T) {
	t.Parallel()
	for _, w := range []int{80, 82, 83, 84, 85, 86, 100, 120} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			m, _ := pubConfirm(t, w, 30, 1)
			m.lang = l
			lines := strings.Split(strings.TrimRight(screenOf(m), "\n"), "\n")
			last := lines[len(lines)-1]
			for _, k := range []string{" y ", "  e ", "  c ", "  r ", "  esc ", "  ? "} {
				if !strings.Contains(last, k) {
					t.Errorf("w %d %v: no %q in %q", w, l, k, last)
				}
			}
		}
	}
}
