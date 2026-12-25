package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// Putting an artifact on a pull request (openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 4・6
// 章): the pull request as the confirmation screen and the send read it, and the one write
// of the REST API yugao makes. PUT replaces the artifact of that name the caller made, or
// makes one; another person's of the same name is not touched.

// ArtifactPull is a pull request an artifact is to be put on, and who asks, in one answer.
type ArtifactPull struct {
	Viewer          Viewer // DatabaseID is 0 when the answer had none of its form
	Found           bool   // the pull request
	ID              string // its node id
	State           string // OPEN, CLOSED or MERGED ("UNKNOWN": another word)
	HeadOID         string // "" when not of its form
	CrossRepository bool
	ViewerDidAuthor bool
	Date            time.Time
}

const artifactPullQuery = `query ArtifactPull($o: String!, $n: String!, $number: Int!) {
  viewer { id login databaseId }
  rateLimit { limit remaining resetAt cost }
  repository(owner: $o, name: $n) { pullRequest(number: $number) {
    id state merged headRefOid isCrossRepository viewerDidAuthor } }
}`

// ArtifactPull reads pull request number of owner/name and the viewer. One that is not
// there is Found false.
func (c *Client) ArtifactPull(ctx context.Context, owner, name string, number int) (ArtifactPull, error) {
	if !ValidRepo(owner, name) || number <= 0 {
		return ArtifactPull{}, fmt.Errorf("%w: a pull request", ErrInvalid)
	}
	r, err := c.Query(ctx, artifactPullQuery, map[string]any{"o": owner, "n": name, "number": number})
	if err != nil {
		return ArtifactPull{}, err
	}
	v, err := viewerOf(r)
	if err != nil {
		return ArtifactPull{}, err
	}
	var d struct {
		Viewer struct {
			DatabaseID any `json:"databaseId"`
		} `json:"viewer"`
		Repo *struct {
			PR *struct {
				ID     string `json:"id"`
				State  string `json:"state"`
				Merged bool   `json:"merged"`
				Head   string `json:"headRefOid"`
				Cross  *bool  `json:"isCrossRepository"`
				Mine   bool   `json:"viewerDidAuthor"`
			} `json:"pullRequest"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return ArtifactPull{}, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	v.DatabaseID = databaseID(d.Viewer.DatabaseID)
	out := ArtifactPull{Viewer: v, Date: r.Date}
	if d.Repo == nil || d.Repo.PR == nil {
		if len(r.Errors) > 0 && !notFound(r.Errors) {
			return ArtifactPull{}, &APIError{Status: http.StatusOK, Message: r.Errors[0].Message, Type: r.Errors[0].Type}
		}
		return out, nil
	}
	pr := d.Repo.PR
	if !ValidNodeID(pr.ID) || pr.Cross == nil {
		return ArtifactPull{}, &APIError{Status: http.StatusOK, Message: "the pull request read is not of its form"}
	}
	out.Found, out.ID, out.CrossRepository, out.ViewerDidAuthor = true, pr.ID, *pr.Cross, pr.Mine
	if review.ValidArtifactCommit(pr.Head) {
		out.HeadOID = pr.Head
	}
	switch {
	case pr.Merged:
		out.State = "MERGED"
	case pr.State == "OPEN" || pr.State == "CLOSED" || pr.State == "MERGED":
		out.State = pr.State
	default:
		out.State = "UNKNOWN"
	}
	return out, nil
}

// NewArtifact is what PutArtifact puts.
type NewArtifact struct {
	Owner, Repo string
	Number      int // the pull request
	Name        string
	Type        string
	Body        string
	CommitOID   string
}

// PutAnswer is what GitHub answered a put with: the artifact as it is there now, and
// whether it was made (201) and not replaced (200).
type PutAnswer struct {
	Artifact Artifact
	Created  bool
	Date     time.Time
}

// PutArtifact puts a on its pull request, once: the viewer's artifact of that very name is
// replaced, or one made. What is not of its form is ErrInvalid and nothing is sent: a name
// of digits alone, which GitHub would read as a number, among it. The other errors are
// restPut's; an answer of a success that is not an artifact is ErrArtifactsChanged or an
// *APIError that is not Refused: GitHub may have done it (DeliveryOf: Unknown).
func (c *Client) PutArtifact(ctx context.Context, a NewArtifact) (PutAnswer, error) {
	digits := strings.Trim(a.Name, "0123456789") == ""
	if !ValidRepo(a.Owner, a.Repo) || a.Number <= 0 || digits || !review.ValidArtifactName(a.Name) ||
		a.Type != review.ArtifactMarkdown || a.Body == "" || !review.ValidArtifactCommit(a.CommitOID) {
		return PutAnswer{}, fmt.Errorf("%w: an artifact to put", ErrInvalid)
	}
	// A name is one segment of the path: it begins with a letter or a digit (never "." or
	// ".."), and everything that is not of a segment is escaped.
	path := "/repos/" + url.PathEscape(a.Owner) + "/" + url.PathEscape(a.Repo) + "/pulls/" + strconv.Itoa(a.Number) +
		"/artifacts/" + url.PathEscape(a.Name)
	got, err := c.restPut(ctx, path, map[string]string{"type": a.Type, "body": a.Body, "commit_oid": a.CommitOID})
	if err != nil {
		return PutAnswer{}, err
	}
	if got.Status != http.StatusOK && got.Status != http.StatusCreated {
		return PutAnswer{}, &APIError{Status: got.Status, Message: "not an answer to putting an artifact"}
	}
	if err := noKeyTwice(got.Body); err != nil {
		return PutAnswer{}, ErrArtifactsChanged
	}
	made, ok := artifactOf(got.Body)
	if !ok {
		return PutAnswer{}, ErrArtifactsChanged
	}
	return PutAnswer{Artifact: made, Created: got.Status == http.StatusCreated, Date: got.Date}, nil
}
