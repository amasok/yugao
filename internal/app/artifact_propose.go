package app

import (
	"context"
	"slices"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
)

// The artifacts a change proposes to put on its own pull request (#387, openspec/changes/archive/
// 2026-12-25-pr-artifacts design-write.md 2・3 章). The user (in the TUI) and an agent put a proposal, a
// name and a Markdown body, replace it and withdraw it; the store alone is written. Nothing
// here reads or writes GitHub: what a proposal would replace is told from the copies the
// sync made, and sending one is the user's approval on its confirmation screen.

// ArtifactInput is a proposal put (ProposeArtifact).
type ArtifactInput struct {
	Change string
	Name   string
	Body   string
	// Seen is, from the user's screens, the version of the proposal of that name they
	// showed (readmodel.ArtifactDraft.Mark; "": none was there): one that is another now is
	// not written over (review.ErrArtifactDraftMoved). nil compares nothing (an agent's).
	Seen *string
}

// WithoutArtifacts makes the use cases refuse the proposals of artifacts ([github]
// artifacts = false).
func (r *Review) WithoutArtifacts() *Review {
	r.noArtifacts = true
	return r
}

// artifactTarget is nil when a proposal of an artifact may be put on c (design-write.md
// 2 章): one's own change with its pull request opened and open, and a link to it that
// checks out with verify.
func artifactTarget(tx ReadTx, verify LinkVerifier, c review.Change) error {
	if err := c.CheckOp(actor.OpProposeArtifact); err != nil {
		return err
	}
	snap, ok, err := tx.PRSnapshot(c.ID)
	if err != nil {
		return err
	}
	if err := review.CheckArtifactTarget(&c, snap, ok); err != nil {
		return err
	}
	m, _, err := tx.RepoMeta()
	if err != nil {
		return err
	}
	if !linkVerified(verify, c, m) || snap.Number != c.PRNumber {
		return review.ErrLinkUnverified
	}
	return nil
}

// ProposeArtifact puts in's proposal on its change, in the place of the one of the same
// name (design-write.md 3 章): by the user in the TUI or by an agent, which may not replace
// one the user wrote. The name and the body are checked before anything is read.
func (r *Review) ProposeArtifact(ctx context.Context, by actor.Actor, in ArtifactInput) (readmodel.ArtifactProposed, error) {
	var out readmodel.ArtifactProposed
	if err := actor.Check(by, actor.OpProposeArtifact); err != nil {
		return out, err
	}
	if r.noArtifacts {
		return out, ErrArtifactsOff
	}
	if err := review.ValidArtifactDraftName(in.Name, termsafe.Safe, textfit.Fold); err != nil {
		return out, inputErr("name", err)
	}
	if _, err := review.CheckArtifactDraftBody(in.Body, termsafe.Safe); err != nil {
		return out, inputErr("body", err)
	}
	id, err := r.changeID(ctx, in.Change)
	if err != nil {
		return out, err
	}
	err = r.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		if err := artifactTarget(tx, r.verify, c); err != nil {
			return err
		}
		cur, err := tx.ArtifactDrafts(id)
		if err != nil {
			return err
		}
		if in.Seen != nil {
			now := ""
			if i := slices.IndexFunc(cur, func(d review.ArtifactDraft) bool { return d.Name == in.Name }); i >= 0 {
				now = cur[i].Mark()
			}
			if now != *in.Seen {
				return review.ErrArtifactDraftMoved
			}
		}
		copies, viewer, err := artifactCopies(tx, id)
		if err != nil {
			return err
		}
		d, err := review.WriteArtifactDraft(cur, id, in.Name, in.Body, by, copies, viewer, r.now(), termsafe.Safe, textfit.Fold)
		if err != nil {
			return err
		}
		item := review.ArtifactItemName(d.Name)
		saw, err := r.sawNow(ctx, tx, id, item)
		if err != nil {
			return err
		}
		if err := tx.PutArtifactDraft(d); err != nil {
			return err
		}
		// The input shows the body only: what it replaces on GitHub was seen before, or the
		// artifact is left to be seen again.
		if saw || d.SeenNumber == 0 {
			if err := r.keepSeen(ctx, tx, by, id, item); err != nil {
				return err
			}
		}
		shown := readmodel.FromArtifactDraft(d, d.SeenNumber, false)
		shown.Mark = "" // the store may write the time shorter: a mark is of a row read
		out = readmodel.ArtifactProposed{Change: string(id), Draft: &shown, NextAction: readmodel.ArtifactNext(false)}
		return nil
	})
	if err != nil {
		return readmodel.ArtifactProposed{}, err
	}
	return out, nil
}

// WithdrawArtifact takes away the proposal named name of changeRef's change: by the user
// or by an agent, which may not withdraw one the user wrote. It asks nothing of the pull
// request: a proposal left on one since closed can still be taken away.
func (r *Review) WithdrawArtifact(ctx context.Context, by actor.Actor, changeRef, name string) (readmodel.ArtifactProposed, error) {
	var out readmodel.ArtifactProposed
	if err := actor.Check(by, actor.OpProposeArtifact); err != nil {
		return out, err
	}
	if r.noArtifacts {
		return out, ErrArtifactsOff
	}
	if err := review.ValidArtifactDraftName(name, termsafe.Safe, textfit.Fold); err != nil {
		return out, inputErr("name", err)
	}
	id, err := r.changeID(ctx, changeRef)
	if err != nil {
		return out, err
	}
	err = r.store.Update(ctx, func(tx Tx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		if err := c.CheckOp(actor.OpProposeArtifact); err != nil {
			return err
		}
		cur, err := tx.ArtifactDrafts(id)
		if err != nil {
			return err
		}
		if err := review.WithdrawArtifactDraft(cur, name, by); err != nil {
			return err
		}
		return tx.DeleteArtifactDraft(id, name)
	})
	if err != nil {
		return out, err
	}
	return readmodel.ArtifactProposed{Change: string(id), Withdrawn: termsafe.TextOf(name), NextAction: readmodel.ArtifactNext(true)}, nil
}

// artifactCopies are the artifacts copied for change id, and the account they were read
// with (0: never read, or not known).
func artifactCopies(tx ReadTx, id review.ChangeID) ([]review.Artifact, int64, error) {
	copies, err := tx.Artifacts(id)
	if err != nil {
		return nil, 0, err
	}
	state, _, err := tx.ArtifactRead(id)
	return copies, state.ViewerID, err
}

// artifactDraftsOf shows the proposals of change id without their bodies, each with the
// number of the artifact it would replace among copies now.
func artifactDraftsOf(tx ReadTx, id review.ChangeID, copies []review.Artifact, viewer int64) ([]readmodel.ArtifactDraft, error) {
	ds, err := tx.ArtifactDrafts(id)
	if err != nil {
		return nil, err
	}
	var out []readmodel.ArtifactDraft
	for _, d := range ds {
		out = append(out, readmodel.FromArtifactDraft(d, replacedBy(d, copies, viewer), false))
	}
	return out, nil
}

// replacedBy is the number of the artifact proposal d would replace among copies (0: none).
func replacedBy(d review.ArtifactDraft, copies []review.Artifact, viewer int64) int {
	before, _ := review.ArtifactBefore(copies, d.Name, viewer)
	return before.Number
}

// ArtifactDraft is the proposal named name of changeRef's change, with its body.
func (q *Query) ArtifactDraft(ctx context.Context, viewer actor.Actor, changeRef, name string) (readmodel.ArtifactDraft, error) {
	var out readmodel.ArtifactDraft
	if q.noArtifacts {
		return out, ErrArtifactsOff
	}
	if err := review.ValidArtifactDraftName(name, termsafe.Safe, textfit.Fold); err != nil {
		return out, inputErr("draft", review.ErrNoArtifactDraft)
	}
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return out, err
	}
	err = q.store.View(ctx, func(tx ReadTx) error {
		if _, err := tx.Change(id); err != nil {
			return err
		}
		ds, err := tx.ArtifactDrafts(id)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(ds, func(d review.ArtifactDraft) bool { return d.Name == name })
		if i < 0 {
			return review.ErrNoArtifactDraft
		}
		copies, acct, err := artifactCopies(tx, id)
		if err != nil {
			return err
		}
		out = readmodel.FromArtifactDraft(ds[i], replacedBy(ds[i], copies, acct), true)
		return nil
	})
	return out, err
}

// ArtifactRedraft is the name and the body a proposal starts from when the user writes
// the artifact number of changeRef's pull request again (design-write.md 3.3 の「付け直し」):
// the user's only, of the user's own artifact whose copy is GitHub's body byte for byte.
// Another person's text never starts a proposal (it would lose its mark of an outsider's),
// nor does a copy that was cut or lost characters (the rest would be written away).
func (q *Query) ArtifactRedraft(ctx context.Context, viewer actor.Actor, changeRef string, number int) (name, body string, err error) {
	if !viewer.IsUser() {
		return "", "", actor.ErrUserOnly
	}
	if q.noArtifacts {
		return "", "", ErrArtifactsOff
	}
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return "", "", err
	}
	err = q.store.View(ctx, func(tx ReadTx) error {
		copies, acct, err := artifactCopies(tx, id)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(copies, func(a review.Artifact) bool { return a.Number == number })
		if i < 0 {
			return ErrArtifactGone
		}
		if err := copies[i].RedraftFrom(acct); err != nil {
			return err
		}
		name, body = copies[i].Name, copies[i].Body
		return nil
	})
	return name, body, err
}
