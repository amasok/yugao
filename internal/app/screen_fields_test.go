package app

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// What becomes of an approval when one field of its screen is not what the screen was made
// with (openspec/changes/archive/2026-12-25-approval-flow design.md 2.3 (a)). The rows are written by hand:
// they are what the approvals did on 2026-12-25. A row that has to change is a change of
// what an approval checks: it needs its own design. A field with no row fails: say what
// becomes of it.

// ---- rows all the screens have ----

// screenRows are the rows of every screen: whose change it is, and who approves.
func screenRows() handlings {
	return handlings{
		"ChangeID":  refusedWith(ErrChangeNotFound),
		"ChangeID=": refusedAny, // "" is the change of the branch checked out: here, one with none
		"ViewerID":  sent,       // in the fingerprint; GitHub is asked again who sends
		"ViewerID=": checked,
		"Viewer":    kept, // the login is signed with the operations
	}
}

// prRows are the rows of the screens on a pull request there already.
func prRows() handlings {
	return rowsOf(screenRows(),
		rows(checked, "Owner Name Number PRNodeID"),
		rows(told("shown only: Owner and Name are what is compared"), "Repo"))
}

const (
	whyShownRow  = "how the row is shown: the draft is compared by its ids and its body"
	whyNotPicked = "of a row not picked: nothing of it is sent"
	whyTogether  = "of the list of what to send: only ApproveAll looks at it"
)

// sendItemRows are the rows of a picked row's SendItem, at path (with its "[]").
func sendItemRows(path string) handlings {
	return rowsOf(
		rows(checked, under(path, "ThreadID ReplyID Body CanSend")),
		rows(sent, under(path, "Selected")),
		rows(told(whyShownRow), under(path, "Label WrittenBy AuthorKind Hidden[]+ Hidden[] Hidden[]- Why Memo Proposal")),
		rows(told(whyTogether), under(path, "Aside")))
}

// unpickedRows are the rows of a row the user put out, at path: its draft becomes a memo.
func unpickedRows(path string) handlings {
	return rowsOf(
		rows(told(whyNotPicked), under(path, "ThreadID Body")),
		rows(kept, under(path, "ReplyID CanSend"))) // which draft becomes a memo, and that it does
}

// under are the names under path.
func under(path, names string) string {
	fs := strings.Fields(names)
	for i, f := range fs {
		fs[i] = path + "." + f
	}
	return strings.Join(fs, " ")
}

// ---- publish_pr ----

func approvePublish(p *Publish, ctx context.Context, by actor.Actor, pv readmodel.PublishPreview) ([]outbox.Op, error) {
	return p.Approve(ctx, by, ApproveInputOf(pv))
}

func publishFieldRows() handlings {
	return rowsOf(screenRows(),
		rows(checked, "Repo Base BaseOID Head HeadOID PushURL Title Body PushRunsOf TaskLink RepoID="),
		rows(kept, "RepoID"), // GitHub's id of the repository checked by its name: signed, not in the fingerprint
		rows(sent, "Draft TaskOff TaskLink="),
		rows(checked, "Stack+"), // (no layer in it)
		rows(told("nothing is held or failed: approving again is approving"), "Reapprove"),
		rows(told("the remote's name here: the push goes to PushURL"), "Remote"),
		rows(told("how the base's oid was read: Base and BaseOID are compared"), "BaseRef"),
		rows(told("GitHub's branch as it was read: the push is of HeadOID, whatever it was"), "RemoteHas RemoteOID"),
		rows(told("the commits up to HeadOID, which is compared"),
			"Commits[]+ Commits[]- Commits[].OID Commits[].Subject Commits[].Unreviewed Commits[].Plans[]+ Commits[].Plans[]- Commits[].Plans[].Thread Commits[].Plans[].Version"),
		rows(told("a count to know, not what is sent"), "Unresolved Local BodyThreads Unreviewed UnreviewedOf"),
		rows(told("words to know"), "Warnings[]+ Warnings[]- Warnings[] Changed[]+ Changed[]- Changed[]"),
		pushRunRows(),
		rows(told("where the link was read, or why there is none: TaskLink is what is compared"), "TaskFrom TaskNote"),
		rows(told("the body as shown with the link: made again of Body and TaskLink"), "BodyWithTask"),
		// Two picked, one not, and one that cannot be.
		rows(sent, "Reviewers[]- Reviewers[].Selected"),
		rows(refusedWith(ErrPickedUnknown), "Reviewers[].ID Reviewers[].Name Reviewers[].Team Reviewers[3].Selected"),
		rows(told("the last one is not picked"), "Reviewers[]+"),
		rows(told("why it is on the screen: who may be picked is what the screen was made with"), "Reviewers[].Source Reviewers[].Why"),
		rows(told(whyNotPicked), "Reviewers[2]- Reviewers[2].ID Reviewers[2].Name Reviewers[2].Team Reviewers[3]- Reviewers[3].ID Reviewers[3].Name Reviewers[3].Team"))
}

func pushRunRows() handlings {
	return rows(told("what runs on push as shown (the first of them): PushRunsOf is of all of them"),
		"PushRuns[]+ PushRuns[]- MorePushRuns "+under("PushRuns[]", "Kind Name Value Hidden Scope Origin InRepo Usual Command"))
}

func TestScreenFieldsPublish(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.hub.knows("octocat", "hubot", "octo/core")
	f.withReviewers("hubot", "nobody")
	if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, []string{"octocat", "octo/core"}); err != nil {
		t.Fatal(err)
	}
	f.git.taskFile, f.git.taskErr = outbox.TaskFile{Data: []byte(`{"task":"12345"}`), Where: ".asana.json"}, nil
	f.git.runs = aPushRun()
	ft := newFieldTrials[readmodel.PublishPreview](publishFieldRows())
	pv := f.prepare(t)
	pv.Warnings, pv.Commits[0].Plans = shownText(), []readmodel.CommitPlan{{Thread: "th_1", Version: 1}} // (told only)
	a := tryOn(f.pubFix, f.publish, f.change, approver(approvePublish))
	ft.on(t, "first", a, pv, handlings{"Reviewers[0] twice": refusedAny}, map[string]func(*readmodel.PublishPreview){
		"Reviewers[0] twice": func(pv *readmodel.PublishPreview) { pv.Reviewers = append(pv.Reviewers, pv.Reviewers[0]) },
	})
	a.end(f.pubFix)

	// Approving again what is held: the head moved on after the approval.
	if _, err := f.publish.Approve(ctx, pubUser, ApproveInputOf(pv)); err != nil {
		t.Fatal(err)
	}
	f.git.commit("feat/x", "more")
	f.send(t)
	again, err := f.publish.Prepare(ctx, pubUser, f.change, true)
	if err != nil {
		t.Fatal(err)
	}
	a = tryOn(f.pubFix, f.publish, f.change, approver(approvePublish))
	ft.on(t, "again", a, again, handlings{"Reapprove": refusedWith(ErrUnfinished)}, nil)
	ft.done(t, "Stack")
}

// layersFieldRows are the rows of the screen of several layers: the layers are what is
// approved, each compared as a screen of its own.
func layersFieldRows() handlings {
	const layer, shown = "Stack.Layers[]", "the layers are what is compared and sent, the last of them the screen's change"
	return rowsOf(
		rows(refusedWith(ErrChangeNotFound), "ChangeID"),
		rows(refusedAny, "ChangeID= Stack-"),
		rows(checked, "Repo RepoID PushURL ViewerID"),
		rows(kept, "Viewer"),
		rows(told(shown), "Remote RemoteHas RemoteOID Base BaseOID BaseRef Head HeadOID Title Body Draft Unresolved Local BodyThreads Unreviewed UnreviewedOf"),
		rows(told(shown), "Warnings[]+ Reapprove Changed[]+ PushRunsOf TaskLink TaskFrom TaskNote TaskOff BodyWithTask Reviewers[]+ Reviewers[]- "+
			under("Reviewers[]", "ID Name Team Source Selected Why")),
		rows(told(shown), "Commits[]+ Commits[]- "+under("Commits[]", "OID Subject Unreviewed Plans[]+")),
		pushRunRows(),

		rows(checked, layer+"+ "+layer+"- "+under(layer, "ChangeID Repo RepoID ViewerID PushURL Base BaseOID Head HeadOID Title Body PushRunsOf TaskLink")),
		rows(sent, under(layer, "Draft Reviewers[].Selected")),
		rows(told("the screen's own is what is signed, and the ids of all are one"), under(layer, "Viewer")),
		rows(told("one alone: as in TestScreenFieldsPublish"), under(layer, "Remote RemoteHas RemoteOID BaseRef Unresolved Local BodyThreads Unreviewed UnreviewedOf "+
			"Warnings[]+ Reapprove Changed[]+ TaskFrom TaskNote BodyWithTask PushRuns[]+ PushRuns[]- MorePushRuns")),
		rows(told("one alone: as in TestScreenFieldsPublish"), under(layer+".PushRuns[]", "Kind Name Value Hidden Scope Origin InRepo Usual Command")),
		rows(told("the commits up to HeadOID, which is compared"), under(layer, "Commits[]+ Commits[]-")+" "+
			under(layer+".Commits[]", "OID Subject Unreviewed Plans[]+")),
		rows(told("there is no link here"), under(layer, "TaskOff")),
		rows(told("it is not picked here"), under(layer, "Reviewers[]+ Reviewers[]-")+" "+under(layer+".Reviewers[]", "ID Name Team Source Why")),
		rows(told("a layer is of one pull request (ApproveInputOf)"), under(layer, "Stack+")),

		rows(told("the layers there already, as shown: the lowest's base is compared"), "Stack.Under[]+ Stack.Under[]- "+
			under("Stack.Under[]", "Number Head Mine")+" Stack.Trunk"),
		rows(sent, "Stack.Stack Stack.CanStack Stack.AddTo"), // (GitHub's stack is asked before it is added to: outbox.StackingCheck)
		rows(told("words, and a count"), "Stack.Why Stack.Size"),
		rows(told("for the browser's server's log only"), "Stack.Unread"),
		rows(told("an agent's proposal, as shown: Stack is what the user chose"), under("Stack.Advice", "Choice Why Kept")),
		rows(refusedWith(outbox.ErrBadPublishLayers), "Stack.With[]+"), // (one alone is added to)
		rows(checked, "Stack.With[]-"),                                 // (the pull request below is there)
		rows(checked, under("Stack.With[]", "Number NodeID Head")))
}

func TestScreenFieldsPublishStack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.published(t)
	f.hub.knows("octocat")
	f.withReviewers("octocat")
	f.git.runs = aPushRun()
	f.git.setTracking("origin/feat/x", f.git.oid("feat/x"))
	f.hub.inStack = outbox.StackState{Number: 900, Whole: true, Pulls: []outbox.StackPull{{NodeID: "PR_1", Number: 1, State: review.PROpen, Mine: true, Branch: "feat/x"}}}
	for _, b := range [][2]string{{"feat/y", "feat/x"}, {"feat/z", "feat/y"}} {
		f.git.setBranch(b[0], f.git.oid(b[1]))
		f.git.commit(b[0], "add "+b[0])
		c, err := f.review.StartReview(ctx, pubAgent, StartInput{Head: b[0], Base: b[1], Title: "変更 " + b[0]})
		if err != nil {
			t.Fatal(err)
		}
		f.change = string(c.ID)
	}
	pv := f.prepare(t)
	if pv.Stack == nil || len(pv.Stack.Layers) != 2 || len(pv.Stack.With) != 1 || len(pv.Stack.Under) != 1 {
		t.Fatalf("screen = %+v", pv.Stack)
	}
	a := tryOn(f.pubFix, f.publish, f.change, approver(approvePublish))
	ft := newFieldTrials[readmodel.PublishPreview](layersFieldRows())
	ft.on(t, "stack", a, pv, nil, nil)
	ft.doneIn(t, "Stack")
}

// ---- respond_pr ----

func respondRows() handlings {
	return rowsOf(prRows(),
		rows(checked, "Head LocalOID Push PushOff PushURL PushRunsOf SendMode Fix+"),
		rows(sent, "GitHubOID"), // GitHub's: compared with GitHub's when it is sent
		rows(told("\"\" is to send at once, as the screen's"), "SendMode="),
		rows(told("nothing is held or failed: approving again is approving"), "Reapprove"),
		rows(told("the remote's name here: the push goes to PushURL"), "Remote"),
		rows(told("the commits up to LocalOID, which is compared"),
			"Commits[]+ Commits[]- Commits[].OID Commits[].Subject Commits[].Unreviewed Commits[].Plans[]+ Commits[].Plans[]- Commits[].Plans[].Thread Commits[].Plans[].Version"),
		rows(told("a count to know, not what is sent"), "Unreviewed UnreviewedOf Unshown LineMemos"),
		rows(told("words to know"), "Warnings[]+ Warnings[]- Warnings[]"),
		pushRunRows(),
		// A reply with a resolve, the conversation's, and one the user put out.
		rows(sent, "Replies[]-"),
		sendItemRows("Replies[]"),
		rows(checked, "Replies[].NodeID Replies[].Kind Replies[0].CanResolve Replies[1].Resolve"),
		rows(sent, "Replies[0].Resolve"),
		rows(told("only a picked resolve needs it"), "Replies[].CanResolve"),
		rows(told("the pull request's title as GitHub gave it, shown only: Number and PRNodeID are compared"), "Title"),
		rows(told("shown only: whose thread it is was kept when the screen was made (isMine)"), "Replies[].Mine Resolves[].Mine"),
		rows(told("the last one is put out"), "Replies[]+"),
		rows(kept, "Replies[2]-"), // its draft is not made a memo
		unpickedRows("Replies[2]"),
		rows(told(whyNotPicked), "Replies[2].NodeID Replies[2].Kind Replies[2].Resolve"),
		// A resolve without a reply.
		rows(sent, "Resolves[]- Resolves[].Selected"),
		rows(checked, "Resolves[]+ Resolves[].ThreadID Resolves[].NodeID Resolves[].CanSend"), // (a thread is resolved once)
		rows(told("a resolve has no draft"), under("Resolves[]", "ReplyID Body Kind Resolve WrittenBy AuthorKind Hidden[]+ Hidden[] Hidden[]- Memo Proposal Aside")),
		rows(told("shown only"), "Resolves[].Label Resolves[].Why"),
		rows(told("CanSend is what a resolve without a reply goes by"), "Resolves[].CanResolve"),
		// One who reviewed and two proposed, all picked; one not; and one that cannot be.
		rows(sent, "Reviewers[]- Reviewers[].Selected"),
		rows(refusedWith(ErrPickedUnknown), under("Reviewers[]", "ID Login Team Requested")+" Reviewers[4].Selected"),
		rows(told("the last one is not picked"), "Reviewers[]+"),
		rows(told("why it is on the screen: who may be picked is what the screen was made with"), under("Reviewers[]", "Source State Left Why")),
		rows(told(whyNotPicked), "Reviewers[3]- "+under("Reviewers[3]", "ID Login Team Requested")+" Reviewers[4]- "+under("Reviewers[4]", "ID Login Team Requested")),
		rows(refusedWith(ErrPendingExists), "PendingReview+"))
}

// respondScreens is a pull request answered: a reply to a thread (resolved with it), one to
// the conversation, one draft the user puts out, and a resolve without a reply.
func respondScreen(t *testing.T) (*sendFix, readmodel.RespondPreview) {
	t.Helper()
	ctx := context.Background()
	f, line, _ := fixed(t)
	f.hub.edit(1, func(p *hubPR) {
		p.threads = append(p.threads, viewersThread(p, "PRRT_2"), viewersThread(p, "PRRT_3"))
	})
	f.syncPR(t)
	f.hub.knows("octocat", "hubot", "octo/core")
	f.withReviewers("hubot", "nobody")
	if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, []string{"octocat", "octo/core"}); err != nil {
		t.Fatal(err)
	}
	f.git.runs = aPushRun()
	for _, th := range f.ghThreads(t) {
		var err error
		switch {
		case th.ID == line.ID:
		case firstBody(th) == "PRRT_3":
			_, err = f.review.SetResolveOnSend(ctx, pubUser, th.ID, true)
		default:
			_, err = f.review.DraftReply(ctx, pubUser, th.ID, "はい")
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	pv := f.prepareRespond(t)
	if len(pv.Replies) != 3 || pv.Replies[1].NodeID != "" || len(pv.Resolves) != 1 || len(pv.Reviewers) != 5 {
		t.Fatalf("not the screen expected: %s", asJSON(pv))
	}
	pv.Replies[2].Selected = false
	return f, pv
}

// viewersThread is a review thread of p the viewer started, with its id as the comment.
func viewersThread(p *hubPR, id string) *hubThread {
	first := p.threads[0]
	return &hubThread{id: id, path: first.path, line: first.line, commit: first.commit,
		comments: []hubComment{hubCommentOf("c_"+id, "me", "OWNER", id, first.comments[0].at)}}
}

func TestScreenFieldsRespond(t *testing.T) {
	t.Parallel()
	f, pv := respondScreen(t)
	fillRespond(&pv)
	// The same stacked on the pending review GitHub has: the conversation's reply cannot be.
	f.hub.setPending(1, &hubPending{id: "PRR_p", commit: pv.GitHubOID})
	pending := f.preparePending(t, false)
	pending.UnpickBlocked()
	pending.Replies[2].Selected = false
	fillRespond(&pending)
	none := pending // and stacked on one this approval makes
	none.PendingReview, none.Replies = nil, slices.Clone(pv.Replies)

	a := tryOn(f.pubFix, f.publish, f.change, approver((*Publish).ApproveRespond))
	ft := newFieldTrials[readmodel.RespondPreview](respondRows())
	ft.on(t, "submit", a, pv, handlings{
		// A thread goes once (#365), its reply and its resolve: the screen's values are not
		// trusted to hold each once.
		"Replies[0] twice":         checked,
		"Replies[0] resolve twice": checked,
		"Reviewers[0] twice":       refusedAny,
		"SendMode:pending":         sent,
		// The kinds there are, of the other sort of thread.
		"Replies[1].Kind:reply_thread": checked,
		"Replies[0].Kind:comment_pr":   checked,
	}, map[string]func(*readmodel.RespondPreview){
		"Replies[1].Kind:reply_thread": func(pv *readmodel.RespondPreview) { pv.Replies[1].Kind = string(outbox.KindReply) },
		"Replies[0].Kind:comment_pr": func(pv *readmodel.RespondPreview) { // (alone: there is one comment at most)
			pv.Replies = pv.Replies[:1]
			pv.Replies[0].Kind = string(outbox.KindComment)
		},
		"Replies[0] twice": func(pv *readmodel.RespondPreview) { pv.Replies = append(pv.Replies, pv.Replies[0]) },
		"Replies[0] resolve twice": func(pv *readmodel.RespondPreview) { // with its reply, and in a row of its own
			it := pv.Replies[0]
			it.Kind, it.ReplyID, it.Body, it.Resolve, it.CanSend = string(outbox.KindResolve), "", "", false, true
			pv.Resolves = append(pv.Resolves, it)
		},
		"Reviewers[0] twice": func(pv *readmodel.RespondPreview) { pv.Reviewers = append(pv.Reviewers, pv.Reviewers[0]) },
		"SendMode:pending":   func(pv *readmodel.RespondPreview) { pv.SendMode = readmodel.SendPending },
	})
	ft.on(t, "pending", a, pending, rowsOf(
		rows(refusedWith(ErrPendingExists), "SendMode="), // to send at once
		rows(sent, "PendingReview- PendingReview.CommitOID"),
		rows(told("shown only: GitHub is asked again for the pending review"), under("PendingReview", "NodeID Comments HasBody")),
		// The conversation's reply is put out, for it is blocked, not by the user: its draft
		// stays as it is.
		rows(told("the conversation's reply is blocked"), "Replies[1]- "+under("Replies[1]", "ThreadID ReplyID Body CanSend NodeID Resolve")),
		rows(refusedWith(ErrPendingNoBody), "Replies[1].Selected"),
		rows(kept, "Replies[1].Kind")), nil) // not blocked, then: put out by the user
	ft.on(t, "pending, none there", a, none, rowsOf(
		rows(sent, "SendMode="), // to send at once
		rows(refusedWith(ErrPendingNoBody), "PendingReview+")), nil)
	ft.done(t, "Fix")
}

// fillRespond puts what is told only where the screen has none.
func fillRespond(pv *readmodel.RespondPreview) {
	pv.Commits = slices.Clone(pv.Commits)
	pv.Commits[0].Plans = []readmodel.CommitPlan{{Thread: "th_1", Version: 1}}
	pv.Resolves = slices.Clone(pv.Resolves)
	pv.Resolves[0].Hidden = shownText()
	for i := range pv.Replies {
		pv.Replies[i].Hidden = shownText()
	}
}

// With the accepted fix (@f): it is what is pushed.
func TestScreenFieldsRespondFix(t *testing.T) {
	t.Parallel()
	f, _, _, _ := acceptedFix(t)
	pv := f.prepareRespond(t)
	if pv.Fix == nil || len(pv.Replies) != 0 || len(pv.Reviewers) != 1 || pv.Reviewers[0].Selected {
		t.Fatalf("not the screen expected: %s", asJSON(pv))
	}
	pv.Fix.Warns = []readmodel.FixWarn{{Why: "shown"}} // (told only)
	a := tryOn(f.pubFix, f.publish, f.change, approver((*Publish).ApproveRespond))
	ft := newFieldTrials[readmodel.RespondPreview](respondRows())
	ft.on(t, "fix", a, pv, rowsOf(
		rows(told(whyNotPicked), "Resolves[]+ Reviewers[]- "+under("Reviewers[]", "ID Login Team Requested")),
		rows(checked, "Fix- Fix.Request Fix.OID GitHubOID"), // (asked on GitHub's head)
		rows(told("GitHubOID is compared with the head it was asked on"), "Fix.HeadOID"),
		rows(told("where its commit is: Fix.OID is compared"), "Fix.Worktree Fix.Branch"),
		rows(told("what its commit changes, and the agent's word: shown only"),
			under("Fix.Files[]", "Path Status Added Deleted Binary")+" Fix.Files[]+ Fix.Files[]- Fix.Warns[]+ Fix.Warns[]- Fix.Warns[].Path Fix.Warns[].Why Fix.DiffBytes Fix.Dirty Fix.Unchecked Fix.Note"),
		rows(told("no reply is sent with it"), "PendingReview+")), nil)
	ft.doneIn(t, "Fix")
}

// ---- merge_pr ----

const whyFollowed = "a warning that yugao took the base by itself: Base is what is compared"

func mergeRows() handlings {
	return rowsOf(prRows(),
		rows(checked, "Head HeadOID Base BaseRepo"),
		rows(refusedWith(outbox.ErrBadMethod), "Method Methods[1] Methods[1]-"), // the method chosen
		rows(told("another method than the one chosen"), "Methods[] Methods[]- Methods[]+"),
		rows(told("GitHub's state when the screen was made: GitHub refuses a merge it does not allow"),
			"Approvers[]+ Approvers[] Approvers[]- ReviewDecision ChecksState FailedChecks[]+ FailedChecks[] FailedChecks[]- MergeState Mergeable"),
		rows(told("words to know"), "Warnings[]+ Warnings[]- Warnings[] Notes[]+ Notes[]- Notes[]"),
		rows(told("what is held is discarded whatever it says"), "Reapprove"),
		rows(told(whyFollowed), "BaseFollowed- "+under("BaseFollowed", "ID Kind From To Commits At")),
		cleanupRows())
}

// cleanupRows are the rows of what is removed after the merge, all of it chosen: the
// worktree, its branch, GitHub's branch, the base's fast-forward and @f's worktree. It is
// signed as the screen has it, and looked at again before it is removed.
func cleanupRows() handlings {
	const item = "Cleanup.Items[]"
	return rowsOf(
		rows(sent, "Cleanup- "+item+"- "+under(item, "Step Can On Layer")), // (of a layer, there being none: not chosen)
		rows(told("of a stack's merge"), "Cleanup.In "+item+".Number"),
		rows(told("the last step twice is one"), item+"+"),
		rows(told("shown only"), "Cleanup.Unread "+under(item, "Shown None Why Names[]+ Names[]- Names[] URL MoreRuns Runs[]+ Runs[]- Ignored.Names[]+ Ignored.Names[]- Ignored.Names[] Ignored.TooMany")+" "+
			under(item+".Runs[]", "Kind Name Value Hidden Scope Origin InRepo Usual Command Use")),
		rows(told("only the base's step has one"), item+".Base+"),
		// The change's worktree (with ignored files) and its branch, which is the merge's.
		rows(sent, "Cleanup.Items[0].Path Cleanup.Items[0].Ignored.Count"),
		rows(refusedWith(outbox.ErrBadCleanup), "Cleanup.Items[0].Path= Cleanup.Items[0].Branch Cleanup.Items[0].Ignored.Digest Cleanup.Items[1].Branch"),
		rows(sent, "Cleanup.Items[1].Branch="), // no local branch is removed
		rows(told("a local branch has no path"), "Cleanup.Items[1].Path Cleanup.Items[1].Ignored.Count Cleanup.Items[1].Ignored.Digest"),
		// The fix's worktree (with none).
		rows(sent, "Cleanup.Items[4].Path Cleanup.Items[4].Branch"),
		rows(refusedWith(outbox.ErrBadCleanup), "Cleanup.Items[4].Path= Cleanup.Items[4].Branch= Cleanup.Items[4].Ignored.Count"),
		rows(told("no ignored file goes with it"), "Cleanup.Items[4].Ignored.Digest"),
		rows(told("GitHub's branch is the merge's Head, which is compared"), under("Cleanup.Items[2]", "Path Branch Ignored.Count Ignored.Digest")),
		rows(told("Base has the base's"), under("Cleanup.Items[3]", "Path Branch Ignored.Count Ignored.Digest")),
		rows(sent, "Cleanup.Items[3].Base- Cleanup.Items[3].Base.Worktree Cleanup.Items[3].Base.URL"),
		rows(refusedWith(outbox.ErrBadCleanup), under("Cleanup.Items[3].Base", "Branch OID Runs URL="))) // not of their form
}

func TestScreenFieldsMerge(t *testing.T) {
	t.Parallel()
	f := cleanableAll(t)
	pv := f.plan(t)
	c := pv.Cleanup.Items
	if len(c) != 5 || c[0].Step != review.CleanupWorktree || c[1].Step != review.CleanupBranch || c[2].Step != review.CleanupGHBranch ||
		c[3].Step != review.CleanupBase || c[4].Step != review.CleanupFix {
		t.Fatalf("not the steps expected: %s", asJSON(c))
	}
	for i := range c {
		c[i].On = true
	}
	c[0].Ignored = review.IgnoredFiles{Count: 3, Digest: strings.Repeat("a", 64), Names: []string{".env"}}
	// (told only)
	c[0].Names, c[3].Runs = shownText(), []readmodel.FFRun{{Use: "shown"}}
	pv.FailedChecks, pv.Warnings, pv.Notes = shownText(), shownText(), shownText()
	pv.BaseFollowed = &readmodel.AutoFollow{ID: 1, Kind: "base", From: "feat/a", To: "main"}
	none := pv
	none.Cleanup = nil

	a := tryOn(f.pubFix, f.publish, f.change, approver((*Publish).ApproveMerge))
	ft := newFieldTrials[readmodel.MergePreview](rowsOf(mergeRows(), rows(checked, "Stack+")))
	ft.on(t, "cleaned up", a, pv, handlings{"Method:REBASE": sent}, map[string]func(*readmodel.MergePreview){
		"Method:REBASE": func(pv *readmodel.MergePreview) { pv.Method = outbox.MethodRebase },
	})
	ft.on(t, "nothing cleaned up", a, none, handlings{"Cleanup+": told("nothing is chosen in it")}, nil)
	ft.done(t, "Stack")
}

// stackRows are the rows of the merge of a stack's layers: they are what is compared, not
// the pull request the screen was opened on.
func stackRows() handlings {
	const layer = "Stack.Layers[]"
	return rowsOf(screenRows(),
		rows(checked, "Owner Name PRNodeID= Base BaseRepo"),
		rows(told("the layers are what is compared"), "Repo Number PRNodeID Head HeadOID"),
		rows(refusedWith(outbox.ErrBadMethod), "Method Methods[1] Methods[1]-"),
		rows(told("another method than the one chosen"), "Methods[] Methods[]- Methods[]+"),
		rows(told("of the layers, not of the screen's own"),
			"Approvers[]+ ReviewDecision ChecksState FailedChecks[]+ MergeState Mergeable Warnings[]+ Notes[]+ Reapprove"),
		rows(told("the merge of a stack cleans nothing up"), "Cleanup+"),
		rows(told(whyFollowed), "BaseFollowed+"),
		rows(checked, "Stack- Stack.Merging Stack.Max"), // (more than there are; as a merge of one, the base is not its own)
		rows(sent, "Stack.Number"),
		rows(told("the ones above those merged"), layer+"+"),
		rows(checked, layer+"- "+under(layer, "Number PRNodeID ChangeID Head HeadOID")),
		rows(told("GitHub's state and words when the screen was made: GitHub refuses a merge it does not allow"),
			under(layer, "Title Author Approvers[]+ Approvers[] Approvers[]- ReviewDecision ChecksState FailedChecks[]+ FailedChecks[] FailedChecks[]- Warnings[]+ Warnings[] Warnings[]- Reapprove Threads Open Why")))
}

func TestScreenFieldsMergeStack(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	pv := f.prepareMerge(t)
	low := readmodel.MergeStackLayer{Number: pv.Number, PRNodeID: pv.PRNodeID, ChangeID: f.change, Head: pv.Head, HeadOID: pv.HeadOID,
		Approvers: shownText(), FailedChecks: shownText(), Warnings: shownText()}
	top := low
	top.Number, top.PRNodeID, top.ChangeID, top.Head = 2, "PR_2", "chg_01J00000000000000000000002", "feat/y"
	f.git.setBranch("feat/y", strings.Repeat("e", 40))
	top.HeadOID = f.git.oid("feat/y")
	f.updateStore(t, func(tx Tx) error {
		c, err := tx.Change(review.ChangeID(f.change))
		if err != nil {
			return err
		}
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		c.ID, c.PRNumber, c.PRNodeID, c.HeadBranch, c.BaseBranch = review.ChangeID(top.ChangeID), top.Number, top.PRNodeID, "feat/y", "feat/x"
		if err := tx.InsertChange(c); err != nil {
			return err
		}
		return tx.SetPRLinkSig(c.ID, mac(testLinkKey, review.LinkOf(c, m).Message()))
	})
	pv.ChangeID, pv.Number, pv.PRNodeID, pv.Head, pv.HeadOID = top.ChangeID, top.Number, top.PRNodeID, top.Head, top.HeadOID // (opened there)
	pv.Approvers, pv.Stack = nil, &readmodel.MergeStack{Number: 900, Layers: []readmodel.MergeStackLayer{low, top}, Merging: 2, Max: 2}

	a := tryOn(f.pubFix, f.publish, top.ChangeID, approver((*Publish).ApproveMerge))
	ft := newFieldTrials[readmodel.MergePreview](stackRows())
	ft.on(t, "stack", a, pv, handlings{"Method:REBASE": sent}, map[string]func(*readmodel.MergePreview){
		"Method:REBASE": func(pv *readmodel.MergePreview) { pv.Method = outbox.MethodRebase },
	})
	ft.doneIn(t, "Stack")
}

// ---- edit_pr ----

func TestScreenFieldsEdit(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.propose(t, pubAgent, ptr("new title"), ptr("new body"))
	pv := f.prepareEdit(t)
	pv.Warnings = shownText() // (told only)
	a := tryOn(f.pubFix, f.publish, f.change, approver((*Publish).ApproveEdit))
	ft := newFieldTrials[readmodel.EditPreview](rowsOf(prRows(),
		rows(checked, "SetTitle BeforeTitle AfterTitle SetBody BeforeBody AfterBody ProposedBy"),
		rows(refusedWith(outbox.ErrEditUnchanged), "HasProposal"),
		rows(told("a rewrite held is discarded whatever it says (TestScreenGatesEdit)"), "Reapprove"),
		rows(told("when GitHub was read: what it read is compared (the befores)"), "ReadAt"),
		rows(told("how the proposal's writer and time are shown: ProposedBy is compared"), "ProposerKind ProposedAt"),
		rows(told("made of the before and the after, which are compared"),
			"BodyDiff[]+ BodyDiff[]- BodyDiff[].Op BodyDiff[].Text Added Removed Markers CRLF"),
		rows(told("the screen refuses y by it; an approval that changes nothing is refused by Set*"), "Unchanged"),
		rows(told("words to know"), "Warnings[]+ Warnings[]- Warnings[]"),
		rows(told("a count to know, not what is sent"), "BodyThreads")))
	ft.on(t, "edit", a, pv, nil, nil)
	ft.done(t, "")
}

// ---- review_pr ----

const (
	whyNoSuggestion = "no suggestion to withdraw it stands"
	whyUsersKind    = "the user picked the kind: the proposal is only shown"
)

func reviewRows() handlings {
	return rowsOf(prRows(),
		rows(checked, "HeadOID SendMode"),
		rows(refusedWith(outbox.ErrBadEvent), "Event"),
		rows(refusedWith(ErrPendingExists), "PendingReview+"),
		rows(told("the pull request's, shown only"), "Title Author"),
		rows(told("words to know"), "Warnings[]+ Warnings[]- Warnings[] OldBody ApproveProposalRefused"),
		rows(told(whyTogether), "EventPicked"),
		rows(told("nothing is held or failed: approving again is approving"), "Reapprove"),
		rows(told("one told that was not withdrawn hides nothing"), "WithdrawnTold[]+ WithdrawnTold[]- WithdrawnTold[]"),
		rows(told(whyUsersKind), "FromProposal Proposal- "+under("Proposal", "Event SendMode Reason By At Current SentAfter")),
		// The conversation's draft.
		rows(sent, "Body-"),
		sendItemRows("Body"),
		rows(told("the body has no place, and is over no limit"), under("Body", "Path Side StartLine Line Capped")),
		rows(told("only a line comment is suggested to be withdrawn"), "Body.Suggested- "+
			under("Body.Suggested", "ID ThreadID Body WrittenBy Version Memo Reason SuggestedBy Request Head SuggestedHead Moved At")),
		rows(told("the screen's memory only"), "Body.Unpicked Lines[].Unpicked"),
		// Line comments: the last is one the user put out.
		rows(sent, "Lines[]-"),
		sendItemRows("Lines[]"),
		rows(checked, under("Lines[]", "Path Side StartLine Line")),
		rows(told(whyNoSuggestion), "Lines[].Suggested+"),
		rows(told("it is picked: over the limit or not is only why one is not"), "Lines[].Capped"),
		// Replies to threads: one resolved with it, and one the user put out.
		rows(sent, "Replies[]- Replies[0].Resolve"),
		sendItemRows("Replies[]"),
		rows(checked, "Replies[].NodeID Replies[0].CanResolve Replies[0].Mine"),
		rows(told("all of them are replies to threads"), "Replies[].Kind"),
		// A resolve without a reply.
		rows(sent, "Resolves[]- Resolves[].Selected"),
		rows(checked, "Resolves[]+ "+under("Resolves[]", "ThreadID NodeID CanResolve Mine")),
		rows(told("a resolve has no draft"), under("Resolves[]", "ReplyID Body Kind Resolve WrittenBy AuthorKind Hidden[]+ Hidden[] Hidden[]- Memo Proposal Aside")),
		rows(told("CanResolve and Mine are what a resolve goes by"), "Resolves[].Label Resolves[].Why Resolves[].CanSend"))
}

// putOutRows are the rows of the line and of the reply the user put out (reviewScreen).
func putOutRows() handlings {
	return rowsOf(
		rows(kept, "Lines[2]- Lines[2].Capped"), // its draft is not made a memo
		unpickedRows("Lines[2]"),
		rows(told(whyNotPicked), "Lines[]+ "+under("Lines[2]", "Path Side StartLine Line")),
		rows(kept, "Replies[1]-"),
		unpickedRows("Replies[1]"),
		rows(told(whyNotPicked), "Replies[]+ Replies[1].NodeID Replies[1].CanResolve Replies[1].Mine"),
		rows(checked, "Replies[1].Resolve")) // a thread not the viewer's
}

// reviewScreen is a review of another person's pull request: a body, three line comments,
// two replies (one with its thread resolved) and a resolve without a reply; the last line
// comment and the last reply are put out.
func reviewScreen(t *testing.T) (*threadsFix, readmodel.ReviewPreview) {
	t.Helper()
	ctx := context.Background()
	w := newThreadsFix(t)
	at := w.clock.Now().Add(-time.Hour)
	w.hub.edit(2, func(p *hubPR) {
		p.threads = append(p.threads, &hubThread{id: "PRRT_3", path: "b.go", line: 1, commit: w.first,
			comments: []hubComment{hubCommentOf("PRRC_31", "me", "OWNER", "third", at)}})
	})
	w.syncTheirs(t, w.id)
	for _, l := range []int{1, 2, 3} {
		if _, _, err := w.review.DraftReplyAt(ctx, pubUser, DraftAtInput{Change: w.id, Path: "b.go", Line: l, Body: "行"}); err != nil {
			t.Fatal(err)
		}
	}
	ths, err := w.query.Threads(ctx, pubUser, w.id, ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	for _, th := range ths {
		if th.GitHub == nil {
			continue
		}
		first := firstBody(th)
		if first != "third" {
			if _, err := w.review.DraftReply(ctx, pubUser, th.ID, "はい"); err != nil {
				t.Fatal(err)
			}
		}
		if first == "third" || first == "ここを直してください" { // the viewer's
			if _, err := w.review.SetResolveOnSend(ctx, pubUser, th.ID, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	w.propose(t, w.id, ProposeReviewInput{Event: review.EventComment, Reason: "why"})
	pv := w.prepareReview(t, w.id)
	if pv.Body == nil || len(pv.Lines) != 3 || len(pv.Replies) != 2 || len(pv.Resolves) != 1 || pv.Proposal == nil {
		t.Fatalf("not the screen expected: %s", asJSON(pv))
	}
	return w, pv
}

// fillReview puts the last ones out, and what is told only where the screen has none.
func fillReview(pv *readmodel.ReviewPreview) {
	pv.Lines[2].Selected, pv.Replies[1].Selected = false, false
	pv.Warnings, pv.Body.Hidden, pv.Lines[0].Hidden = shownText(), shownText(), shownText()
	pv.Replies[0].Hidden, pv.Resolves[0].Hidden = shownText(), shownText()
	pv.Body.Suggested, pv.WithdrawnTold = &readmodel.WithdrawSuggestion{Version: 1}, []string{"rp_shown"}
}

func TestScreenFieldsReview(t *testing.T) {
	t.Parallel()
	w, pv := reviewScreen(t)
	fillReview(&pv)
	// The same stacked on the pending review GitHub has: the body cannot be.
	w.hub.setPending(2, &hubPending{id: "PRR_p", commit: pv.HeadOID})
	pending := w.prepareReview(t, w.id)
	pending.SendMode = readmodel.SendPending
	pending.UnpickBlocked()
	fillReview(&pending)

	a := tryOn(w.pubFix, w.publish, w.id, approver((*Publish).ApproveReview))
	ft := newFieldTrials[readmodel.ReviewPreview](reviewRows())
	ft.on(t, "submit", a, pv, rowsOf(putOutRows(),
		rows(sent, "Event:APPROVE SendMode:pending"),
		// A thread goes once.
		handlings{"Lines[0] twice": checked, "Replies[0] twice": checked}), map[string]func(*readmodel.ReviewPreview){
		"Event:APPROVE":    func(pv *readmodel.ReviewPreview) { pv.Event = readmodel.ReviewApprove },
		"SendMode:pending": func(pv *readmodel.ReviewPreview) { pv.SendMode = readmodel.SendPending },
		"Lines[0] twice":   func(pv *readmodel.ReviewPreview) { pv.Lines = append(pv.Lines, pv.Lines[0]) },
		"Replies[0] twice": func(pv *readmodel.ReviewPreview) { pv.Replies = append(pv.Replies, pv.Replies[0]) },
	})
	ft.on(t, "pending", a, pending, rowsOf(putOutRows(),
		rows(told("the kind is chosen on GitHub's Submit"), "Event"),
		rows(sent, "PendingReview-"),
		rows(refusedWith(ErrLinesBlocked), "PendingReview.CommitOID"), // of another commit than the head
		rows(told("shown only: GitHub is asked again for the pending review"), under("PendingReview", "NodeID Comments HasBody")),
		// The body is put out, for it is blocked, not by the user: its draft stays as it is.
		rows(told("the body is blocked"), "Body- "+under("Body", "ThreadID ReplyID Body CanSend")),
		rows(refusedWith(ErrPendingNoBody), "Body.Selected")), nil)
	ft.done(t, "Lines[].Suggested")
}

// A line comment an agent suggested to withdraw, and a draft an agent withdrew.
func TestScreenFieldsReviewWithdrawn(t *testing.T) {
	t.Parallel()
	w, id, picked := drafted(t)
	w.accept(t, picked, sugBody)
	th, _, err := w.review.DraftReplyAt(context.Background(), pubAgent, DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: "二つ目"})
	if err != nil {
		t.Fatal(err)
	}
	req := w.again(t, id)
	w.suggest(t, picked, req)
	if err := w.withdraw(pubAgent, string(th.ID), req); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, id)
	if len(pv.Lines) != 1 || !pv.Lines[0].Selected || pv.Lines[0].Suggested == nil || len(pv.WithdrawnTold) != 1 {
		t.Fatalf("not the screen expected: %s", asJSON(pv))
	}
	pv.Event = readmodel.ReviewApprove // goes without a line comment too
	a := tryOn(w.pubFix, w.publish, id, approver((*Publish).ApproveReview))
	ft := newFieldTrials[readmodel.ReviewPreview](reviewRows())
	ft.on(t, "withdrawn", a, pv, rowsOf(
		// Another suggestion than the one shown, or another draft withdrawn, is shown first.
		rows(checked, "Lines[]+ Lines[].Suggested- "+under("Lines[].Suggested", "ID Version Reason At")),
		rows(told("ID, Version, Reason and At are what a suggestion is known by"),
			under("Lines[].Suggested", "ThreadID Body WrittenBy Memo SuggestedBy Request Head SuggestedHead Moved")),
		rows(checked, "WithdrawnTold[]- WithdrawnTold[]"),
		rows(checked, "FromProposal"), // an APPROVE not picked needs the proposal
		rows(told(whyUsersKind), "Proposal+"),
		emptyRows()), nil)
	ft.doneIn(t, "Lines[].Suggested")
}

// emptyRows are the rows of the slices and pointers a screen has nothing in: a row put
// there that is not picked is nothing.
func emptyRows() handlings {
	return rows(told(whyNotPicked), "Body+ Replies[]+ Resolves[]+")
}

// An agent's APPROVE the user did not pick (approve_proposal).
func TestScreenFieldsReviewFromProposal(t *testing.T) {
	t.Parallel()
	w, id, _ := proposedApprove(t)
	pv := w.prepareReview(t, id)
	if !pv.FromProposal {
		t.Fatalf("not from the proposal: %s", asJSON(pv))
	}
	pv.Body, pv.Lines, pv.Replies, pv.Resolves = nil, nil, nil, nil // an APPROVE goes without
	a := tryOn(w.pubFix, w.publish, id, approver((*Publish).ApproveReview))
	ft := newFieldTrials[readmodel.ReviewPreview](reviewRows())
	ft.on(t, "from the proposal", a, pv, rowsOf(emptyRows(),
		rows(told(whyNotPicked), "Lines[]+"),
		rows(checked, "Reapprove Proposal- "+under("Proposal", "Event SendMode Reason By At Current SentAfter")),
		rows(told("then the user picked the kind, which goes"), "FromProposal")), nil)
}

// ---- small things ----

// firstBody is a thread's first comment ("" for none).
func firstBody(th readmodel.Thread) string {
	if len(th.Comments) == 0 {
		return ""
	}
	return string(th.Comments[0].Body)
}

func shownText() []termsafe.Text { return []termsafe.Text{termsafe.TextOf("shown")} }

// strs is the texts of a screen as plain strings.
func strs(ts []termsafe.Text) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.String()
	}
	return out
}

func aPushRun() []outbox.PushRun {
	return []outbox.PushRun{{Kind: outbox.RunHook, Name: "/r/hooks/pre-push", Value: "v", InRepo: true}}
}
