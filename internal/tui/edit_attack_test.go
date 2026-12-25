package tui

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The rewrite of a pull request's title and body under attack (#166, pr-edit c.6): the
// fields a save passes, the user's proposal, y pressed twice, a held rewrite, text from
// GitHub with control characters, and E → e → y on wire with the fake GitHub.

// The fields the save of a proposal passes (design-ui.md 1.2): GitHub's, left out, unless
// the proposal changes them now (then written, back to GitHub's: taken out).
func TestAttackEditSaveFields(t *testing.T) {
	t.Parallel()
	moved := &app.EditBlockedError{Reasons: []string{"案を作った後に GitHub で変わりました"}, Moved: true}
	type want struct{ title, body *string }
	str := func(s string) *string { return &s }
	for name, tc := range map[string]struct {
		setTitle, setBody bool
		text              string
		want              want
	}{
		"body only, text as GitHub's: the body's taken out":   {false, true, "T\n\nGH body", want{nil, str("GH body")}},
		"title only, text as GitHub's: the title's taken out": {true, false, "T\n\nGH body", want{str("T"), nil}},
		"both, text as GitHub's":                              {true, true, "T\n\nGH body", want{str("T"), str("GH body")}},
		"both, new title and body":                            {true, true, "T2\n\nnew", want{str("T2"), str("new")}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rv := &fakeProposals{}
			m := editModel(&fakeRewriter{err: moved}, rv)
			m.ov.PR = &readmodel.PRState{External: true, Title: "T", Body: "GH body"}
			m.ov.PREdit = &readmodel.PREditState{SetTitle: tc.setTitle, SetBody: tc.setBody, Title: "agent T", Body: "agent body",
				Author: "agent:cli", AuthorKind: "agent", UpdatedAt: editAt}
			openEdit(t, m)
			editOf(m).key(m, "e")
			if m.input == nil {
				t.Fatal("no input")
			}
			m.input.setText(tc.text)
			cmd := m.save()
			if tc.want.title == nil && tc.want.body == nil {
				if cmd != nil {
					t.Fatal("wrote")
				}
				return
			}
			if cmd == nil {
				t.Fatalf("no write: %q", m.status)
			}
			cmd()
			if len(rv.by) != 1 || rv.by[0] != me {
				t.Fatalf("by = %v", rv.by)
			}
			got := func(p *string) string {
				if p == nil {
					return "<nil>"
				}
				return *p
			}
			if got(rv.titles[0]) != got(tc.want.title) || got(rv.bodies[0]) != got(tc.want.body) {
				t.Errorf("title %s body %s, want %s %s", got(rv.titles[0]), got(rv.bodies[0]), got(tc.want.title), got(tc.want.body))
			}
		})
	}
}

// Saving an over-long title or an empty one writes nothing and keeps the input.
func TestAttackEditSaveInvalid(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"empty title":  "\n\nbody",
		"long title":   strings.Repeat("あ", 5000) + "\n\nbody",
		"long body":    "T\n\n" + strings.Repeat("x", 1<<20),
		"control char": "T\x00\n\nbody",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rv := &fakeProposals{}
			m := editModel(&fakeRewriter{pv: editPV()}, rv)
			openEdit(t, m)
			editOf(m).key(m, "e")
			m.input.setText(text)
			if cmd := m.save(); cmd != nil {
				cmd()
			}
			if len(rv.by) != 0 {
				t.Errorf("an invalid text was written: %q %q", derefs(rv.titles), derefs(rv.bodies))
			}
		})
	}
}

func derefs(ps []*string) []string {
	var out []string
	for _, p := range ps {
		if p != nil {
			out = append(out, (*p)[:min(len(*p), 40)])
		}
	}
	return out
}

// A proposal by the user is said so on the screen and the overview; the agent's is not.
func TestAttackEditUsersProposal(t *testing.T) {
	t.Parallel()
	pv := editPV()
	pv.ProposedBy, pv.ProposerKind = "user:tui", "user"
	m := editModel(&fakeRewriter{pv: pv}, &fakeProposals{})
	openEdit(t, m)
	if text := strings.Join(editOf(m).all(m, 100), "\n"); !strings.Contains(text, "あなたの案です (エージェントは直せません)") {
		t.Errorf("a user's proposal is not said so:\n%s", text)
	}
	pv.ProposedBy, pv.ProposerKind = "agent:cli", "agent"
	m = editModel(&fakeRewriter{pv: pv}, &fakeProposals{})
	openEdit(t, m)
	if text := strings.Join(editOf(m).all(m, 100), "\n"); strings.Contains(text, "エージェントは直せません") {
		t.Errorf("an agent's proposal is said to be the user's:\n%s", text)
	}
}

// y twice: the second press, while the first is being approved, does nothing; the
// approval is made once. After it, the screen is gone and y goes nowhere.
func TestAttackEditDoubleY(t *testing.T) {
	t.Parallel()
	pub := &fakeRewriter{pv: editPV()}
	m := editModel(pub, &fakeProposals{})
	openEdit(t, m)
	ev := editOf(m)
	first := ev.key(m, "y")
	if first == nil {
		t.Fatal("y made no command")
	}
	if second := ev.key(m, "y"); second != nil {
		second()
	}
	msg := first().(confirmDoneMsg)
	m.gotConfirmDone(msg)
	if len(pub.approved) != 1 {
		t.Fatalf("approved %d times", len(pub.approved))
	}
	if editOf(m) != nil {
		t.Error("the screen stayed after approving")
	}
	// Late press on the dropped screen's value: not busy any more, but nothing opens.
	if m.top() == view(ev) {
		t.Error("the dropped screen is on top")
	}
}

// A failed approval (changed since) tells so and reads again; the screen is dropped.
func TestAttackEditApproveFails(t *testing.T) {
	t.Parallel()
	m := editModel(&fakeRewriter{pv: editPV()}, &fakeProposals{})
	openEdit(t, m)
	m.gotConfirmDone(confirmDoneMsg{id: "c1", kind: readmodel.ScreenEdit, err: app.ErrChanged})
	if !m.isErr || !strings.Contains(m.status, "E で開き直してください") || editOf(m) != nil {
		t.Errorf("status = %q (err %v)", m.status, m.isErr)
	}
}

// E on a change whose rewrite is under way opens the list of what to send, to follow it, and
// so does a held or failed one (to approve it again there): never the input for a new one.
func TestAttackEditHeldOverview(t *testing.T) {
	t.Parallel()
	pub := &fakeRewriter{pv: editPV()}
	m := editModel(pub, &fakeProposals{})
	m.ov.Outbox = []readmodel.PublishOp{{Approval: string(outbox.ApprovalEdit), Kind: string(outbox.KindUpdatePR), State: "pending"}}
	if cmd := m.oview.key(m, "E"); cmd == nil || m.input != nil || m.status != tToSendReading.In(m.lang) {
		t.Errorf("E over a rewrite being sent: %v, input %v, %q", cmd != nil, m.input != nil, m.status)
	}
	for _, st := range []string{"held", "failed"} {
		m = editModel(pub, &fakeProposals{})
		m.ov.Outbox = []readmodel.PublishOp{{Approval: string(outbox.ApprovalEdit), Kind: string(outbox.KindUpdatePR), State: st}}
		if !m.stuck() {
			t.Fatalf("%s is not stuck", st)
		}
		if cmd := m.oview.key(m, "E"); cmd == nil || m.input != nil || m.status != tToSendReading.In(m.lang) {
			t.Errorf("E on a %s rewrite: %v, input %v, %q", st, cmd != nil, m.input != nil, m.status)
		}
		if k := m.overviewKeys(); !strings.Contains(k, "E 承認し直す") || strings.Contains(k, "S 承認し直す") {
			t.Errorf("%s keys = %q", st, k)
		}
	}
}

// E without Publish does nothing and does not panic.
func TestAttackEditNoPublish(t *testing.T) {
	t.Parallel()
	m := editModel(&fakeRewriter{}, &fakeProposals{})
	m.opt.Publish = nil
	if cmd := m.oview.key(m, "E"); cmd != nil {
		t.Error("a command without Publish")
	}
}

// The overview's line of the proposal is for a published change only, and shows nothing
// of GitHub's words that a terminal would act on.
func TestAttackEditLineClean(t *testing.T) {
	t.Parallel()
	m := editModel(&fakeRewriter{}, &fakeProposals{})
	m.ov.PREdit = &readmodel.PREditState{SetBody: true, Author: termsafe.TextOf("agent:\x1b]52;c;ZXZpbA==\x07x‮y"),
		AuthorKind: "agent", UpdatedAt: editAt, Stale: true}
	l := m.editLine(100)
	if !strings.Contains(l, "案の後に GitHub で変わりました") {
		t.Errorf("line = %q", l)
	}
	for _, bad := range []string{"\x1b", "\x07", "‮"} {
		if strings.Contains(l, bad) {
			t.Errorf("%q reached the line: %q", bad, l)
		}
	}
	m.ov.State = "open"
	if l := m.editLine(100); l != "" {
		t.Errorf("an open change shows the line: %q", l)
	}
	m.ov.State, m.ov.PREdit = "published", nil
	if l := m.editLine(100); l != "" {
		t.Errorf("no proposal, a line: %q", l)
	}
}

// When the screen did not open, GitHub's words as the sync copied them reach the screen
// clean, and so do the reasons.
func TestAttackEditBlockedCleanLines(t *testing.T) {
	t.Parallel()
	evil := "\x1b]52;c;ZXZpbA==\x07evil\x1b[2J‮txt"
	blocked := &app.EditBlockedError{Reasons: []string{evil}, Moved: true}
	m := editModel(&fakeRewriter{err: blocked}, &fakeProposals{})
	m.ov.Repo = "acme/api"
	m.ov.PR = &readmodel.PRState{External: true, Title: termsafe.TextOf(evil), Body: termsafe.TextOf("b\n" + evil)}
	m.ov.PREdit = &readmodel.PREditState{SetTitle: true, SetBody: true, Title: termsafe.TextOf(evil), Body: termsafe.TextOf("c\n" + evil),
		Author: termsafe.TextOf(evil), AuthorKind: "agent", UpdatedAt: editAt}
	openEdit(t, m)
	ev := editOf(m)
	if ev == nil || ev.blocked == nil {
		t.Fatalf("no blocked screen: %q", m.status)
	}
	text := ev.title(m) + "\n" + strings.Join(ev.all(m, 100), "\n") + "\n" + ev.keys(m)
	for _, bad := range []string{"\x1b", "\x07", "‮"} {
		if strings.Contains(text, stripSGR(bad, text)) && bad != "\x1b" {
			t.Errorf("%q reached the screen", bad)
		}
	}
	if strings.Contains(stripSGR("", text), "\x1b]") || strings.Contains(text, "\x1b[2J") {
		t.Errorf("an escape sequence reached the screen: %q", text)
	}
}

// stripSGR removes the colors the screen draws itself (ESC [ ... m), so that what is left
// of an ESC is not the drawing's.
func stripSGR(_, s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] == ';' || (s[j] >= '0' && s[j] <= '9')) {
				j++
			}
			if j < len(s) && s[j] == 'm' {
				i = j
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// The same on the screen that opened: GitHub's title, the proposal and the notes.
func TestAttackEditOpenCleanLines(t *testing.T) {
	t.Parallel()
	evil := "\x1b]8;;https://evil.example\x07link\x1b]8;;\x07 \x1b[2J‮txt"
	pv := editPV()
	pv.BeforeTitle, pv.AfterTitle, pv.SetTitle = termsafe.TextOf(evil), termsafe.TextOf("x"+evil), true
	pv.BeforeBody, pv.AfterBody = termsafe.TextOf(evil+"\nold"), termsafe.TextOf(evil+"\nnew")
	pv.ProposedBy, pv.Viewer = termsafe.TextOf(evil), termsafe.TextOf(evil)
	pv.Warnings = []termsafe.Text{termsafe.TextOf(evil)}
	pv.BodyDiff, pv.Added, pv.Removed = app.EditDiff(pv.BeforeBody.String(), pv.AfterBody.String())
	m := editModel(&fakeRewriter{pv: pv}, &fakeProposals{})
	openEdit(t, m)
	ev := editOf(m)
	if ev == nil {
		t.Fatalf("no screen: %q", m.status)
	}
	for _, full := range []bool{false, true} {
		ev.full = full
		text := stripSGR("", strings.Join(ev.all(m, 100), "\n")+ev.title(m))
		for _, bad := range []string{"\x1b", "\x07", "‮"} {
			if strings.Contains(text, bad) {
				t.Errorf("full=%v: %q reached the screen:\n%q", full, bad, text)
			}
		}
	}
}

// A proposal of the same text as GitHub (Unchanged, no proposal): y is refused and nothing
// is approved; and y while a read again is on its way waits.
func TestAttackEditYRefusals(t *testing.T) {
	t.Parallel()
	pv := editPV()
	pv.HasProposal, pv.SetBody, pv.Unchanged, pv.BodyDiff = false, false, true, nil
	pub := &fakeRewriter{pv: pv}
	m := editModel(pub, &fakeProposals{})
	openEdit(t, m)
	if cmd := editOf(m).key(m, "y"); cmd != nil {
		t.Error("y on an unchanged screen made a command")
	}
	if !m.isErr || len(pub.approved) != 0 {
		t.Errorf("status = %q, approved %d", m.status, len(pub.approved))
	}
	// x with no proposal discards nothing.
	if editOf(m).key(m, "x"); m.confirm != nil {
		t.Error("x asked to discard a proposal that is not there")
	}
}

// Two of x: the question's answer other than y leaves the proposal.
func TestAttackEditDiscardDeclined(t *testing.T) {
	t.Parallel()
	rv := &fakeProposals{}
	m := editModel(&fakeRewriter{pv: editPV()}, rv)
	openEdit(t, m)
	editOf(m).key(m, "x")
	if m.confirm == nil {
		t.Fatal("no question")
	}
	if cmd := m.confirmKey("n"); cmd != nil {
		cmd()
	}
	if len(rv.discarded) != 0 || editOf(m) == nil {
		t.Errorf("discarded %v", rv.discarded)
	}
}

// A late answer of a read for another change does not open a screen on this one.
func TestAttackEditPrepForOtherChange(t *testing.T) {
	t.Parallel()
	m := editModel(&fakeRewriter{pv: editPV()}, &fakeProposals{})
	m.gotConfirmRead(editPrep("other", editPV(), nil))
	if editOf(m) != nil {
		t.Error("a screen of another change opened")
	}
}

// Concurrent y from the key loop is not possible, but ApproveEdit may be called while a
// proposal is saved: whatever the order, the fake sees by == user only.
func TestAttackEditWritesAreTheUsers(t *testing.T) {
	t.Parallel()
	rv := &fakeProposals{}
	pub := &fakeRewriter{pv: editPV()}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m := editModel(pub, rv)
			openEdit(t, m)
			editOf(m).key(m, "e")
			m.input.setText("New title\n\nbody")
			if cmd := m.save(); cmd != nil {
				cmd()
			}
		}()
	}
	wg.Wait()
	for _, by := range rv.by {
		if by != me {
			t.Errorf("written by %v", by)
		}
	}
	if len(rv.by) != 8 {
		t.Errorf("%d writes", len(rv.by))
	}
}

// E → e → y on wire, with the fake GitHub: the proposal is the user's, the rewrite is
// sent once, however often y is pressed.
func TestAttackEditEndToEnd(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.publishedBefore(t)
	f.pulls.EditReview(1, func(d *fakegithub.ReviewData) { d.HeadOID = f.repo.OID("feat/x") })
	ctx := context.Background()
	if _, err := f.tui.Sync.SyncPR(ctx, me, f.change, app.SyncOptions{Force: true}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	body := "a.go の 3 行と 4 行を変える\nRefs: #9"
	if _, err := f.other.Review.UpdateDescription(ctx, agent, "", f.change, nil, &body); err != nil {
		t.Fatalf("propose: %v", err)
	}
	r := start(t, f.syncOptions())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("書き換えの案があります")
	r.key("E")
	r.waitFor("送るもの ─ octo/hello #1")
	r.waitFor("見ていない 1 件は送りません")
	r.waitFor("+ Refs: #9")
	// e: the user's own text over the agent's.
	r.key("e")
	r.waitFor("題と本文を直す")
	r.key("enter")
	r.typeText("User line.")
	r.key("ctrl+s")
	r.waitFor("+ User line.")
	r.waitFor("● あなた が書いた")
	r.waitFor("y 1 件を承認して送る") // (one's own words are read)
	r.yAgain()
	r.key("y")
	r.waitFor("1 件を送りました")
	r.settle() // the sending, and a second one if the second y made it
	ups := f.pulls.Updates()
	if len(ups) != 1 {
		t.Fatalf("updates = %+v", ups)
	}
	if ups[0].Title != nil || ups[0].Body == nil || !strings.Contains(*ups[0].Body, "User line.") ||
		!strings.Contains(*ups[0].Body, "Refs: #9") {
		t.Errorf("update = %+v", ups[0])
	}
	// The agent can no longer change the user's proposal's text (it was sent: gone), and
	// the change has no proposal left.
	ov, err := f.tui.Query.Overview(ctx, me, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if ov.PREdit != nil {
		t.Errorf("proposal after the send: %+v", ov.PREdit)
	}
	_ = review.StatePublished
}

// GitHub's title and body with control characters, copied after the proposal was made:
// the screen that does not open, and the input to write again, do not let them through.
func TestAttackEditGitHubControlChars(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.publishedBefore(t)
	f.pulls.EditReview(1, func(d *fakegithub.ReviewData) { d.HeadOID = f.repo.OID("feat/x") })
	ctx := context.Background()
	if _, err := f.tui.Sync.SyncPR(ctx, me, f.change, app.SyncOptions{Force: true}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	body := "agent's body"
	if _, err := f.other.Review.UpdateDescription(ctx, agent, "", f.change, nil, &body); err != nil {
		t.Fatalf("propose: %v", err)
	}
	f.pulls.SetText(1, "T \x1b]52;c;ZXZpbA==\x07 title‮gnp", "gh \x1b]8;;https://evil.example\x07link\x1b]8;;\x07 body\x1b[2J ‮x")
	if _, err := f.tui.Sync.SyncPR(ctx, me, f.change, app.SyncOptions{Force: true}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	r := start(t, f.syncOptions())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("書き換えの案があります")
	r.key("E")
	// A GitHub text with control characters is refused (to fix on GitHub), not shown.
	r.waitFor("画面に出せない文字")
	r.key("e")
	r.settle()
	if strings.Contains(r.screen(), "題と本文を直す") {
		t.Error("e opened the input over a text the screen cannot show")
	}
	for _, bad := range []string{"\x1b]52", "\x1b]8;", "\x1b[2J", "‮", "\x07"} {
		if strings.Contains(r.raw(), bad) {
			t.Errorf("%q reached the terminal", bad)
		}
	}
}
