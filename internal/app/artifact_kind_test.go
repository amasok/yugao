package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The approval that puts an artifact (artifact_pr, #387) beside the others
// (openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 4・5・8 章, tasks.md 4.5〜4.7): its
// operations and the other approvals' hold each other back only while one is being sent or
// ready to be sent. Nothing makes one yet, so the rows are written into the store here as
// the store takes them (not signed with the key: the sender would not send them).

// putArtifactOp writes an operation of artifact_pr of f's change, approved after every
// other (the newest approval), in state.
func (f *sendFix) putArtifactOp(t *testing.T, n, name string, state outbox.State) {
	t.Helper()
	payload := `{"owner":"octo","name":"hello","number":1,"pr_node_id":"PR_1","viewer_db_id":1001,"artifact_name":"` + name +
		`","type":"generic","has_before":false,"before_number":0,"before_sha":"","before_commit":"","after_body":"# Report\n",` +
		`"commit_oid":"` + strings.Repeat("a", 40) + `","proposed_by":"agent:cli"}`
	f.exec(t, `INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by,
  approved_at, viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at,
  revoke_settled) VALUES ('op_art`+n+`', '`+f.change+`', 'apv_art`+n+`', 'artifact_pr', 1, 'put_artifact', '', '`+payload+`', '`+
		strings.Repeat("d", 64)+`', 'user:tui', '2099-01-01T00:00:0`+n+`Z', 'U_me', 'me', '`+string(state)+
		`', 0, '', 0, NULL, NULL, 'sig', '2099-01-01T00:00:0`+n+`Z', '2099-01-01T00:00:0`+n+`Z', 0)`)
}

// artifactOps are the states of the operations of artifact_pr, by their id.
func (f *sendFix) artifactOps(t *testing.T) string {
	t.Helper()
	return f.query1(t, `SELECT ifnull(group_concat(state, ','), '') FROM (SELECT state FROM outbox WHERE approval_kind = 'artifact_pr' ORDER BY id)`)
}

// putArtifactDraft writes a proposal of an artifact of f's change.
func (f *sendFix) putArtifactDraft(t *testing.T, name, body string) {
	t.Helper()
	f.exec(t, `INSERT INTO artifact_drafts (change_id, name, body, proposed_by, created_at, updated_at) VALUES ('`+f.change+
		`', '`+name+`', '`+body+`', 'agent:cli', '2026-12-25T01:00:00Z', '2026-12-25T01:30:00Z')`)
}

func artOp(approval, name string, state outbox.State) outbox.Op {
	return outbox.Op{ID: "op_" + approval, ApprovalID: approval, ApprovalKind: outbox.ApprovalArtifact, Kind: outbox.KindPutArtifact,
		Seq: 1, State: state, Artifact: &outbox.ArtifactPayload{ArtifactName: name}}
}

func otherOp(approval string, kind outbox.ApprovalKind, k outbox.Kind, state outbox.State) outbox.Op {
	return outbox.Op{ID: "op_" + approval, ApprovalID: approval, ApprovalKind: kind, Kind: k, Seq: 1, State: state}
}

// The state of a change's operations keeps the artifacts' apart: held or failed, they are
// neither stuck, nor the latest approval, nor what another approval looks at.
func TestOpsStateKeepsArtifactsApart(t *testing.T) {
	t.Parallel()
	reply := otherOp("a1", outbox.ApprovalRespond, outbox.KindReply, outbox.Done)
	for _, st := range []outbox.State{outbox.Held, outbox.Failed} {
		s := opsStateOf([]outbox.Op{reply, artOp("a2", "report", st)})
		if s.blocking || s.unfinished() || len(s.stuck) != 0 || len(s.all) != 1 || len(s.latest) != 1 || s.latest[0].ID != reply.ID {
			t.Errorf("%s: blocking %v, unfinished %v, stuck %d, all %d, latest %+v", st, s.blocking, s.unfinished(), len(s.stuck), len(s.all), s.latest)
		}
		// It may still be sent (again), it is the approval last recorded, and r and x reach it.
		if !s.mayStillSend() || len(s.artifactStuck()) != 1 || len(s.newest) != 1 || s.newest[0].ApprovalKind != outbox.ApprovalArtifact ||
			len(s.byApprov["a2"]) != 1 {
			t.Errorf("%s: may still send %v, stuck artifacts %d, newest %+v", st, s.mayStillSend(), len(s.artifactStuck()), s.newest)
		}
		// No other screen opens again for it, none is stopped by it, none would discard it.
		if againOf(s, outbox.ApprovalRespond) || againOf(s, outbox.ApprovalEdit) || latestOf(s, readmodel.ScreenRespond)[0].ID != reply.ID ||
			latestOf(s, readmodel.ScreenEdit) != nil {
			t.Errorf("%s: another screen opens again", st)
		}
		if again, blocked := mergeOps(s); again || blocked {
			t.Errorf("%s: the merge: again %v, blocked %v", st, again, blocked)
		}
		if again, others, sending := editOps(s); again || others || sending {
			t.Errorf("%s: the rewrite: again %v, others %v, sending %v", st, again, others, sending)
		}
		if len(editOnly(s).all) != 0 {
			t.Errorf("%s: a rewrite's approval would discard it", st)
		}
	}
	// A reply held with an artifact failed after it: the reply is what is approved again.
	s := opsStateOf([]outbox.Op{otherOp("a1", outbox.ApprovalRespond, outbox.KindReply, outbox.Held), artOp("a2", "report", outbox.Failed)})
	if !againOf(s, outbox.ApprovalRespond) || len(s.stuck) != 1 || s.stuck[0].ApprovalKind != outbox.ApprovalRespond || !s.unfinished() {
		t.Errorf("the reply held is not approved again: %+v", s.stuck)
	}
	// Pending or being sent, it holds every other approval back, as theirs hold it.
	for _, st := range []outbox.State{outbox.Pending, outbox.Sending} {
		s := opsStateOf([]outbox.Op{reply, artOp("a2", "report", st)})
		_, blocked := mergeOps(s)
		_, others, _ := editOps(s)
		if !s.blocking || !s.unfinished() || !s.mayStillSend() || !blocked || !others {
			t.Errorf("%s: blocking %v, unfinished %v, the merge blocked %v, the rewrite's others %v", st, s.blocking, s.unfinished(), blocked, others)
		}
	}
	if s := opsStateOf([]outbox.Op{otherOp("a1", outbox.ApprovalMerge, outbox.KindMerge, outbox.Pending)}); !s.blocking {
		t.Error("a merge to be sent does not block")
	}
	// Done or discarded, it is nothing to anyone.
	for _, st := range []outbox.State{outbox.Done, outbox.Discarded} {
		if s := opsStateOf([]outbox.Op{artOp("a2", "report", st)}); s.blocking || s.unfinished() || s.mayStillSend() {
			t.Errorf("%s still counts", st)
		}
	}
}

// Approving an artifact again throws away the earlier approvals of that very name only.
func TestArtifactOnlyIsOfOneName(t *testing.T) {
	t.Parallel()
	s := opsStateOf([]outbox.Op{
		otherOp("a1", outbox.ApprovalRespond, outbox.KindReply, outbox.Held),
		artOp("a2", "report", outbox.Failed),
		artOp("a3", "plan", outbox.Held),
		artOp("a4", "report", outbox.Held),
		artOp("a5", "Report", outbox.Failed),
	})
	only := artifactOnly(s, "report")
	ids := func(ops []outbox.Op) string {
		var out []string
		for _, o := range ops {
			out = append(out, o.ApprovalID)
		}
		return strings.Join(out, ",")
	}
	if ids(only.all) != "a2,a4" || ids(only.stuck) != "a2,a4" || ids(only.latest) != "a4" || only.blocking {
		t.Errorf("all %s, stuck %s, latest %s", ids(only.all), ids(only.stuck), ids(only.latest))
	}
	if none := artifactOnly(s, "none"); len(none.all) != 0 || len(none.stuck) != 0 || none.latest != nil {
		t.Errorf("a name with no approval has %+v", none.all)
	}
	// What blocks still blocks, whatever the name.
	s = opsStateOf([]outbox.Op{artOp("a2", "plan", outbox.Pending)})
	if !artifactOnly(s, "report").blocking {
		t.Error("another name being sent does not block")
	}
}

// A put_artifact held or failed stops no reply: the screen opens, is approved and sent,
// and approving the reply again does not throw the artifact's approval away.
func TestStuckArtifactStopsNoReply(t *testing.T) {
	t.Parallel()
	for _, st := range []outbox.State{outbox.Failed, outbox.Held} {
		t.Run(string(st), func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f, pv := respondScreen(t)
			f.putArtifactOp(t, "1", "report", st)
			f.putArtifactDraft(t, "report", "# Report")
			// The screen opens as if it were not there: not to approve again, nothing changed.
			again := f.prepareRespond(t)
			if again.Reapprove || len(again.Replies) != len(pv.Replies) {
				t.Fatalf("the screen with an artifact %s: %s", st, asJSON(again))
			}
			if _, err := f.publish.ApproveRespond(ctx, pubUser, pv); err != nil {
				t.Fatalf("approve: %v", err)
			}
			if got := f.artifactOps(t); got != string(st) {
				t.Fatalf("approving the reply left the artifact %q", got)
			}
			// The reply fails; approved again, its own operations are discarded, not the artifact's.
			f.exec(t, `UPDATE outbox SET state = 'failed' WHERE change_id = '`+f.change+`' AND approval_kind = 'respond_pr'`)
			pv2, err := f.publish.PrepareRespond(ctx, pubUser, f.change, true)
			if err != nil || !pv2.Reapprove {
				t.Fatalf("the reply does not open again: %v", err)
			}
			if _, err := f.publish.ApproveRespond(ctx, pubUser, pv2); err != nil {
				t.Fatalf("approve again: %v", err)
			}
			if got := f.artifactOps(t); got != string(st) {
				t.Errorf("approving the reply again left the artifact %q", got)
			}
			if n := f.query1(t, `SELECT count(*) FROM outbox WHERE approval_kind = 'respond_pr' AND state = 'discarded'`); n == "0" {
				t.Error("the earlier reply was not discarded: the test shows nothing")
			}
			if res := f.send(t); res.Stopped != "" {
				t.Fatalf("send stopped: %s", res.Stopped)
			}
			if n := f.query1(t, `SELECT count(*) FROM outbox WHERE approval_kind = 'respond_pr' AND state = 'done'`); n == "0" {
				t.Error("nothing of the reply was sent")
			}
			if got, drafts := f.artifactOps(t), f.query1(t, `SELECT count(*) FROM artifact_drafts`); got != string(st) || drafts != "1" {
				t.Errorf("after the send the artifact is %q, %s proposals", got, drafts)
			}
		})
	}
}

// Nor a merge: it opens, is approved (again too) and sent, the artifact's approval and
// its proposal left as they were.
func TestStuckArtifactStopsNoMerge(t *testing.T) {
	t.Parallel()
	for _, st := range []outbox.State{outbox.Failed, outbox.Held} {
		t.Run(string(st), func(t *testing.T) {
			t.Parallel()
			f := mergeable(t)
			f.syncPR(t)
			f.putArtifactOp(t, "1", "report", st)
			f.putArtifactDraft(t, "report", "# Report")
			if st := f.mergeShown(t); !st.Ready {
				t.Fatalf("the overview does not offer the merge: %s", whyShown(st))
			}
			f.approveMerge(t, "")
			// Approved again after it failed: the merge's own operation only is discarded.
			f.exec(t, `UPDATE outbox SET state = 'failed' WHERE change_id = '`+f.change+`' AND approval_kind = 'merge_pr'`)
			if pv := f.approveMerge(t, ""); !pv.Reapprove {
				t.Error("the merge is not approved again")
			}
			if got := f.artifactOps(t); got != string(st) {
				t.Fatalf("approving the merge left the artifact %q", got)
			}
			res := f.send(t)
			if len(res.Merged) != 1 || len(f.hub.mergesOf()) != 1 {
				t.Fatalf("send = %+v, %d merges", res, len(f.hub.mergesOf()))
			}
			if got, drafts := f.artifactOps(t), f.query1(t, `SELECT count(*) FROM artifact_drafts`); got != string(st) || drafts != "1" {
				t.Errorf("after the merge the artifact is %q, %s proposals", got, drafts)
			}
		})
	}
}

// While a put_artifact is ready to be sent, no other screen opens.
func TestPendingArtifactBlocksTheOthers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("reply", func(t *testing.T) {
		t.Parallel()
		f, pv := respondScreen(t)
		f.putArtifactOp(t, "1", "report", outbox.Pending)
		for _, again := range []bool{false, true} {
			if _, err := f.publish.PrepareRespond(ctx, pubUser, f.change, again); !errors.Is(err, ErrUnfinished) {
				t.Errorf("the reply's screen (again %v): %v", again, err)
			}
		}
		if _, err := f.publish.ApproveRespond(ctx, pubUser, pv); !errors.Is(err, ErrUnfinished) {
			t.Errorf("the reply is approved: %v", err)
		}
	})
	t.Run("merge", func(t *testing.T) {
		t.Parallel()
		f := mergeable(t)
		pv := f.prepareMerge(t)
		f.putArtifactOp(t, "1", "report", outbox.Pending)
		if why := f.blockedBy(t); why == "" {
			t.Error("the merge's screen opens")
		}
		if _, err := f.publish.ApproveMerge(ctx, pubUser, pv); err == nil {
			t.Error("the merge is approved")
		}
		f.noMerge(t)
	})
}

// The overview's r and x do not reach a put_artifact, which the overview does not show one
// by one: the artifacts' screen's own do (RetryArtifact, DiscardArtifact), a name at a time.
func TestRetryAndDiscardLeaveArtifacts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := mergeable(t)
	f.putArtifactOp(t, "1", "report", outbox.Failed)
	f.putArtifactOp(t, "2", "plan", outbox.Held)
	if err := f.publish.Retry(ctx, pubAgent, f.change); !errors.Is(err, actor.ErrUserOnly) {
		t.Fatalf("an agent retried: %v", err)
	}
	if err := f.publish.Retry(ctx, pubUser, f.change); !errors.Is(err, ErrNothingToRetry) {
		t.Fatalf("the overview's retry: %v", err)
	}
	if err := f.publish.Discard(ctx, pubUser, f.change); !errors.Is(err, ErrNothingToDiscard) {
		t.Fatalf("the overview's discard: %v", err)
	}
	if got := f.artifactOps(t); got != "failed,held" {
		t.Fatalf("after the overview's: %s", got)
	}
	if err := f.publish.RetryArtifact(ctx, pubUser, f.change, "report"); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if got := f.artifactOps(t); got != "pending,held" {
		t.Fatalf("after the retry: %s", got)
	}
	// Ready to be sent, it blocks the merge until it is settled.
	if why := f.blockedBy(t); why == "" {
		t.Error("the merge opens while the artifact is to be sent")
	}
	f.exec(t, `UPDATE outbox SET state = 'failed' WHERE id = 'op_art1'`)
	if err := f.publish.DiscardArtifact(ctx, pubUser, ArtifactDrop{Change: f.change, Name: "report"}); err != nil {
		t.Fatalf("discard: %v", err)
	}
	if got := f.artifactOps(t); got != "discarded,held" {
		t.Errorf("after the discard: %s", got)
	}
	if err := f.publish.DiscardArtifact(ctx, pubUser, ArtifactDrop{Change: f.change, Name: "report"}); !errors.Is(err, ErrNothingToDiscard) {
		t.Errorf("a second discard: %v", err)
	}
}

// An agent cannot put artifact_pr in a group of approvals, and no digest of a group is made
// of it.
func TestGroupRefusesArtifact(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _ := respondScreen(t)
	f.putArtifactDraft(t, "report", "# Report")
	_, err := f.review.WithGroups(f.groups()).GroupApprovals(ctx, pubAgent,
		GroupInput{Items: []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenArtifact}}})
	var ie *InputError
	if !errors.As(err, &ie) || !errors.Is(err, review.ErrBadGroupKind) {
		t.Fatalf("a group of artifact_pr: %v", err)
	}
	// With a kind a group takes beside it, the whole call is refused: nothing is written.
	_, err = f.review.WithGroups(f.groups()).GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{
		{Change: f.change, Kind: readmodel.ScreenRespond}, {Change: f.change, Kind: readmodel.ScreenArtifact}}})
	if !errors.Is(err, review.ErrBadGroupKind) {
		t.Fatalf("a group with artifact_pr in it: %v", err)
	}
	if n := f.query1(t, `SELECT count(*) FROM approval_groups`); n != "0" {
		t.Errorf("%s groups were written", n)
	}
	if slices.Contains(review.GroupKinds, readmodel.ScreenArtifact) || review.ValidGroupKind(readmodel.ScreenArtifact) {
		t.Error("artifact_pr is a group's kind")
	}
	err = testStore{f.st}.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(review.ChangeID(f.change))
		if err != nil {
			return err
		}
		_, err = GroupDigest(ctx, tx, f.hgit, c, readmodel.ScreenArtifact)
		return err
	})
	if !errors.Is(err, review.ErrBadGroupKind) {
		t.Errorf("the digest of artifact_pr: %v", err)
	}
	if g, err := f.groups().ScreenGroup(ctx, f.change, readmodel.ScreenArtifact); g != nil || err != nil {
		t.Errorf("artifact_pr waits in a group: %+v, %v", g, err)
	}
	// Nor is it a screen of the browser.
	if _, err := f.publish.WebScreenAgain(ctx, actor.UserWeb, f.change, readmodel.ScreenArtifact, WebPicks{}); err == nil {
		t.Error("the browser opens artifact_pr")
	}
}

// approval show and approval list: one artifact_pr screen and one item a change in version
// 3, with a send a proposal; versions 1 and 2 only count them.
func TestApprovalShowAndListArtifacts(t *testing.T) {
	t.Parallel()
	f, _ := respondScreen(t)
	before, listBefore := f.showAndList(t, 3)
	if screenOf(before, readmodel.ScreenArtifact) != nil || itemOf(listBefore, readmodel.ScreenArtifact) != nil {
		t.Fatal("artifact_pr is shown with no proposal")
	}
	f.putArtifactDraft(t, "plan", "# Plan")
	f.putArtifactDraft(t, "report", "# Report")
	a, l := f.showAndList(t, 3)
	s := screenOf(a, readmodel.ScreenArtifact)
	if a.SchemaVersion != 3 || s == nil || !s.Opens || s.TUIKey != "a" || len(s.Sends) != 2 || a.HiddenScreens != 0 ||
		!slices.Contains(s.LeftToTUI, readmodel.LeftArtifactOnGitHub) || s.PRNumber != 1 {
		t.Fatalf("the screen = %s", asJSON(a))
	}
	x := s.Sends[0]
	if x.Op != "put_artifact" || x.Artifact == nil || x.Artifact.Name != "plan" || x.Artifact.Type != review.ArtifactMarkdown ||
		x.Text == nil || x.Text.Body != "# Plan" || x.Author != "agent:cli" || x.AuthorKind != "agent" || s.Sends[1].Artifact.Name != "report" {
		t.Errorf("the sends = %s", asJSON(s.Sends))
	}
	it := itemOf(l, readmodel.ScreenArtifact)
	if l.SchemaVersion != 3 || it == nil || !it.Opens || it.Summary != "artifact の案 2 件" || it.CreatedBy != "agent:cli" || l.Hidden != 0 ||
		it.ID != f.change+"/artifact_pr" {
		t.Fatalf("the item = %s", asJSON(l))
	}
	n := 0
	for _, x := range l.Approvals {
		if x.Kind == readmodel.ScreenArtifact {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d artifact_pr items for one change", n)
	}
	// The other screens are as they were.
	for _, kind := range []string{readmodel.ScreenRespond, readmodel.ScreenMerge} {
		was, is := screenOf(before, kind), screenOf(a, kind)
		if was == nil || is == nil || was.Opens != is.Opens {
			t.Errorf("%s changed with the proposals: %+v, %+v", kind, was, is)
		}
		if was, is := itemOf(listBefore, kind), itemOf(l, kind); (was == nil) != (is == nil) || was != nil && was.Opens != is.Opens {
			t.Errorf("the item %s changed with the proposals", kind)
		}
	}
	for _, v := range []int{1, 2} {
		a, l := f.showAndList(t, v)
		js := asJSON(a) + asJSON(l)
		if a.SchemaVersion != v || screenOf(a, readmodel.ScreenArtifact) != nil || a.HiddenScreens != 1 ||
			l.SchemaVersion != v || itemOf(l, readmodel.ScreenArtifact) != nil || l.Hidden != 1 {
			t.Errorf("v%d: hidden_screens %d, hidden %d", v, a.HiddenScreens, l.Hidden)
		}
		for _, w := range []string{"artifact_pr", "put_artifact", "artifact_on_github", "# Plan"} {
			if strings.Contains(js, w) {
				t.Errorf("v%d has %s", v, w)
			}
		}
	}

	// An operation failed: still listed, the other screens still as they were, and it is the
	// approval last recorded (versions 1 and 2 only count its operation).
	f.putArtifactOp(t, "1", "report", outbox.Failed)
	a, l = f.showAndList(t, 3)
	if s := screenOf(a, readmodel.ScreenArtifact); s == nil || !s.Opens || a.Recorded == nil || a.Recorded.Kind != "artifact_pr" ||
		len(a.Recorded.Ops) != 1 || a.Recorded.Ops[0].Op != "put_artifact" || a.Recorded.Ops[0].State != "failed" ||
		a.Recorded.Ops[0].Artifact == nil || a.Recorded.Ops[0].Artifact.Name != "report" {
		t.Errorf("with a failed operation: %s", asJSON(a))
	}
	for _, kind := range []string{readmodel.ScreenRespond, readmodel.ScreenMerge} {
		was, is := screenOf(before, kind), screenOf(a, kind)
		if is == nil || was.Opens != is.Opens || is.Reapprove != nil && *is.Reapprove {
			t.Errorf("%s changed with the failed artifact: %+v", kind, is)
		}
		if was, is := itemOf(listBefore, kind), itemOf(l, kind); (was == nil) != (is == nil) || was != nil && was.Opens != is.Opens {
			t.Errorf("the item %s changed with the failed artifact", kind)
		}
	}
	if v2, _ := f.showAndList(t, 2); v2.Recorded == nil || v2.Recorded.Kind != "?" || len(v2.Recorded.Ops) != 0 || v2.Recorded.HiddenOps != 1 {
		t.Errorf("v2 recorded = %s", asJSON(v2.Recorded))
	}
	// Only the failed operation left (the proposals gone): still one screen and one item.
	f.exec(t, `DELETE FROM artifact_drafts`)
	a, l = f.showAndList(t, 3)
	if s, it := screenOf(a, readmodel.ScreenArtifact), itemOf(l, readmodel.ScreenArtifact); s == nil || !s.Opens || len(s.Sends) != 0 ||
		it == nil || it.Summary != "artifact の案 0 件" {
		t.Errorf("with the operation alone: %s / %s", asJSON(s), asJSON(it))
	}
	// Ready to be sent: neither it nor the others open.
	f.exec(t, `UPDATE outbox SET state = 'pending' WHERE id = 'op_art1'`)
	a, l = f.showAndList(t, 3)
	if s := screenOf(a, readmodel.ScreenArtifact); s != nil {
		t.Errorf("artifact_pr is shown with neither a proposal nor a stuck operation: %+v", s)
	}
	if s := screenOf(a, readmodel.ScreenRespond); s == nil || s.Opens {
		t.Errorf("the reply opens while the artifact is to be sent: %+v", s)
	}
	f.putArtifactDraft(t, "plan", "# Plan")
	a, l = f.showAndList(t, 3)
	if s, it := screenOf(a, readmodel.ScreenArtifact), itemOf(l, readmodel.ScreenArtifact); s == nil || s.Opens || len(s.Sends) != 0 ||
		it == nil || it.Opens {
		t.Errorf("artifact_pr opens while one is to be sent: %s / %s", asJSON(s), asJSON(it))
	}
}
