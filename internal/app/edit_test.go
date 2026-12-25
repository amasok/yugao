package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Rewriting a published change's pull request's title and body (#166,
// openspec/changes/archive/2026-12-15-pr-edit design.md 3〜6 章, design-ui.md 8 章「案を置く」「画面」「送り出し」
// 「書き手」) on the hub's fake GitHub and the real store.

// editable is a published change whose pull request's title and body were synced.
func editable(t *testing.T) *sendFix {
	t.Helper()
	f := newSendFix(t)
	f.published(t)
	f.syncPR(t)
	return f
}

// ghBody is the pull request's body on the fake GitHub.
func (f *sendFix) ghBody() string {
	f.hub.hmu.Lock()
	defer f.hub.hmu.Unlock()
	return f.hub.byNumber(1).body
}

func (f *sendFix) ghTitle() string {
	f.hub.hmu.Lock()
	defer f.hub.hmu.Unlock()
	return f.hub.byNumber(1).title
}

func (f *sendFix) setGH(title, body string) {
	f.hub.edit(1, func(p *hubPR) { p.title, p.body = title, body })
}

// propose puts a proposal as by.
func (f *sendFix) propose(t *testing.T, by actor.Actor, title, body *string) {
	t.Helper()
	if _, err := f.review.UpdateDescription(context.Background(), by, "", f.change, title, body); err != nil {
		t.Fatalf("propose: %v", err)
	}
}

// proposeAdding proposes the body on GitHub (without yugao's marker) with line added.
func (f *sendFix) proposeAdding(t *testing.T, by actor.Actor, line string) string {
	t.Helper()
	b := review.CanonBody(f.ghBody()) + "\n" + line
	f.propose(t, by, nil, &b)
	return b
}

func (f *sendFix) prepareEdit(t *testing.T) readmodel.EditPreview {
	t.Helper()
	pv, err := f.publish.PrepareEdit(context.Background(), pubUser, f.change)
	if err != nil {
		t.Fatalf("prepare edit: %v", err)
	}
	return pv
}

func (f *sendFix) approveEdit(t *testing.T) readmodel.EditPreview {
	t.Helper()
	pv := f.prepareEdit(t)
	if _, err := f.publish.ApproveEdit(context.Background(), pubUser, pv); err != nil {
		t.Fatalf("approve edit: %v", err)
	}
	return pv
}

func (f *sendFix) editBlocked(t *testing.T) *EditBlockedError {
	t.Helper()
	_, err := f.publish.PrepareEdit(context.Background(), pubUser, f.change)
	var be *EditBlockedError
	if !errors.As(err, &be) {
		t.Fatalf("prepare edit = %v, want it blocked", err)
	}
	return be
}

func (f *sendFix) proposals(t *testing.T) string {
	t.Helper()
	return f.query1(t, `SELECT count(*) FROM pr_edits`)
}

func (f *sendFix) editState(t *testing.T) string {
	t.Helper()
	return f.query1(t, `SELECT coalesce(group_concat(state, ','), '') FROM outbox WHERE kind = 'update_pr'`)
}

// A proposal is put without anything sent; the screen shows the one line added, with the
// marker carried over; the user's approval sends one updatePullRequest with the body
// proposed and the marker at its end; the proposal goes and the copy is GitHub's answer,
// so that the next proposal, put at once, opens (spec pr-sync「書き換えを送ったあとに続けて
// 案を置く」).
func TestEditRoundTrip(t *testing.T) {
	t.Parallel()
	f := editable(t)
	before := f.ghBody()
	marker := review.OwnMarkers(before)
	if len(marker) != 1 {
		t.Fatalf("the body made has no marker: %q", before)
	}
	f.proposeAdding(t, pubAgent, "Refs: https://example.com/1")
	if f.hub.wrote("UpdatePullRequest") != 0 || f.proposals(t) != "1" {
		t.Fatalf("proposing wrote %s, proposals %s", f.hub.opsOf(), f.proposals(t))
	}
	if got := f.query1(t, `SELECT body FROM changes`); strings.Contains(got, "Refs:") {
		t.Fatalf("the change's body was changed: %q", got)
	}
	pv := f.prepareEdit(t)
	if !pv.SetBody || pv.SetTitle || pv.Added != 1 || pv.Removed != 0 || pv.Markers != 1 || pv.ProposedBy.String() != string(pubAgent) ||
		pv.ProposerKind != "agent" || pv.Unchanged || !strings.HasSuffix(pv.AfterBody.String(), marker[0]) {
		t.Fatalf("preview = %+v", pv)
	}
	if _, err := f.publish.ApproveEdit(context.Background(), pubAgent, pv); !errors.Is(err, actor.ErrUserOnly) {
		t.Fatalf("an agent approved: %v", err)
	}
	if _, err := f.publish.ApproveEdit(context.Background(), pubUser, pv); err != nil {
		t.Fatal(err)
	}
	res := f.send(t)
	if len(res.Edited) != 1 || res.Stopped != "" {
		t.Fatalf("send = %+v (%s)", res, f.editState(t))
	}
	if n := f.hub.wrote("UpdatePullRequest"); n != 1 {
		t.Fatalf("%d updates", n)
	}
	if got := f.ghBody(); got != pv.AfterBody.String() || !strings.Contains(got, "Refs: https://example.com/1") {
		t.Fatalf("GitHub's body = %q", got)
	}
	if _, ok := outbox.MarkerAtEnd(f.ghBody()); !ok {
		t.Errorf("the marker is not at the end: %q", f.ghBody())
	}
	if f.proposals(t) != "0" {
		t.Errorf("the proposal sent is still there")
	}
	if got := f.query1(t, `SELECT body FROM pr_snapshots`); got != f.ghBody() {
		t.Errorf("the copy = %q, want GitHub's answer", got)
	}
	f.send(t)
	if n := f.hub.wrote("UpdatePullRequest"); n != 1 {
		t.Errorf("%d updates after a second send", n)
	}
	// The next proposal at once, without a sync: made on the answer, it opens.
	f.proposeAdding(t, pubAgent, "Refs: https://example.com/2")
	pv = f.prepareEdit(t)
	if pv.Added != 1 || pv.Removed != 0 {
		t.Fatalf("the next preview = %+v", pv)
	}
}

// The title alone: only it is sent.
func TestEditTitleOnly(t *testing.T) {
	t.Parallel()
	f := editable(t)
	body := f.ghBody()
	title := "A new title"
	f.propose(t, pubMCP, &title, nil)
	pv := f.approveEdit(t)
	if !pv.SetTitle || pv.SetBody || pv.BeforeTitle.String() == title {
		t.Fatalf("preview = %+v", pv)
	}
	f.send(t)
	if f.ghTitle() != title || f.ghBody() != body {
		t.Fatalf("GitHub = %q %q", f.ghTitle(), f.ghBody())
	}
	for _, w := range f.hub.writesOf() {
		if w.op == "UpdatePullRequest" && w.body != "" {
			t.Errorf("the body was sent: %+v", w)
		}
	}
}

// A title's rewrite opens on a pull request whose body is over the bytes a body sent may
// have (GitHub counts characters): the body is not sent, so it is not bounded.
func TestEditTitleOnlyOnALargeBody(t *testing.T) {
	t.Parallel()
	f := editable(t)
	large := strings.Repeat("あ", 70000/3) + "\n" + f.ghBody()
	f.setGH(f.ghTitle(), large)
	f.syncPR(t)
	title := "A new title"
	f.propose(t, pubMCP, &title, nil)
	pv := f.approveEdit(t)
	if !pv.SetTitle || pv.SetBody {
		t.Fatalf("preview = %+v", pv)
	}
	f.send(t)
	if f.ghTitle() != title || f.ghBody() != large {
		t.Fatalf("GitHub's title %q, body of %d bytes", f.ghTitle(), len(f.ghBody()))
	}
}

// The screen does not open when GitHub's body changed after the proposal was made, nor
// when it has a character the screen cannot show; "\r\n" is "\n".
func TestEditScreenConditions(t *testing.T) {
	t.Parallel()
	t.Run("moved", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		f.proposeAdding(t, pubAgent, "x")
		f.setGH(f.ghTitle(), f.ghBody()+"\nedited on GitHub")
		be := f.editBlocked(t)
		if !be.Moved || len(be.Reasons) != 1 || !strings.Contains(be.Reasons[0], "本文が変わりました") {
			t.Fatalf("blocked = %+v", be)
		}
		if f.proposals(t) != "1" {
			t.Errorf("the proposal was taken away")
		}
	})
	t.Run("unsafe", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		f.setGH(f.ghTitle(), "evil ‮ text")
		be := f.editBlocked(t)
		if be.Moved || !strings.Contains(strings.Join(be.Reasons, " "), "U+202E") {
			t.Fatalf("blocked = %+v", be)
		}
	})
	t.Run("crlf", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		f.setGH(f.ghTitle(), "line 1\r\nline 2")
		f.syncPR(t)
		b := "line 1\r\nline 2\r\nline 3"
		f.propose(t, pubAgent, nil, &b)
		pv := f.prepareEdit(t)
		if !pv.CRLF || pv.BeforeBody.String() != "line 1\nline 2" || pv.AfterBody.String() != "line 1\nline 2\nline 3" || pv.Added != 1 {
			t.Fatalf("preview = %+v", pv)
		}
	})
	t.Run("no proposal", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		pv := f.prepareEdit(t)
		if !pv.Unchanged || pv.HasProposal {
			t.Fatalf("preview = %+v", pv)
		}
		if _, err := f.publish.ApproveEdit(context.Background(), pubUser, pv); !errors.Is(err, outbox.ErrEditUnchanged) {
			t.Fatalf("approving nothing = %v", err)
		}
	})
}

// Approved, then GitHub's body changed: not sent, held.
func TestEditHeldWhenGitHubMoved(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.proposeAdding(t, pubAgent, "x")
	f.approveEdit(t)
	f.setGH(f.ghTitle(), "someone else's")
	f.send(t)
	if f.hub.wrote("UpdatePullRequest") != 0 || f.editState(t) != "held" || f.ghBody() != "someone else's" {
		t.Fatalf("state %s, GitHub %q", f.editState(t), f.ghBody())
	}
	// A held rewrite stops the screen to respond (even approving again) and to merge.
	if _, err := f.publish.PrepareRespond(context.Background(), pubUser, f.change, true); !errors.Is(err, ErrUnfinished) {
		t.Errorf("respond = %v", err)
	}
	if f.editState(t) != "held" {
		t.Errorf("the held rewrite = %s", f.editState(t))
	}
	if _, err := f.publish.PrepareMerge(context.Background(), pubUser, f.change); err == nil {
		t.Errorf("merge opened")
	}
}

// What the store holds, written after the approval: the payload's after (its signature
// does not match) or the proposal (not the one approved) holds it, nothing sent.
func TestEditHeldWhenStoreWritten(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, q string }{
		{"payload", `UPDATE outbox SET payload = replace(payload, 'Refs: x', 'Refs: y') WHERE kind = 'update_pr'`},
		{"proposal", `UPDATE pr_edits SET body = replace(body, 'Refs: x', 'Refs: y')`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := editable(t)
			f.proposeAdding(t, pubAgent, "Refs: x")
			f.approveEdit(t)
			f.exec(t, tc.q)
			f.send(t)
			if f.hub.wrote("UpdatePullRequest") != 0 || f.editState(t) != "held" {
				t.Fatalf("state %s, writes %s", f.editState(t), f.hub.opsOf())
			}
		})
	}
}

// An answer lost: left sending, then read again — the after is there, so it is done
// without a second update.
func TestEditLostAnswerNotSentTwice(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.proposeAdding(t, pubAgent, "x")
	pv := f.approveEdit(t)
	f.hub.cutAfter("UpdatePullRequest", 1)
	f.send(t)
	// Unsure: left to be looked for (pending, to verify), not done nor held.
	if s := f.editState(t); s != "pending" && s != "sending" {
		t.Fatalf("state = %s", s)
	}
	f.reopen(t)
	f.send(t)
	if n := f.hub.wrote("UpdatePullRequest"); n != 1 || f.editState(t) != "done" || f.ghBody() != pv.AfterBody.String() {
		t.Fatalf("%d updates, state %s", n, f.editState(t))
	}
}

// Not reached (GitHub still has the before when read again): sent once more.
func TestEditNotReachedSentAgain(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.proposeAdding(t, pubAgent, "x")
	pv := f.approveEdit(t)
	f.hub.fail("UpdatePullRequest", &outbox.Report{Outcome: outbox.Unsure, Message: saidUnsure})
	f.send(t)
	f.hub.fail("UpdatePullRequest", nil)
	f.reopen(t)
	f.send(t)
	if n := f.hub.wrote("UpdatePullRequest"); n != 2 || f.editState(t) != "done" || f.ghBody() != pv.AfterBody.String() {
		t.Fatalf("%d updates, state %s", n, f.editState(t))
	}
}

// The proposal's refusals (design.md 3.2): before the copy, while a rewrite is sent; an
// agent does not replace or discard the user's; a discard while sending is refused and the
// approved rewrite goes.
func TestEditProposalRules(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("not read", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		f.exec(t, `UPDATE pr_snapshots SET text_read = 0`)
		b := "x"
		if _, err := f.review.UpdateDescription(ctx, pubAgent, "", f.change, nil, &b); !errors.Is(err, review.ErrEditNotRead) {
			t.Fatalf("= %v", err)
		}
	})
	t.Run("user's", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		f.proposeAdding(t, pubUser, "mine")
		b := "agent's"
		if _, err := f.review.UpdateDescription(ctx, pubAgent, "", f.change, nil, &b); !errors.Is(err, review.ErrEditByUser) {
			t.Fatalf("replace = %v", err)
		}
		if err := f.review.DiscardEdit(ctx, pubAgent, f.change); !errors.Is(err, review.ErrEditByUser) {
			t.Fatalf("discard = %v", err)
		}
		if err := f.review.DiscardEdit(ctx, pubUser, f.change); err != nil || f.proposals(t) != "0" {
			t.Fatalf("the user's discard = %v (%s)", err, f.proposals(t))
		}
	})
	t.Run("sending", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		f.proposeAdding(t, pubAgent, "x")
		pv := f.approveEdit(t)
		b := "y"
		if _, err := f.review.UpdateDescription(ctx, pubAgent, "", f.change, nil, &b); !errors.Is(err, review.ErrEditSending) {
			t.Fatalf("propose while pending = %v", err)
		}
		if err := f.review.DiscardEdit(ctx, pubAgent, f.change); !errors.Is(err, review.ErrEditSending) {
			t.Fatalf("discard while pending = %v", err)
		}
		f.send(t)
		if f.editState(t) != "done" || f.ghBody() != pv.AfterBody.String() {
			t.Fatalf("state %s", f.editState(t))
		}
	})
	t.Run("same as GitHub", func(t *testing.T) {
		t.Parallel()
		f := editable(t)
		b := f.ghBody() + "  \n"
		f.propose(t, pubAgent, nil, &b)
		if f.proposals(t) != "0" {
			t.Fatalf("a proposal that changes nothing was kept")
		}
	})
}
