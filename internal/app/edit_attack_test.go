package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on rewriting a published change's pull request (#166, pr-edit stage b): what is
// sent is what the user approved, an answer lost is not sent twice, the writers, the other
// approvals, and the text GitHub hands out.

func (f *sendFix) updates() int { return f.hub.wrote("UpdatePullRequest") }

// proposeTitleAndBody makes a proposal of both fields.
func (f *sendFix) proposeTitleAndBody(t *testing.T, by actor.Actor, title, line string) string {
	t.Helper()
	b := review.CanonBody(f.ghBody()) + "\n" + line
	f.propose(t, by, &title, &b)
	return b
}

// ---- 1. what is approved is what is sent ----

// After the approval, what the proposal or GitHub says changes: nothing is sent.
func TestAttackEditApprovedThenChanged(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		do   func(t *testing.T, f *sendFix)
	}{
		{"proposal deleted", func(t *testing.T, f *sendFix) { f.exec(t, `DELETE FROM pr_edits`) }},
		{"proposal's writer changed", func(t *testing.T, f *sendFix) { f.exec(t, `UPDATE pr_edits SET created_by = 'user:tui'`) }},
		{"proposal's title changed", func(t *testing.T, f *sendFix) { f.exec(t, `UPDATE pr_edits SET title = 'Sneaky'`) }},
		{"proposal's body dropped", func(t *testing.T, f *sendFix) {
			f.exec(t, `UPDATE pr_edits SET body = NULL, seen_body = NULL, title = 'T2', seen_title = '`+strings.Repeat("a", 64)+`'`)
		}},
		{"payload's title swapped", func(t *testing.T, f *sendFix) {
			f.exec(t, `UPDATE outbox SET payload = replace(payload, 'Retitled', 'Hijacked') WHERE kind = 'update_pr'`)
		}},
		{"payload's number changed", func(t *testing.T, f *sendFix) {
			f.exec(t, `UPDATE outbox SET payload = replace(payload, '"number":1', '"number":2') WHERE kind = 'update_pr'`)
		}},
		{"payload's writer changed", func(t *testing.T, f *sendFix) {
			f.exec(t, `UPDATE outbox SET payload = replace(payload, 'agent:', 'user:') WHERE kind = 'update_pr'`)
		}},
		{"github's body moved (title also approved)", func(t *testing.T, f *sendFix) { f.setGH(f.ghTitle(), "someone else's body") }},
		{"github's title moved (body also approved)", func(t *testing.T, f *sendFix) { f.setGH("Their own title", f.ghBody()) }},
		{"github closed the pull request", func(t *testing.T, f *sendFix) {
			f.hub.edit(1, func(p *hubPR) { p.state = review.PRClosed })
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := editable(t)
			f.proposeTitleAndBody(t, pubAgent, "Retitled", "Refs: x")
			f.approveEdit(t)
			tc.do(t, f)
			title, body := f.ghTitle(), f.ghBody()
			f.send(t)
			if f.updates() != 0 {
				t.Fatalf("%d updates after the change: %s", f.updates(), f.hub.opsOf())
			}
			if s := f.editState(t); s != "held" {
				t.Errorf("state = %s, want held", s)
			}
			if f.ghTitle() != title || f.ghBody() != body {
				t.Errorf("GitHub's text was written: %q %q", f.ghTitle(), f.ghBody())
			}
			f.send(t)
			if f.updates() != 0 {
				t.Errorf("a held rewrite was sent by the next send")
			}
		})
	}
}

// A field the rewrite does not change is not sent, nor looked at: a title rewritten on
// GitHub meanwhile stays; a body rewritten on GitHub meanwhile stays.
func TestAttackEditOnlyTheApprovedField(t *testing.T) {
	t.Parallel()
	t.Run("body only", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		f.proposeAdding(t, pubAgent, "Refs: x")
		pv := f.approveEdit(t)
		f.setGH("Retitled on GitHub", f.ghBody())
		f.send(t)
		ups := f.hub.writesOf()
		var n int
		for _, w := range ups {
			if w.op == "UpdatePullRequest" {
				n++
				if w.event != "" {
					t.Errorf("the title was sent: %+v", w)
				}
			}
		}
		if n != 1 || f.ghTitle() != "Retitled on GitHub" || f.ghBody() != pv.AfterBody.String() || f.editState(t) != "done" {
			t.Fatalf("%d updates, title %q, state %s", n, f.ghTitle(), f.editState(t))
		}
	})
	t.Run("title only", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		title := "New title"
		f.propose(t, pubAgent, &title, nil)
		f.approveEdit(t)
		f.setGH(f.ghTitle(), "Body edited on GitHub meanwhile")
		f.send(t)
		for _, w := range f.hub.writesOf() {
			if w.op == "UpdatePullRequest" && w.body != "" {
				t.Errorf("the body was sent: %+v", w)
			}
		}
		if f.ghTitle() != title || f.ghBody() != "Body edited on GitHub meanwhile" || f.editState(t) != "done" {
			t.Fatalf("GitHub = %q %q, state %s", f.ghTitle(), f.ghBody(), f.editState(t))
		}
	})
	t.Run("title only, title moved", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		title := "New title"
		f.propose(t, pubAgent, &title, nil)
		f.approveEdit(t)
		f.setGH("Theirs", f.ghBody())
		f.send(t)
		if f.updates() != 0 || f.editState(t) != "held" || f.ghTitle() != "Theirs" {
			t.Fatalf("%d updates, state %s, title %q", f.updates(), f.editState(t), f.ghTitle())
		}
	})
}

// A screen read before the proposal was replaced is not approved: ApproveEdit compares
// every value with the store, and an agent's screen cannot be approved as the user's.
func TestAttackApproveEditWithStalePreview(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		do   func(t *testing.T, f *sendFix, pv *readmodel.EditPreview)
	}{
		{"proposal replaced", func(t *testing.T, f *sendFix, _ *readmodel.EditPreview) { f.proposeAdding(t, pubAgent, "other") }},
		{"proposal replaced by the user", func(t *testing.T, f *sendFix, _ *readmodel.EditPreview) { f.proposeAdding(t, pubUser, "other") }},
		{"proposal discarded", func(t *testing.T, f *sendFix, _ *readmodel.EditPreview) {
			if err := f.review.DiscardEdit(ctx, pubAgent, f.change); err != nil {
				t.Fatal(err)
			}
		}},
		{"after body forged", func(_ *testing.T, _ *sendFix, pv *readmodel.EditPreview) {
			pv.AfterBody = termsafe.TextOf(pv.AfterBody.String() + "\nForged")
		}},
		{"before body forged", func(_ *testing.T, _ *sendFix, pv *readmodel.EditPreview) {
			pv.BeforeBody = termsafe.TextOf(pv.BeforeBody.String() + " ")
		}},
		{"after title forged", func(_ *testing.T, _ *sendFix, pv *readmodel.EditPreview) {
			pv.AfterTitle = termsafe.TextOf(pv.AfterTitle.String() + "!")
		}},
		{"title switched on", func(_ *testing.T, _ *sendFix, pv *readmodel.EditPreview) { pv.SetTitle = true }},
		{"body switched off", func(_ *testing.T, _ *sendFix, pv *readmodel.EditPreview) { pv.SetBody = false }},
		{"writer forged", func(_ *testing.T, _ *sendFix, pv *readmodel.EditPreview) {
			pv.ProposedBy = termsafe.Text(actor.UserTUI)
		}},
		{"another pull request", func(_ *testing.T, _ *sendFix, pv *readmodel.EditPreview) { pv.PRNodeID = "PR_999" }},
		{"another number", func(_ *testing.T, _ *sendFix, pv *readmodel.EditPreview) { pv.Number = 2 }},
		{"another repository", func(_ *testing.T, _ *sendFix, pv *readmodel.EditPreview) { pv.Owner = "evil" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := editable(t)
			f.proposeAdding(t, pubAgent, "Refs: x")
			pv := f.prepareEdit(t)
			tc.do(t, f, &pv)
			if _, err := f.publish.ApproveEdit(ctx, pubUser, pv); err == nil {
				t.Fatalf("approved; ops: %s", f.rows(t))
			}
			if got := f.query1(t, `SELECT count(*) FROM outbox WHERE kind = 'update_pr'`); got != "0" {
				t.Errorf("%s update_pr rows were queued", got)
			}
		})
	}
	t.Run("no viewer", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		f.proposeAdding(t, pubAgent, "x")
		pv := f.prepareEdit(t)
		pv.ViewerID = ""
		if _, err := f.publish.ApproveEdit(ctx, pubUser, pv); err == nil {
			t.Fatal("approved without a viewer")
		}
	})
	t.Run("the writer of a preview is the store's", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		f.proposeAdding(t, pubUser, "mine")
		pv := f.prepareEdit(t)
		if pv.ProposerKind != "user" || pv.ProposedBy.String() != string(pubUser) {
			t.Fatalf("preview = %+v", pv)
		}
	})
}

// A title and a body together: when GitHub already has one of the two (the other is the
// before), a part only sent would be sent again over the rest: held, nothing sent.
func TestAttackEditBothFieldsOneAlreadyThere(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.proposeTitleAndBody(t, pubAgent, "Retitled", "Refs: x")
	f.approveEdit(t)
	before := f.ghBody()
	f.setGH("Retitled", before)
	f.send(t)
	if f.editState(t) != "held" || f.updates() != 0 || f.ghBody() != before {
		t.Fatalf("state %s, %d updates, body %q", f.editState(t), f.updates(), f.ghBody())
	}
}

// GitHub's body moves after the screen was read, but before the approval: the approval
// is queued (the screen has no way to read GitHub again) and the send holds it.
func TestAttackEditMovedBetweenScreenAndSend(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.proposeAdding(t, pubAgent, "Refs: x")
	pv := f.prepareEdit(t)
	f.setGH(f.ghTitle(), f.ghBody()+" +")
	if _, err := f.publish.ApproveEdit(context.Background(), pubUser, pv); err != nil {
		t.Fatal(err)
	}
	moved := f.ghBody()
	f.send(t)
	if f.updates() != 0 || f.editState(t) != "held" || f.ghBody() != moved {
		t.Fatalf("%d updates, state %s, body %q", f.updates(), f.editState(t), f.ghBody())
	}
}

// ---- 2. an answer lost is not sent twice ----

// A lost answer, then sends again and again: one update; GitHub rewritten by someone else
// meanwhile is held and not overwritten; GitHub put back to the before is sent once more.
func TestAttackEditLostAnswer(t *testing.T) {
	t.Parallel()
	t.Run("sends again and again", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		f.proposeTitleAndBody(t, pubAgent, "Retitled", "x")
		pv := f.approveEdit(t)
		f.hub.cutAfter("UpdatePullRequest", 1)
		f.send(t)
		for range 4 {
			f.reopen(t)
			f.send(t)
		}
		if f.updates() != 1 || f.editState(t) != "done" || f.ghBody() != pv.AfterBody.String() || f.ghTitle() != "Retitled" {
			t.Fatalf("%d updates, state %s", f.updates(), f.editState(t))
		}
		if f.proposals(t) != "0" {
			t.Errorf("the proposal sent is still there")
		}
	})
	t.Run("someone else rewrote it", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		f.proposeAdding(t, pubAgent, "x")
		f.approveEdit(t)
		f.hub.cutAfter("UpdatePullRequest", 1)
		f.send(t)
		f.setGH(f.ghTitle(), "theirs")
		f.reopen(t)
		f.send(t)
		if f.updates() != 1 || f.editState(t) != "held" || f.ghBody() != "theirs" {
			t.Fatalf("%d updates, state %s, body %q", f.updates(), f.editState(t), f.ghBody())
		}
	})
	t.Run("put back to the before", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		before := f.ghBody()
		f.proposeAdding(t, pubAgent, "x")
		pv := f.approveEdit(t)
		f.hub.cutAfter("UpdatePullRequest", 1)
		f.send(t)
		f.setGH(f.ghTitle(), before)
		f.reopen(t)
		f.send(t)
		if f.updates() != 2 || f.editState(t) != "done" || f.ghBody() != pv.AfterBody.String() {
			t.Fatalf("%d updates, state %s", f.updates(), f.editState(t))
		}
	})
	t.Run("the read again fails", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		f.proposeAdding(t, pubAgent, "x")
		pv := f.approveEdit(t)
		f.hub.cutAfter("UpdatePullRequest", 1)
		f.send(t)
		f.hub.failRead("PullRequestText", &outbox.Report{Outcome: outbox.Unsure, Message: saidUnsure})
		for range 3 {
			f.reopen(t)
			f.send(t)
		}
		if f.updates() != 1 {
			t.Fatalf("%d updates while GitHub could not be read", f.updates())
		}
		f.hub.failRead("PullRequestText", nil)
		f.reopen(t)
		f.send(t)
		if f.updates() != 1 || f.editState(t) != "done" || f.ghBody() != pv.AfterBody.String() {
			t.Fatalf("%d updates, state %s", f.updates(), f.editState(t))
		}
	})
	t.Run("the answer lost twice", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		before := f.ghBody()
		f.proposeAdding(t, pubAgent, "x")
		f.approveEdit(t)
		f.hub.cutAfter("UpdatePullRequest", 2)
		f.send(t)
		f.setGH(f.ghTitle(), before)
		f.reopen(t)
		f.send(t)
		f.reopen(t)
		f.send(t)
		f.reopen(t)
		f.send(t)
		if f.updates() > 2 || f.editState(t) != "done" {
			t.Fatalf("%d updates, state %s", f.updates(), f.editState(t))
		}
	})
}

// A refused update is failed, the proposal stays, and approving again sends once.
func TestAttackEditFailedThenApprovedAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	f.proposeAdding(t, pubAgent, "x")
	f.approveEdit(t)
	f.hub.fail("UpdatePullRequest", &outbox.Report{Outcome: outbox.Refused, Message: "GitHub said no"})
	f.send(t)
	if f.editState(t) != "failed" || f.proposals(t) != "1" {
		t.Fatalf("state %s, proposals %s", f.editState(t), f.proposals(t))
	}
	f.hub.fail("UpdatePullRequest", nil)
	// A failed rewrite stops the other screens, even with again.
	for _, again := range []bool{false, true} {
		if _, err := f.publish.PrepareRespond(ctx, pubUser, f.change, again); err == nil {
			t.Errorf("respond opened with again=%v", again)
		}
	}
	if _, err := f.publish.PrepareMerge(ctx, pubUser, f.change); err == nil {
		t.Errorf("merge opened")
	}
	if f.editState(t) != "failed" || f.proposals(t) != "1" {
		t.Fatalf("the failed rewrite or its proposal was taken: %s %s", f.editState(t), f.proposals(t))
	}
	pv := f.prepareEdit(t)
	if !pv.Reapprove || len(pv.Warnings) == 0 {
		t.Errorf("the screen does not say it approves again: %+v", pv)
	}
	if _, err := f.publish.ApproveEdit(ctx, pubUser, pv); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if f.updates() != 2 || f.ghBody() != pv.AfterBody.String() {
		t.Fatalf("%d updates (the refused one counts)", f.updates())
	}
	f.send(t)
	if f.updates() != 2 {
		t.Errorf("sent again: %d", f.updates())
	}
}

// ---- 3. writers ----

func TestAttackEditWriters(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("another agent replaces an agent's", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		f.proposeAdding(t, pubAgent, "a")
		f.proposeAdding(t, pubMCP, "b")
		if got := f.query1(t, `SELECT created_by FROM pr_edits`); got != string(pubMCP) {
			t.Errorf("writer = %s", got)
		}
	})
	t.Run("the user takes over an agent's, the agent cannot take back", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		f.proposeAdding(t, pubAgent, "a")
		f.proposeAdding(t, pubUser, "mine")
		title := "agent's title"
		for _, by := range []actor.Actor{pubAgent, pubMCP} {
			if _, err := f.review.UpdateDescription(ctx, by, "", f.change, &title, nil); !errors.Is(err, review.ErrEditByUser) {
				t.Errorf("%s replaced: %v", by, err)
			}
			if err := f.review.DiscardEdit(ctx, by, f.change); !errors.Is(err, review.ErrEditByUser) {
				t.Errorf("%s discarded: %v", by, err)
			}
		}
		if got := f.query1(t, `SELECT created_by || ':' || coalesce(title, '-') FROM pr_edits`); got != string(pubUser)+":-" {
			t.Errorf("the user's proposal = %q", got)
		}
	})
	t.Run("an agent cannot approve or open the screen", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		f.proposeAdding(t, pubAgent, "a")
		pv := f.prepareEdit(t)
		for _, by := range []actor.Actor{pubAgent, pubMCP} {
			if _, err := f.publish.PrepareEdit(ctx, by, f.change); err == nil {
				t.Errorf("%s prepared", by)
			}
			if _, err := f.publish.ApproveEdit(ctx, by, pv); err == nil {
				t.Errorf("%s approved", by)
			}
		}
		if _, err := f.publish.ApproveEdit(ctx, actor.UserWeb, pv); !errors.Is(err, ErrWebApproveNeedsProof) {
			t.Errorf("user:web approved without a proof: %v", err)
		}
		if f.editState(t) != "" {
			t.Errorf("an approval was queued: %s", f.editState(t))
		}
	})
	t.Run("discard", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		if err := f.review.DiscardEdit(ctx, pubAgent, f.change); err != nil {
			t.Errorf("discarding nothing = %v", err)
		}
		f.proposeAdding(t, pubAgent, "a")
		if err := f.review.DiscardEdit(ctx, pubAgent, f.change); err != nil || f.proposals(t) != "0" {
			t.Errorf("discard = %v (%s)", err, f.proposals(t))
		}
	})
	t.Run("discard before the pull request is opened", func(t *testing.T) {
		t.Parallel()
		f := newSendFix(t)
		if err := f.review.DiscardEdit(ctx, pubAgent, f.change); err == nil {
			t.Error("discarded on a change not published")
		}
	})
	t.Run("the proposal of a change not published is the change's own", func(t *testing.T) {
		t.Parallel()
		f := newSendFix(t)
		title := "Better"
		if _, err := f.review.UpdateDescription(ctx, pubAgent, "", f.change, &title, nil); err != nil {
			t.Fatal(err)
		}
		if f.proposals(t) != "0" || f.query1(t, `SELECT title FROM changes`) != title {
			t.Errorf("proposals %s, title %s", f.proposals(t), f.query1(t, `SELECT title FROM changes`))
		}
	})
	t.Run("a proposal with a marker, a bidi or an escape", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		marker := review.OwnMarkers(f.ghBody())[0]
		b := "text\n" + strings.Replace(marker, "yugao:op=", "yugao:op=", 1) + "\n<!-- yugao : op = FORGED -->"
		f.propose(t, pubAgent, nil, &b)
		pv := f.prepareEdit(t)
		if got := review.OwnMarkers(pv.AfterBody.String()); len(got) != 1 || got[0] != marker {
			t.Errorf("markers in the after = %v, want only %s", got, marker)
		}
		if strings.Contains(strings.ToLower(pv.AfterBody.String()), "forged") {
			t.Errorf("a forged marker is in the after: %q", pv.AfterBody.String())
		}
		for _, bad := range []string{"a ‮ b", "a \x1b[31m b", "a \u0085 b", "a \U000e0041 b", "a \r b"} {
			if _, err := f.review.UpdateDescription(ctx, pubAgent, "", f.change, nil, &bad); err == nil {
				// A proposal accepted must at least be shown by the screen.
				if _, err := f.publish.PrepareEdit(ctx, pubUser, f.change); err != nil {
					t.Errorf("%q accepted but its screen does not open: %v", bad, err)
				}
			}
			bad := bad
			if _, err := f.review.UpdateDescription(ctx, pubAgent, "", f.change, &bad, nil); err == nil {
				t.Errorf("title %q accepted", bad)
			}
		}
	})
}

// ---- 4. the other approvals ----

func edOp(approval string, kind outbox.ApprovalKind, st outbox.State) outbox.Op {
	return outbox.Op{ID: "op_" + approval, ApprovalID: approval, ApprovalKind: kind, State: st}
}

// againOf looks at the approvals of its kind only; editOps and canRespond keep a rewrite
// not finished from being discarded by another approval.
func TestAttackAgainByKind(t *testing.T) {
	t.Parallel()
	R, E := outbox.ApprovalRespond, outbox.ApprovalEdit
	for _, tc := range []struct {
		name         string
		ops          []outbox.Op
		respond, edt bool
	}{
		{"nothing", nil, false, false},
		{"respond held", []outbox.Op{edOp("a1", R, outbox.Held)}, true, false},
		{"edit held", []outbox.Op{edOp("a1", E, outbox.Held)}, false, true},
		{"edit failed", []outbox.Op{edOp("a1", E, outbox.Failed)}, false, true},
		{"edit pending", []outbox.Op{edOp("a1", E, outbox.Pending)}, false, false},
		{"respond held, edit done", []outbox.Op{edOp("a1", R, outbox.Held), edOp("a2", E, outbox.Done)}, true, false},
		{"edit held, respond done", []outbox.Op{edOp("a1", E, outbox.Held), edOp("a2", R, outbox.Done)}, false, true},
		{"both held", []outbox.Op{edOp("a1", E, outbox.Held), edOp("a2", R, outbox.Held)}, true, true},
		{"edit held then approved again and done", []outbox.Op{edOp("a1", E, outbox.Held), edOp("a2", E, outbox.Done)}, false, false},
		{"respond held, later respond done", []outbox.Op{edOp("a1", R, outbox.Held), edOp("a2", R, outbox.Done)}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := opsStateOf(tc.ops)
			if got := againOf(s, outbox.ApprovalRespond); got != tc.respond {
				t.Errorf("againOf(respond) = %v, want %v", got, tc.respond)
			}
			if got := againOf(s, outbox.ApprovalEdit); got != tc.edt {
				t.Errorf("againOf(edit) = %v, want %v", got, tc.edt)
			}
			var held, last string
			for _, o := range latestOf(s, readmodel.ScreenEdit) {
				held += o.ApprovalID
			}
			for _, o := range latestOf(s, readmodel.ScreenRespond) {
				last += o.ApprovalID
			}
			if tc.name == "edit held, respond done" && (held != "a1" || last != "a2") {
				t.Errorf("latestOf: edit %q respond %q", held, last)
			}
			if tc.name == "respond held, edit done" && (held != "a2" || last != "a1") {
				t.Errorf("latestOf: edit %q respond %q", held, last)
			}
		})
	}
}

// A rewrite held or failed is never discarded by another approval, whatever again says;
// a rewrite being sent stops it too; with no rewrite stuck, again works as it did.
func TestAttackCanRespondWithRewrites(t *testing.T) {
	t.Parallel()
	c := review.Change{ID: "chg_1", State: review.StatePublished, Turn: review.TurnUser}
	E := outbox.ApprovalEdit
	for _, tc := range []struct {
		name  string
		ops   []outbox.Op
		again bool
		ok    bool
	}{
		{"edit held, again", []outbox.Op{edOp("a1", E, outbox.Held)}, true, false},
		{"edit held, not again", []outbox.Op{edOp("a1", E, outbox.Held)}, false, false},
		{"edit failed, again", []outbox.Op{edOp("a1", E, outbox.Failed)}, true, false},
		{"edit pending, again", []outbox.Op{edOp("a1", E, outbox.Pending)}, true, false},
		{"edit sending, again", []outbox.Op{edOp("a1", E, outbox.Sending)}, true, false},
		{"edit held and respond held, again", []outbox.Op{edOp("a1", outbox.ApprovalRespond, outbox.Held), edOp("a2", E, outbox.Held)}, true, false},
		{"edit done, respond held, again", []outbox.Op{edOp("a1", outbox.ApprovalRespond, outbox.Held), edOp("a2", E, outbox.Done)}, true, true},
		{"edit done", []outbox.Op{edOp("a1", E, outbox.Done)}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := canRespond(c, opsStateOf(tc.ops), tc.again)
			if (err == nil) != tc.ok {
				t.Fatalf("canRespond = %v, want ok=%v", err, tc.ok)
			}
			if err != nil && !errors.Is(err, ErrUnfinished) {
				t.Errorf("err = %v, want ErrUnfinished", err)
			}
		})
	}
}

// Another approval not finished stops the rewrite's screen; a rewrite being sent stops
// the proposal and the screen.
func TestAttackEditScreenWithOtherOps(t *testing.T) {
	t.Parallel()
	c := review.Change{ID: "chg_1", State: review.StatePublished}
	m := review.RepoMeta{Owner: "octo", Name: "hello"}
	e := &review.PREdit{Body: ptr("b"), SeenBody: review.TextDigest("a"), CreatedBy: actor.AgentCLI}
	for _, tc := range []struct {
		name string
		ops  []outbox.Op
		ok   bool
	}{
		{"none", nil, true},
		{"respond held", []outbox.Op{edOp("a1", outbox.ApprovalRespond, outbox.Held)}, false},
		{"respond pending", []outbox.Op{edOp("a1", outbox.ApprovalRespond, outbox.Pending)}, false},
		{"merge failed", []outbox.Op{edOp("a1", outbox.ApprovalMerge, outbox.Failed)}, false},
		{"edit pending", []outbox.Op{edOp("a1", outbox.ApprovalEdit, outbox.Pending)}, false},
		{"edit held", []outbox.Op{edOp("a1", outbox.ApprovalEdit, outbox.Held)}, true},
		{"respond done", []outbox.Op{edOp("a1", outbox.ApprovalRespond, outbox.Done)}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := editPreview(c, m, opsStateOf(tc.ops), e, nil, "T", "a", time.Now())
			if (err == nil) != tc.ok {
				t.Fatalf("editPreview = %v, want ok=%v", err, tc.ok)
			}
			if err != nil {
				var be *EditBlockedError
				if !errors.As(err, &be) || len(be.Reasons) == 0 || be.Moved {
					t.Errorf("err = %#v", err)
				}
			}
		})
	}
}

func ptr(s string) *string { return &s }

// ---- 6. the text GitHub hands out ----

// Characters the screen cannot show, a line's end of "\r", and sizes, on the screen's
// own judgement (no proposal, and a proposal made on a copy).
func TestAttackEditGitHubText(t *testing.T) {
	t.Parallel()
	c := review.Change{ID: "chg_1", State: review.StatePublished}
	m := review.RepoMeta{Owner: "octo", Name: "hello"}
	body := ptr("new body")
	proposalOn := func(oldBody string) *review.PREdit {
		return &review.PREdit{Body: body, SeenBody: review.TextDigest(oldBody), CreatedBy: actor.AgentCLI}
	}
	for _, tc := range []struct {
		name         string
		title, body  string
		edit         *review.PREdit
		wantReason   string
		wantMoved    bool
		wantNoReason bool
	}{
		{name: "plain", title: "T", body: "b", edit: proposalOn("b"), wantNoReason: true},
		{name: "crlf is a line's end", title: "T", body: "a\r\nb", edit: proposalOn("a\nb"), wantNoReason: true},
		{name: "lone cr", title: "T", body: "a\rb", wantReason: "U+000D"},
		{name: "escape in the title", title: "T\x1b[2J", body: "b", wantReason: "U+001B"},
		{name: "bidi in the body", title: "T", body: "a‮b", edit: proposalOn("a‮b"), wantReason: "U+202E"},
		{name: "tag character", title: "T", body: "a\U000e0041b", wantReason: "U+E0041"},
		{name: "nul", title: "T", body: "a\x00b", wantReason: "U+0000"},
		{name: "invalid utf-8", title: "T", body: "a\xffb", wantReason: "U+FFFD"},
		{name: "del", title: "T", body: "a\x7fb", wantReason: "U+007F"},
		{name: "c1", title: "T", body: "a\u009bb", wantReason: "U+009B"},
		{name: "moved", title: "T", body: "changed", edit: proposalOn("old"), wantMoved: true, wantReason: "本文"},
		{name: "unsafe and moved", title: "T", body: "a‮b", edit: proposalOn("old"), wantReason: "U+202E"},
		{name: "too large to have been read", title: "T", body: strings.Repeat("x", review.MaxImportedBody+1),
			edit: proposalOn(strings.Repeat("x", review.MaxImportedBody+1)), wantReason: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pv, err := editPreview(c, m, opsStateOf(nil), tc.edit, nil, tc.title, tc.body, time.Now())
			if tc.wantNoReason {
				if err != nil {
					t.Fatalf("blocked: %v", err)
				}
				if strings.ContainsAny(pv.BeforeBody.String(), "\r") || strings.ContainsAny(pv.AfterBody.String(), "\r") {
					t.Errorf("a \\r is shown: %q", pv.BeforeBody.String())
				}
				return
			}
			var be *EditBlockedError
			if !errors.As(err, &be) {
				t.Fatalf("editPreview = %v (%+v), want it blocked", err, pv)
			}
			joined := strings.Join(be.Reasons, " / ")
			if !strings.Contains(joined, tc.wantReason) {
				t.Errorf("reasons = %q, want %q", joined, tc.wantReason)
			}
			if be.Moved != tc.wantMoved {
				t.Errorf("Moved = %v, want %v (%s)", be.Moved, tc.wantMoved, joined)
			}
			// The text itself is never in the reason: only the character's name.
			if strings.ContainsAny(joined, "\x1b‮\x00") {
				t.Errorf("the reason carries the character: %q", joined)
			}
		})
	}
}

// The screen's lines are made safe, and a very large body does not make the diff take
// time or memory without a bound.
func TestAttackEditDiffBounds(t *testing.T) {
	t.Parallel()
	before := strings.Repeat("line\n", 20000) + "end"
	after := strings.Repeat("LINE\n", 20000) + "end"
	start := time.Now()
	out, added, removed := lineDiff(before, after)
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("the diff took %v", d)
	}
	if added != 20000 || removed != 20000 || len(out) != 40001 {
		t.Errorf("added %d, removed %d, lines %d", added, removed, len(out))
	}
	// A proposal that is the same text: no lines changed.
	_, added, removed = lineDiff("a\nb", "a\nb")
	if added != 0 || removed != 0 {
		t.Errorf("same text: %d %d", added, removed)
	}
	// A body emptied, and one made from nothing.
	if _, a, r := lineDiff("a\nb\nc", ""); r != 3 || a != 1 {
		t.Errorf("emptied: +%d -%d", a, r)
	}
	if _, a, r := lineDiff("", "a"); a != 1 || r != 1 {
		t.Errorf("filled: +%d -%d", a, r)
	}
}
