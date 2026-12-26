package tui

import (
	"context"
	"strings"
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
			m := editModel(rv)
			agentEdit(m, tc.setTitle, tc.setBody)
			m.rewriteOnGitHub()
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
			m := editModel(rv)
			m.firstPREdit()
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

// E on a change whose rewrite is under way opens the list of what to send, to follow it, and
// so does a held or failed one (to approve it again there): never the input for a new one.
func TestAttackEditHeldOverview(t *testing.T) {
	t.Parallel()
	m := editModel(&fakeProposals{})
	m.ov.Outbox = []readmodel.PublishOp{{Approval: string(outbox.ApprovalEdit), Kind: string(outbox.KindUpdatePR), State: "pending"}}
	if cmd := m.oview.key(m, "E"); cmd == nil || m.input != nil || m.status != tToSendReading.In(m.lang) {
		t.Errorf("E over a rewrite being sent: %v, input %v, %q", cmd != nil, m.input != nil, m.status)
	}
	for _, st := range []string{"held", "failed"} {
		m = editModel(&fakeProposals{})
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
	m := editModel(&fakeProposals{})
	m.opt.Publish = nil
	if cmd := m.oview.key(m, "E"); cmd != nil {
		t.Error("a command without Publish")
	}
}

// The overview's line of the proposal is for a published change only, and shows nothing
// of GitHub's words that a terminal would act on.
func TestAttackEditLineClean(t *testing.T) {
	t.Parallel()
	m := editModel(&fakeProposals{})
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
