package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// user:web (openspec/changes/archive/2026-12-07-web-approval design.md 2 章) may call no public method that
// takes a writer but the confirmation screens' Prepare* and ReadForSend: the TUI's
// approvals refuse it (it approves only through the passkey's check, a later stage), and
// every other operation is the TUI's or an agent's. Each is refused before any port is
// used: the use cases here have none.
func TestWebIsRefusedAllButPreparing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	by := actor.UserWeb
	rv, pb, sy, cr, ff := &Review{}, &Publish{}, &Sync{}, &Cross{}, &FastForward{}
	calls := map[string]func() error{
		// The TUI's approvals: refused until ApproveVerified.
		"Approve":        func() error { _, err := pb.Approve(ctx, by, ApproveInput{}); return err },
		"ApproveLayers":  func() error { _, err := pb.ApproveLayers(ctx, by, ApproveInput{}); return err },
		"ApproveRespond": func() error { _, err := pb.ApproveRespond(ctx, by, readmodel.RespondPreview{}); return err },
		"ApproveMerge":   func() error { _, err := pb.ApproveMerge(ctx, by, readmodel.MergePreview{}); return err },
		"ApproveReview":  func() error { _, err := pb.ApproveReview(ctx, by, readmodel.ReviewPreview{}); return err },
		"ApproveEdit":    func() error { _, err := pb.ApproveEdit(ctx, by, readmodel.EditPreview{}); return err },
		// An artifact is prepared, approved, sent again and thrown away in the TUI only (#387).
		"PrepareArtifact": func() error { _, err := pb.PrepareArtifact(ctx, by, "c", "report"); return err },
		"ApproveArtifact": func() error { _, err := pb.ApproveArtifact(ctx, by, readmodel.ArtifactPreview{}); return err },
		"RetryArtifact":   func() error { return pb.RetryArtifact(ctx, by, "c", "report") },
		"DiscardArtifact": func() error { return pb.DiscardArtifact(ctx, by, ArtifactDrop{Change: "c", Name: "report"}) },
		// Operations webOps holds for the preparation only.
		"Retry":          func() error { return pb.Retry(ctx, by, "c") },
		"Discard":        func() error { return pb.Discard(ctx, by, "c") },
		"LookupReviewer": func() error { _, err := pb.LookupReviewer(ctx, by, "c", "rev"); return err },
		"Refresh":        func() error { _, err := rv.Refresh(ctx, by, "c"); return err },
		"SyncPR":         func() error { _, err := sy.SyncPR(ctx, by, "c", SyncOptions{Force: true}); return err },
		"SyncOwn":        func() error { _, err := cr.SyncOwn(ctx, by, true); return err },
		"FetchTheirs":    func() error { _, err := sy.FetchTheirs(ctx, by, "c", &TheirsConfirm{}); return err },
		// The other operations of the user's and of the agents'.
		"StartTheirs":        func() error { _, _, err := sy.StartTheirs(ctx, by, "", 1, &TheirsConfirm{}); return err },
		"StartTheirsOf":      func() error { _, _, err := sy.StartTheirsOf(ctx, by, "", 1, "o/n", nil); return err },
		"MarkAddressed":      func() error { _, err := rv.MarkAddressed(ctx, by, "t", nil, "b"); return err },
		"PrepareFastForward": func() error { _, err := ff.PrepareFastForward(ctx, by, "c"); return err },
		"RunFastForward":     func() error { _, err := ff.RunFastForward(ctx, by, readmodel.FFPreview{}); return err },
		"MarkSeen":           func() error { return sy.MarkSeen(ctx, by, "t") },
		"Register":           func() error { return cr.Register(ctx, by, nil) },
		"Unregister":         func() error { return cr.Unregister(ctx, by, "o/n") },
		"SetWorktrees":       func() error { return cr.SetWorktrees(ctx, by, ".w") },
		"SetRepoWorktrees":   func() error { return cr.SetRepoWorktrees(ctx, by, "o/n", []string{".w"}) },
		"CheckRepoWorktrees": func() error { _, err := cr.CheckRepoWorktrees(ctx, by, "o/n", []string{".w"}); return err },
		"DraftReplyAt":       func() error { _, _, err := rv.DraftReplyAt(ctx, by, DraftAtInput{}); return err },
		"DraftReply":         func() error { _, err := rv.DraftReply(ctx, by, "t", "b"); return err },
		"DeleteReply":        func() error { return rv.DeleteReply(ctx, by, "t", "b", 1) },
		"PickSeen":           func() error { _, err := rv.PickSeen(ctx, by, "t", "b", 1, true); return err },
		"SetResolveOnSend":   func() error { _, err := rv.SetResolveOnSend(ctx, by, "t", true); return err },
		"SetHold":            func() error { _, err := rv.SetHold(ctx, by, "t", review.Hold("")); return err },
		"FindLink":           func() error { _, err := sy.FindLink(ctx, by, "c"); return err },
		"AutoLink":           func() error { _, err := sy.AutoLink(ctx, by, "c", true); return err },
		"AutoLinkedPR":       func() error { _, err := sy.AutoLinkedPR(ctx, by, "c"); return err },
		"UnlinkPR":           func() error { return sy.UnlinkPR(ctx, by, LinkedPRScreen{}) },
		// link_pr's approval in the TUI and the discard of a proposal (#169): the browser
		// approves with its passkey's proof only, and does not discard.
		"ApproveLink":         func() error { _, err := sy.ApproveLink(ctx, by, readmodel.LinkPreview{}); return err },
		"DiscardLinkProposal": func() error { return sy.DiscardLinkProposal(ctx, by, "c") },
		// Aligning a base in the TUI (#367): the browser approves with its passkey's proof only.
		"ApproveAlignBase":  func() error { _, err := pb.ApproveAlignBase(ctx, by, readmodel.AlignBasePreview{}); return err },
		"AutoFollow":        func() error { _, err := sy.AutoFollow(ctx, by, []string{"c"}); return err },
		"FollowHeads":       func() error { _, err := sy.FollowHeads(ctx, by, []string{"c"}); return err },
		"LinkPR":            func() error { _, err := sy.LinkPR(ctx, by, LinkCandidate{}); return err },
		"StartCandidates":   func() error { _, err := sy.StartCandidates(ctx, by); return err },
		"StartFromPR":       func() error { _, _, err := sy.StartFromPR(ctx, by, review.OpenPR{}); return err },
		"StartMine":         func() error { _, _, err := sy.StartMine(ctx, by, StartMineInput{}); return err },
		"StartReview":       func() error { _, err := rv.StartReview(ctx, by, StartInput{}); return err },
		"AddComment":        func() error { _, err := rv.AddComment(ctx, by, CommentInput{}); return err },
		"StartThread":       func() error { _, _, err := rv.StartThread(ctx, by, CommentInput{}); return err },
		"Reply":             func() error { _, err := rv.Reply(ctx, by, "t", "b"); return err },
		"EditDraft":         func() error { _, err := rv.EditDraft(ctx, by, "cm", "b"); return err },
		"DeleteDraft":       func() error { _, err := rv.DeleteDraft(ctx, by, "cm"); return err },
		"HandOff":           func() error { _, err := rv.HandOff(ctx, by, "c"); return err },
		"TakeBack":          func() error { return rv.TakeBack(ctx, by, "c") },
		"TakeBackRound":     func() error { _, err := rv.TakeBackRound(ctx, by, "c", 1); return err },
		"HandOffAgain":      func() error { _, err := rv.HandOffAgain(ctx, by, "c", 1); return err },
		"HandArtifact":      func() error { return rv.HandArtifact(ctx, by, "c", 1, "", true) },
		"RequestReview":     func() error { _, _, err := rv.RequestReview(ctx, by, "", "c", "m"); return err },
		"Resolve":           func() error { _, err := rv.Resolve(ctx, by, "t"); return err },
		"Reopen":            func() error { _, err := rv.Reopen(ctx, by, "t"); return err },
		"ReviewMarkSeen":    func() error { return rv.MarkSeen(ctx, by, "t") },
		"MarkSendSeen":      func() error { return rv.MarkSendSeen(ctx, by, "c", review.SendPush, "d") },
		"MarkFileSeen":      func() error { return rv.MarkFileSeen(ctx, by, FileSeenInput{Change: "c", Seen: true}) },
		"MarkHeadSeen":      func() error { _, err := rv.MarkHeadSeen(ctx, by, "c"); return err },
		"Close":             func() error { return rv.Close(ctx, by, "c") },
		"UpdateDescription": func() error { _, err := rv.UpdateDescription(ctx, by, "", "c", nil, nil); return err },
		"SaveDescription": func() error {
			_, err := rv.SaveDescription(ctx, by, "", "c", nil, nil, TextsShown{})
			return err
		},
		"ProposeReviewers": func() error { _, err := rv.ProposeReviewers(ctx, by, "c", nil); return err },
		"ProposeStack": func() error {
			_, err := rv.ProposeStack(ctx, by, "", "c", ProposeStackInput{Choice: review.StackAdd})
			return err
		},
		"DiscardEdit": func() error { return rv.DiscardEdit(ctx, by, "c") },
		"ProposeReview": func() error {
			_, err := rv.ProposeReview(ctx, by, "", "c", ProposeReviewInput{Event: "COMMENT"})
			return err
		},
		"DiscardReviewProposal": func() error { _, err := rv.DiscardReviewProposal(ctx, by, "c"); return err },
		"Say":                   func() error { _, err := rv.Say(ctx, by, SayInput{Change: "c", Body: "b"}); return err },
		"ReadConversation": func() error {
			_, err := rv.ReadConversation(ctx, by, "c", time.Unix(1, 0))
			return err
		},
		"EditAccept":      func() error { _, err := rv.EditAccept(ctx, by, "t", "b", 1); return err },
		"DiscardProposal": func() error { return rv.Discard(ctx, by, "t", 1) },
		"WithdrawDraft": func() error {
			_, err := rv.WithdrawDraft(ctx, by, WithdrawInput{Thread: "t", Reason: "r", Request: "q"})
			return err
		},
		"TakeSuggestions":     func() error { return rv.TakeSuggestions(ctx, by, "c", []review.SuggestionSeen{{ReplyID: "rp"}}) },
		"KeepSuggested":       func() error { return rv.KeepSuggested(ctx, by, review.SuggestionSeen{ReplyID: "rp"}) },
		"RestoreDraft":        func() error { _, err := rv.RestoreDraft(ctx, by, "rp"); return err },
		"AcceptSeen":          func() error { _, err := rv.AcceptSeen(ctx, by, "t", "b", 1); return err },
		"DraftReplyFor":       func() error { _, err := rv.DraftReplyFor(ctx, by, "t", "b", "p", "r"); return err },
		"AcceptPlan":          func() error { _, err := rv.AcceptPlan(ctx, by, "", "t", "b", 1); return err },
		"EditPlan":            func() error { _, err := rv.EditPlan(ctx, by, "", "t", 1, "b"); return err },
		"DraftRewrite":        func() error { return rv.DraftRewrite(ctx, by, RewriteInput{}) },
		"AcceptRewrite":       func() error { _, err := rv.AcceptRewrite(ctx, by, "", "t", review.RewriteSeen{}); return err },
		"EditRewrite":         func() error { _, err := rv.EditRewrite(ctx, by, "", "t", review.RewriteSeen{}, "a", "b"); return err },
		"DiscardPlan":         func() error { return rv.DiscardPlan(ctx, by, "t", 1) },
		"DiscardAcceptedPlan": func() error { return rv.DiscardAcceptedPlan(ctx, by, "t", 1) },
		"Request":             func() error { _, err := rv.Request(ctx, by, RequestInput{Change: "c", Kind: "reply"}); return err },
		"Cancel":              func() error { _, err := rv.Cancel(ctx, by, "r"); return err },
		"Take":                func() error { _, err := rv.Take(ctx, by, "r"); return err },
		"Finish":              func() error { _, err := rv.Finish(ctx, by, FinishInput{Request: "r"}); return err },
		"AcceptFix":           func() error { _, err := rv.AcceptFix(ctx, by, "r"); return err },
		"DiscardFix":          func() error { return rv.DiscardFix(ctx, by, "r") },
		"ProposeArtifact": func() error {
			_, err := rv.ProposeArtifact(ctx, by, ArtifactInput{Change: "c", Name: "n", Body: "b"})
			return err
		},
		"WithdrawArtifact": func() error { _, err := rv.WithdrawArtifact(ctx, by, "c", "n"); return err },
		"SetBase":          func() error { _, err := rv.SetBase(ctx, by, "c", "main"); return err },
		"StartStack":       func() error { _, _, err := rv.StartStack(ctx, by, StartStackInput{}); return err },
		"SetRefs":          func() error { _, err := rv.SetRefs(ctx, by, "c", review.RefsInput{}); return err },
		// An agent's group of approvals (#213): the agents' only.
		"GroupApprovals": func() error { _, err := rv.GroupApprovals(ctx, by, GroupInput{}); return err },
		// Everything approved at once (#419): the TUI's only.
		"ApproveAll": func() error {
			_, err := pb.ApproveAll(ctx, by, SendSelection{Screens: []readmodel.Screen{readmodel.EditPreview{}}})
			return err
		},
		"PrepareTogether": func() error { _, err := pb.PrepareTogether(ctx, by, "c", readmodel.ScreenEdit); return err },
		"SendList":        func() error { _, err := pb.SendList(ctx, by, "c"); return err },
		"SendTogether":    func() error { _, err := pb.SendTogether(ctx, by, "c", ""); return err },
		"SendProgress":    func() error { _, err := pb.SendProgress(ctx, by, "c"); return err },
		"PushDiff":        func() error { _, err := pb.PushDiff(ctx, by, "c", "a", "b"); return err },
		"StopSending":     func() error { _, err := pb.StopSending(ctx, by, "c", "op"); return err },
		"RetryStack":      func() error { return pb.RetryStack(ctx, by, "c", "op") },
		"Create":          func() error { _, err := (&Groups{}).Create(ctx, by, GroupInput{}); return err },
	}
	for name, call := range calls {
		err := call()
		switch name {
		case "Approve", "ApproveLayers", "ApproveRespond", "ApproveMerge", "ApproveReview", "ApproveEdit", "ApproveAlignBase":
			if !errors.Is(err, ErrWebApproveNeedsProof) {
				t.Errorf("%s: %v, want ErrWebApproveNeedsProof", name, err)
			}
		case "MarkAddressed", "RequestReview", "ProposeReviewers", "ProposeReview", "DiscardReviewProposal", "Take", "Finish",
			"GroupApprovals", "Create", "WithdrawDraft", "ProposeStack":
			if !errors.Is(err, actor.ErrAgentOnly) {
				t.Errorf("%s: %v, want ErrAgentOnly", name, err)
			}
		default:
			if !errors.Is(err, actor.ErrTUIOnly) {
				t.Errorf("%s: %v, want ErrTUIOnly", name, err)
			}
		}
	}
}
