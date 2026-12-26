package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// The order of a send and what waits (openspec/changes/archive/2026-12-26-send-all design-approve.md 4 章, 6 章
// 「送り出し」), on the hub's fake GitHub and the real store.

// changeOps are every operation of the change.
func (f *sendFix) changeOps(t *testing.T) []outbox.Op {
	t.Helper()
	var ops []outbox.Op
	if err := (testStore{f.st}).View(context.Background(), func(tx ReadTx) error {
		var err error
		ops, err = tx.OpsOfChange(review.ChangeID(f.change))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return ops
}

// takeOut takes the one pending operation of kind k out of the outbox.
func (f *sendFix) takeOut(t *testing.T, k outbox.Kind) outbox.Op {
	t.Helper()
	for _, o := range f.changeOps(t) {
		if o.Kind == k && o.State == outbox.Pending {
			f.exec(t, `DELETE FROM outbox WHERE id = '`+o.ID+`'`)
			return o
		}
	}
	t.Fatalf("no pending %s", k)
	return outbox.Op{}
}

// putIn signs os and puts them in the outbox.
func (f *sendFix) putIn(t *testing.T, os ...outbox.Op) {
	t.Helper()
	if err := (testStore{f.st}).Update(context.Background(), func(tx Tx) error {
		for _, o := range os {
			o.Signature, _ = f.signer.Sign(outbox.SignedMessage(o))
			if err := tx.InsertOp(o); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// oneY is a change with everything a y approves at once: a push, a reply with its resolve, a
// comment, a review request (one approval), the body rewritten and an artifact, the last two
// approvals of the same time as the first.
func oneY(t *testing.T) *sendFix {
	t.Helper()
	ctx := context.Background()
	f, _, fix := fixed(t)
	f.hub.edit(1, func(p *hubPR) { p.headOID = "" }) // the head follows the push
	for _, th := range f.ghThreads(t) {
		if th.GitHub.Subject != string(review.SubjectConversation) {
			continue
		}
		if _, err := f.review.DraftReply(ctx, pubUser, th.ID, "全体へのお返事"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.review.PickReply(ctx, pubUser, th.ID, true); err != nil {
			t.Fatal(err)
		}
	}
	f.copyArts(t)
	f.proposeArt(t, pubAgent, "plan", "the plan")
	f.approveArt(t, "plan")
	art := f.takeOut(t, outbox.KindPutArtifact)
	f.proposeAdding(t, pubAgent, "one more line")
	f.approveEdit(t)
	edit := f.takeOut(t, outbox.KindUpdatePR)
	f.approveRespond(t, false)
	at := f.pending(t)[0].ApprovedAt
	art.Artifact.CommitOID = fix
	art.Digest = outbox.ArtifactDigest(*art.Artifact, art.Viewer.ID)
	for _, o := range []*outbox.Op{&art, &edit} {
		o.ApprovedAt, o.CreatedAt = at, at
	}
	f.putIn(t, art, edit)
	return f
}

// stateOf are the states of the change's operations of kinds ks that were not thrown away,
// in ks's order.
func (f *sendFix) stateOf(t *testing.T, ks ...outbox.Kind) string {
	t.Helper()
	var out []string
	ops := f.changeOps(t)
	for _, k := range ks {
		for _, o := range ops {
			if o.Kind == k && o.State != outbox.Discarded && o.ApprovalKind != outbox.ApprovalPublish {
				out = append(out, string(o.State))
			}
		}
	}
	return strings.Join(out, ",")
}

// inOneY are the kinds of oneY's operations, in the order they go.
var inOneY = []outbox.Kind{outbox.KindPush, outbox.KindUpdatePR, outbox.KindReply, outbox.KindComment, outbox.KindResolve,
	outbox.KindRequest, outbox.KindPutArtifact}

const (
	oneYDone   = "done,done,done,done,done,done,done"
	oneYWrites = "UpdatePullRequest,AddThreadReply,AddPRComment,ResolveThread,RequestReviews,PutArtifact"
)

// wroteAll are the writes to the pull request asked, in order.
func (f *sendFix) wroteAll() string { return f.hub.opsOf(strings.Split(oneYWrites, ",")...) }

// once checks that GitHub has each thing of oneY exactly once.
func (f *sendFix) once(t *testing.T) {
	t.Helper()
	f.hub.hmu.Lock()
	defer f.hub.hmu.Unlock()
	p := f.hub.byNumber(1)
	count := func(cs []hubComment, text string) (n int) {
		for _, c := range cs {
			if strings.Contains(c.body, text) {
				n++
			}
		}
		return n
	}
	if n := count(p.threads[0].comments, "2 にしました"); n != 1 {
		t.Errorf("the reply is on GitHub %d times", n)
	}
	if n := count(p.comments, "全体へのお返事"); n != 1 {
		t.Errorf("the comment is on GitHub %d times", n)
	}
	if n := strings.Count(p.body, "one more line"); n != 1 {
		t.Errorf("the line is in the body %d times", n)
	}
	if len(p.artifacts) != 1 || p.artifacts[0].Body != "the plan" {
		t.Errorf("artifacts = %+v", p.artifacts)
	}
}

func TestSendOneY(t *testing.T) {
	t.Parallel()
	f := oneY(t)
	if r := f.send(t); r.Stopped != "" || f.stateOf(t, inOneY...) != oneYDone {
		t.Fatalf("send = %+v, %s", r, f.stateOf(t, inOneY...))
	}
	if got := f.wroteAll(); got != oneYWrites {
		t.Errorf("writes = %s", got)
	}
	f.once(t)
	if r := f.send(t); r.Sent != 0 {
		t.Errorf("sent again: %+v", r)
	}
}

// One reply refused: the comment, the body and the artifact go; its resolve and the request
// are held. Sent again, the rest goes, each once.
func TestSendReplyRefusedKeepsNoOther(t *testing.T) {
	t.Parallel()
	f := oneY(t)
	no := refused("locked")
	f.hub.fail("AddThreadReply", &no)
	r := f.send(t)
	if got := f.stateOf(t, inOneY...); got != "done,done,failed,done,held,held,done" {
		t.Fatalf("ops = %s", got)
	}
	if r.Stopped != no.Message {
		t.Errorf("stopped = %q", r.Stopped)
	}
	for _, o := range f.changeOps(t) {
		if o.State == outbox.Held && o.Result.Message != tBehind.In(i18n.Default()) {
			t.Errorf("%s held for %q", o.Kind, o.Result.Message)
		}
	}
	f.send(t)
	if got := f.hub.wrote("AddThreadReply"); got != 1 {
		t.Errorf("a refused reply was tried %d times by itself", got)
	}
	f.hub.fail("AddThreadReply", nil)
	f.clock.add(outbox.ResendAfter) // a write tried once is written again only later
	if err := f.publish.Retry(context.Background(), pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if got := f.stateOf(t, inOneY...); got != oneYDone {
		t.Fatalf("after sending again: %s", got)
	}
	f.once(t)
	for op, want := range map[string]int{"UpdatePullRequest": 1, "AddPRComment": 1, "ResolveThread": 1, "RequestReviews": 1, "PutArtifact": 1} {
		if got := f.hub.wrote(op); got != want {
			t.Errorf("%s written %d times", op, got)
		}
	}
}

// The process ends right after each write reached GitHub: the ones that do not wait for it
// had gone or go, and after the restart everything is on GitHub once.
func TestSendEndedAfterEachWrite(t *testing.T) {
	t.Parallel()
	for op, tt := range map[string]struct {
		kind  outbox.Kind
		first string // the states after the first send, but the one lost
	}{
		"Push":              {outbox.KindPush, "?,pending,pending,pending,pending,pending,pending"},
		"UpdatePullRequest": {outbox.KindUpdatePR, "done,?,done,done,done,done,done"},
		"AddThreadReply":    {outbox.KindReply, "done,done,?,done,pending,pending,done"},
		"AddPRComment":      {outbox.KindComment, "done,done,done,?,done,pending,done"},
		"ResolveThread":     {outbox.KindResolve, "done,done,done,done,?,done,done"},
		"RequestReviews":    {outbox.KindRequest, "done,done,done,done,done,?,done"},
		"PutArtifact":       {outbox.KindPutArtifact, "done,done,done,done,done,done,?"},
	} {
		t.Run(op, func(t *testing.T) {
			t.Parallel()
			f := oneY(t)
			if op == "Push" {
				f.remote.on(op, func(o outbox.Op) (outbox.Report, bool) {
					f.remote.setBranch(o.Push.Branch, o.Push.OID)
					return hubLost, true
				})
			} else {
				f.hub.cutAfter(op, 1)
			}
			f.send(t)
			f.remote.on("Push", nil)
			f.exec(t, `UPDATE outbox SET state = 'sending' WHERE state = 'pending' AND kind = '`+string(tt.kind)+`'`)
			if got := f.stateOf(t, inOneY...); got != strings.Replace(tt.first, "?", "sending", 1) {
				t.Fatalf("after the first send: %s", got)
			}
			f.reopen(t)
			f.send(t)
			if got := f.stateOf(t, inOneY...); got != oneYDone {
				t.Fatalf("after the restart: %s", got)
			}
			f.once(t)
			for _, w := range strings.Split(oneYWrites, ",") {
				want := 1
				if w == op && op == "RequestReviews" {
					want = 2 // asked again: GitHub keeps one request of a reviewer
				}
				if got := f.hub.wrote(w); got != want {
					t.Errorf("%s written %d times", w, got)
				}
			}
		})
	}
}

// An operation GitHub cannot be asked about is tried once in a send, not over and over.
func TestSendTriesEachOnce(t *testing.T) {
	t.Parallel()
	f := oneY(t)
	f.hub.cutAfter("AddThreadReply", 1)
	f.send(t)
	f.hub.failRead("Look", &outbox.Report{Outcome: outbox.Retryable, Message: "?"})
	f.send(t)
	if n := f.hub.wrote("AddThreadReply"); n != 1 {
		t.Errorf("written %d times", n)
	}
	if got := f.stateOf(t, inOneY...); got != "done,done,pending,done,pending,pending,done" {
		t.Errorf("ops = %s", got)
	}
}

// The push refused: everything of the y is held with why, and sent again goes after it.
func TestSendPushRefusedHoldsTheRest(t *testing.T) {
	t.Parallel()
	f := oneY(t)
	f.remote.on("Push", func(outbox.Op) (outbox.Report, bool) { return refused("no"), true })
	f.send(t)
	if got := f.stateOf(t, inOneY...); got != "failed,held,held,held,held,held,held" || f.wroteAll() != "" {
		t.Fatalf("ops = %s, writes %s", got, f.wroteAll())
	}
	for _, o := range f.changeOps(t) {
		if o.State == outbox.Held && o.Result.Message != tBehindPush.In(i18n.Default()) {
			t.Errorf("%s held for %q", o.Kind, o.Result.Message)
		}
	}
	f.remote.on("Push", nil)
	if err := f.publish.Retry(context.Background(), pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if got := f.stateOf(t, inOneY...); got != oneYDone || f.wroteAll() != oneYWrites {
		t.Fatalf("after sending again: %s, writes %s", got, f.wroteAll())
	}
	f.once(t)
}

// Only the git remote is away: what needs the push waits, nothing is held, and it goes once
// the remote is back.
func TestSendRemoteAwayWaitsForThePush(t *testing.T) {
	t.Parallel()
	for name, away := range map[string]func(f *sendFix, on bool){
		"before the push": func(f *sendFix, on bool) {
			var err error
			if on {
				err = fmt.Errorf("%w: x", outbox.ErrOffline)
			}
			f.remote.setBranchErr("feat/x", err)
		},
		"at the push": func(f *sendFix, on bool) {
			f.remote.on("Push", func(outbox.Op) (outbox.Report, bool) {
				return outbox.Report{Outcome: outbox.NotSent, RemoteAway: true, Message: "x"}, on
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := oneY(t)
			away(f, true)
			f.send(t)
			if got := f.stateOf(t, inOneY...); got != strings.Repeat("pending,", 6)+"pending" || f.wroteAll() != "" {
				t.Fatalf("ops = %s, writes %s", got, f.wroteAll())
			}
			away(f, false)
			f.send(t)
			if got := f.stateOf(t, inOneY...); got != oneYDone {
				t.Fatalf("ops = %s", got)
			}
			f.once(t)
		})
	}
}

// Without a push the replies do not need the git remote: GitHub's API says where the branch
// is, and a branch that moved holds them all the same.
func TestSendRepliesWithTheRemoteAway(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		oid  string
		err  error
		want string
	}{
		"same":     {"", nil, "done"},
		"moved":    {strings.Repeat("9", 40), nil, "held"},
		"API away": {"", fmt.Errorf("%w: x", outbox.ErrOffline), "pending"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f := handedOff(t, true)
			line := f.lineThread(t)
			if err := f.review.TakeBack(ctx, pubUser, f.change); err != nil {
				t.Fatal(err)
			}
			if _, err := f.review.DraftReply(ctx, pubUser, line.ID, "このままにします"); err != nil {
				t.Fatal(err)
			}
			if _, err := f.review.PickReply(ctx, pubUser, line.ID, true); err != nil {
				t.Fatal(err)
			}
			f.approveRespond(t, false)
			f.remote.setBranchErr("feat/x", fmt.Errorf("%w: x", outbox.ErrOffline))
			oid, _ := f.remote.remoteOID("feat/x")
			if tt.oid != "" {
				oid = tt.oid
			}
			f.remote.mu.Lock()
			f.remote.headPulls = map[string]review.HeadPulls{"feat/x": {BranchOID: oid}}
			f.remote.headPullsErr = tt.err
			f.remote.mu.Unlock()
			f.send(t)
			if got := f.stateOf(t, outbox.KindReply); got != tt.want {
				t.Errorf("reply = %s, want %s", got, tt.want)
			}
		})
	}
}

// GitHub away, the login gone or a limit reached: nothing more is tried, nothing is held, and
// the next send does all of it once.
func TestSendGitHubAwayStopsAll(t *testing.T) {
	t.Parallel()
	f := oneY(t)
	f.hub.fail("UpdatePullRequest", &outbox.Report{Outcome: outbox.NotSent, Message: "away"})
	r := f.send(t)
	if got := f.stateOf(t, inOneY...); got != "done"+strings.Repeat(",pending", 6) || f.wroteAll() != "UpdatePullRequest" {
		t.Fatalf("ops = %s, writes %s", got, f.wroteAll())
	}
	if r.Stopped != "away" {
		t.Errorf("stopped = %q", r.Stopped)
	}
	f.hub.fail("UpdatePullRequest", nil)
	f.send(t)
	if got := f.stateOf(t, inOneY...); got != oneYDone {
		t.Fatalf("ops = %s", got)
	}
	f.once(t)
}

// GitHub's branch is not at the commit pushed any more: the rewrite and the artifact of the
// same y do not go.
func TestSendAfterThePushedBranchMoved(t *testing.T) {
	t.Parallel()
	f := oneY(t)
	f.remote.on("Push", func(o outbox.Op) (outbox.Report, bool) {
		f.remote.setBranch(o.Push.Branch, strings.Repeat("9", 40))
		return outbox.Report{Outcome: outbox.Sent}, true
	})
	f.send(t)
	if got := f.stateOf(t, inOneY...); got != "done,held,held,held,held,held,held" || f.wroteAll() != "" {
		t.Errorf("ops = %s, writes %s", got, f.wroteAll())
	}
}

// The branch is read before the pull request's text, which is written over at once; and a
// rewrite GitHub has already is found done though the branch moved meanwhile.
func TestSendRewriteReadsTheBranchFirst(t *testing.T) {
	t.Parallel()
	f := oneY(t)
	f.hub.cutAfter("UpdatePullRequest", 1)
	f.send(t)
	f.remote.setBranch("feat/x", strings.Repeat("9", 40))
	f.send(t)
	if got := f.stateOf(t, outbox.KindUpdatePR); got != "done" || f.hub.wrote("UpdatePullRequest") != 1 {
		t.Errorf("the rewrite there already = %s, written %d times", got, f.hub.wrote("UpdatePullRequest"))
	}

	f = oneY(t)
	reads := 0
	f.remote.on("Push", func(o outbox.Op) (outbox.Report, bool) {
		f.remote.setBranch(o.Push.Branch, o.Push.OID)
		reads = f.remote.called("RemoteBranch")
		return outbox.Report{Outcome: outbox.Sent}, true
	})
	at := -1
	f.hub.edit(1, func(p *hubPR) { p.onText = func() { at = f.remote.called("RemoteBranch") } })
	f.hub.fail("UpdatePullRequest", &outbox.Report{Outcome: outbox.NotSent, Message: "away"})
	f.send(t)
	if now := f.remote.called("RemoteBranch"); at <= reads || at != now {
		t.Errorf("the branch was read %d times after the push before the text, %d after it", at-reads, now-at)
	}
}

// Trouble with git or an answer about one change's repository keeps that push alone: another
// change's rewrite goes, though the push approved first is tried first every time.
func TestSendTroubleOfOnePushKeepsNoOtherChange(t *testing.T) {
	t.Parallel()
	for name, trouble := range map[string]func(f *sendFix){
		"remote not reached": func(f *sendFix) { f.remote.setBranchErr("main", fmt.Errorf("%w: x", outbox.ErrOffline)) },
		"key refused":        func(f *sendFix) { f.remote.setBranchErr("main", errors.New("Permission denied (publickey)")) },
		"commit not read": func(f *sendFix) {
			f.remote.setBranch("main", strings.Repeat("9", 40))
			f.remote.mu.Lock()
			defer f.remote.mu.Unlock()
			f.remote.commitErr = errors.New("502")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := editable(t)
			f.proposeAdding(t, pubAgent, "x")
			f.approveEdit(t)
			edit := f.takeOut(t, outbox.KindUpdatePR)
			f.git.setBranch("feat/y", f.git.oid("main"))
			f.git.commit("feat/y", "another")
			other, err := f.review.StartReview(context.Background(), pubAgent, StartInput{Head: "feat/y", Title: "別の変更", Body: "b"})
			if err != nil {
				t.Fatal(err)
			}
			first := f.change
			f.change = string(other.ID)
			f.approve(t)
			f.clock.add(time.Minute)
			edit.ApprovedAt, edit.CreatedAt = f.clock.Now(), f.clock.Now()
			f.putIn(t, edit)
			trouble(f)
			f.send(t)
			if got := f.states(t); got != "pending,pending" {
				t.Errorf("the push in trouble = %s", got)
			}
			f.change = first
			if got := f.stateOf(t, outbox.KindUpdatePR); got != "done" {
				t.Errorf("the other change's rewrite = %s", got)
			}
		})
	}
}

// More than maxSendSteps approved: one send tries them all.
func TestSendTriesAllOfMany(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.proposeAdding(t, pubAgent, "x")
	f.approveEdit(t)
	edit := f.takeOut(t, outbox.KindUpdatePR)
	many := make([]outbox.Op, maxSendSteps+20)
	for i := range many {
		o := edit
		o.ID, o.ApprovalID, o.Digest = fmt.Sprintf("op_many%d", i), fmt.Sprintf("apv_many%d", i), "another"
		many[i] = o
	}
	f.putIn(t, many...)
	f.send(t)
	if n := len(slices.DeleteFunc(f.changeOps(t), func(o outbox.Op) bool { return o.State != outbox.Pending })); n != 0 {
		t.Errorf("%d not tried", n)
	}
}

// A review request sent while a resolve failed is not sent again, whatever the store says of
// it: GitHub does not tell that it was.
func TestSendRequestDoneIsRevoked(t *testing.T) {
	t.Parallel()
	f := oneY(t)
	no := refused("no")
	f.hub.fail("ResolveThread", &no)
	f.send(t)
	if got := f.stateOf(t, inOneY...); got != "done,done,done,done,failed,done,done" {
		t.Fatalf("ops = %s", got)
	}
	f.exec(t, `UPDATE outbox SET state = 'pending' WHERE kind = 'request_reviews' AND state = 'done'`)
	f.send(t)
	if n := f.hub.wrote("RequestReviews"); n != 1 {
		t.Errorf("requested %d times", n)
	}
}
