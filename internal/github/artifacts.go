package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// A pull request's artifacts (openspec/changes/archive/2026-12-25-pr-artifacts design.md 1・3.2 章): documents
// beside a pull request, which only the REST API has, in public preview. Only the list is
// read. Each one is checked for its form before it is handed on; one that is not is left
// out and counted, and a key yugao does not know is dropped (the preview may add some).

// ErrArtifactsChanged is an answer that is not the list yugao knows: not JSON, not an
// array, or with a key twice.
var ErrArtifactsChanged = errors.New("github: the artifacts are not of the form yugao knows")

// MaxArtifactsPerPage is GitHub's bound of per_page.
const MaxArtifactsPerPage = 100

// Artifact is one artifact as read, checked for its form. Body is whole, as GitHub gave it
// (up to megabytes; not made terminal-safe: the caller cuts and keeps it).
type Artifact struct {
	ID        int64
	Number    int
	Name      string
	Type      string // GitHub's word, whatever it is
	Body      string
	Creator   string // a login of its form, else "ghost"
	CreatorID int64
	Updater   string // "" when GitHub names nobody
	UpdaterID int64  // 0 when GitHub names nobody
	CommitOID string // "": bound to no commit
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ArtifactList is one page of a pull request's artifacts.
type ArtifactList struct {
	Items   []Artifact
	Count   int // the elements of the page, those left out too
	Skipped int // those left out for not being of their form
	// SkippedIDs are the ids of those left out whose id could be read: they are on GitHub,
	// though not copied. Unknown counts those left out whose id could not be read.
	SkippedIDs []int64
	Unknown    int
	Next       bool // GitHub says there is a next page
}

// ListArtifacts reads page (from 1) of the artifacts of pull request number of owner/name,
// perPage a page, of every commit (commit_oid=all: the default leaves out those bound to an
// older head), in the order of their numbers. The errors are restGet's, and
// ErrArtifactsChanged.
func (c *Client) ListArtifacts(ctx context.Context, owner, name string, number, perPage, page int) (ArtifactList, error) {
	if !ValidOwner(owner) || !ValidRepoName(name) || number < 1 || perPage < 1 || perPage > MaxArtifactsPerPage || page < 1 {
		return ArtifactList{}, fmt.Errorf("github: not a page of a pull request's artifacts: %s/%s#%d (%d, %d)",
			c.clip(owner, 50), c.clip(name, 110), number, perPage, page)
	}
	path := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + "/pulls/" + strconv.Itoa(number) + "/artifacts"
	q := url.Values{"commit_oid": {"all"}, "per_page": {strconv.Itoa(perPage)}, "page": {strconv.Itoa(page)}}
	a, err := c.restGet(ctx, path, q)
	if err != nil {
		return ArtifactList{}, err
	}
	out, err := parseArtifacts(a.Body)
	out.Next = a.Next
	return out, err
}

func parseArtifacts(raw []byte) (ArtifactList, error) {
	if err := noKeyTwice(raw); err != nil {
		return ArtifactList{}, ErrArtifactsChanged
	}
	var elems []json.RawMessage
	if err := json.Unmarshal(raw, &elems); err != nil || elems == nil {
		// "null" decodes into a nil slice: not an array either.
		return ArtifactList{}, ErrArtifactsChanged
	}
	out := ArtifactList{Count: len(elems)}
	for _, e := range elems {
		if a, ok := artifactOf(e); ok {
			out.Items = append(out.Items, a)
		} else {
			out.Skipped++
			if id, ok := idOf(e); ok {
				out.SkippedIDs = append(out.SkippedIDs, id)
			} else {
				out.Unknown++
			}
		}
	}
	return out, nil
}

// idOf reads the id alone of an element that is not of its form.
func idOf(raw json.RawMessage) (int64, bool) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return 0, false
	}
	return positive(m["id"])
}

// artifactOf reads one element, by the keys exactly as GitHub spells them (a struct would
// take "ID" for "id").
func artifactOf(raw json.RawMessage) (Artifact, bool) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return Artifact{}, false
	}
	var a Artifact
	var ok bool
	if a.ID, ok = positive(m["id"]); !ok {
		return Artifact{}, false
	}
	n, ok := positive(m["number"])
	if !ok || !review.ValidArtifactNumber(int(min(n, 1<<31-1))) {
		return Artifact{}, false
	}
	a.Number = int(n)
	if a.Name, ok = jsonString(m["name"]); !ok || !review.ValidArtifactName(a.Name) {
		return Artifact{}, false
	}
	if a.Type, ok = jsonString(m["type"]); !ok {
		return Artifact{}, false
	}
	if a.Body, ok = jsonString(m["body"]); !ok {
		return Artifact{}, false
	}
	if a.Creator, a.CreatorID, ok = actorOf(m["creator"]); !ok {
		return Artifact{}, false
	}
	if !isNull(m["updated_by_actor"]) {
		if a.Updater, a.UpdaterID, ok = actorOf(m["updated_by_actor"]); !ok {
			return Artifact{}, false
		}
	}
	if !isNull(m["commit_oid"]) {
		if a.CommitOID, ok = jsonString(m["commit_oid"]); !ok || !review.ValidArtifactCommit(a.CommitOID) {
			return Artifact{}, false
		}
	}
	if a.CreatedAt, ok = jsonTime(m["created_at"]); !ok {
		return Artifact{}, false
	}
	if a.UpdatedAt, ok = jsonTime(m["updated_at"]); !ok {
		return Artifact{}, false
	}
	return a, true
}

// actorOf reads {login, id}: the id a positive number, the login of its form or "ghost".
func actorOf(raw json.RawMessage) (string, int64, bool) {
	var m map[string]json.RawMessage
	if isNull(raw) || json.Unmarshal(raw, &m) != nil || m == nil {
		return "", 0, false
	}
	id, ok := positive(m["id"])
	if !ok {
		return "", 0, false
	}
	login, ok := jsonString(m["login"])
	if !ok || !ValidLogin(login) {
		login = "ghost"
	}
	return login, id, true
}

func isNull(raw json.RawMessage) bool { return len(raw) == 0 || string(bytes.TrimSpace(raw)) == "null" }

// positive reads a whole number from 1 to 2^53 written in digits only (not 1.0, 1e3 or "1").
func positive(raw json.RawMessage) (int64, bool) {
	s := string(bytes.TrimSpace(raw))
	if s == "" || len(s) > 16 {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n >= 1 && n <= 1<<53
}

func jsonString(raw json.RawMessage) (string, bool) {
	if t := bytes.TrimSpace(raw); len(t) == 0 || t[0] != '"' {
		return "", false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", false
	}
	return s, true
}

func jsonTime(raw json.RawMessage) (time.Time, bool) {
	s, ok := jsonString(raw)
	if !ok {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil || t.Year() < 2000 || t.Year() > 9999 {
		return time.Time{}, false
	}
	return t.UTC(), true
}

// maxJSONDepth is how deep the objects and arrays of an answer may be.
const maxJSONDepth = 32

// noKeyTwice reads raw as one JSON value and refuses an object with the same key twice
// (encoding/json would take the last), anything after the value, and one nested deeper
// than maxJSONDepth.
func noKeyTwice(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	type level struct {
		keys map[string]bool // nil: an array
		key  bool            // the next token of an object is a key
	}
	var stack []level
	for {
		tok, err := dec.Token()
		if err != nil {
			// The end before the value's: nothing at all, or a value cut short.
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return err
		}
		top := len(stack) - 1
		if top >= 0 && stack[top].keys != nil && stack[top].key {
			if d, ok := tok.(json.Delim); !ok || d != '}' {
				k, _ := tok.(string)
				if stack[top].keys[k] {
					return errors.New("a key twice")
				}
				stack[top].keys[k] = true
				stack[top].key = false
				continue
			}
			// The object's end: a value of what it is in.
			stack = stack[:top]
			top--
		} else if d, ok := tok.(json.Delim); ok {
			switch d {
			case '{', '[':
				if len(stack) >= maxJSONDepth {
					return errors.New("too deep")
				}
				l := level{}
				if d == '{' {
					l = level{keys: map[string]bool{}, key: true}
				}
				stack = append(stack, l)
				continue
			case ']':
				stack = stack[:top]
				top--
			}
		}
		// A value (or an array's end) is done: the object it is in expects a key next.
		if top >= 0 && stack[top].keys != nil {
			stack[top].key = true
		}
		if len(stack) == 0 {
			break
		}
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("something follows the JSON value")
	}
	return nil
}
