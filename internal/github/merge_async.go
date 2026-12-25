package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/strictjson"
)

// The merge of the pull requests of a stack (openspec/changes/archive/2026-12-25-stacked-prs design-github.md
// 2・3.3): GraphQL's mergePullRequest does not take a pull request of a stack, so GitHub is
// asked by REST to merge one with those under it, and asked again what came of it. Only
// internal/ghsync calls AskMerge (archtest).

// The words GitHub answers of an asked merge (status).
const (
	MergePending  = "pending"  // GitHub is at it
	MergeMerged   = "merged"   // all of them are in
	MergeEnqueued = "enqueued" // in the merge queue
	MergeFailed   = "failed"   // none is in
)

// mergeActionDirect is the only merge_action yugao asks for: merge now, no merge queue.
const mergeActionDirect = "direct_merge"

// MergeAsk is a merge to ask for: of pull request Number and those under it, while its head
// is HeadOID, by Method (MERGE, SQUASH or REBASE).
type MergeAsk struct {
	Owner, Repo string
	Number      int
	HeadOID     string
	Method      string
}

// AsyncMerge is what GitHub says of an asked merge.
type AsyncMerge struct {
	Status  string // one of the Merge… words
	UUID    string // the request's id ("" when not said, or not of its form)
	Message string // GitHub's text, terminal-safe and cut
	Date    time.Time
}

// MergeInProgressError is GitHub's 409: a merge of the pull request was asked for already.
// UUID is that request's, given only when it is the very one that was to be asked (the same
// head, method and action, and the rules not bypassed): another is never taken over.
type MergeInProgressError struct{ UUID string }

func (e *MergeInProgressError) Error() string { return "github: another merge is in progress" }

// uuidRE is a request's id.
var uuidRE = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// ValidMergeUUID reports whether s is the id of an asked merge.
func ValidMergeUUID(s string) bool { return uuidRE.MatchString(s) }

// mergeDetails are the details of an answer (of the statuses' several forms, together).
type mergeDetails struct {
	Message string `json:"message"`
	UUID    string `json:"uuid"`
	Method  string `json:"merge_method"`
	Action  string `json:"merge_action"`
	Head    string `json:"expected_head_sha"`
	Bypass  *bool  `json:"bypass_rules"` // GitHub documents a missing one as false
}

// is reports whether d is the request a would make. An option GitHub left out is not that
// of a, but bypass_rules.
func (d mergeDetails) is(a MergeAsk) bool {
	return d.Head == a.HeadOID && d.Method == strings.ToLower(a.Method) && d.Action == mergeActionDirect && (d.Bypass == nil || !*d.Bypass)
}

type mergeAnswer struct {
	Status  string        `json:"status"`
	Details *mergeDetails `json:"details"`
	mergeDetails
}

// readMerge reads an answer's body. The details are where GitHub documents them, or (a 409,
// whose form it does not document) beside the status.
func readMerge(raw []byte) (string, mergeDetails, bool) {
	var a mergeAnswer
	if noKeyTwice(raw) != nil || strictjson.BytesNewer(raw, &a) != nil {
		return "", mergeDetails{}, false
	}
	if a.Details != nil {
		return a.Status, *a.Details, true
	}
	return a.Status, a.mergeDetails, true
}

func (c *Client) asyncMerge(got restAnswer) (AsyncMerge, mergeDetails, error) {
	status, d, ok := readMerge(got.Body)
	switch status {
	case MergePending, MergeMerged, MergeEnqueued, MergeFailed:
	default:
		ok = false
	}
	if !ok {
		return AsyncMerge{}, d, &APIError{Status: got.Status, Message: "the answer is not of the expected form"}
	}
	out := AsyncMerge{Status: status, Message: c.clip(d.Message, maxMessage), Date: got.Date}
	if ValidMergeUUID(d.UUID) {
		out.UUID = d.UUID
	}
	return out, d, nil
}

func mergePath(owner, repo string, number int) string {
	return "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/pulls/" + strconv.Itoa(number) + "/merge-async"
}

// AskMerge asks GitHub to merge a's pull request and those under it, once. A pending answer
// has the request's UUID, to ask with AskedMerge. The errors are restPut's, and
// *MergeInProgressError.
func (c *Client) AskMerge(ctx context.Context, a MergeAsk) (AsyncMerge, error) {
	if !ValidRepo(a.Owner, a.Repo) || a.Number <= 0 || !ValidOID(a.HeadOID) || (a.Method != "MERGE" && a.Method != "SQUASH" && a.Method != "REBASE") {
		return AsyncMerge{}, fmt.Errorf("%w: a merge", ErrInvalid)
	}
	got, err := c.restPut(ctx, mergePath(a.Owner, a.Repo, a.Number), map[string]any{
		"sha": a.HeadOID, "merge_method": strings.ToLower(a.Method), "merge_action": mergeActionDirect, "bypass_rules": false})
	if err != nil {
		if got.Status == http.StatusConflict {
			_, d, ok := readMerge(got.Body)
			if !ok || d.UUID == "" {
				// It names no request: that may be the one asked for before, so the merge is not
				// known to be refused (DeliveryOf: Unknown).
				return AsyncMerge{}, &APIError{Status: got.Status, Message: c.clip(d.Message, maxMessage)}
			}
			e := &MergeInProgressError{}
			if ValidMergeUUID(d.UUID) && d.is(a) {
				e.UUID = d.UUID
			}
			return AsyncMerge{}, e
		}
		return AsyncMerge{}, err
	}
	// Taken (202) or over (200): what was asked just now, whatever else the answer has.
	out, _, err := c.asyncMerge(got)
	if err != nil {
		return AsyncMerge{}, err
	}
	if out.Status == MergePending && out.UUID == "" {
		return AsyncMerge{}, &APIError{Status: got.Status, Message: "GitHub gave no id of the merge asked"}
	}
	return out, nil
}

// AskedMerge reads what came of the merge asked as uuid of pull request number. A request
// GitHub no longer has (24 hours after its last change) is an *APIError of status 404.
func (c *Client) AskedMerge(ctx context.Context, owner, repo string, number int, uuid string) (AsyncMerge, error) {
	if !ValidRepo(owner, repo) || number <= 0 || !ValidMergeUUID(uuid) {
		return AsyncMerge{}, fmt.Errorf("%w: a merge asked", ErrInvalid)
	}
	got, err := c.restGet(ctx, mergePath(owner, repo, number)+"/"+url.PathEscape(uuid), nil)
	if err != nil {
		return AsyncMerge{}, err
	}
	out, _, err := c.asyncMerge(got)
	return out, err
}

// MaxStackPulls is how many pull requests of a stack StackPulls reads.
const MaxStackPulls = 100

// maxStackTitle bounds the title of a pull request of a stack.
const maxStackTitle = 300

// StackPull is a pull request of a stack. A value not of its form is given as "".
type StackPull struct {
	ID          string
	Number      int
	Position    int    // in the stack, 1 the bottom (0: read by its id)
	Title       string // terminal-safe and cut
	Author      string
	State       string // OPEN, CLOSED or MERGED
	Draft       bool
	Mine        bool // the viewer made it
	Queued      bool // in the merge queue
	HeadBranch  string
	HeadOID     string
	BaseBranch  string
	BaseRepo    string // owner/name
	MergeCommit string // of a merged one
}

// StackPulls is a stack and pull requests read in one answer: those asked by their ids that
// are there, and the stack of one of them (Stack zero: in none) with all its pull requests.
type StackPulls struct {
	Asked []StackPull
	Stack PullStack // Position is 0
	Pulls []StackPull
	// Whole: Pulls are all of the stack's.
	Whole bool
	Date  time.Time
}

const stackPullFields = `fragment stackPull on PullRequest {
  id number title state merged isDraft viewerDidAuthor isInMergeQueue headRefName headRefOid baseRefName
  author { login } baseRepository { nameWithOwner } mergeCommit { oid }
}`

const stackPullsQuery = `query StackPulls($ids: [ID!]!, $of: ID!, $first: Int!) {
  rateLimit { limit remaining resetAt cost }
  nodes(ids: $ids) { __typename ...stackPull }
  node(id: $of) { ... on PullRequest { stack { number size baseRefName
    entries(first: $first) { totalCount pageInfo { hasNextPage } nodes { position pullRequest { ...stackPull } } } } } }
}
` + stackPullFields

type stackPullJSON struct {
	ID         string `json:"id"`
	Number     int    `json:"number"`
	Title      string `json:"title"`
	State      string `json:"state"`
	Merged     bool   `json:"merged"`
	Draft      bool   `json:"isDraft"`
	Mine       bool   `json:"viewerDidAuthor"`
	Queued     bool   `json:"isInMergeQueue"`
	HeadBranch string `json:"headRefName"`
	HeadOID    string `json:"headRefOid"`
	BaseBranch string `json:"baseRefName"`
	Author     *struct {
		Login string `json:"login"`
	} `json:"author"`
	BaseRepo *struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"baseRepository"`
	MergeCommit *commitRef `json:"mergeCommit"`
}

func (c *Client) stackPull(j stackPullJSON) StackPull {
	p := StackPull{Number: j.Number, Title: c.clip(j.Title, maxStackTitle), State: prStateOf(j.State, j.Merged), Draft: j.Draft, Mine: j.Mine, Queued: j.Queued}
	if ValidNodeID(j.ID) {
		p.ID = j.ID
	}
	if j.Author != nil && ValidLogin(j.Author.Login) {
		p.Author = j.Author.Login
	}
	if ValidRef(j.HeadBranch) {
		p.HeadBranch = j.HeadBranch
	}
	if ValidOID(j.HeadOID) {
		p.HeadOID = j.HeadOID
	}
	if ValidRef(j.BaseBranch) {
		p.BaseBranch = j.BaseBranch
	}
	if j.BaseRepo != nil {
		if owner, name, ok := strings.Cut(j.BaseRepo.NameWithOwner, "/"); ok && ValidRepo(owner, name) {
			p.BaseRepo = owner + "/" + name
		}
	}
	if p.State == "MERGED" {
		p.MergeCommit = j.MergeCommit.oid()
	}
	return p
}

// StackPulls reads the pull requests of ids (at most MaxStackPulls), and the stack that of
// is in. One that is not there is not among Asked.
func (c *Client) StackPulls(ctx context.Context, ids []string, of string) (StackPulls, error) {
	if len(ids) == 0 || len(ids) > MaxStackPulls || !ValidNodeID(of) {
		return StackPulls{}, fmt.Errorf("%w: pull requests of a stack", ErrInvalid)
	}
	for _, id := range ids {
		if !ValidNodeID(id) {
			return StackPulls{}, fmt.Errorf("%w: pull requests of a stack", ErrInvalid)
		}
	}
	r, err := c.Query(ctx, stackPullsQuery, map[string]any{"ids": ids, "of": of, "first": MaxStackPulls})
	if err != nil {
		return StackPulls{}, err
	}
	var d struct {
		Nodes []*struct {
			Typename string `json:"__typename"`
			stackPullJSON
		} `json:"nodes"`
		Node *struct {
			Stack *struct {
				Number  int    `json:"number"`
				Size    int    `json:"size"`
				Base    string `json:"baseRefName"`
				Entries *struct {
					Total int `json:"totalCount"`
					Page  struct {
						Next bool `json:"hasNextPage"`
					} `json:"pageInfo"`
					Nodes []*struct {
						Position int            `json:"position"`
						Pull     *stackPullJSON `json:"pullRequest"`
					} `json:"nodes"`
				} `json:"entries"`
			} `json:"stack"`
		} `json:"node"`
	}
	if err := json.Unmarshal(r.Data, &d); err != nil || (len(d.Nodes) != len(ids) && len(r.Errors) == 0) {
		return StackPulls{}, &APIError{Status: http.StatusOK, Message: "the answer is not of the expected form"}
	}
	// What is gone comes as null with a NOT_FOUND; any other error leaves in doubt what is
	// there.
	if len(r.Errors) > 0 && !notFound(r.Errors) {
		return StackPulls{}, &APIError{Status: http.StatusOK, Message: r.Errors[0].Message, Type: r.Errors[0].Type}
	}
	out := StackPulls{Date: r.Date}
	for i, n := range d.Nodes {
		if n == nil || n.Typename != "PullRequest" || i >= len(ids) || n.ID != ids[i] {
			continue
		}
		out.Asked = append(out.Asked, c.stackPull(n.stackPullJSON))
	}
	if d.Node == nil || d.Node.Stack == nil {
		return out, nil
	}
	s := d.Node.Stack
	out.Stack = PullStack{Number: s.Number, Size: s.Size, Base: s.Base}
	if s.Entries == nil {
		return out, nil
	}
	out.Whole = !s.Entries.Page.Next && s.Entries.Total == len(s.Entries.Nodes)
	for _, e := range s.Entries.Nodes {
		if e == nil || e.Pull == nil { // one the viewer cannot see
			out.Whole = false
			continue
		}
		p := c.stackPull(*e.Pull)
		p.Position = e.Position
		out.Pulls = append(out.Pulls, p)
	}
	return out, nil
}
