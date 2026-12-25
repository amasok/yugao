package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// allThree is one's own pull request with everything to send that ApproveAll takes of it: a
// fix to push and the reply that links to it, a new title, and an artifact. Nothing but the
// reply was seen.
func allThree(t *testing.T) (*sendFix, string, review.SendItemName) {
	t.Helper()
	f, line, fix := fixed(t)
	f.copyArts(t)
	f.propose(t, pubAgent, ptr("new title"), nil)
	f.proposeArt(t, pubAgent, "plan", "# plan")
	f.git.setRuns()
	reply := review.ThreadItemName(review.ThreadID(line.ID))
	f.markSeen(t, reply)
	return f, fix, reply
}

// setRuns makes runs what a push runs.
func (g *fakeGit) setRuns(runs ...outbox.PushRun) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.runs = runs
}

var aHook = outbox.PushRun{Kind: outbox.RunHook, Name: "pre-push", Value: "sha256:1", Scope: "local", Origin: ".git/hooks", InRepo: true}

// together are the screens of f's change to approve at once, as the list of what to send
// opens them.
func (f *sendFix) together(t *testing.T, kinds ...string) []readmodel.Screen {
	t.Helper()
	var out []readmodel.Screen
	for _, k := range kinds {
		if k == readmodel.ScreenArtifact {
			out = append(out, f.prepareArt(t, "plan"))
			continue
		}
		pv, err := f.publish.PrepareTogether(context.Background(), pubUser, f.change, k)
		if err != nil {
			t.Fatalf("prepare %s: %v", k, err)
		}
		out = append(out, pv)
	}
	return out
}

func (f *sendFix) all(t *testing.T) []readmodel.Screen {
	t.Helper()
	return f.together(t, readmodel.ScreenRespond, readmodel.ScreenEdit, readmodel.ScreenArtifact)
}

func (f *sendFix) approveAll(screens ...readmodel.Screen) ([]outbox.Op, error) {
	return f.publish.ApproveAll(context.Background(), pubUser, SendSelection{Screens: screens})
}

// notSeen are the items err names, sorted.
func notSeen(t *testing.T, err error) string {
	t.Helper()
	var ns *NotSeenError
	if !errors.As(err, &ns) || !errors.Is(err, ErrNotSeen) {
		t.Fatalf("err = %v, want ErrNotSeen", err)
	}
	var out []string
	for _, it := range ns.Items {
		out = append(out, string(it.Item))
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// One y: the three approvals go in together, of one time, each signed; the artifact is bound
// to the head that is pushed. Done again (another TUI), it is refused.
func TestApproveAllThreeKinds(t *testing.T) {
	t.Parallel()
	f, fix, _ := allThree(t)
	screens := f.all(t)
	f.markSeen(t, review.SendPush)
	f.markSeen(t, review.SendEdit)
	f.markSeen(t, review.ArtifactItemName("plan"))
	ops, err := f.approveAll(screens...)
	if err != nil {
		t.Fatalf("approve all: %v", err)
	}
	kinds, approvals := map[outbox.ApprovalKind]string{}, map[string]bool{}
	for _, o := range ops {
		kinds[o.ApprovalKind] = o.ApprovalID
		approvals[o.ApprovalID] = true
		if !o.ApprovedAt.Equal(ops[0].ApprovedAt) {
			t.Errorf("%s was approved at %v, %s at %v", o.Kind, o.ApprovedAt, ops[0].Kind, ops[0].ApprovedAt)
		}
		if ok, err := f.signer.Verify(outbox.SignedMessage(o), o.Signature); err != nil || !ok {
			t.Errorf("%s is not signed: %v", o.Kind, err)
		}
		if o.Kind == outbox.KindPutArtifact && o.Artifact.CommitOID != fix {
			t.Errorf("the artifact is of %s, want the head pushed %s", o.Artifact.CommitOID, fix)
		}
	}
	if len(kinds) != 3 || len(approvals) != 3 {
		t.Fatalf("approvals = %v", kinds)
	}
	if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE state = 'pending'`); n != len(ops) {
		t.Errorf("%d operations wait, want %d", n, len(ops))
	}
	before := f.rows(t)
	if _, err := f.approveAll(screens...); !errors.Is(err, ErrStillSending) {
		t.Errorf("again = %v, want ErrStillSending", err)
	}
	if f.rows(t) != before {
		t.Error("the second approval wrote")
	}
}

// What was not seen, whatever the screens have picked: nothing goes in, and every one is
// named. A record of another content is none.
func TestApproveAllNotSeen(t *testing.T) {
	t.Parallel()
	f, _, reply := allThree(t)
	screens, before := f.all(t), f.rows(t)
	refused := func(want string, screens ...readmodel.Screen) {
		t.Helper()
		_, err := f.approveAll(screens...)
		if got := notSeen(t, err); got != want {
			t.Errorf("not seen: %q, want %q", got, want)
		}
		if f.rows(t) != before {
			t.Fatal("something was approved")
		}
	}
	refused("artifact:plan edit push", screens...)
	f.markSeen(t, review.SendPush)
	refused("artifact:plan edit", screens...)
	f.markSeen(t, review.SendEdit)
	refused("artifact:plan", screens...)
	f.markSeen(t, review.ArtifactItemName("plan"))

	// The agent writes the title again: the record is of the other title, and the screen
	// opened before is of what is not there.
	f.propose(t, pubAgent, ptr("newer title"), nil)
	if _, err := f.approveAll(screens...); !errors.Is(err, ErrChanged) {
		t.Errorf("a screen of the old title = %v, want ErrChanged", err)
	}
	refused("edit", f.all(t)...)
	f.markSeen(t, review.SendEdit)

	// A row whose signature is not of this record, as another process would write it.
	f.sql(t, `UPDATE send_seen SET mac = 'x' WHERE item = ?`, string(reply))
	refused(string(reply), f.all(t)...)

	if msg := i18n.Message(i18n.En, &NotSeenError{Items: make([]NotSeen, 2)}); !strings.Contains(msg, "2 things") {
		t.Errorf("message = %q", msg)
	}
}

// One screen of the three that does not stand any more: none is approved, and what was held
// before is still there.
func TestApproveAllAllOrNone(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(s []readmodel.Screen){
		"respond": func(s []readmodel.Screen) {
			pv := s[0].(readmodel.RespondPreview)
			pv.PRNodeID = "PR_other"
			s[0] = pv
		},
		"edit": func(s []readmodel.Screen) {
			pv := s[1].(readmodel.EditPreview)
			pv.PRNodeID = "PR_other"
			s[1] = pv
		},
		"artifact": func(s []readmodel.Screen) {
			pv := s[2].(readmodel.ArtifactPreview)
			cf := *pv.Confirm
			cf.PRNodeID, pv.Confirm = "PR_other", &cf
			s[2] = pv
		},
		"the head the artifact was read at": func(s []readmodel.Screen) {
			pv := s[2].(readmodel.ArtifactPreview)
			cf := *pv.Confirm
			cf.CommitOID, pv.Confirm = strings.Repeat("a", 40), &cf
			s[2] = pv
		},
		"a screen twice": func(s []readmodel.Screen) { s[2] = s[1] },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, _, _ := allThree(t)
			f.markSeen(t, review.SendPush)
			f.markSeen(t, review.SendEdit)
			f.markSeen(t, review.ArtifactItemName("plan"))
			screens, before := f.all(t), f.rows(t)
			good := slices.Clone(screens)
			spoil(screens)
			if _, err := f.approveAll(screens...); !errors.Is(err, ErrChanged) {
				t.Fatalf("approve = %v, want ErrChanged", err)
			}
			if f.rows(t) != before {
				t.Fatal("something was approved")
			}
			if _, err := f.approveAll(good...); err != nil {
				t.Errorf("as they were: %v", err)
			}
		})
	}
}

// Two TUIs press y at the same time: one set of approvals.
func TestApproveAllTwiceAtOnce(t *testing.T) {
	t.Parallel()
	f, _, _ := allThree(t)
	f.markSeen(t, review.SendPush)
	f.markSeen(t, review.SendEdit)
	f.markSeen(t, review.ArtifactItemName("plan"))
	screens := f.all(t)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Go(func() { _, errs[i] = f.approveAll(screens...) })
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) || !errors.Is(errors.Join(errs...), ErrStillSending) {
		t.Errorf("errs = %v, want one ErrStillSending", errs)
	}
	if n := f.countRows(t, `SELECT count(DISTINCT approval_id) FROM outbox WHERE state = 'pending'`); n != 3 {
		t.Errorf("%d approvals, want 3", n)
	}
}

// A hook put after the commits were seen: they are seen, what runs is not. One changed
// after it was seen is not seen, and one changed after the screen opened is ErrChanged.
func TestApproveAllPushRuns(t *testing.T) {
	t.Parallel()
	f, _, _ := allThree(t)
	f.markSeen(t, review.SendPush)
	f.git.setRuns(aHook)
	pv := f.together(t, readmodel.ScreenRespond)
	_, err := f.approveAll(pv...)
	if got := notSeen(t, err); got != "push-runs" {
		t.Fatalf("not seen: %q", got)
	}
	f.markSeen(t, review.SendPushRuns)
	other := aHook
	other.Value = "sha256:2"
	f.git.setRuns(other)
	if _, err := f.approveAll(pv...); !errors.Is(err, ErrChanged) {
		t.Errorf("another hook under an open screen = %v, want ErrChanged", err)
	}
	pv = f.together(t, readmodel.ScreenRespond)
	_, err = f.approveAll(pv...)
	if got := notSeen(t, err); got != "push-runs" {
		t.Errorf("another hook: not seen %q", got)
	}
	f.markSeen(t, review.SendPushRuns)
	if _, err := f.approveAll(pv...); err != nil {
		t.Errorf("seen: %v", err)
	}
}

// The pull request made by ApproveAll: its text and its commits must have been seen.
func TestApproveAllPublish(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	f.git.setRuns()
	pv := f.together(t, readmodel.ScreenPublish)
	_, err := f.approveAll(pv...)
	if got := notSeen(t, err); got != "publish push" {
		t.Fatalf("not seen: %q", got)
	}
	f.markSeen(t, review.SendPublish)
	f.markSeen(t, review.SendPush)
	if _, err := f.approveAll(pv...); err != nil {
		t.Errorf("approve: %v", err)
	}
}

// The push taken out: the reply linking to its commit cannot go without it; one that links
// to nothing goes, and the artifact stays bound to the head GitHub has. The screen approved
// alone has no such choice.
func TestApproveAllPushOff(t *testing.T) {
	t.Parallel()
	off := func(s readmodel.Screen) readmodel.RespondPreview {
		pv := s.(readmodel.RespondPreview)
		pv.PushOff = true
		return pv
	}
	f, _, _ := allThree(t)
	pv := off(f.together(t, readmodel.ScreenRespond)[0])
	if _, err := f.approveAll(pv); !errors.Is(err, ErrNeedsPush) {
		t.Errorf("a reply that links to it = %v, want ErrNeedsPush", err)
	}
	if _, err := f.publish.ApproveRespond(context.Background(), pubUser, pv); !errors.Is(err, ErrChanged) {
		t.Errorf("alone = %v, want ErrChanged", err)
	}

	for _, mode := range []string{readmodel.SendSubmit, readmodel.SendPending} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			pushOff(t, mode)
		})
	}
}

// pushOff sends a reply by mode and an artifact, the push taken out.
func pushOff(t *testing.T, mode string) {
	t.Helper()
	f := newSendFix(t)
	f.published(t)
	f.reviewed()
	f.syncPR(t)
	f.copyArts(t)
	f.git.setRuns()
	head := f.git.oid("feat/x")
	if _, err := f.review.DraftReply(context.Background(), pubUser, f.lineThread(t).ID, "このままにします"); err != nil {
		t.Fatal(err)
	}
	f.git.commit("feat/x", "more")
	f.proposeArt(t, pubUser, "plan", "# plan")
	f.markSeen(t, review.ArtifactItemName("plan"))
	screens := f.together(t, readmodel.ScreenRespond, readmodel.ScreenArtifact)
	rpv := screens[0].(readmodel.RespondPreview)
	rpv.PushOff, rpv.SendMode = true, mode
	if !rpv.Push {
		t.Fatal("nothing to push")
	}
	ops, err := f.approveAll(rpv, screens[1])
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	for _, o := range ops {
		switch {
		case o.Kind == outbox.KindPush:
			t.Error("it pushes")
		case o.Respond != nil && (o.Respond.Push || o.Respond.PushRuns != ""):
			t.Errorf("%s is of an approval that pushes", o.Kind)
		case o.Artifact != nil && o.Artifact.CommitOID != head:
			t.Errorf("the artifact is of %s, want %s", o.Artifact.CommitOID, head)
		}
	}
	f.send(t)
	if n := f.hub.wrote("AddThreadReply"); n != 1 {
		t.Errorf("replied %d times: %s", n, f.states(t))
	}
	for _, w := range f.hub.writesOf() {
		if w.op == "AddPendingReview" && w.commit != head {
			t.Errorf("the pending review is on %s, want %s", w.commit, head)
		}
	}
	if n := f.hub.wrote("AddPendingReview"); (n == 1) != (mode == readmodel.SendPending) {
		t.Errorf("%d pending reviews made", n)
	}
	if got, _ := f.remote.remoteOID("feat/x"); got != head {
		t.Errorf("GitHub's branch = %s, want %s", got, head)
	}
}

// A held rewrite does not stop the replies, nor do they throw it away; approving it again
// does, and only it (design-approve.md 3 章). Alone, it still stops them.
func TestApproveAllHeldEditOnItsOwn(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, _ := allThree(t)
	// (held as a rewrite of a title GitHub changed since)
	f.approveEdit(t)
	was := f.ghTitle()
	f.setGH("someone else's", f.ghBody())
	f.send(t)
	if f.editState(t) != "held" {
		t.Fatalf("the rewrite is %s", f.editState(t))
	}
	f.setGH(was, f.ghBody())
	f.syncPR(t)
	if _, err := f.publish.PrepareRespond(ctx, pubUser, f.change, false); !errors.Is(err, ErrUnfinished) {
		t.Errorf("alone = %v, want ErrUnfinished", err)
	}
	f.markSeen(t, review.SendPush)
	f.markSeen(t, review.SendEdit)
	if _, err := f.approveAll(f.together(t, readmodel.ScreenRespond)...); err != nil {
		t.Fatalf("the replies: %v", err)
	}
	if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE kind = 'update_pr' AND state = 'held'`); n != 1 {
		t.Error("the replies threw the held rewrite away")
	}
	if _, err := f.publish.PrepareTogether(ctx, pubUser, f.change, readmodel.ScreenEdit); !errors.Is(err, ErrStillSending) {
		t.Errorf("the rewrite while the replies wait = %v, want ErrStillSending", err)
	}
}

// Held operations of both approved again at once: each discarded once, the new ones in.
func TestApproveAllAgain(t *testing.T) {
	t.Parallel()
	f, _, _ := allThree(t)
	f.markSeen(t, review.SendPush)
	f.markSeen(t, review.SendEdit)
	f.markSeen(t, review.ArtifactItemName("plan"))
	if _, err := f.approveAll(f.all(t)...); err != nil {
		t.Fatal(err)
	}
	f.sql(t, `UPDATE outbox SET state = 'held' WHERE state = 'pending'`)
	held := f.countRows(t, `SELECT count(*) FROM outbox WHERE state = 'held'`)
	ops, err := f.approveAll(f.all(t)...)
	if err != nil {
		t.Fatalf("again: %v", err)
	}
	if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE state = 'discarded'`); n != held {
		t.Errorf("%d discarded, want %d", n, held)
	}
	if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE state = 'pending'`); n != len(ops) || n != held {
		t.Errorf("%d wait, %d approved, want %d", n, len(ops), held)
	}
}

// The accepted fix of an agent (@f) is what is pushed, and what is seen.
func TestApproveAllAcceptedFix(t *testing.T) {
	t.Parallel()
	f, _, _, oid := acceptedFix(t)
	f.git.setRuns()
	pv := f.together(t, readmodel.ScreenRespond)
	if !pv[0].(readmodel.RespondPreview).Push {
		t.Fatal("nothing to push")
	}
	_, err := f.approveAll(pv...)
	if got := notSeen(t, err); !strings.Contains(got, "push") {
		t.Fatalf("not seen: %q", got)
	}
	var ns *NotSeenError
	errors.As(err, &ns)
	for _, it := range ns.Items {
		f.markSeen(t, it.Item)
	}
	ops, err := f.approveAll(pv...)
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if ops[0].Kind != outbox.KindPush || ops[0].Respond.HeadOID != oid {
		t.Errorf("pushes %+v, want %s", ops[0].Respond, oid)
	}
}

// Another person's pull request: the line of the agent's and its kind of review must have
// been seen; a kind the user picked need not.
func TestApproveAllReview(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, line := drafted(t)
	w.propose(t, id, ProposeReviewInput{Event: review.EventRequestChanges, Reason: "why"})
	open := func() readmodel.ReviewPreview {
		t.Helper()
		s, err := w.publish.PrepareTogether(ctx, pubUser, id, readmodel.ScreenReview)
		if err != nil {
			t.Fatal(err)
		}
		pv := s.(readmodel.ReviewPreview)
		pv.Lines[0].Selected = true
		return pv
	}
	see := func(name review.SendItemName) {
		t.Helper()
		it, _ := w.itemNow(t, id, name)
		if err := w.review.MarkSendSeen(ctx, pubUser, id, name, review.SeenDigest(it)); err != nil {
			t.Fatal(err)
		}
	}
	pv := open()
	if pv.Event != readmodel.ReviewRequestChanges {
		t.Fatalf("event = %s", pv.Event)
	}
	_, err := w.approveAll(pv)
	if got := notSeen(t, err); got != "thread:"+line+" verdict" {
		t.Fatalf("not seen: %q", got)
	}
	see(review.ThreadItemName(review.ThreadID(line)))
	_, err = w.approveAll(pv)
	if got := notSeen(t, err); got != "verdict" {
		t.Fatalf("not seen: %q", got)
	}
	// A kind that is neither the proposal's nor said to be the user's.
	bad := pv
	bad.Event = readmodel.ReviewApprove
	if _, err := w.approveAll(bad); !errors.Is(err, ErrChanged) {
		t.Errorf("a kind from nowhere = %v, want ErrChanged", err)
	}
	see(review.SendVerdict)
	// The proposal rewritten after the screen opened, to a comment: the screen's kind is
	// nobody's now.
	w.propose(t, id, ProposeReviewInput{Event: review.EventComment, Reason: "why"})
	if _, err := w.approveAll(pv); !errors.Is(err, ErrChanged) {
		t.Errorf("the proposal rewritten = %v, want ErrChanged", err)
	}
	pv.EventPicked = true
	if _, err := w.approveAll(pv); err != nil {
		t.Errorf("the user's own pick: %v", err)
	}
}

// A draft left out: by the user it becomes a memo; set aside by the list (not seen), it
// stays a draft.
func TestApproveAllAside(t *testing.T) {
	t.Parallel()
	for _, aside := range []bool{false, true} {
		w, id, line := drafted(t)
		ctx := context.Background()
		if _, _, err := w.review.DraftReplyAt(ctx, pubUser, DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: "自分の"}); err != nil {
			t.Fatal(err)
		}
		pv := w.prepareReview(t, id)
		for i := range pv.Lines {
			l := &pv.Lines[i]
			l.Selected = l.ThreadID == line
			l.Aside = aside && !l.Selected
		}
		it, _ := w.itemNow(t, id, review.ThreadItemName(review.ThreadID(line)))
		if err := w.review.MarkSendSeen(ctx, pubUser, id, it.Name(), review.SeenDigest(it)); err != nil {
			t.Fatal(err)
		}
		if _, err := w.approveAll(pv); err != nil {
			t.Fatalf("aside %v: %v", aside, err)
		}
		memo := w.countRows(t, `SELECT count(*) FROM gh_replies WHERE thread_id != ? AND memo = 1`, line)
		if (memo == 1) == aside {
			t.Errorf("aside %v: %d memos", aside, memo)
		}
	}
}

// Only the user in the TUI: no agent, not the browser, not the sync.
func TestApproveAllWhoMay(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, _ := allThree(t)
	f.markSeen(t, review.SendPush)
	screens, before := f.together(t, readmodel.ScreenRespond), f.rows(t)
	for by, want := range map[actor.Actor]error{pubAgent: actor.ErrUserOnly, pubMCP: actor.ErrUserOnly, actor.UserWeb: actor.ErrTUIOnly,
		actor.UserAuto: actor.ErrUserOnly} {
		if _, err := f.publish.ApproveAll(ctx, by, SendSelection{Screens: screens}); !errors.Is(err, want) {
			t.Errorf("%s = %v, want %v", by, err, want)
		}
	}
	for name, s := range map[string]readmodel.Screen{"a merge": readmodel.MergePreview{ChangeID: f.change},
		"a base": readmodel.AlignBasePreview{ChangeID: f.change}} {
		if _, err := f.approveAll(s); err == nil {
			t.Errorf("%s was approved with others", name)
		}
	}
	if _, err := f.approveAll(); !errors.Is(err, outbox.ErrNothingToSend) {
		t.Errorf("nothing = %v", err)
	}
	if f.rows(t) != before {
		t.Error("something was approved")
	}
	f.publish.seen = nil
	if _, err := f.publish.ApproveAll(ctx, pubUser, SendSelection{Screens: screens}); !errors.Is(err, errNoSeenSigner) {
		t.Errorf("with nothing to check with = %v", err)
	}
}

// Of a group, a part can be approved: the item is marked and the rest waits. Without the
// group's id, an item of it is not approved. Items of one label go together or not at all.
func TestApproveAllGroup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, label := range []string{"", "pair"} {
		w, id, _ := drafted(t)
		w.published(t)
		w.syncPR(t)
		w.sendFix.propose(t, pubAgent, ptr("new title"), nil)
		w.markSeen(t, review.SendEdit)
		out, err := w.review.WithGroups(w.groups()).GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{
			{Change: id, Kind: readmodel.ScreenReview, Label: label}, {Change: w.change, Kind: readmodel.ScreenEdit, Label: label}}})
		if err != nil {
			t.Fatal(err)
		}
		epv, rpv := w.prepareEdit(t), w.reviewPicked(t, id)
		if _, err := w.approveAll(epv); !errors.Is(err, review.ErrInGroup) {
			t.Errorf("without the group = %v, want ErrInGroup", err)
		}
		sel := SendSelection{Screens: []readmodel.Screen{epv}, GroupID: out.GroupID, GroupRev: 1}
		if _, err := w.publish.ApproveAll(ctx, pubUser, sel); !errors.Is(err, review.ErrGroupChanged) {
			t.Errorf("another rev = %v, want ErrGroupChanged", err)
		}
		sel.GroupRev = 0
		if label != "" {
			if _, err := w.publish.ApproveAll(ctx, pubUser, sel); !errors.Is(err, ErrLabelSplit) || !strings.Contains(err.Error(), label) {
				t.Errorf("one of a label = %v, want ErrLabelSplit", err)
			}
			it, _ := w.itemNow(t, id, review.ThreadItemName(review.ThreadID(rpv.Lines[0].ThreadID)))
			if err := w.review.MarkSendSeen(ctx, pubUser, id, it.Name(), review.SeenDigest(it)); err != nil {
				t.Fatal(err)
			}
			sel.Screens = append(sel.Screens, rpv)
		}
		ops, err := w.publish.ApproveAll(ctx, pubUser, sel)
		if err != nil {
			t.Fatalf("label %q: %v", label, err)
		}
		want := "1:- 2:" + ops[0].ApprovalID
		if label != "" {
			want = "1:" + ops[len(ops)-1].ApprovalID + " 2:" + ops[0].ApprovalID
		}
		if got := w.approvedItems(t, out.GroupID); got != want || w.groupRev(t, out.GroupID) != "1" {
			t.Errorf("label %q: items %q, want %q, rev %s", label, got, want, w.groupRev(t, out.GroupID))
		}
	}
}
