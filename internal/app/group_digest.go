package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// The contents' digest of a screen in an agent's group of approvals (#213,
// openspec/changes/archive/2026-12-19-approval-groups design-store.md 2 章): what the agent can change of
// what the screen would send, read from the store and from git without the network (the
// head branch's oid). A group is bound to it: an item whose digest is no longer the one it
// was made with is "changed", and is not approved with the group. It never reads GitHub,
// takes no writer and writes nothing. What GitHub says (the viewer, the pull request's
// state, the repository's id) and the user's choices on the screens are not in it.

// GroupGit is what the digest reads of git: the oid of a local branch (refs/heads/<name>),
// without the network (a part of PublishGit).
type GroupGit interface {
	BranchOID(ctx context.Context, name string) (string, error)
}

// groupDigestTag is the digest's version, first in what is hashed.
const groupDigestTag = "yugao-group-digest/v1"

// GroupDigest is the contents' digest of change c's screen of kind (one of
// review.GroupKinds), read in tx and from git: the SHA-256 (hex) of the JSON of
// [tag, change id, kind, the materials of every kind, those of kind] (design-store.md
// 2 章's table). The materials are, for each kind, the store's rows the kind's Prepare*
// reads to make the screen's first values.
func GroupDigest(ctx context.Context, tx ReadTx, git GroupGit, c review.Change, kind string) (string, error) {
	if !review.ValidGroupKind(kind) {
		return "", review.ErrBadGroupKind
	}
	head := c.HeadOID // another person's: the head the store fetched
	if !c.IsTheirs() {
		oid, err := git.BranchOID(ctx, c.HeadBranch)
		if err != nil {
			return "", err
		}
		head = oid
	}
	parts := []any{groupDigestTag, string(c.ID), kind, string(c.Role), c.HeadBranch, head, c.BaseBranch}
	more, err := groupMaterials(tx, c, kind)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(append(parts, more...))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// groupMaterials are the materials of change c's screen of kind, in their order.
func groupMaterials(tx ReadTx, c review.Change, kind string) ([]any, error) {
	k, ok := kindNamed(kind)
	if !ok || !k.group || k.materials == nil {
		return nil, review.ErrBadGroupKind
	}
	return k.materials(tx, c)
}

func publishMaterials(tx ReadTx, c review.Change) ([]any, error) {
	names, err := proposedNames(tx, c.ID)
	if err != nil {
		return nil, err
	}
	out := []any{"title", c.Title, "body", c.Body, "reviewers", names}
	p, ok, err := tx.StackProposal(c.ID)
	if err != nil {
		return nil, err
	}
	if ok { // (with none, the digest is the one a group made before there were any has)
		out = append(out, "stack", []any{p.Choice, p.BaseBranch, string(p.Under)})
	}
	return out, nil
}

func respondMaterials(tx ReadTx, c review.Change) ([]any, error) {
	drafts, err := groupDrafts(tx, c)
	if err != nil {
		return nil, err
	}
	fix, err := groupFix(tx, c)
	if err != nil {
		return nil, err
	}
	names, err := proposedNames(tx, c.ID)
	if err != nil {
		return nil, err
	}
	return []any{"drafts", drafts, "fix", fix, "reviewers", names}, nil
}

func mergeMaterials(tx ReadTx, c review.Change) ([]any, error) {
	snap, ok, err := tx.PRSnapshot(c.ID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return []any{"pr", nil}, nil
	}
	methods := slices.Clone(snap.MergeMethods)
	slices.Sort(methods)
	return []any{"pr", []any{methods, snap.HeadOID}}, nil
}

func reviewMaterials(tx ReadTx, c review.Change) ([]any, error) {
	var prop any
	p, ok, err := tx.ReviewProposal(c.ID)
	if err != nil {
		return nil, err
	}
	if ok {
		// When it was put decides whether the screen uses it (proposalView's SentAfter).
		prop = []any{p.Event, p.SendMode, digestOf(p.Reason), string(p.ProposedBy), p.HeadOID, digestTime(p.ProposedAt)}
	}
	drafts, err := groupDrafts(tx, c)
	if err != nil {
		return nil, err
	}
	return []any{"proposal", prop, "drafts", drafts}, nil
}

func editMaterials(tx ReadTx, c review.Change) ([]any, error) {
	e, ok, err := tx.PREdit(c.ID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return []any{"edit", nil}, nil
	}
	return []any{"edit", []any{e.Title != nil, deref(e.Title), e.Body != nil, digestOf(deref(e.Body)),
		e.SeenTitle, e.SeenBody, string(e.CreatedBy), digestTime(e.UpdatedAt)}}, nil
}

func linkMaterials(tx ReadTx, c review.Change) ([]any, error) {
	p, ok, err := tx.LinkProposal(c.ID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return []any{"link", nil}, nil
	}
	return []any{"link", []any{p.Repo, p.Number, p.NodeID, p.HeadBranch, p.BaseBranch, p.HeadOID,
		string(p.ProposedBy), digestTime(p.ProposedAt), p.ApprovalID}}, nil
}

// groupDrafts are change c's drafts to GitHub (the replies, the conversation's comments
// and the line drafts of a review): each one's thread, id, body's SHA-256, writer and its
// thread's place; then the threads to resolve on sending. Whether the user picked a draft
// (and so whether it is still a proposal) is the user's choice: not in it.
func groupDrafts(tx ReadTx, c review.Change) ([]any, error) {
	ths, err := tx.Threads(c.ID)
	if err != nil {
		return nil, err
	}
	byID := map[review.ThreadID]review.Thread{}
	var resolves []string
	for _, th := range ths {
		byID[th.ID] = th
		if th.ResolveOnSend {
			resolves = append(resolves, string(th.ID))
		}
	}
	slices.Sort(resolves)
	replies, err := tx.RepliesOfChange(c.ID)
	if err != nil {
		return nil, err
	}
	var drafts []review.GHReply
	for _, r := range replies {
		// (one an older yugao wrote on a question only thread is never sent)
		if r.State == review.ReplyDraft && r.ChangeID == c.ID && !byID[r.ThreadID].Question {
			drafts = append(drafts, r)
		}
	}
	slices.SortFunc(drafts, func(a, b review.GHReply) int {
		if x := strings.Compare(string(a.ThreadID), string(b.ThreadID)); x != 0 {
			return x
		}
		return strings.Compare(a.ID, b.ID)
	})
	out := []any{}
	for _, r := range drafts {
		var place any
		if th, ok := byID[r.ThreadID]; ok && th.Anchor != nil {
			a := th.Anchor
			place = []any{a.Path, string(a.Side), a.StartLine, a.Line, a.CommitOID}
		}
		out = append(out, []any{string(r.ThreadID), r.ID, digestOf(r.Body), string(r.WrittenBy), place})
	}
	if resolves == nil {
		resolves = []string{}
	}
	return []any{out, resolves}, nil
}

// groupFix is the accepted fix the screen to respond would push (fixToPushOf's choice of
// change c's requests: the latest fix, accepted and not pushed): its id, head and commit,
// nil for none.
func groupFix(tx ReadTx, c review.Change) (any, error) {
	rs, err := tx.Requests(c.ID)
	if err != nil {
		return nil, err
	}
	for i := len(rs) - 1; i >= 0; i-- {
		r := rs[i]
		if r.Kind != review.RequestFix {
			continue
		}
		if r.AcceptedOID == "" || r.State != review.RequestDone || r.PushedOID != "" {
			return nil, nil
		}
		return []any{r.ID, r.HeadOID, r.AcceptedOID, r.Worktree}, nil
	}
	return nil, nil
}

// digestOf is the SHA-256 (hex) of s.
func digestOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// deref is *s, "" for nil.
func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// digestTime is t as the digest takes it ("" for zero).
func digestTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// groupDigestSame reports whether change c's contents are still those item it was made
// with (false when they cannot be read).
func groupDigestSame(ctx context.Context, tx ReadTx, git GroupGit, c review.Change, it review.GroupItem) bool {
	d, err := GroupDigest(ctx, tx, git, c, it.Kind)
	return err == nil && d == it.Digest
}
