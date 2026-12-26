package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The very values of the contents' digest of each kind of screen in a group
// (openspec/changes/archive/2026-12-25-approval-flow design.md 3 章の 1). A group in a store is bound to them:
// a change here makes every group made before "changed".
//
// These are values the code gave on 2026-12-25. Do not write them again to make the test pass.

// digestRows is a store of only the rows GroupDigest reads.
type digestRows struct {
	ReadTx
	names    []string
	meta     review.RepoMeta
	threads  []review.Thread
	replies  []review.GHReply
	requests []review.Request
	snap     *review.PRSnapshot
	proposal *review.ReviewProposal
	edit     *review.PREdit
	link     *review.LinkProposal
}

func (d digestRows) ProposedReviewers(review.ChangeID) ([]string, bool, error) {
	return d.names, false, nil
}
func (d digestRows) StackProposal(review.ChangeID) (review.StackProposal, bool, error) {
	return review.StackProposal{}, false, nil
}
func (d digestRows) RepoMeta() (review.RepoMeta, bool, error)           { return d.meta, true, nil }
func (d digestRows) Threads(review.ChangeID) ([]review.Thread, error)   { return d.threads, nil }
func (d digestRows) Requests(review.ChangeID) ([]review.Request, error) { return d.requests, nil }
func (d digestRows) RepliesOfChange(review.ChangeID) ([]review.GHReply, error) {
	return d.replies, nil
}
func (d digestRows) PRSnapshot(review.ChangeID) (review.PRSnapshot, bool, error) {
	return deref2(d.snap)
}
func (d digestRows) ReviewProposal(review.ChangeID) (review.ReviewProposal, bool, error) {
	return deref2(d.proposal)
}
func (d digestRows) PREdit(review.ChangeID) (review.PREdit, bool, error) { return deref2(d.edit) }
func (d digestRows) LinkProposal(review.ChangeID) (review.LinkProposal, bool, error) {
	return deref2(d.link)
}

func deref2[T any](p *T) (T, bool, error) {
	var zero T
	if p == nil {
		return zero, false, nil
	}
	return *p, true, nil
}

// digestHead is a git whose every branch is at one commit.
type digestHead string

func (h digestHead) BranchOID(context.Context, string) (string, error) { return string(h), nil }

func TestGoldenGroupDigest(t *testing.T) {
	t.Parallel()
	at := time.Date(2031, 5, 5, 12, 0, 0, 7, time.UTC)
	oid := func(c string) string { return strings.Repeat(c, 40) }
	mine := review.Change{ID: "chg_1", Role: review.RoleMine, HeadBranch: "feat/x", BaseBranch: "main", HeadOID: oid("1"), Title: "題 <b>", Body: "本文\n2"}
	theirs := review.Change{ID: "chg_2", Role: review.RoleTheirs, HeadBranch: "their/x", BaseBranch: "main", HeadOID: oid("2")}
	rows := digestRows{
		names: []string{"alice", "octo/core"},
		meta:  review.RepoMeta{Owner: "octo", Name: "hello"},
		threads: []review.Thread{
			{ID: "th_2", Anchor: &anchor.Anchor{Path: "a.go", Side: anchor.Right, StartLine: 1, Line: 2, CommitOID: oid("a")}, ResolveOnSend: true},
			{ID: "th_1"},
		},
		requests: []review.Request{{ID: "rq_1", Kind: review.RequestFix, State: review.RequestDone, HeadOID: oid("3"), AcceptedOID: oid("4"), Worktree: "/w/fix"}},
		snap:     &review.PRSnapshot{MergeMethods: []string{"SQUASH", "MERGE"}, HeadOID: oid("5")},
		proposal: &review.ReviewProposal{Event: review.EventComment, SendMode: review.SendModeSubmit, Reason: "わけ", ProposedBy: pubAgent, HeadOID: oid("2"), ProposedAt: at},
		edit:     &review.PREdit{Title: ptr("新しい題"), SeenTitle: "s1", SeenBody: "s2", CreatedBy: pubAgent, UpdatedAt: at},
		link: &review.LinkProposal{Repo: "octo/hello", Number: 7, NodeID: "PR_7", HeadBranch: "feat/x", BaseBranch: "main", HeadOID: oid("6"),
			ProposedBy: pubAgent, ProposedAt: at},
	}
	for _, id := range []review.ChangeID{"chg_1", "chg_2"} {
		rows.replies = append(rows.replies,
			review.GHReply{ID: "rp_2", ChangeID: id, ThreadID: "th_2", Body: "はい", WrittenBy: pubAgent, State: review.ReplyDraft},
			review.GHReply{ID: "rp_1", ChangeID: id, ThreadID: "th_1", Body: "all", WrittenBy: pubUser, State: review.ReplyDraft})
	}
	for _, tc := range []struct {
		kind string
		c    review.Change
		want string
	}{
		{readmodel.ScreenPublish, mine, "c1d90e55bd90348e583b9d14ef5140a72fb475fe51b5ad71da5e798ebc001df0"},
		{readmodel.ScreenRespond, mine, "5916db9ee5b553bea4bd23edfbb920187c1ca77069ead9e60f03473272d731e1"},
		{readmodel.ScreenMerge, mine, "f932d0299f532157b5cb48a4bb333e75cbc64d412623d4e8b7f222edcf4532c9"},
		{readmodel.ScreenReview, theirs, "4e5bf919505535f5710d5965f86dcf97161337b65357a8e1a174caa8864a234d"},
		{readmodel.ScreenEdit, mine, "4000dd3b84e39a93adb5c9ea5a7ceda6a60a21dd828cbfdf8d41a7aeecb2b3e4"},
		{readmodel.ScreenLink, mine, "473d3860da0c6b5e7f51996cbd55aabccbc2244e8c10e9c8ee989beb6c4a8338"},
	} {
		got, err := GroupDigest(context.Background(), rows, digestHead(oid("b")), tc.c, tc.kind)
		if err != nil || got != tc.want {
			t.Errorf("%s: %s, %v, want %s", tc.kind, got, err, tc.want)
		}
	}
}
