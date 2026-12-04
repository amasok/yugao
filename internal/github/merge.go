package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Merging a pull request (openspec/changes/archive/2026-12-04-review-response design.md 6.6): the read of the
// pull request a merge makes before it is sent, and the merge. Only internal/ghsync calls
// MergePullRequest (archtest).

// PRState is a pull request as PullRequestState read it. The strings are GitHub's and only
// compared by the caller (an oid or a branch not of its form is given as "").
type PRState struct {
	Found      bool   // the node is a pull request
	ID         string // its node id
	State      string // OPEN, CLOSED or MERGED
	HeadOID    string
	BaseBranch string
	BaseRepo   string // owner/name
	Date       time.Time
}

const prStateQuery = `query PullRequestState($id: ID!) {
  rateLimit { limit remaining resetAt cost }
  node(id: $id) { __typename ... on PullRequest {
    id state merged headRefOid baseRefName baseRepository { nameWithOwner } } }
}`

// oidRE is a whole commit id.
var oidRE = regexp.MustCompile(`^[0-9a-f]{40}$`)

// ValidOID reports whether s is a whole commit id.
func ValidOID(s string) bool { return oidRE.MatchString(s) }

// PullRequestState reads pull request id: its state, head and base. A node that is not
// there, or not a pull request, is Found false.
func (c *Client) PullRequestState(ctx context.Context, id string) (PRState, error) {
	if !ValidNodeID(id) {
		return PRState{}, fmt.Errorf("%w: a pull request's id", ErrInvalid)
	}
	r, err := c.Query(ctx, prStateQuery, map[string]any{"id": id})
	if err != nil {
		return PRState{}, err
	}
	var d struct {
		Node *struct {
			Typename    string `json:"__typename"`
			ID          string `json:"id"`
			State       string `json:"state"`
			Merged      bool   `json:"merged"`
			HeadRefOID  string `json:"headRefOid"`
			BaseRefName string `json:"baseRefName"`
			BaseRepo    *struct {
				NameWithOwner string `json:"nameWithOwner"`
			} `json:"baseRepository"`
		} `json:"node"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return PRState{}, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	out := PRState{Date: r.Date}
	n := d.Node
	if n == nil {
		if len(r.Errors) > 0 && !notFound(r.Errors) {
			return PRState{}, &APIError{Status: http.StatusOK, Message: r.Errors[0].Message, Type: r.Errors[0].Type}
		}
		return out, nil // gone
	}
	if n.Typename != "PullRequest" || n.ID != id {
		return out, nil
	}
	out.Found, out.ID = true, n.ID
	switch {
	case n.Merged:
		out.State = "MERGED"
	case n.State == "OPEN" || n.State == "CLOSED" || n.State == "MERGED":
		out.State = n.State
	default:
		out.State = "UNKNOWN"
	}
	if ValidOID(n.HeadRefOID) {
		out.HeadOID = n.HeadRefOID
	}
	if ValidRef(n.BaseRefName) {
		out.BaseBranch = n.BaseRefName
	}
	if n.BaseRepo != nil {
		if owner, name, ok := strings.Cut(n.BaseRepo.NameWithOwner, "/"); ok && ValidRepo(owner, name) {
			out.BaseRepo = owner + "/" + name
		}
	}
	return out, nil
}

const mergeMutation = `mutation MergePullRequest($p: ID!, $h: GitObjectID!, $m: PullRequestMergeMethod!) {
  mergePullRequest(input: {pullRequestId: $p, expectedHeadOid: $h, mergeMethod: $m}) { pullRequest { id merged } }
}`

// MergePullRequest merges pull request prID by method (MERGE, SQUASH or REBASE), only
// while its head is headOID (expectedHeadOid). GitHub's refusal is an *APIError, Refused.
func (c *Client) MergePullRequest(ctx context.Context, prID, headOID, method string) (time.Time, error) {
	if !ValidNodeID(prID) || !ValidOID(headOID) || (method != "MERGE" && method != "SQUASH" && method != "REBASE") {
		return time.Time{}, fmt.Errorf("%w: a merge", ErrInvalid)
	}
	r, err := c.Query(ctx, mergeMutation, map[string]any{"p": prID, "h": headOID, "m": method})
	if err != nil {
		return time.Time{}, err
	}
	var d struct {
		PR *struct {
			ID     string `json:"id"`
			Merged bool   `json:"merged"`
		} `json:"pullRequest"`
	}
	if err := mutationResult(r, "mergePullRequest", &d); err != nil {
		return time.Time{}, err
	}
	if d.PR == nil || d.PR.ID != prID || !d.PR.Merged {
		return time.Time{}, &APIError{Status: http.StatusOK, Message: "GitHub did not say it was merged"}
	}
	return r.Date, nil
}
