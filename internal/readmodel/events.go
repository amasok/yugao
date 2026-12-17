package readmodel

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// The lines of `yugao events --jsonl` and MCP list_events (#197,
// openspec/changes/external-tools design.md 3.2, 3.3). A line has no text from outside:
// kinds, counts, the registration's owner/name, the pull request's number and the
// change's name, and a summary of fixed words (7.1).

// EventLineVersion is the version of a line's form (v).
const EventLineVersion = 1

// The kinds of the lines that are not the store's events.
const (
	EventKindCursor = "cursor" // the position to keep, with nothing that happened
	EventKindGap    = "gap"    // events were lost (the store made again, deleted, restored)
)

// EventLine is one line. A field a kind does not have is left out.
type EventLine struct {
	V           int           `json:"v"`
	Kind        string        `json:"kind"`
	Cursor      string        `json:"cursor,omitempty"`
	At          string        `json:"at,omitempty"`
	Repo        string        `json:"repo,omitempty"`
	Change      string        `json:"change,omitempty"`
	Number      int           `json:"number,omitempty"`
	Approval    string        `json:"approval,omitempty"`
	Reason      string        `json:"reason,omitempty"`
	Request     string        `json:"request,omitempty"`
	RequestKind string        `json:"request_kind,omitempty"`
	Count       *int          `json:"count,omitempty"`
	By          string        `json:"by,omitempty"`
	Summary     termsafe.Text `json:"summary,omitempty"`
}

// EventList is MCP list_events's result (design.md 4 章): the lines, the position after
// them, and whether there are more after it.
type EventList struct {
	Events []EventLine `json:"events"`
	Cursor string      `json:"cursor"`
	More   bool        `json:"more"`
}

// EventIn is what a line of one of the store's events is made of: the event, the
// registration's owner/name of its store, the change's name (a name `<change>` takes) and
// its pull request's number (0 none), and the position after it.
type EventIn struct {
	Event  review.Event
	Repo   string
	Change string
	Number int
	Cursor string
}

// eventAt is t as a line writes it (RFC 3339, UTC, seconds).
func eventAt(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// EventLineOf is the line of in, its summary in i18n.Default().
func EventLineOf(in EventIn) EventLine {
	e := in.Event
	l := EventLine{V: EventLineVersion, Kind: string(e.Kind), Cursor: in.Cursor, At: eventAt(e.At),
		Repo: termsafe.Visible(in.Repo), Change: termsafe.Visible(in.Change), Number: max(in.Number, 0),
		Approval: string(e.Approval), Reason: string(e.Reason), By: string(e.By)}
	switch e.Kind {
	case review.EventThreadHanded, review.EventApprovalSent:
		n := e.Count
		l.Count = &n
	case review.EventAgentRequest:
		n := e.Count
		l.Count = &n
		l.Request, l.RequestKind = termsafe.Visible(e.Request), string(e.RequestKind)
	}
	l.Summary = termsafe.TextOf(eventSummary(i18n.Default(), e))
	return l
}

// EventGapLine is the line that tells events of repo were lost, read at at; cursor is the
// position after it (where the store is read again from).
func EventGapLine(repo, cursor string, at time.Time) EventLine {
	return EventLine{V: EventLineVersion, Kind: EventKindGap, Cursor: cursor, At: eventAt(at), Repo: termsafe.Visible(repo),
		Summary: termsafe.TextOf(tEventGap.In(i18n.Default()))}
}

// EventCursorLine is the line of the position cursor only.
func EventCursorLine(cursor string) EventLine {
	return EventLine{V: EventLineVersion, Kind: EventKindCursor, Cursor: cursor}
}

// eventSummary is the fixed words of e in l: its kinds and count only.
func eventSummary(l i18n.Lang, e review.Event) string {
	switch e.Kind {
	case review.EventThreadHanded:
		return tEventHanded.N(l, e.Count, e.Count)
	case review.EventApprovalQueued:
		return tEventQueued.F(l, eventApprovalName(l, e.Approval))
	case review.EventApprovalSent:
		return tEventSent.N(l, e.Count, e.Count, eventApprovalName(l, e.Approval))
	case review.EventApprovalRejected:
		return tEventRejected.F(l, eventApprovalName(l, e.Approval))
	case review.EventApprovalFailed:
		if e.Reason == review.EventHeld {
			return tEventHeld.F(l, eventApprovalName(l, e.Approval))
		}
		return tEventFailed.F(l, eventApprovalName(l, e.Approval))
	case review.EventAgentRequest:
		switch e.RequestKind {
		case review.RequestReply:
			return tEventAskReply.N(l, e.Count, e.Count)
		case review.RequestFix:
			return tEventAskFix.N(l, e.Count, e.Count)
		}
		return tEventAskReview.In(l)
	}
	return ""
}

// eventApprovalName is the name of approval kind a in l.
func eventApprovalName(l i18n.Lang, a review.EventApproval) string {
	switch a {
	case review.EventPublishPR:
		return tEventPublish.In(l)
	case review.EventRespondPR:
		return tEventRespond.In(l)
	case review.EventMergePR:
		return tEventMerge.In(l)
	case review.EventReviewPR:
		return tEventReview.In(l)
	case review.EventEditPR:
		return tEventEdit.In(l)
	case review.EventLinkPR:
		return tEventLink.In(l)
	}
	return "?"
}

// The cursor (design.md 3.3): "e1_" and, for each store in the order of their keys,
// <key>.<epoch>.<seq> joined with "_". The key is the first 8 hexadecimal digits of the
// sha256 of the registration's owner/name (lower case), never the name itself; the epoch
// tells a store made again; seq is the last event read.

const (
	cursorPrefix = "e1_"
	// MaxCursorBytes bounds a cursor taken.
	MaxCursorBytes = 8 << 10
	eventKeyLen    = 8
	eventEpochLen  = 12
)

// ErrCursorShape is a cursor not of the form.
var ErrCursorShape = i18n.Errorf(tCursorShape)

// CursorAt is the position in one store.
type CursorAt struct {
	Epoch string
	Seq   int64
}

// Cursor is the positions, by key.
type Cursor map[string]CursorAt

// EventKey is the key of the store of the registration's owner/name scope.
func EventKey(scope string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(scope)))
	return hex.EncodeToString(sum[:])[:eventKeyLen]
}

// String is c as a line writes it.
func (c Cursor) String() string {
	var b strings.Builder
	b.WriteString(cursorPrefix)
	for i, k := range slices.Sorted(maps.Keys(c)) {
		if i > 0 {
			b.WriteByte('_')
		}
		p := c[k]
		b.WriteString(k)
		b.WriteByte('.')
		b.WriteString(p.Epoch)
		b.WriteByte('.')
		b.WriteString(strconv.FormatInt(p.Seq, 10))
	}
	return b.String()
}

// ParseCursor is the cursor s, or ErrCursorShape: at most 8 KiB of [a-z0-9._] only, each
// key 8 and each epoch 12 hexadecimal digits, each seq a decimal of 0 to 2^63-1 without
// leading zeros, no key twice. Nothing in it names a path or a repository.
func ParseCursor(s string) (Cursor, error) {
	if len(s) > MaxCursorBytes {
		return nil, ErrCursorShape
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '.' && c != '_' {
			return nil, ErrCursorShape
		}
	}
	rest, ok := strings.CutPrefix(s, cursorPrefix)
	if !ok {
		return nil, ErrCursorShape
	}
	out := Cursor{}
	if rest == "" {
		return out, nil
	}
	for part := range strings.SplitSeq(rest, "_") {
		f := strings.Split(part, ".")
		if len(f) != 3 || !isHex(f[0], eventKeyLen) || !isHex(f[1], eventEpochLen) {
			return nil, ErrCursorShape
		}
		seq, ok := parseSeq(f[2])
		if !ok {
			return nil, ErrCursorShape
		}
		if _, dup := out[f[0]]; dup {
			return nil, ErrCursorShape
		}
		out[f[0]] = CursorAt{Epoch: f[1], Seq: seq}
	}
	return out, nil
}

// ValidEpoch reports whether s is an epoch as a cursor holds it.
func ValidEpoch(s string) bool { return isHex(s, eventEpochLen) }

func isHex(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func parseSeq(s string) (int64, bool) {
	if s == "" || len(s) > 19 || (len(s) > 1 && s[0] == '0') {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n >= 0
}
