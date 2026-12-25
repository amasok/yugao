package ghsync

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/textfit"
)

// Putting an artifact on a pull request (#387, openspec/changes/archive/2026-12-25-pr-artifacts
// design-write.md 4・6・7 章): the reading its confirmation screen and its send make, the
// same one, and the put. The reading is of every artifact with its whole body, unlike the
// sync's: one not read could be the one replaced. Whether to put app.Publish decides; what
// is put is the operation's payload, whose signature the use case checked.

// The bounds of one such reading.
const (
	artifactTargetPages   = 10 // from the first page, at one size
	artifactTargetAsks    = 20 // requests in all, the sizes tried again among them
	artifactTargetTimeout = 30 * time.Second
)

var (
	errArtifactsUnread = i18n.Errorf(tArtUnreadAll)
	errArtifactsForm   = i18n.Errorf(tArtUnreadForm)
	errArtifactsTime   = i18n.Errorf(tArtUnreadTime)
)

// ArtifactTarget reads link's pull request, who asks, and every artifact the viewer made on
// it, for the confirmation screen of putting one. It writes nothing. A list that cannot be
// read whole is an error: nothing of it is told.
func (s *Sender) ArtifactTarget(ctx context.Context, link review.PRLink) (review.ArtifactTarget, error) {
	gh, err := s.gh(ctx)
	if err != nil {
		return review.ArtifactTarget{}, loginErr(err)
	}
	pull, all, err := s.readArtifactTarget(ctx, gh, link.Owner, link.Name, link.Number)
	if err != nil {
		return review.ArtifactTarget{}, artifactReadErr(err)
	}
	out := review.ArtifactTarget{Found: pull.Found, NodeID: pull.ID, State: pull.State, HeadOID: pull.HeadOID,
		CrossRepository: pull.CrossRepository, AuthorIsViewer: pull.ViewerDidAuthor,
		ViewerID: pull.Viewer.ID, ViewerLogin: pull.Viewer.Login, ViewerDBID: pull.Viewer.DatabaseID, ReadAt: pull.Date.UTC()}
	for _, a := range all {
		if pull.Viewer.DatabaseID > 0 && a.CreatorID == pull.Viewer.DatabaseID {
			out.Mine = append(out.Mine, artifactShown(a))
		}
	}
	return out, nil
}

// artifactShown is a for the confirmation screen's difference: as the sync copies it, but a
// body whose only trouble is "\r\n" line ends has them made "\n" (a proposal's are), so
// that GitHub's writing them so does not keep the screen shut. BodySHA stays that of
// GitHub's body.
func artifactShown(a github.Artifact) review.Artifact {
	it := artifactOf(a)
	if it.BodyExact {
		return it
	}
	lf := a
	lf.Body = review.NormalizeNL(a.Body)
	if n := artifactOf(lf); n.BodyExact && it.BodyBytes <= review.MaxArtifactBody {
		it.Body, it.BodyExact = n.Body, true
	}
	return it
}

// readArtifactTarget reads the pull request, then all its artifacts (none when it is not
// there).
func (s *Sender) readArtifactTarget(ctx context.Context, gh *github.Client, owner, name string, number int) (github.ArtifactPull, []github.Artifact, error) {
	ctx, cancel := context.WithTimeout(ctx, artifactTargetTimeout)
	defer cancel()
	pull, err := gh.ArtifactPull(ctx, owner, name, number)
	if err != nil {
		s.forget(err)
		return pull, nil, err
	}
	s.saw(pull.Date)
	if !pull.Found {
		return pull, nil, nil
	}
	all, err := allArtifacts(ctx, gh, owner, name, number)
	if err != nil {
		s.forget(err)
		if ctx.Err() != nil {
			err = errArtifactsTime
		}
		return pull, nil, err
	}
	return pull, all, nil
}

// allArtifacts are the artifacts of a pull request, every one: a page too large to read is
// asked again from the first page at half the size; more pages than artifactTargetPages, or
// an element not of the form yugao knows (whose name and maker are not known), is an error.
func allArtifacts(ctx context.Context, gh *github.Client, owner, name string, number int) ([]github.Artifact, error) {
	per, asks := github.MaxArtifactsPerPage, 0
restart:
	for {
		var out []github.Artifact
		seen := map[int64]bool{}
		for page := 1; page <= artifactTargetPages; page++ {
			if asks++; asks > artifactTargetAsks {
				return nil, errArtifactsUnread
			}
			got, err := gh.ListArtifacts(ctx, owner, name, number, per, page)
			if errors.Is(err, github.ErrTooLarge) && per > 1 {
				per /= 2
				continue restart
			}
			if err != nil {
				return nil, err
			}
			if got.Skipped > 0 {
				return nil, errArtifactsForm
			}
			for _, a := range got.Items {
				if !seen[a.ID] {
					seen[a.ID] = true
					out = append(out, a)
				}
			}
			if !got.Next {
				return out, nil
			}
		}
		return nil, errArtifactsUnread
	}
}

// artifactReadErr is err of the reading as the user is to read it.
func artifactReadErr(err error) error {
	var rl *github.RateLimitedError
	var ae *github.APIError
	switch {
	case errors.As(err, &rl):
		return i18n.Errorf(tGHWait, clock(rl.Until))
	case errors.Is(err, github.ErrArtifactsChanged):
		return errArtifactsForm
	case errors.As(err, &ae) && (ae.Status == http.StatusNotFound || ae.Status == http.StatusForbidden):
		return i18n.Errorf(tArtReadRefused, ae.Status)
	}
	return loginErr(err)
}

// clock is t as the hour and minute of this computer.
func clock(t time.Time) string { return t.Local().Format("15:04") }

// artifactPayloadOf is o's artifact (nil when o does not put one).
func artifactPayloadOf(o outbox.Op) *outbox.ArtifactPayload {
	if o.Kind != outbox.KindPutArtifact || o.ApprovalKind != outbox.ApprovalArtifact {
		return nil
	}
	return o.Artifact
}

// LookArtifact reads again the pull request of v and the viewer's artifacts of its name
// (outbox.ArtifactCheck says what is to be done of it).
func (s *Sender) LookArtifact(ctx context.Context, v outbox.Verified) outbox.ArtifactSeen {
	p := artifactPayloadOf(v.Op())
	if p == nil {
		return outbox.ArtifactSeen{Failed: &outbox.Report{Outcome: outbox.Refused, Message: say(tNoArtifactOp)}}
	}
	gh, err := s.ghAs(ctx, v.Op().Viewer)
	if err != nil {
		r := clientReport(err)
		return outbox.ArtifactSeen{Failed: &r}
	}
	pull, all, err := s.readArtifactTarget(ctx, gh, p.Owner, p.Name, p.Number)
	if err != nil {
		r := outbox.Report{Outcome: outbox.Retryable, Message: clip(i18n.Message(i18n.Default(), artifactReadErr(err)))}
		if github.DeliveryOf(err) == github.NotReached {
			r.Outcome = outbox.NotSent
		}
		return outbox.ArtifactSeen{Failed: &r}
	}
	return artifactSeenOf(*p, pull, all)
}

// artifactSeenOf compares what was read with payload p.
func artifactSeenOf(p outbox.ArtifactPayload, pull github.ArtifactPull, all []github.Artifact) outbox.ArtifactSeen {
	out := outbox.ArtifactSeen{Found: pull.Found, NodeID: pull.ID, State: pull.State, HeadOID: pull.HeadOID,
		// One of a fork takes no artifact from here: it is as another's.
		AuthorIsViewer: pull.ViewerDidAuthor && !pull.CrossRepository,
		ViewerID:       pull.Viewer.ID, ViewerDBID: pull.Viewer.DatabaseID, At: pull.Date.UTC()}
	fold := textfit.Fold(p.ArtifactName)
	for _, a := range all {
		if pull.Viewer.DatabaseID <= 0 || a.CreatorID != pull.Viewer.DatabaseID || textfit.Fold(a.Name) != fold {
			continue
		}
		out.Alike++
		if a.Name != p.ArtifactName {
			out.OtherSpelling = true
			continue
		}
		it := artifactOf(a)
		out.Has, out.Number, out.Commit, out.Item = true, a.Number, a.CommitOID, &it
		if a.Type == review.ArtifactMarkdown {
			// Of another type it is neither the before nor the after: SHA stays "".
			out.SHA, out.IsAfter = it.BodySHA, outbox.ArtifactBodyEqual(a.Body, p.AfterBody)
		}
	}
	return out
}

// PutArtifact puts v's artifact, once. An answer that is not what was sent, or not where it
// was to go, is held: it may be another artifact than the approved one that was replaced.
func (s *Sender) PutArtifact(ctx context.Context, v outbox.Verified) outbox.Report {
	p := artifactPayloadOf(v.Op())
	if p == nil {
		return outbox.Report{Outcome: outbox.Refused, Message: say(tNoArtifactOp)}
	}
	gh, err := s.ghWrite(ctx, v.Op().Viewer)
	if err != nil {
		return clientReport(err)
	}
	if err := s.pace(ctx); err != nil {
		return outbox.Report{Outcome: outbox.NotSent, Message: clip(err.Error())}
	}
	got, err := gh.PutArtifact(ctx, github.NewArtifact{Owner: p.Owner, Repo: p.Name, Number: p.Number,
		Name: p.ArtifactName, Type: p.Type, Body: p.AfterBody, CommitOID: p.CommitOID})
	s.wroteNow()
	if err != nil {
		s.forget(err)
		return artifactPutReport(err)
	}
	s.saw(got.Date)
	if other := artifactAnswerOther(*p, got); len(other) > 0 {
		return outbox.Report{Outcome: outbox.Moved, Message: sayf(tArtAnswerOther, strings.Join(other, say(tListJoin)))}
	}
	made := artifactOf(got.Artifact)
	return outbox.Report{Outcome: outbox.Sent, Result: outbox.Result{Number: made.Number, At: got.Date.UTC()}, Artifact: &made}
}

// artifactAnswerOther names what of answer got is not as payload p says.
func artifactAnswerOther(p outbox.ArtifactPayload, got github.PutAnswer) []string {
	a := got.Artifact
	var out []string
	add := func(bad bool, t i18n.Text) {
		if bad {
			out = append(out, say(t))
		}
	}
	add(a.Name != p.ArtifactName, tArtWhatName)
	add(a.CreatorID != p.ViewerDBID, tArtWhatMaker)
	add(a.Type != p.Type, tArtWhatType)
	add(!outbox.ArtifactBodyEqual(a.Body, p.AfterBody), tArtWhatBody)
	add(a.CommitOID != p.CommitOID, tArtWhatCommit)
	// Replacing answers 200 with the number it had; making a new one answers 201.
	add(got.Created == p.HasBefore || (p.HasBefore && a.Number != p.BeforeNumber), tArtWhatNumber)
	return out
}

// artifactPutReport is a put's error as an outcome (design-write.md 7 章).
func artifactPutReport(err error) outbox.Report {
	var rl *github.RateLimitedError
	var ae *github.APIError
	switch {
	case errors.As(err, &rl):
		return outbox.Report{Outcome: outbox.NotSent, Message: sayf(tGHWait, clock(rl.Until))}
	case errors.As(err, &ae) && ae.Refused:
		switch ae.Status {
		case http.StatusNotFound, http.StatusForbidden:
			return outbox.Report{Outcome: outbox.Refused, Message: sayf(tArtPutRefused, ae.Status)}
		case http.StatusConflict:
			return outbox.Report{Outcome: outbox.Moved, Message: say(tArtConflict)}
		}
		return outbox.Report{Outcome: outbox.Refused, Message: sayf(tArtPutBad, ae.Error())}
	}
	return writeReport(err)
}
