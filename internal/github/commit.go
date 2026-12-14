package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

const commitExistsQuery = `query CommitExists($o: String!, $n: String!, $oid: GitObjectID!) {
  rateLimit { remaining resetAt cost }
  repository(owner: $o, name: $n) { object(oid: $oid) { __typename ... on Commit { oid } } }
}`

// CommitExists reads whether GitHub has commit oid in repository owner/name (ADR 0100:
// the base of an approval to publish, when GitHub's base is at a commit the repository
// has not fetched). A commit GitHub has, it has with all its history. A repository GitHub
// gives nothing for is an *APIError of type NOT_FOUND, Refused.
func (c *Client) CommitExists(ctx context.Context, owner, name, oid string) (bool, error) {
	if !ValidRepo(owner, name) {
		return false, fmt.Errorf("%w: the repository %q", ErrInvalid, clip(owner+"/"+name, maxMessage))
	}
	if !ValidOID(oid) {
		return false, fmt.Errorf("%w: the commit %q", ErrInvalid, clip(oid, maxMessage))
	}
	r, err := c.Query(ctx, commitExistsQuery, map[string]any{"o": owner, "n": name, "oid": oid})
	if err != nil {
		return false, err
	}
	var d struct {
		Repo *struct {
			Object *struct {
				Type string `json:"__typename"`
				OID  string `json:"oid"`
			} `json:"object"`
		} `json:"repository"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return false, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	if d.Repo == nil {
		e := &APIError{Status: http.StatusOK, Message: "the repository was not found", Type: "NOT_FOUND", Refused: true}
		if len(r.Errors) > 0 && r.Errors[0].Type != "" {
			e.Type, e.Message = r.Errors[0].Type, r.Errors[0].Message
		}
		return false, e
	}
	o := d.Repo.Object
	return o != nil && o.Type == "Commit" && o.OID == oid, nil
}
