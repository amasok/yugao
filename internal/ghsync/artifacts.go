package ghsync

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/termsafe"
)

// Reading a pull request's artifacts for the sync (openspec/changes/archive/2026-12-25-pr-artifacts design.md
// 2・3.2・6 章). The API is in public preview: whatever it answers, the reading ends with an
// outcome, not an error, so that the sync it follows stays done. Only a 401 and GitHub's
// asking to wait are errors, handled as for any other reading.

// The bounds of one reading (design.md 7 章).
const (
	artifactsPerPage = 50               // of the first try: one page of all that is kept
	artifactsAsks    = 8                // requests of one reading
	artifactsTimeout = 10 * time.Second // of one reading, whatever the sync's own
)

// ReadArtifacts reads the artifacts of link's pull request: at most review.MaxArtifacts,
// each checked for its form, its body cut at review.MaxArtifactBody. A page too large to
// read (bodies of megabytes) is asked again from the first page at half the size, so that
// no page's edge is passed over.
func (i *Importer) ReadArtifacts(ctx context.Context, link review.PRLink) (review.ArtifactsRead, error) {
	c, err := i.gh(ctx)
	if err != nil {
		return review.ArtifactsRead{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, artifactsTimeout)
	defer cancel()
	per, asks := artifactsPerPage, 0
restart:
	for {
		out := review.ArtifactsRead{Outcome: review.ArtifactsOK}
		seen := map[int64]bool{}
		count := 0
		for page := 1; ; page++ {
			if asks >= artifactsAsks {
				return review.ArtifactsRead{Outcome: review.ArtifactsFailed, Reason: say(tArtifactsPages)}, nil
			}
			asks++
			got, err := c.ListArtifacts(ctx, link.Owner, link.Name, link.Number, per, page)
			if errors.Is(err, github.ErrTooLarge) && per > 1 {
				per /= 2
				continue restart
			}
			if err != nil {
				return i.artifactsFailed(ctx, err)
			}
			count += got.Count
			out.Skipped += got.Skipped
			out.Unknown += got.Unknown
			out.Kept = append(out.Kept, got.SkippedIDs...)
			out.Paged = page > 1
			for _, a := range got.Items {
				if seen[a.ID] {
					continue // the same one on two pages (one was added meanwhile)
				}
				seen[a.ID] = true
				if len(out.Items) >= review.MaxArtifacts {
					out.More = true
					continue
				}
				// A name the terminal's filter changes (invisible characters) would not
				// be read back from the store: left out here, and counted.
				if termsafe.String(a.Name) != a.Name {
					out.Skipped++
					out.Kept = append(out.Kept, a.ID)
					continue
				}
				out.Items = append(out.Items, artifactOf(a))
			}
			done := !got.Next || got.Count == 0
			if !done && count >= review.MaxArtifacts {
				out.More, done = true, true
			}
			if !done {
				continue
			}
			// There are artifacts and none is of the form yugao knows: the form changed
			// (design.md 6 章), and the copies made before stay.
			if count > 0 && len(out.Items) == 0 && out.Skipped > 0 {
				return review.ArtifactsRead{Outcome: review.ArtifactsChanged}, nil
			}
			return out, nil
		}
	}
}

// artifactsFailed is the outcome of a reading that err ended, or the error itself for
// what the sync handles as for its own reading (a 401, GitHub's asking to wait).
func (i *Importer) artifactsFailed(ctx context.Context, err error) (review.ArtifactsRead, error) {
	var rl *github.RateLimitedError
	var ae *github.APIError
	switch {
	case errors.Is(err, github.ErrUnauthorized), errors.As(err, &rl):
		return review.ArtifactsRead{}, i.failed(err)
	case errors.Is(err, github.ErrArtifactsChanged):
		return review.ArtifactsRead{Outcome: review.ArtifactsChanged}, nil
	case errors.As(err, &ae) && (ae.Status == http.StatusNotFound || ae.Status == http.StatusForbidden):
		return review.ArtifactsRead{Outcome: review.ArtifactsRefused, HTTP: ae.Status}, nil
	case errors.As(err, &ae):
		return review.ArtifactsRead{Outcome: review.ArtifactsFailed, HTTP: ae.Status, Reason: clip(ae.Error())}, nil
	case ctx.Err() != nil:
		return review.ArtifactsRead{Outcome: review.ArtifactsFailed, Reason: say(tArtifactsTimeout)}, nil
	}
	return review.ArtifactsRead{Outcome: review.ArtifactsFailed, Reason: clip(err.Error())}, nil
}

// artifactOf makes an artifact read the domain's: its type one yugao knows, its body valid
// UTF-8 and cut, with the SHA-256 of the whole body as GitHub gave it.
func artifactOf(a github.Artifact) review.Artifact {
	whole := strings.ToValidUTF8(a.Body, "\uFFFD")
	body, cut := review.CutArtifactBody(whole)
	return review.Artifact{
		GHID: a.ID, Number: a.Number, Name: a.Name, Type: review.ArtifactTypeOf(a.Type),
		Body: body, BodyBytes: len(a.Body), BodySHA: review.ArtifactBodySHA(a.Body),
		// What the store hands back went through termsafe: a body that changes there is not
		// one to write back to GitHub.
		// Nor is one with U+FFFD: reading the JSON puts it in place of bytes that are not
		// UTF-8 and of half a surrogate pair, and what was there is not known.
		BodyExact: !cut && whole == a.Body && termsafe.String(body) == body && !strings.ContainsRune(body, '\uFFFD'),
		Creator:   a.Creator, CreatorID: a.CreatorID, Updater: a.Updater, UpdaterID: a.UpdaterID,
		CommitOID: a.CommitOID, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
}
