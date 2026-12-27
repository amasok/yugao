package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// The pull request's use cases on a fakeQuery's changes (#153 段 l): GitHub as the merge
// screen, the sync and the fast-forward see it, with no wire, no git, no store and no
// fake GitHub server. fakeHub holds each change's pull request — the same
// fakegithub.ReviewData a test edits on the fake server, so a test reads the same — and
// fakePublish (Options.Publish), fakeSync (Options.Sync) and fakeForward
// (Options.FastForward) read and write it and the fakeQuery's change as wire's do.
//
// fakePublish takes the merge (PrepareMerge, ApproveMerge, and Send of the merge), fakeSync
// takes SyncPR and HeadRelation, fakeForward takes both of its methods. A method they do
// not take is the nil interface's: a call panics, so a test that reaches past what the
// fakes hold fails instead of passing on nothing.
//
// They are kept to wire's by TestFakeGitHubMatchesWire (fake_github_wire_test.go): the
// same pull request on the fake server and on the hub gives the same sync, overview,
// merge screen (or the same refusal), merge, fast-forward screen and fast-forward.
//
// What stays on wire, and why:
//   - making the pull request (publish_test.go, publish_view_test.go's flows,
//     reviewers*_test.go): its screen shows what git and the store give (the push runs
//     of git's settings and hooks, the remote's branch, the base's oid, the commits not
//     reviewed) and the approval is signed with the key; a fake would have to
//     reimplement Prepare and Approve (a later step, if wanted).
//   - the replies and the reviews (send_*_test.go, respond_test.go, response*_test.go,
//     pending_test.go): the GitHub threads written into the store by the sync.
//   - TestHeadBehindSaysF: the commits behind are counted by git once GitHub's head is
//     fetched here.
//   - TestSyncOnScreen and the agent's sync: another process's writes through the store.
//   - the other people's pull requests and the cross-repo view (cross_mine*_test.go,
//     TestCrossMineAttackRefusalsNeverStartOrWriteGitHub among them): what the store's
//     repo_meta, a store swapped or an old one, a remote changed and the registration
//     decide before GitHub is asked; that is the behavior they check.

// fakeHub is GitHub's side of a fakeQuery's changes.
type fakeHub struct {
	q        *fakeQuery
	prs      map[string]*fakePR // change id → its pull request
	merges   []fakegithub.Merge // the merges asked (refused ones too), in order
	worktree string             // where the head branches are checked out (FFPreview.Worktree)
	pending  map[string]outbox.Op
	links    map[string]*fakeLink  // change id → an agent's proposal of linking it
	aligns   map[string]*fakeAlign // change id → its base GitHub changed (align_base_test.go)
	// follow answers AutoFollow (nil: nothing to say); followed are the changes asked of.
	follow   func(ids []string) []app.AutoFollowed
	followed [][]string
	// heads answers FollowHeads (nil: nothing to say); touched are the changes asked of.
	heads   func(ids []string) []app.HeadFollowed
	touched [][]string
}

// fakePR is one change's pull request.
type fakePR struct {
	number int
	data   fakegithub.ReviewData
	merged bool
	// remote are the commits on GitHub's branch the change's head does not have, newest
	// first (a suggestion applied on GitHub); dirty: the work tree has changes not
	// committed.
	remote []readmodel.FFCommit
	dirty  bool
}

// hub is GitHub's side of q's changes: they are of octo/hello (origin is on GitHub).
func (q *fakeQuery) hub() *fakeHub {
	for _, c := range q.changes {
		c.ov.Repo = fakeRepo
	}
	return &fakeHub{q: q, prs: map[string]*fakePR{}, worktree: "/work/repo", pending: map[string]outbox.Op{},
		links: map[string]*fakeLink{}}
}

// options are the TUI's options on the fakes, with the hub's Publish, Sync and
// FastForward.
func (h *fakeHub) options() Options {
	o := h.q.writeOptions()
	o.Publish, o.Sync, o.FastForward = &fakePublish{h: h}, &fakeSync{h: h}, &fakeForward{h: h}
	o.SyncPoll = -1
	o.OpenURL = func(string) error { return nil }
	return o
}

const fakeRepo = "octo/hello"

func fakePRURL(n int) string { return fmt.Sprintf("https://github.com/%s/pull/%d", fakeRepo, n) }

// publish is the pull request made for the change id (P and y on wire): the change is
// published with its pull request, the approval's two operations done.
func (h *fakeHub) publish(id string) {
	h.q.write(id, func(c *fakeChange) {
		n := len(h.prs) + 1
		h.prs[id] = &fakePR{number: n}
		c.change().State = review.StatePublished
		c.ov.State, c.ov.PRNumber, c.ov.PRURL = string(review.StatePublished), n, termsafe.Text(fakePRURL(n))
		c.ov.Outbox = []readmodel.PublishOp{
			{ID: fakeID("op_"), Approval: string(outbox.ApprovalPublish), Kind: string(outbox.KindPush), State: string(outbox.Done)},
			{ID: fakeID("op_"), Approval: string(outbox.ApprovalPublish), Kind: string(outbox.KindCreatePR), State: string(outbox.Done),
				PRNumber: n, PRURL: termsafe.Text(fakePRURL(n))},
		}
		c.ov.OutboxFingerprint = fakeID("fp_")
		c.ov.LastSent, c.ov.SentOID = &readmodel.Sending{Ops: c.ov.Outbox, At: time.Now().UTC()}, c.ov.HeadOID
		c.ov.GH = &readmodel.GHBoard{}
	})
}

// editReview changes what GitHub has of the change id's pull request (Pulls.EditReview).
func (h *fakeHub) editReview(id string, fn func(*fakegithub.ReviewData)) {
	h.q.mu.Lock()
	defer h.q.mu.Unlock()
	fn(&h.prs[id].data)
}

// suggest is a commit on GitHub's branch of the change id (a suggestion applied), by
// author; it returns its oid.
func (h *fakeHub) suggest(id, headline, author string) string {
	h.q.mu.Lock()
	defer h.q.mu.Unlock()
	oid := fmt.Sprintf("%040d", fakeIDs.Add(1))
	pr := h.prs[id]
	pr.remote = append([]readmodel.FFCommit{{OID: oid, Headline: termsafe.Text(headline), Author: termsafe.Text(author)}}, pr.remote...)
	return oid
}

// setDirty is the work tree with changes not committed (or not).
func (h *fakeHub) setDirty(id string, dirty bool) {
	h.q.mu.Lock()
	defer h.q.mu.Unlock()
	h.prs[id].dirty = dirty
}

// Merges are the merges asked so far (Pulls.Merges).
func (h *fakeHub) Merges() []fakegithub.Merge {
	h.q.mu.Lock()
	defer h.q.mu.Unlock()
	return slices.Clone(h.merges)
}

// mergeState and mergeable are GitHub's (the fake server's defaults when not given).
func mergeState(d fakegithub.ReviewData) string {
	switch {
	case d.NoMergeState:
		return ""
	case d.MergeState == "":
		return "CLEAN"
	}
	return d.MergeState
}

func mergeable(d fakegithub.ReviewData) string {
	if d.Mergeable == "" {
		return "MERGEABLE"
	}
	return d.Mergeable
}

// failedChecks are the checks of d that failed, by name.
func failedChecks(d fakegithub.ReviewData) []string {
	out := []string{}
	for _, c := range d.Checks {
		switch {
		case c.Context != "" && (c.State == "FAILURE" || c.State == "ERROR"):
			out = append(out, termsafe.String(c.Context))
		case c.Context == "" && slices.Contains([]string{"FAILURE", "TIMED_OUT", "CANCELLED", "ACTION_REQUIRED", "STARTUP_FAILURE"}, c.Conclusion):
			out = append(out, termsafe.String(c.Name))
		}
	}
	return out
}

func runningChecks(d fakegithub.ReviewData) []string {
	out := []string{}
	for _, c := range d.Checks {
		if (c.Context != "" && (c.State == "PENDING" || c.State == "EXPECTED")) || (c.Context == "" && c.Status != "" && c.Status != "COMPLETED") {
			out = append(out, termsafe.String(c.Name+c.Context))
		}
	}
	return out
}

// sync reads the pull request into the change c (q.mu held), as wire's sync writes it.
func (h *fakeHub) sync(c *fakeChange) (*readmodel.PRState, error) {
	pr := h.prs[c.ov.ID]
	d := pr.data
	if !review.ValidOID(d.HeadOID) {
		return nil, errBadPRHead // GitHub's read is refused whole: nothing is written
	}
	state := review.PROpen
	if pr.merged {
		state = "MERGED"
	}
	now := time.Now().UTC()
	ps := &readmodel.PRState{Number: pr.number, URL: termsafe.Text(fakePRURL(pr.number)), State: string(state),
		ReviewDecision: d.ReviewDecision, Checks: readmodel.PRChecks{State: d.ChecksState, Failing: termsafe.TextsOf(failedChecks(d))},
		GitHubHeadOID: d.HeadOID, Mergeable: mergeable(d), MergeState: termsafe.String(mergeState(d)),
		ViewerLogin: "me", ReadAt: now.Format(time.RFC3339), SyncedAt: now, Complete: true}
	for _, r := range d.Latest {
		if !review.ValidLogin(r.Author) {
			continue // GitHub's sync drops a login that is not one
		}
		ps.Reviewers = append(ps.Reviewers, readmodel.PRReviewer{Login: termsafe.TextOf(r.Author), State: r.State, Insider: r.Association == "MEMBER" || r.Association == "OWNER" || r.Association == "COLLABORATOR"})
	}
	gh := *c.ov.GH
	gh.State, gh.ReviewDecision, gh.ChecksState, gh.MergeState = ps.State, ps.ReviewDecision, ps.Checks.State, ps.MergeState
	gh.SyncedAt = &now
	c.ov.GH, c.ov.PR, c.synced = &gh, ps, &d
	cp := *ps
	// A base GitHub changed is read in and marked, not refused: nothing is sent to it
	// (openspec/changes/archive/2026-12-25-stacked-prs design-base.md 2 章).
	c.ov.BaseMoved = nil
	if pr.merged {
		c.change().State, c.change().ClosedBy = review.StateClosed, review.ClosedByGitHub
	} else {
		if baseMoved(c, d) {
			c.ov.BaseMoved = readmodel.BaseMovedOf(string(review.StatePublished), review.PROpen, string(c.ov.Base), d.BaseRef)
		}
		// The overview of a published change has GitHub's title and body as copied
		// (readmodel.PRState.WithMine): the pull request was made with the change's, and
		// yugao's one marker at the end of the body. The sync's result has not.
		ov := *ps
		ov.External, ov.Title, ov.Body, ov.Markers = true, c.ov.Title, termsafe.TextOf(review.CanonBody(c.ov.Body.String())), 1
		c.ov.PR = &ov
	}
	return &cp, nil
}

// baseMoved: the pull request d is on a base that is not c's (GitHub changed it; "" is c's).
func baseMoved(c *fakeChange, d fakegithub.ReviewData) bool {
	return d.BaseRef != "" && d.BaseRef != string(c.ov.Base)
}

// errBadPRHead is ghsync's refusal of a pull request whose head is not an oid.
var errBadPRHead = errors.New("GitHub の PR の head が読めません")

// fakeSync is Options.Sync on a fakeHub.
type fakeSync struct {
	noAutoLink
	h *fakeHub
}

func (s *fakeSync) SyncPR(_ context.Context, by actor.Actor, id string, _ app.SyncOptions) (readmodel.SyncResult, error) {
	if by != me {
		return readmodel.SyncResult{}, actor.ErrUserOnly
	}
	var res readmodel.SyncResult
	err := s.h.q.writes().update(by, actor.OpSync, func() error {
		c, err := s.h.q.find(id)
		if err != nil {
			return err
		}
		if s.h.prs[id] == nil {
			return app.ErrNotPublished
		}
		ps, err := s.h.sync(c)
		if err != nil {
			return err
		}
		res = readmodel.SyncResult{PR: ps, Fresh: true, Complete: true, BaseMoved: c.ov.BaseMoved,
			GitHubRate: review.GitHubRate{Limit: 5000, Remaining: 4999, Known: true}}
		return nil
	})
	return res, err
}

func (s *fakeSync) AutoFollow(_ context.Context, by actor.Actor, ids []string) ([]app.AutoFollowed, error) {
	if by != me {
		return nil, actor.ErrUserOnly
	}
	s.h.q.mu.Lock()
	s.h.followed = append(s.h.followed, slices.Clone(ids))
	follow := s.h.follow
	s.h.q.mu.Unlock()
	if follow == nil {
		return nil, nil
	}
	return follow(ids), nil
}

func (s *fakeSync) FollowHeads(_ context.Context, by actor.Actor, ids []string) ([]app.HeadFollowed, error) {
	if by != me {
		return nil, actor.ErrUserOnly
	}
	s.h.q.mu.Lock()
	s.h.touched = append(s.h.touched, slices.Clone(ids))
	heads := s.h.heads
	s.h.q.mu.Unlock()
	if heads == nil {
		return nil, nil
	}
	return heads(ids), nil
}

// fakeLink is an agent's proposal of linking a change to the user's pull request, as the
// screen link_pr reads it on GitHub (openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 1 章).
type fakeLink struct {
	pv  readmodel.LinkPreview
	why []string // the screen does not open: why
	err error    // GitHub is not read (offline, its limit)
	// moved: GitHub changed between the screen and y (y says ErrChanged).
	moved bool
}

// propose puts an agent's proposal of linking the open change id to pull request number.
func (h *fakeHub) propose(id string, number int) *fakeLink {
	at := time.Date(2026, 12, 15, 10, 2, 0, 0, time.UTC)
	l := &fakeLink{pv: readmodel.LinkPreview{ChangeID: id, Repo: fakeRepo, Number: number, PRNodeID: "PR_n", Title: "Fix cache eviction",
		Head: "feat/x", Base: "main", HeadOID: fakeHeadOID, ProposedOID: fakeHeadOID, Author: "me", Viewer: "me", ViewerID: "U_me",
		ProposedBy: "agent:mcp:claude-code", ProposedAt: at, Fingerprint: strings.Repeat("a", 64)}}
	h.q.write(id, func(c *fakeChange) {
		h.links[id] = l
		c.ov.LinkProposal = &readmodel.LinkProposalView{PRNumber: number, Head: "feat/x", Base: "main",
			ProposedBy: "agent:mcp:claude-code", ProposedAt: at, State: readmodel.LinkAwaitingApproval}
	})
	return l
}

func (s *fakeSync) PrepareLink(_ context.Context, by actor.Actor, id string) (readmodel.LinkPreview, error) {
	if by != me {
		return readmodel.LinkPreview{}, actor.ErrUserOnly
	}
	s.h.q.mu.Lock()
	defer s.h.q.mu.Unlock()
	c, err := s.h.q.find(id)
	if err != nil {
		return readmodel.LinkPreview{}, err
	}
	l := s.h.links[id]
	if c.ov.LinkProposal == nil || l == nil {
		return readmodel.LinkPreview{}, review.ErrNoLinkProposal
	}
	if l.why != nil {
		return readmodel.LinkPreview{}, &app.LinkBlockedError{Reasons: l.why}
	}
	if l.err != nil {
		return readmodel.LinkPreview{}, l.err
	}
	return l.pv, nil
}

// ApproveLink links the change as wire's does when GitHub is still what the screen showed:
// published with its pull request, the proposal approved, then synced.
func (s *fakeSync) ApproveLink(ctx context.Context, by actor.Actor, pv readmodel.LinkPreview) (readmodel.SyncResult, error) {
	if by != me {
		return readmodel.SyncResult{}, actor.ErrUserOnly
	}
	s.h.q.mu.Lock()
	l := s.h.links[pv.ChangeID]
	if l == nil || l.moved || l.pv.Fingerprint != pv.Fingerprint {
		s.h.q.mu.Unlock()
		return readmodel.SyncResult{}, app.ErrChanged
	}
	delete(s.h.links, pv.ChangeID)
	s.h.q.mu.Unlock()
	s.h.q.write(pv.ChangeID, func(c *fakeChange) {
		s.h.prs[pv.ChangeID] = &fakePR{number: pv.Number, data: fakegithub.ReviewData{HeadOID: pv.HeadOID}}
		c.change().State = review.StatePublished
		c.ov.State, c.ov.PRNumber, c.ov.PRURL = string(review.StatePublished), pv.Number, termsafe.Text(fakePRURL(pv.Number))
		c.ov.LinkProposal = nil
		c.ov.GH = &readmodel.GHBoard{}
	})
	return s.SyncPR(ctx, by, pv.ChangeID, app.SyncOptions{})
}

func (s *fakeSync) DiscardLinkProposal(_ context.Context, by actor.Actor, id string) error {
	if by != me {
		return actor.ErrUserOnly
	}
	return s.h.q.writes().update(by, actor.OpApproveLink, func() error {
		c, err := s.h.q.find(id)
		if err != nil {
			return err
		}
		if c.ov.LinkProposal == nil {
			return review.ErrNoLinkProposal
		}
		c.ov.LinkProposal = nil
		delete(s.h.links, id)
		return nil
	})
}

// HeadRelation is the heads of the change id: the same on GitHub and here, or GitHub ahead
// (the commits a fast-forward takes in).
func (s *fakeSync) HeadRelation(_ context.Context, id string) (app.HeadRelation, error) {
	s.h.q.mu.Lock()
	defer s.h.q.mu.Unlock()
	c, err := s.h.q.find(id)
	if err != nil {
		return app.HeadRelation{}, err
	}
	if pr := s.h.prs[id]; pr == nil || c.ov.PR == nil || !review.ValidOID(c.ov.PR.GitHubHeadOID) {
		return app.HeadRelation{}, nil // no sync yet, or no head GitHub gave
	}
	// GitHub's commits not here are not fetched (only F takes them in): not counted; the
	// work tree F would move is named then.
	h := app.HeadRelation{Known: true, GitHubOID: c.ov.PR.GitHubHeadOID, LocalOID: c.ov.HeadOID}
	if h.GitHubOID != h.LocalOID {
		h.BehindUnknown, h.Worktree = true, s.h.worktree
	}
	return h, nil
}

// fakePublish is Options.Publish on a fakeHub: the merge.
type fakePublish struct {
	Publisher
	h *fakeHub
}

// SendTogether is the list of a change whose link waits for the user's approval, which is
// all the hub has of it: nothing but why.
func (p *fakePublish) SendTogether(_ context.Context, _ actor.Actor, id, _ string) (readmodel.SendTogether, error) {
	p.h.q.mu.Lock()
	defer p.h.q.mu.Unlock()
	c, err := p.h.q.find(id)
	if err != nil {
		return readmodel.SendTogether{}, err
	}
	if c.ov.LinkProposal == nil {
		return readmodel.SendTogether{}, errors.New("not on the hub")
	}
	return alone(readmodel.SendList{ChangeID: id, Repo: fakeRepo, Head: "feat/x", Base: "main", Why: review.ErrLinkAwaiting}, nil)
}

// The reasons and the words of the merge screen (app's text_send.go), as Japanese reads
// them: TestFakeGitHubMatchesWire compares them with wire's.
const (
	whyAgentTurnJA   = "エージェントの番です。取り戻してから"
	whyGitHubAheadJA = "GitHub のブランチに手元にないコミットがあります。F で取り込んでから"
	whyBaseMovedJA   = "PR の base がつないだときと違います"
	whyUnfinishedJA  = "終わっていない送り出しの操作があります。送り終えるか、x で捨ててから"
	whyChangesJA     = "変更の依頼が残っています"
	whyBlockedJA     = "保護のルールで止まっています (必須のレビュー・必須の check など)"
	whyBehindJA      = "base より遅れています"
	whyDirtyJA       = "conflict があります"
	whyDraftJA       = "draft の PR です。GitHub で Ready for review にしてから"
	whyUnknownJA     = "GitHub が計算中です。少し待ってから"
	whyNotMergeJA    = "GitHub が merge できると言っていません"
	whyChecksJA      = "CI が成功していません"
	whyReviewReqJA   = "必須のレビューが残っています"
	whyNoMethodJA    = "このリポジトリで使える merge の方法がありません"
	mergeAgainJA     = "保留・失敗した merge の操作は、承認し直すと捨てます"
)

// mergeJudgeJA is app's mergeJudge on d.
func mergeJudgeJA(d fakegithub.ReviewData) (why []string, warn string) {
	switch mergeState(d) {
	case "CLEAN", "HAS_HOOKS":
		return nil, ""
	case "UNSTABLE":
		failed, running := failedChecks(d), runningChecks(d)
		switch {
		case len(failed) > 0:
			return nil, "必須でない check が失敗しています: " + strings.Join(failed, "、")
		case len(running) > 0:
			return nil, "必須でない check が実行中です: " + strings.Join(running, "、")
		case d.ChecksState == "PENDING" || d.ChecksState == "EXPECTED":
			return nil, "必須でない check が実行中です"
		}
		return nil, "必須でない check が失敗しています"
	case "BLOCKED":
		return []string{whyBlockedJA}, ""
	case "BEHIND":
		return []string{whyBehindJA}, ""
	case "DIRTY":
		return []string{whyDirtyJA}, ""
	case "DRAFT":
		return []string{whyDraftJA}, ""
	case "UNKNOWN":
		return []string{whyUnknownJA}, ""
	}
	if mergeable(d) != "MERGEABLE" {
		why = append(why, whyNotMergeJA)
	}
	if d.ChecksState != "" && d.ChecksState != "SUCCESS" {
		why = append(why, whyChecksJA)
	}
	if d.ReviewDecision == "REVIEW_REQUIRED" {
		why = append(why, whyReviewReqJA)
	}
	return why, ""
}

// outboxState is the latest approval's operations of c: a merge's held or failed (again),
// or one not finished of another approval (blocked).
func outboxState(c *fakeChange) (again, blocked bool) {
	for _, o := range c.ov.Outbox {
		if o.State == string(outbox.Done) || o.State == string(outbox.Discarded) {
			continue
		}
		if o.Approval != string(outbox.ApprovalMerge) || o.State == string(outbox.Pending) || o.State == string(outbox.Sending) {
			return false, true
		}
		again = true
	}
	return again, false
}

// toSend is what c's synced pull request has to send, as app's sendCount counts it, of what
// a fakeHub has: a merge on its way, else a head that is not GitHub's and the reviewers to
// ask again.
func (c *fakeChange) toSend() readmodel.SendCount {
	var n readmodel.SendCount
	for _, o := range c.ov.Outbox {
		if o.State == string(outbox.Pending) || o.State == string(outbox.Sending) {
			n.Active = true
			n.All++
		}
	}
	if n.Active {
		return n
	}
	if c.ov.State == string(review.StateOpen) && c.ov.Role != string(review.RoleTheirs) {
		return readmodel.SendCount{Rows: 2, Unseen: 1} // (the push, and the pull request)
	}
	if c.ov.PR == nil {
		return n
	}
	if c.ov.PR.GitHubHeadOID != c.ov.HeadOID {
		n.Rows++
	}
	for _, r := range c.ov.PR.Reviewers {
		if r.Insider && !r.Requested && (r.State == "CHANGES_REQUESTED" || r.State == "COMMENTED") {
			n.Rows++
		}
	}
	return n
}

// mergeWhy is what keeps c's pull request d from being merged, the warning of the screen
// and the methods allowed: the screen's and the overview's.
func (c *fakeChange) mergeWhy(d fakegithub.ReviewData) (why []string, warn string, methods []string) {
	if c.change().Turn != review.TurnUser {
		why = append(why, whyAgentTurnJA)
	}
	// The sync refused a head that is not an oid. GitHub's commits are never here
	// before F (no fetch), so a head that is not the local one is GitHub's ahead.
	if d.HeadOID != c.ov.HeadOID {
		why = append(why, whyGitHubAheadJA)
	}
	if baseMoved(c, d) {
		why = append(why, whyBaseMovedJA)
	}
	if _, blocked := outboxState(c); blocked {
		why = append(why, whyUnfinishedJA)
	}
	if d.ReviewDecision == "CHANGES_REQUESTED" {
		why = append(why, whyChangesJA)
	}
	judged, warn := mergeJudgeJA(d)
	why = append(why, judged...)
	for _, m := range []struct {
		name string
		off  bool
	}{{outbox.MethodMerge, d.NoMerge}, {outbox.MethodSquash, d.NoSquash}, {outbox.MethodRebase, d.NoRebase}} {
		if !m.off {
			methods = append(methods, m.name)
		}
	}
	if len(methods) == 0 {
		why = append(why, whyNoMethodJA)
	}
	return why, warn, methods
}

func (p *fakePublish) PrepareMerge(_ context.Context, by actor.Actor, id string) (readmodel.MergePreview, error) {
	var out readmodel.MergePreview
	if err := actor.Check(by, actor.OpApproveMerge); err != nil {
		return out, err
	}
	// The screen syncs the pull request first: what it read is the overview's too, and
	// stays (data_version moves) when the screen then does not open.
	err := p.h.q.writes().update(by, actor.OpApproveMerge, func() error {
		c, err := p.h.q.find(id)
		if err != nil {
			return err
		}
		switch ch := c.change(); ch.State {
		case review.StateOpen:
			return app.ErrNotPublished
		case review.StateClosed:
			return review.ErrChangeClosed
		}
		_, err = p.h.sync(c)
		return err
	})
	if err != nil {
		return out, err
	}
	err = p.h.q.writes().update(by, actor.OpApproveMerge, func() error {
		c, err := p.h.q.find(id)
		if err != nil {
			return err
		}
		pr := p.h.prs[id]
		if pr.merged {
			return app.ErrPRNotOpen
		}
		d := pr.data
		if baseMoved(c, d) {
			return review.ErrBaseMoved // GitHub changed the base: no screen, nothing is sent (#367)
		}
		why, warn, methods := c.mergeWhy(d)
		again, _ := outboxState(c)
		if len(why) > 0 {
			return &app.MergeBlockedError{Reasons: why}
		}
		method := methods[0]
		if slices.Contains(methods, outbox.MethodSquash) {
			method = outbox.MethodSquash
		}
		out = readmodel.MergePreview{ChangeID: id, Repo: fakeRepo, Owner: "octo", Name: "hello", Number: pr.number,
			PRNodeID: fmt.Sprint("PR_", pr.number), Viewer: "me", ViewerID: "U_me",
			Head: termsafe.Text(c.ov.Head), HeadOID: c.ov.HeadOID, Base: termsafe.Text(c.ov.Base), BaseRepo: fakeRepo,
			Approvers: []termsafe.Text{}, ReviewDecision: d.ReviewDecision, ChecksState: d.ChecksState,
			MergeState: termsafe.String(mergeState(d)), Mergeable: termsafe.String(mergeable(d)),
			Methods: methods, Method: method, Warnings: []termsafe.Text{}, Notes: []termsafe.Text{}, Reapprove: again}
		for _, r := range d.Latest {
			if r.State == "APPROVED" && review.ValidLogin(r.Author) {
				out.Approvers = append(out.Approvers, termsafe.TextOf(r.Author))
			}
		}
		if f := failedChecks(d); len(f) > 0 {
			out.FailedChecks = termsafe.TextsOf(f)
		}
		if warn != "" {
			out.Warnings = append(out.Warnings, termsafe.TextOf(warn))
		}
		if again {
			out.Warnings = append(out.Warnings, mergeAgainJA)
		}
		n, open := 0, 0
		for _, th := range c.current().Threads {
			if th.Origin == "github" {
				continue
			}
			n++
			if th.State != string(review.ThreadResolved) {
				open++
			}
		}
		switch {
		case open > 0:
			out.Notes = append(out.Notes, termsafe.TextOf(fmt.Sprintf("ローカルのやりとり %d 件は、変更を閉じたあとも読めます (未解決 %d 件)", n, open)))
		case n > 0:
			out.Notes = append(out.Notes, termsafe.TextOf(fmt.Sprintf("ローカルのやりとり %d 件は、変更を閉じたあとも読めます", n)))
		}
		return nil
	})
	if err != nil {
		return readmodel.MergePreview{}, err
	}
	return out, nil
}

func (p *fakePublish) ApproveMerge(_ context.Context, by actor.Actor, pv readmodel.MergePreview) ([]outbox.Op, error) {
	if err := actor.Check(by, actor.OpApproveMerge); err != nil {
		return nil, err
	}
	if !outbox.ValidMethod(pv.Method) || !pv.Allows(pv.Method) {
		return nil, outbox.ErrBadMethod
	}
	if pv.ViewerID == "" || pv.PRNodeID == "" {
		return nil, app.ErrChanged
	}
	var ops []outbox.Op
	err := p.h.q.writes().update(by, actor.OpApproveMerge, func() error {
		c, err := p.h.q.find(pv.ChangeID)
		if err != nil {
			return err
		}
		if c.change().State != review.StatePublished {
			return review.ErrChangeClosed
		}
		if c.ov.HeadOID != pv.HeadOID || string(c.ov.Head) != pv.Head.String() || string(c.ov.Base) != pv.Base.String() {
			return app.ErrChanged
		}
		if _, blocked := outboxState(c); blocked {
			return app.ErrChanged
		}
		op := outbox.Op{ID: fakeID("op_"), ChangeID: pv.ChangeID, ApprovalKind: outbox.ApprovalMerge, Seq: 1,
			Kind: outbox.KindMerge, State: outbox.Pending, ApprovedBy: by,
			Merge: &outbox.MergePayload{Owner: pv.Owner, Name: pv.Name, Number: pv.Number, PRNodeID: pv.PRNodeID, Branch: pv.Head.String(),
				HeadOID: pv.HeadOID, BaseBranch: pv.Base.String(), BaseRepo: pv.BaseRepo.String(), Method: pv.Method}}
		c.ov.Outbox = []readmodel.PublishOp{{ID: op.ID, Approval: string(outbox.ApprovalMerge), Kind: string(outbox.KindMerge), State: string(outbox.Pending)}}
		c.ov.OutboxFingerprint = fakeID("fp_")
		ops = []outbox.Op{op}
		p.h.pending[op.ID] = op
		return nil
	})
	return ops, err
}

// Send sends the merges approved: GitHub merges (or refuses), and the change is closed by
// GitHub as the sync after the merge reads it.
func (p *fakePublish) Send(context.Context) (readmodel.SendResult, error) {
	var res readmodel.SendResult
	err := p.h.q.writes().update(me, actor.OpApproveMerge, func() error {
		for _, c := range p.h.q.changes {
			// A new slice: the overviews read before share the one there (no write in place).
			c.ov.Outbox = slices.Clone(c.ov.Outbox)
			for i, o := range c.ov.Outbox {
				if o.Kind != string(outbox.KindMerge) || o.State != string(outbox.Pending) {
					continue
				}
				m := p.h.pending[o.ID].Merge
				pr := p.h.prs[c.ov.ID]
				p.h.merges = append(p.h.merges, fakegithub.Merge{PRID: m.PRNodeID, HeadOID: m.HeadOID, Method: m.Method})
				if pr.data.MergeRefusal != "" {
					msg := termsafe.String("GitHub に断られました: github: HTTP 200: " + pr.data.MergeRefusal)
					c.ov.Outbox[i].State, c.ov.Outbox[i].Message = string(outbox.Failed), termsafe.Text(msg)
					res.Stopped = msg
					res.Stops = append(res.Stops, readmodel.SendStop{Changes: []string{c.ov.ID}, Why: msg})
					return nil
				}
				c.ov.Outbox[i].State = string(outbox.Done)
				pr.merged = true
				if _, err := p.h.sync(c); err != nil {
					return err
				}
				res.Sent++
				res.Merged = append(res.Merged, c.ov.ID)
				res.Made = append(res.Made, readmodel.MergeMade{ChangeID: c.ov.ID, Number: m.Number, Base: termsafe.VisibleText(m.BaseBranch),
					Method: readmodel.MethodWord(m.Method)})
			}
		}
		return nil
	})
	return res, err
}

// fakeForward is Options.FastForward on a fakeHub.
type fakeForward struct {
	FastForwarder
	h *fakeHub
}

func (f *fakeForward) guide() *readmodel.FFGuide {
	return &readmodel.FFGuide{Reason: string(outbox.FFDirty),
		Text: termsafe.Text(f.h.worktree + " に commit していない変更があります。commit するか片付けてから F (手で取り込むなら `git pull --ff-only`)")}
}

func (f *fakeForward) PrepareFastForward(_ context.Context, by actor.Actor, id string) (readmodel.FFPreview, error) {
	if err := actor.Check(by, actor.OpFastForward); err != nil {
		return readmodel.FFPreview{}, err
	}
	f.h.q.mu.Lock()
	defer f.h.q.mu.Unlock()
	c, err := f.h.q.find(id)
	if err != nil {
		return readmodel.FFPreview{}, err
	}
	pr := f.h.prs[id]
	if pr == nil || c.change().State != review.StatePublished {
		return readmodel.FFPreview{}, app.ErrNotPublished
	}
	if len(pr.remote) == 0 {
		return readmodel.FFPreview{}, errors.New("fakeForward: nothing on GitHub to take in")
	}
	pv := readmodel.FFPreview{ChangeID: id, Repo: fakeRepo, PRNumber: pr.number, Branch: termsafe.Text(c.ov.Head), LocalOID: c.ov.HeadOID,
		RemoteOID: pr.remote[0].OID, Commits: slices.Clone(pr.remote), URL: "https://github.com/" + fakeRepo + ".git",
		Worktree: termsafe.Text(f.h.worktree), CheckedOut: true, Runs: []readmodel.FFRun{}}
	if pr.dirty {
		pv.Guide = f.guide()
	}
	return pv, nil
}

func (f *fakeForward) RunFastForward(_ context.Context, by actor.Actor, pv readmodel.FFPreview) (readmodel.FFResult, error) {
	if err := actor.Check(by, actor.OpFastForward); err != nil {
		return readmodel.FFResult{}, err
	}
	var res readmodel.FFResult
	err := f.h.q.writes().update(by, actor.OpFastForward, func() error {
		c, err := f.h.q.find(pv.ChangeID)
		if err != nil {
			return err
		}
		pr := f.h.prs[pv.ChangeID]
		if pr.dirty {
			res.Guide = f.guide()
			return nil
		}
		if pv.LocalOID != c.ov.HeadOID {
			res.Guide = &readmodel.FFGuide{Reason: string(outbox.FFLocalMoved), Text: "手元のブランチが動きました。もう一度 F を"}
			return nil
		}
		if len(pr.remote) == 0 || pv.RemoteOID != pr.remote[0].OID {
			return app.ErrChanged
		}
		c.change().HeadOID, c.ov.HeadOID = pv.RemoteOID, pv.RemoteOID
		pr.remote = nil
		res.Done = true
		return nil
	})
	return res, err
}
