package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Deleting a merged pull request's head branch (#258, openspec/changes/archive/2026-12-23-pr-followup
// design-merge.md 4 章): the read of all that may keep it, in one query, and the deletion,
// which GitHub makes only while the branch is at the commit given (updateRefs' beforeOid).
// Only internal/ghsync calls DeleteBranch (archtest).

// BranchState is a pull request and its head branch as HeadBranch read them. The strings are
// GitHub's and only compared by the caller; one not of its form is "".
type BranchState struct {
	Found                     bool   // the node is a pull request
	State                     string // OPEN, CLOSED or MERGED
	HeadOID, HeadRef, BaseRef string
	CrossRepository           bool
	BaseRepo, RepoID          string // the base's repository: owner/name and its node id
	DefaultBranch             string
	DeleteOnMerge             bool   // the repository's deleteBranchOnMerge
	There                     bool   // the repository has the branch asked for
	OID                       string // the commit it is at
	OtherPulls                bool   // another open pull request has it as its base or its head
	Protected                 bool   // a branch protection rule is of it, or a ruleset forbids deleting it
	Date                      time.Time
}

// maxBranchPulls is how many of the open pull requests from the branch are read: with more,
// one is another's.
const maxBranchPulls = 20

// maxBranchRules is how many of the rulesets' rules are read: with more, the branch is taken
// as protected.
const maxBranchRules = 100

const headBranchQuery = `query HeadBranch($id: ID!, $branch: String!, $ref: String!, $pulls: Int!, $rules: Int!) {
  rateLimit { limit remaining resetAt cost }
  node(id: $id) { __typename ... on PullRequest {
    id state merged headRefOid headRefName baseRefName isCrossRepository
    baseRepository { id nameWithOwner deleteBranchOnMerge defaultBranchRef { name }
      ref(qualifiedName: $ref) { target { oid } branchProtectionRule { id } refUpdateRule { allowsDeletions }
        rules(first: $rules) { totalCount nodes { type } }
        associatedPullRequests(states: [OPEN], first: $pulls) { totalCount nodes { id } } }
      based: pullRequests(baseRefName: $branch, states: [OPEN], first: 1) { totalCount }
      from: pullRequests(headRefName: $branch, states: [OPEN], first: $pulls) { totalCount nodes { id isCrossRepository } } } } }
}`

// HeadBranch reads pull request id and branch, its head branch, in the base's repository.
// What a value that is missing would say is taken the way that keeps the branch.
func (c *Client) HeadBranch(ctx context.Context, id, branch string) (BranchState, error) {
	if !ValidNodeID(id) || !ValidRef(branch) {
		return BranchState{}, fmt.Errorf("%w: a pull request's branch", ErrInvalid)
	}
	r, err := c.Query(ctx, headBranchQuery, map[string]any{"id": id, "branch": branch, "ref": "refs/heads/" + branch,
		"pulls": maxBranchPulls, "rules": maxBranchRules})
	if err != nil {
		return BranchState{}, err
	}
	var d struct {
		Node *struct {
			Typename string `json:"__typename"`
			ID       string `json:"id"`
			State    string `json:"state"`
			Merged   bool   `json:"merged"`
			HeadOID  string `json:"headRefOid"`
			HeadRef  string `json:"headRefName"`
			BaseRef  string `json:"baseRefName"`
			Cross    *bool  `json:"isCrossRepository"`
			Repo     *struct {
				ID            string `json:"id"`
				NameWithOwner string `json:"nameWithOwner"`
				DeleteOnMerge bool   `json:"deleteBranchOnMerge"`
				Default       *struct {
					Name string `json:"name"`
				} `json:"defaultBranchRef"`
				Ref *struct {
					Target *struct {
						OID string `json:"oid"`
					} `json:"target"`
					Protection *struct {
						ID string `json:"id"`
					} `json:"branchProtectionRule"`
					Update *struct {
						Deletions bool `json:"allowsDeletions"`
					} `json:"refUpdateRule"`
					Rules *struct {
						Total int `json:"totalCount"`
						Nodes []struct {
							Type string `json:"type"`
						} `json:"nodes"`
					} `json:"rules"`
					// Those of its head in any repository: one of a fork to its parent too.
					Pulls *struct {
						Total int `json:"totalCount"`
						Nodes []struct {
							ID string `json:"id"`
						} `json:"nodes"`
					} `json:"associatedPullRequests"`
				} `json:"ref"`
				Based *struct {
					Total int `json:"totalCount"`
				} `json:"based"`
				From *struct {
					Total int `json:"totalCount"`
					Nodes []struct {
						ID    string `json:"id"`
						Cross bool   `json:"isCrossRepository"`
					} `json:"nodes"`
				} `json:"from"`
			} `json:"baseRepository"`
		} `json:"node"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil {
		return BranchState{}, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	out := BranchState{Date: r.Date}
	n := d.Node
	// A branch protection rule only the repository's administrators may read is an error of
	// its own field: the branch is taken as protected.
	hidden := false
	errs := slices.DeleteFunc(slices.Clone(r.Errors), func(e GraphQLError) bool {
		rule := n != nil && len(e.Path) > 0 && e.Path[len(e.Path)-1] == "branchProtectionRule"
		hidden = hidden || rule
		return rule
	})
	if len(errs) > 0 && (n != nil || !notFound(errs)) {
		return BranchState{}, &APIError{Status: http.StatusOK, Message: errs[0].Message, Type: errs[0].Type}
	}
	if n == nil || n.Typename != "PullRequest" || n.ID != id {
		return out, nil // gone, or not a pull request
	}
	out.Found, out.State = true, prStateOf(n.State, n.Merged)
	out.CrossRepository = n.Cross == nil || *n.Cross
	if ValidOID(n.HeadOID) {
		out.HeadOID = n.HeadOID
	}
	if ValidRef(n.HeadRef) {
		out.HeadRef = n.HeadRef
	}
	if ValidRef(n.BaseRef) {
		out.BaseRef = n.BaseRef
	}
	repo := n.Repo
	if repo == nil {
		return out, nil // no repository, no default branch: the branch is kept
	}
	if owner, name, ok := strings.Cut(repo.NameWithOwner, "/"); ok && ValidRepo(owner, name) && ValidNodeID(repo.ID) {
		out.BaseRepo, out.RepoID = owner+"/"+name, repo.ID
	}
	if repo.Default != nil && ValidRef(repo.Default.Name) {
		out.DefaultBranch = repo.Default.Name
	}
	out.DeleteOnMerge = repo.DeleteOnMerge
	out.OtherPulls = repo.Based == nil || repo.Based.Total > 0 || repo.From == nil || repo.From.Total > len(repo.From.Nodes)
	if repo.From != nil {
		for _, p := range repo.From.Nodes {
			out.OtherPulls = out.OtherPulls || p.ID != id && !p.Cross
		}
	}
	if ref := repo.Ref; ref != nil {
		out.There = true
		if ref.Target != nil && ValidOID(ref.Target.OID) {
			out.OID = ref.Target.OID
		}
		out.OtherPulls = out.OtherPulls || ref.Pulls == nil || ref.Pulls.Total > len(ref.Pulls.Nodes)
		if ref.Pulls != nil {
			for _, p := range ref.Pulls.Nodes {
				out.OtherPulls = out.OtherPulls || p.ID != id
			}
		}
		out.Protected = hidden || ref.Protection != nil || ref.Update != nil && !ref.Update.Deletions ||
			ref.Rules == nil || ref.Rules.Total > len(ref.Rules.Nodes)
		if ref.Rules != nil {
			for _, x := range ref.Rules.Nodes {
				out.Protected = out.Protected || x.Type == "DELETION" || x.Type == "" // (not said)
			}
		}
	}
	return out, nil
}

// prStateOf is a pull request's state: OPEN, CLOSED or MERGED, else UNKNOWN.
func prStateOf(state string, merged bool) string {
	switch {
	case merged:
		return "MERGED"
	case state == "OPEN" || state == "CLOSED" || state == "MERGED":
		return state
	}
	return "UNKNOWN"
}

// zeroOID is updateRefs' afterOid that deletes a ref.
const zeroOID = "0000000000000000000000000000000000000000"

const deleteBranchMutation = `mutation DeleteBranch($r: ID!, $ref: GitRefname!, $at: GitObjectID!, $zero: GitObjectID!) {
  updateRefs(input: {repositoryId: $r, refUpdates: [{name: $ref, beforeOid: $at, afterOid: $zero}]}) { clientMutationId }
}`

// DeleteBranch deletes branch of the repository with node id repoID, only while it is at
// commit oid (GitHub compares them as it deletes it). GitHub's refusal is an *APIError,
// Refused.
func (c *Client) DeleteBranch(ctx context.Context, repoID, branch, oid string) (time.Time, error) {
	if !ValidNodeID(repoID) || !ValidRef(branch) || !ValidOID(oid) || oid == zeroOID {
		return time.Time{}, fmt.Errorf("%w: the deletion of a branch", ErrInvalid)
	}
	r, err := c.Query(ctx, deleteBranchMutation, map[string]any{"r": repoID, "ref": "refs/heads/" + branch, "at": oid, "zero": zeroOID})
	if err != nil {
		return time.Time{}, err
	}
	var d struct{}
	if err := mutationResult(r, "updateRefs", &d); err != nil {
		return time.Time{}, err
	}
	return r.Date, nil
}

// IsProtected reports whether err is GitHub refusing the deletion for a protected branch or
// a repository rule.
func IsProtected(err error) bool {
	var e *APIError
	if !errors.As(err, &e) || !e.Refused {
		return false
	}
	m := strings.ToLower(e.Message)
	return strings.Contains(m, "protected") || strings.Contains(m, "rule violation")
}
