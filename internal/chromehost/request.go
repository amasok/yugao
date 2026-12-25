package chromehost

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/strictjson"
)

// request is one message from the extension: a command and the fields it takes. A field of
// another command is refused as an unknown one (fieldsOf).
type request struct {
	ID      int64   `json:"id"`
	Cmd     string  `json:"cmd"`
	Version string  `json:"version"`
	Repo    string  `json:"repo"`
	PR      int     `json:"pr"`
	Places  []place `json:"places"`
	Place   *place  `json:"place"`
	HeadOID string  `json:"head_oid"`
	BaseOID string  `json:"base_oid"`
	Hash    string  `json:"hash"`
	From    *int    `json:"from"`
	Thread  string  `json:"thread"`
	After   string  `json:"after"`
	Body    string  `json:"body"`
	Mark    string  `json:"mark"`
	PRs     []prRef `json:"prs"`
}

// prRef is a pull request watched.
type prRef struct {
	Repo string `json:"repo"`
	PR   int    `json:"pr"`
}

// fieldsOf are the commands (design-bridge.md 2 章; files and lines:
// openspec/changes/archive/2026-12-25-chrome-ask-panel-lines design.md 3 章) and the fields each takes besides
// id and cmd.
var fieldsOf = map[string][]string{
	"hello": {"version"},
	"talks": {"repo", "pr"},
	"check": {"repo", "pr", "places"},
	"read":  {"repo", "pr", "thread", "after"},
	"files": {"repo", "pr"},
	"lines": {"repo", "pr", "hash", "base_oid", "head_oid", "from"},
	"ask":   {"repo", "pr", "place", "head_oid", "base_oid", "body", "mark"},
	"say":   {"repo", "pr", "thread", "body", "mark"},
	"sent":  {"repo", "pr", "mark"},
	"watch": {"prs"},
}

const (
	maxPlaces  = 20
	maxWatched = 8
	maxBody    = 16 << 10
	maxRepo    = 256
	maxVersion = 256     // "<version> (commit …, <date>)": 81 characters from go install
	maxID      = 1 << 53 // JavaScript's integers
	// maxFrom is over what a diff within its bounds can hold (its lines and their hunks'
	// headings).
	maxFrom = 1 << 20
)

// parse is the message b as a request of its command's form, else a Refusal. The request's
// id is given back with a Refusal too, when it could be read (0: not).
func parse(b []byte) (request, error) {
	var q request
	var keys map[string]json.RawMessage
	if !utf8.Valid(b) || json.Unmarshal(b, &keys) != nil {
		return request{}, refuse(KindBadRequest)
	}
	if json.Unmarshal(keys["id"], &q.ID) != nil || q.ID < 1 || q.ID > maxID {
		return request{}, refuse(KindBadRequest)
	}
	id := request{ID: q.ID}
	if strictjson.Bytes(b, &q) != nil {
		return id, refuse(KindBadRequest)
	}
	fields, ok := fieldsOf[q.Cmd]
	if !ok {
		return id, refuse(KindBadRequest)
	}
	for k := range keys { // as spelt: encoding/json matches names of any case
		if k != "id" && k != "cmd" && !slices.Contains(fields, k) {
			return id, refuse(KindBadRequest)
		}
	}
	if err := q.check(); err != nil {
		return id, err
	}
	return q, nil
}

// check is nil when q's values are of their form.
func (q request) check() error {
	bad := refuse(KindBadRequest)
	if slices.Contains(fieldsOf[q.Cmd], "repo") && !(prRef{q.Repo, q.PR}).valid() {
		return bad
	}
	switch q.Cmd {
	case "hello":
		if q.Version == "" || len(q.Version) > maxVersion {
			return bad
		}
	case "check":
		if len(q.Places) < 1 || len(q.Places) > maxPlaces || slices.ContainsFunc(q.Places, func(p place) bool { return !p.valid() }) {
			return bad
		}
	case "read":
		if !validThread(q.Thread) || q.After != "" && !review.ValidID(review.PrefixMessage, q.After) && !review.ValidID(review.PrefixComment, q.After) {
			return bad
		}
	case "lines":
		if !validHash(q.Hash) || !review.ValidOID(q.BaseOID) || !review.ValidOID(q.HeadOID) {
			return bad
		}
		if q.From == nil || *q.From < 0 || *q.From > maxFrom {
			return bad
		}
	case "ask":
		if q.Place == nil || !review.ValidOID(q.HeadOID) || !validMark(q.Mark) {
			return bad
		}
		// Two forms, and no other: the page's lines to compare (the flower), or the version of
		// the diff the line was chosen in and no lines (the panel).
		if q.BaseOID == "" {
			if !q.Place.valid() {
				return bad
			}
		} else if !review.ValidOID(q.BaseOID) || q.Place.Rows != nil || !q.Place.validSpot() {
			return bad
		}
		return checkBody(q.Body)
	case "say":
		if !validThread(q.Thread) || !validMark(q.Mark) {
			return bad
		}
		return checkBody(q.Body)
	case "sent":
		if !validMark(q.Mark) {
			return bad
		}
	case "watch":
		if len(q.PRs) > maxWatched || slices.ContainsFunc(q.PRs, func(p prRef) bool { return !p.valid() }) {
			return bad
		}
	}
	return nil
}

// valid reports whether p may be looked for: the name's own form is the registration's to
// check (Repos), which it is only compared with.
func (p prRef) valid() bool {
	return p.Repo != "" && len(p.Repo) <= maxRepo && review.ValidPRNumber(p.PR)
}

// key is p to compare with: GitHub's names are of no case.
func (p prRef) key() prRef { return prRef{Repo: strings.ToLower(p.Repo), PR: p.PR} }

// validThread reports whether s is a thread's whole id, or "" (the whole change).
func validThread(s string) bool { return s == "" || review.ValidID(review.PrefixThread, s) }

// validMark reports whether s is a sending's mark: 32 lower case hexadecimal digits.
func validMark(s string) bool {
	return len(s) == 32 && strings.Trim(s, "0123456789abcdef") == ""
}

func checkBody(s string) error {
	if len(s) > maxBody || strings.TrimSpace(s) == "" {
		return refuse(KindBody)
	}
	return nil
}
