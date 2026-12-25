package app

import (
	"context"
	"errors"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// A pull request's artifacts (openspec/changes/archive/2026-12-25-pr-artifacts design.md 2・5 章): the sync
// copies them after everything else of the pull request, and the entry points read the
// copies. An artifact is a document anyone who may write to the pull request can put
// there, so an agent reads only the user's own and those the user handed to it, as with
// other people's comments; of the rest it gets a count.

// ArtifactReader reads a pull request's artifacts on GitHub (ghsync.Importer). Whatever
// GitHub answers is an outcome of the reading, not an error: the errors are the ones the
// sync handles as for its own reading (not logged in, GitHub's asking to wait).
type ArtifactReader interface {
	ReadArtifacts(ctx context.Context, link review.PRLink) (review.ArtifactsRead, error)
}

var (
	// ErrArtifactsOff is the artifacts asked for when the settings turn them off.
	ErrArtifactsOff = i18n.Errorf(tArtifactsOff)
	// ErrNoArtifact is an artifact that is not there, or not the agent's to read.
	ErrNoArtifact = i18n.Errorf(tNoArtifact)
	// ErrArtifactStale is an artifact the user handed to the agent that changed since: the
	// agent is told so, and nothing of it, until the user hands it over again.
	ErrArtifactStale = i18n.Errorf(tArtifactStale)
	// ErrArtifactMoved is an artifact handed to the agent that is no longer what the user
	// was shown: nothing is handed, and the user looks again.
	ErrArtifactMoved = i18n.Errorf(tArtifactMoved)
	// ErrArtifactMine is the user's own artifact handed: an agent reads it as it is.
	ErrArtifactMine = i18n.Errorf(tArtifactMine)
	// ErrArtifactGone is an artifact handed that is no longer among the copies.
	ErrArtifactGone = i18n.Errorf(tArtifactGone)
)

// HandArtifact hands the artifact ghID (GitHub's id) of changeRef's pull request to the
// agents as it is now, or (on false) takes the handing away (design.md 5 章): the user's
// only, in the TUI. seen is the artifact's mark as the screen showed it
// (readmodel.Artifact.Mark): one whose name, type or body is another now is not handed
// (ErrArtifactMoved), so that the agents get only what the user looked at. Taking away
// needs no such look.
func (r *Review) HandArtifact(ctx context.Context, by actor.Actor, changeRef string, ghID int64, seen string, on bool) error {
	if err := actor.Check(by, actor.OpHandArtifact); err != nil {
		return err
	}
	id, err := r.changeID(ctx, changeRef)
	if err != nil {
		return err
	}
	return r.store.Update(ctx, func(tx Tx) error {
		as, err := tx.Artifacts(id)
		if err != nil {
			return err
		}
		state, _, err := tx.ArtifactRead(id)
		if err != nil {
			return err
		}
		for _, a := range as {
			if a.GHID != ghID {
				continue
			}
			switch {
			case !on:
				return tx.SetArtifactHanded(id, ghID, "", r.now())
			case a.Mine(state.ViewerID):
				return ErrArtifactMine
			case seen == "" || a.HandMark() != seen:
				return ErrArtifactMoved
			}
			return tx.SetArtifactHanded(id, ghID, a.HandMark(), r.now())
		}
		return ErrArtifactGone
	})
}

// WithArtifacts makes the sync read the pull request's artifacts with r (nil: it reads
// none, the settings' [github] artifacts = false).
func (s *Sync) WithArtifacts(r ArtifactReader) *Sync {
	s.artifacts = r
	return s
}

// WithoutArtifacts makes the queries show no artifacts ([github] artifacts = false).
func (q *Query) WithoutArtifacts() *Query {
	q.noArtifacts = true
	return q
}

// syncArtifacts reads the artifacts of change id's pull request after a sync that read it
// (read) and writes the copies. What GitHub answers never fails the sync: the outcome is
// kept beside the copies. auto is the TUI's own sync, which reads them at most once in
// review.ArtifactAutoGap. The error is one the sync handles as its own.
func (s *Sync) syncArtifacts(ctx context.Context, id review.ChangeID, read review.PRRead, auto bool) error {
	if s.artifacts == nil {
		return nil
	}
	var c review.Change
	var m review.RepoMeta
	var last review.ArtifactReadState
	var hasLast bool
	err := s.store.View(ctx, func(tx ReadTx) error {
		var err error
		if c, err = tx.Change(id); err != nil {
			return err
		}
		if m, _, err = tx.RepoMeta(); err != nil {
			return err
		}
		last, hasLast, err = tx.ArtifactRead(id)
		return err
	})
	// The sync is done: a change that cannot be read now (closed and cleaned up meanwhile)
	// or whose link no longer checks out has no artifacts to read.
	if err != nil || c.PRNumber == 0 || c.PRNumber != read.Snapshot.Number || !s.linkOK(c, m) {
		return nil
	}
	now := s.now()
	if auto && hasLast && !last.ReadAt.After(now) && now.Sub(last.ReadAt) < review.ArtifactAutoGap {
		return nil
	}
	got, err := s.artifacts.ReadArtifacts(ctx, review.LinkOf(c, m))
	var rl *review.RateLimitedError
	if errors.As(err, &rl) {
		return s.paused(ctx, rl.Until)
	}
	if err != nil {
		return err
	}
	at := s.now()
	err = s.store.Update(ctx, func(tx Tx) error { return tx.PutArtifacts(id, got, read.ViewerDBID, at) })
	if err != nil {
		// The copies could not be written: say so in the reading's result, which a reading
		// that failed writes alone.
		failed := review.ArtifactsRead{Outcome: review.ArtifactsFailed, Reason: termsafe.Clip(termsafe.ErrorText(err).String(), 200)}
		_ = s.store.Update(ctx, func(tx Tx) error { return tx.PutArtifacts(id, failed, read.ViewerDBID, at) })
	}
	return nil
}

// artifactsOf reads the artifacts of v's change as viewer may see them: every one for the
// user; for an agent, its user's own and those handed as they are now, the number alone of
// one that changed since it was handed, and nothing of the rest but their count. withBody
// keeps the bodies.
func artifactsOf(tx ReadTx, id review.ChangeID, viewer actor.Actor, withBody bool) (readmodel.Artifacts, error) {
	out := readmodel.Artifacts{Items: []readmodel.Artifact{}}
	as, err := tx.Artifacts(id)
	if err != nil {
		return out, err
	}
	state, ok, err := tx.ArtifactRead(id)
	if err != nil {
		return out, err
	}
	if ok {
		out.FromArtifactRead(state)
	}
	head := ""
	if snap, ok, err := tx.PRSnapshot(id); err != nil {
		return out, err
	} else if ok {
		head = snap.HeadOID
	}
	agent := viewer.IsAgent()
	if agent {
		out.Reason = "" // GitHub's words on a failure are not the agent's to read
	}
	for _, a := range as {
		mine := a.Mine(state.ViewerID)
		if !mine && a.HandedMark == "" {
			out.NotHanded++
		}
		switch {
		case !agent || a.AgentSees(state.ViewerID):
			out.Items = append(out.Items, readmodel.FromArtifact(a, head, state.ViewerID, withBody))
		case a.HandedStale():
			out.Stale = append(out.Stale, readmodel.StaleArtifact{Number: a.Number, HandedStale: true})
		}
	}
	// The proposals (design-write.md 3.3): text written here, the user's and the agents'.
	if out.Drafts, err = artifactDraftsOf(tx, id, as, state.ViewerID); err != nil || agent {
		return out, err
	}
	s, err := readOps(tx, id)
	if err != nil {
		return out, err
	}
	withArtifactOps(&out, s)
	return out, nil
}

// Artifacts are the artifacts of changeRef's pull request, without their bodies, as viewer
// may see them (artifactsOf).
func (q *Query) Artifacts(ctx context.Context, viewer actor.Actor, changeRef string) (readmodel.Artifacts, error) {
	if q.noArtifacts {
		return readmodel.Artifacts{}, ErrArtifactsOff
	}
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return readmodel.Artifacts{}, err
	}
	var out readmodel.Artifacts
	err = q.store.View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		if out, err = artifactsOf(tx, id, viewer, false); err != nil {
			return err
		}
		out.CanPropose = artifactTarget(tx, q.verify, c) == nil
		return nil
	})
	return out, err
}

// Artifact is the artifact number of changeRef's pull request with its body. One an agent
// may not read is ErrNoArtifact, as one that is not there.
func (q *Query) Artifact(ctx context.Context, viewer actor.Actor, changeRef string, number int) (readmodel.Artifact, error) {
	if q.noArtifacts {
		return readmodel.Artifact{}, ErrArtifactsOff
	}
	if !review.ValidArtifactNumber(number) {
		return readmodel.Artifact{}, inputErr("number", ErrNoArtifact)
	}
	id, err := q.changeID(ctx, changeRef)
	if err != nil {
		return readmodel.Artifact{}, err
	}
	var out readmodel.Artifact
	found := false
	err = q.store.View(ctx, func(tx ReadTx) error {
		if _, err := tx.Change(id); err != nil {
			return err
		}
		all, err := artifactsOf(tx, id, viewer, true)
		if err != nil {
			return err
		}
		for _, a := range all.Items {
			if a.Number == number {
				out, found = a, true
				return nil
			}
		}
		for _, a := range all.Stale {
			if a.Number == number {
				return ErrArtifactStale
			}
		}
		return nil
	})
	if err == nil && !found {
		err = ErrNoArtifact
	}
	return out, err
}

// prArtifacts are the counts of a change's artifacts for its detail (nil when it has none,
// or the settings turn them off).
func (q *Query) prArtifacts(tx ReadTx, id review.ChangeID, viewer actor.Actor) (*readmodel.PRArtifacts, error) {
	if q.noArtifacts {
		return nil, nil
	}
	// Counted without the bodies: every look at a change reads this. Every copy is one of
	// the three for an agent (shown, changed since it was handed, or not handed), so the
	// count is the same for the user and the agent.
	state, ok, err := tx.ArtifactRead(id)
	if err != nil {
		return nil, err
	}
	count, notHanded, err := tx.ArtifactCounts(id, state.ViewerID)
	if err != nil {
		return nil, err
	}
	drafts, err := tx.CountArtifactDrafts(id)
	if err != nil {
		return nil, err
	}
	out := &readmodel.PRArtifacts{Count: count, NotHanded: notHanded, Drafts: drafts}
	if !viewer.IsAgent() {
		s, err := readOps(tx, id)
		if err != nil {
			return nil, err
		}
		for _, o := range s.artifacts {
			switch o.State {
			case outbox.Failed:
				out.Failed++
			case outbox.Held:
				out.Held++
			case outbox.Pending, outbox.Sending:
				out.Waiting++
			}
		}
	}
	if count == 0 && drafts == 0 && out.Failed+out.Held+out.Waiting == 0 {
		return nil, nil
	}
	if ok {
		var read readmodel.Artifacts
		read.FromArtifactRead(state)
		out.ReadAt, out.OKAt = read.ReadAt, read.OKAt
	}
	return out, nil
}
