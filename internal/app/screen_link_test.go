package app

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// link_pr's screen (openspec/changes/archive/2026-12-25-approval-flow design.md 2.3 (a)): its fields, and what
// is compared of GitHub and the store when it is approved.

// linkReads is GitHub with one pull request to be linked.
type linkReads struct {
	PRReader
	read review.LinkRead
}

func (r *linkReads) ReadLinkPR(context.Context, string, string, int) (review.LinkRead, review.GitHubRate, error) {
	return r.read, review.GitHubRate{}, nil
}

func (r *linkReads) ReadPR(context.Context, review.PRLink) (review.PRRead, review.GitHubRate, error) {
	return review.PRRead{}, review.GitHubRate{}, errors.New("not read here")
}

// linkFix is an agent's proposal to link f.change to the user's pull request #7.
type linkFix struct {
	*sendFix
	gh *linkReads
}

func linkable(t *testing.T) *linkFix {
	t.Helper()
	s := newSendFix(t)
	f := &linkFix{sendFix: s, gh: &linkReads{PRReader: hubReader{h: s.hub}}}
	links := fakeLinks{}
	f.sync = NewSync(testStore{f.st}, f.hgit, f.clock, f.gh, links).WithSigner(links).WithTheirs(f.hgit, hubReader{h: f.hub}, links, f.lock).
		WithRegisteredRepo(fixedRegistry("octo/hello"))
	f.publish.WithResponding(f.sync)
	head := f.git.oid("feat/x")
	f.gh.read = review.LinkRead{ViewerID: "U_me", ViewerLogin: "me", Repo: "octo/hello", Number: 7, NodeID: "PR_7", State: review.PROpen,
		Title: "題", HeadBranch: "feat/x", BaseBranch: "main", HeadOID: head, ViewerDidAuthor: true, AuthorLogin: "me", Commits: 1}
	p, err := review.NewLinkProposal(review.ChangeID(f.change), review.LinkProposalIn{Repo: "octo/hello", Number: 7, NodeID: "PR_7",
		HeadBranch: "feat/x", BaseBranch: "main", HeadOID: head, Author: "me", Title: "題", By: pubAgent, At: f.clock.Now()})
	if err != nil {
		t.Fatal(err)
	}
	f.updateStore(t, func(tx Tx) error { return tx.PutLinkProposal(p) })
	return f
}

func (f *linkFix) prepareLink(t *testing.T) readmodel.LinkPreview {
	t.Helper()
	pv, err := f.sync.PrepareLink(context.Background(), pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	return pv
}

// tryLink is an approving of f's link_pr in the TUI.
func (f *linkFix) tryLink() approving[readmodel.LinkPreview] {
	f.clock.tick = 0
	st := &trialStore{Store: testStore{f.st}, change: review.ChangeID(f.change)}
	f.sync.store = st
	return approving[readmodel.LinkPreview]{d: &f.sync.deps, st: st, approve: func(ctx context.Context, pv readmodel.LinkPreview) error {
		_, err := f.sync.ApproveLink(ctx, pubUser, pv)
		return err
	}}
}

func TestScreenFieldsLink(t *testing.T) {
	t.Parallel()
	f := linkable(t)
	ft := newFieldTrials[readmodel.LinkPreview](rowsOf(
		rows(checked, "ChangeID HeadOID ProposedOID Fingerprint"),
		rows(told("Fingerprint is of it, and is compared with the one of GitHub read again"), "Repo Number PRNodeID Head Base ViewerID"),
		rows(told("shown only: what is linked is what GitHub has, read again"), "Title Author Viewer"),
		rows(told("HeadOID and ProposedOID are compared"), "Pushed"),
		rows(told("a word of the screen: approving it is choosing it again"), "Undone"),
		rows(told("who proposed it and when: ProposedOID is compared"), "ProposedBy ProposedAt")))
	ft.on(t, "link", f.tryLink(), f.prepareLink(t), nil, nil)
	ft.done(t, "")
}

// GitHub read again by the approval: another pull request than the one shown is not linked.
func TestScreenLinkGitHubMoved(t *testing.T) {
	t.Parallel()
	f := linkable(t)
	pv := f.prepareLink(t)
	a := f.tryLink()
	was := f.gh.read
	for name, tc := range map[string]struct {
		move func(r *review.LinkRead)
		want error
	}{
		"head pushed":      {func(r *review.LinkRead) { r.HeadOID = f.git.oid("main") }, ErrChanged},
		"another viewer":   {func(r *review.LinkRead) { r.ViewerID = "U_other" }, ErrChanged},
		"not the author":   {func(r *review.LinkRead) { r.ViewerDidAuthor = false }, review.ErrLinkNotYours},
		"closed":           {func(r *review.LinkRead) { r.State = review.PRClosed }, ErrPRClosed},
		"from a fork":      {func(r *review.LinkRead) { r.CrossRepository = true }, review.ErrLinkFork},
		"another repo":     {func(r *review.LinkRead) { r.Repo = "octo/other" }, review.ErrLinkFork},
		"another number":   {func(r *review.LinkRead) { r.Number = 8 }, review.ErrLinkPRChanged},
		"another node":     {func(r *review.LinkRead) { r.NodeID = "PR_8" }, review.ErrLinkPRChanged},
		"another head":     {func(r *review.LinkRead) { r.HeadBranch = "main" }, review.ErrLinkPRChanged},
		"another base":     {func(r *review.LinkRead) { r.BaseBranch = "feat/x" }, review.ErrLinkPRChanged},
		"too many commits": {func(r *review.LinkRead) { r.Commits = review.MaxPRCommits + 1 }, review.ErrPRTooLarge},
	} {
		tc.move(&f.gh.read)
		if got := a.try(t, pv); !errors.Is(got.err, tc.want) {
			t.Errorf("%s: %v, want %v", name, got.err, tc.want)
		}
		f.gh.read = was
	}
	if got := a.try(t, pv); got.err != nil {
		t.Errorf("as it was: %v", got.err)
	}
}

// The store written between GitHub's reading and the approval's transaction: each value of
// the change, the repository and the proposal is compared again there.
func TestScreenLinkStoreMoved(t *testing.T) {
	t.Parallel()
	f := linkable(t)
	a := f.tryLink()
	a.st.late = true
	link := func(move func(p *review.LinkProposal)) movedRows { return movedRows{link: move} }
	a.refuses(t, f.prepareLink(t), []movedCase{
		{"another person's change", movedRows{change: func(c *review.Change) { c.Role = review.RoleTheirs }}, ErrChanged},
		{"a published change", movedRows{change: func(c *review.Change) { c.State = review.StatePublished }}, ErrChanged},
		{"the change's head", movedRows{change: func(c *review.Change) { c.HeadBranch = "feat/y" }}, ErrChanged},
		{"the change's base", movedRows{change: func(c *review.Change) { c.BaseBranch = "dev" }}, ErrChanged},
		{"the repository", movedRows{meta: func(m *review.RepoMeta) { m.Name = "other" }}, ErrChanged},
		{"the proposal's repository", link(func(p *review.LinkProposal) { p.Repo = "octo/other" }), ErrChanged},
		{"the proposal's number", link(func(p *review.LinkProposal) { p.Number = 8 }), ErrChanged},
		{"the proposal's node", link(func(p *review.LinkProposal) { p.NodeID = "PR_8" }), ErrChanged},
		{"the proposal's head", link(func(p *review.LinkProposal) { p.HeadBranch = "feat/y" }), ErrChanged},
		{"the proposal's base", link(func(p *review.LinkProposal) { p.BaseBranch = "dev" }), ErrChanged},
		{"the proposal's commit", link(func(p *review.LinkProposal) { p.HeadOID = f.git.oid("main") }), ErrChanged},
		{"an approved proposal", link(func(p *review.LinkProposal) { p.ApprovalID, p.ApprovedBy = "ap_1", actor.UserTUI }), ErrChanged},
	})
}
