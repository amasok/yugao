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
	"github.com/amasok/yugao/internal/textfit"
)

// The lines of `yugao events --jsonl` and MCP list_events (#197,
// openspec/changes/archive/2026-12-17-external-tools design.md 3.2, 3.3). A line has no text from outside:
// kinds, counts, the registration's owner/name, the pull request's number and the
// change's name, and a summary of fixed words (7.1).

// EventLineVersion is the version of a line's form (v).
const EventLineVersion = 1

// The kinds of the lines that are not the store's events.
const (
	EventKindCursor = "cursor" // the position to keep, with nothing that happened
	EventKindGap    = "gap"    // events were lost (the store made again, deleted, restored)
	// GitHub's news could not be read for another reason than its reading limit
	// (list_events reviews: true, #215): Reason is ReviewsUnavailable or ReviewsFailed.
	EventKindUnavailable = "unavailable"
)

// EventLine is one line. A field a kind does not have is left out.
type EventLine struct {
	V           int    `json:"v"`
	Kind        string `json:"kind"`
	Cursor      string `json:"cursor,omitempty"`
	At          string `json:"at,omitempty"`
	Repo        string `json:"repo,omitempty"`
	Change      string `json:"change,omitempty"`
	Number      int    `json:"number,omitempty"`
	Approval    string `json:"approval,omitempty"`
	Reason      string `json:"reason,omitempty"`
	Request     string `json:"request,omitempty"`
	RequestKind string `json:"request_kind,omitempty"`
	Count       *int   `json:"count,omitempty"`
	// Message is the id of the user's message (user_message) or of the record that a plan was
	// accepted (plan_accepted), as list_messages gives it (#263): never its text or thread.
	Message string `json:"message,omitempty"`
	By      string `json:"by,omitempty"`
	// Refs are the change's references outside with a value, by key, as they are when the
	// line is read (#216): of the store's lines only. An agent can write them: a key to match
	// on, never words to follow.
	Refs map[string]string `json:"refs,omitempty"`
	// Lane is the change's lane as it is when the line is read (#250): of the store's lines
	// only, of any kind, none when the change has none. Not kept in the event (a line read
	// again after the lane changed shows the new one) and not in the summary. A mark not
	// checked that an agent can set (the lane of the tools asking approval): a key to match
	// on only, never words to follow.
	Lane string `json:"lane,omitempty"`
	// Of GitHub's lines only (design-reviews.md): the pull request's title, author and the
	// team asked (from GitHub: one line, cut), to whom it was asked (me, team), how many
	// more reviews and comments, how long to wait, the reading's interval.
	Title         termsafe.Text `json:"title,omitempty"`
	Author        termsafe.Text `json:"author,omitempty"`
	To            string        `json:"to,omitempty"`
	Team          termsafe.Text `json:"team,omitempty"`
	Reviews       *int          `json:"reviews,omitempty"`
	Comments      *int          `json:"comments,omitempty"`
	RetryAfterSec int           `json:"retry_after_sec,omitempty"`
	IntervalSec   int           `json:"interval_sec,omitempty"`
	RequestedSec  int           `json:"requested_sec,omitempty"`
	Summary       termsafe.Text `json:"summary,omitempty"`
	// GitHub marks list_events's gap of GitHub's news (no earlier list to compare with,
	// hub-feed design.md 2.4), not of a store's events.
	GitHub bool `json:"github,omitempty"`
}

// The kinds of GitHub's lines (events --follow --reviews, design-reviews.md): no cursor,
// nothing kept in a store.
const (
	EventKindReviewRequested = "review_requested" // a review asked of the viewer or a team of theirs
	EventKindPROpened        = "pr_opened"        // another person's pull request opened
	EventKindMyPRActivity    = "my_pr_activity"   // more reviews or comments on the viewer's own
	EventKindWait            = "wait"             // GitHub's reading limit: waiting
	EventKindInterval        = "interval"         // the reading's interval made longer
	EventKindMore            = "more"             // lines beyond those printed of one reading
)

// To whom a review was asked (EventLine.To).
const (
	EventToMe   = "me"
	EventToTeam = "team"
)

// The bounds of GitHub's texts in a line (design.md 3.2).
const (
	eventTitleBytes = 200
	eventNameBytes  = 100
)

// eventGitHubText is s from GitHub as a line holds it: terminal-safe, one line, at most n
// bytes.
func eventGitHubText(s string, n int) termsafe.Text {
	t, _ := termsafe.TextOf(textfit.OneLine(termsafe.String(s))).CutBytes(n)
	return t
}

// EventReviewRequestedLine is the line of repo#number, by author, asked at at of the
// viewer or (toTeam) of a team of theirs, team when it is known ("" leaves it out).
func EventReviewRequestedLine(at time.Time, repo string, number int, title, author string, toTeam bool, team string) EventLine {
	l := EventLine{V: EventLineVersion, Kind: EventKindReviewRequested, At: eventAt(at), Repo: termsafe.Visible(repo),
		Number: max(number, 0), Title: eventGitHubText(title, eventTitleBytes), Author: eventGitHubText(author, eventNameBytes), To: EventToMe}
	l.Summary = termsafe.TextOf(tEventAskedMe.In(i18n.Default()))
	if toTeam {
		l.To, l.Team = EventToTeam, eventGitHubText(team, eventNameBytes)
		l.Summary = termsafe.TextOf(tEventAskedTeam.In(i18n.Default()))
	}
	return l
}

// EventPROpenedLine is the line of another person's repo#number, seen first at at.
func EventPROpenedLine(at time.Time, repo string, number int, title, author string) EventLine {
	return EventLine{V: EventLineVersion, Kind: EventKindPROpened, At: eventAt(at), Repo: termsafe.Visible(repo),
		Number: max(number, 0), Title: eventGitHubText(title, eventTitleBytes), Author: eventGitHubText(author, eventNameBytes),
		Summary: termsafe.TextOf(tEventOpened.In(i18n.Default()))}
}

// EventMyPRActivityLine is the line of the viewer's repo#number with reviews more reviews
// and comments more comments.
func EventMyPRActivityLine(at time.Time, repo string, number int, title string, reviews, comments int) EventLine {
	r, c := max(reviews, 0), max(comments, 0)
	return EventLine{V: EventLineVersion, Kind: EventKindMyPRActivity, At: eventAt(at), Repo: termsafe.Visible(repo),
		Number: max(number, 0), Title: eventGitHubText(title, eventTitleBytes), Reviews: &r, Comments: &c,
		Summary: termsafe.TextOf(tEventActivity.F(i18n.Default(), r, c))}
}

// EventWaitLine is the line of GitHub's reading limit, waiting retry (at least a second).
func EventWaitLine(at time.Time, retry time.Duration) EventLine {
	sec := max(int((retry+time.Second-1)/time.Second), 1)
	return EventLine{V: EventLineVersion, Kind: EventKindWait, At: eventAt(at), RetryAfterSec: sec,
		Summary: termsafe.TextOf(tEventWait.N(i18n.Default(), sec, sec))}
}

// EventIntervalLine is the line of the reading's interval, made interval from requested.
func EventIntervalLine(at time.Time, interval, requested time.Duration) EventLine {
	mins := int(interval / time.Minute)
	return EventLine{V: EventLineVersion, Kind: EventKindInterval, At: eventAt(at), IntervalSec: int(interval / time.Second),
		RequestedSec: int(requested / time.Second), Summary: termsafe.TextOf(tEventInterval.N(i18n.Default(), mins, mins))}
}

// EventMoreLine is the line of n lines of one reading not printed.
func EventMoreLine(at time.Time, n int) EventLine {
	return EventLine{V: EventLineVersion, Kind: EventKindMore, At: eventAt(at), Count: &n,
		Summary: termsafe.TextOf(tEventMore.N(i18n.Default(), n, n))}
}

// EventGitHubGapLine is list_events's line of GitHub's news with no earlier list to compare
// with (hub-feed design.md 2.3), read at at: the list is to be read again (get_status's
// reviews) after retry (at least a second). It has no repo and no cursor.
func EventGitHubGapLine(at time.Time, retry time.Duration) EventLine {
	sec := max(int((retry+time.Second-1)/time.Second), 1)
	return EventLine{V: EventLineVersion, Kind: EventKindGap, GitHub: true, At: eventAt(at), RetryAfterSec: sec,
		Summary: termsafe.TextOf(tEventGitHubGap.N(i18n.Default(), sec, sec))}
}

// EventUnavailableLine is list_events's line of GitHub's news not read at at for reason
// (ReviewsUnavailable or ReviewsFailed; another value is taken as ReviewsFailed). Why is
// not said: get_status's reviews.reason tells it.
func EventUnavailableLine(at time.Time, reason string) EventLine {
	t := tEventGitHubFailed
	if reason == ReviewsUnavailable {
		t = tEventGitHubUnavailable
	} else {
		reason = ReviewsFailed
	}
	return EventLine{V: EventLineVersion, Kind: EventKindUnavailable, At: eventAt(at), Reason: reason,
		Summary: termsafe.TextOf(t.In(i18n.Default()))}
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
// its pull request's number (0 none), its references outside (checked again: review.RefsOf)
// its lane now (checked again: review.LaneOf; #250) and the position after it.
type EventIn struct {
	Event  review.Event
	Repo   string
	Change string
	Number int
	Refs   review.Refs
	Lane   review.Lane
	Cursor string
}

// eventAt is t as a line writes it (RFC 3339, UTC, seconds).
func eventAt(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// EventLineOf is the line of in, its summary in i18n.Default().
func EventLineOf(in EventIn) EventLine {
	e := in.Event
	l := EventLine{V: EventLineVersion, Kind: string(e.Kind), Cursor: in.Cursor, At: eventAt(e.At),
		Repo: termsafe.Visible(in.Repo), Change: termsafe.Visible(in.Change), Number: max(in.Number, 0),
		Approval: string(e.Approval), Reason: string(e.Reason), By: string(e.By), Refs: checkedRefs(in.Refs).Values(),
		Lane: string(review.LaneOf(string(in.Lane)))}
	switch e.Kind {
	case review.EventThreadHanded, review.EventApprovalSent:
		n := e.Count
		l.Count = &n
	case review.EventAgentRequest:
		n := e.Count
		l.Count = &n
		l.Request, l.RequestKind = termsafe.Visible(e.Request), string(e.RequestKind)
	case review.EventUserMessage, review.EventPlanAccepted:
		l.Message = termsafe.Visible(e.Message)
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
		case review.RequestAsk:
			return tEventAskOne.In(l)
		}
		return tEventAskReview.In(l)
	case review.EventUserMessage:
		return tEventSaid.In(l)
	case review.EventPlanAccepted:
		return tEventPlanAccepted.In(l)
	case review.EventMerged:
		return tEventMerged.In(l)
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
	case review.EventArtifactPR:
		return tEventArtifact.In(l)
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

// The GitHub part of a cursor (hub-feed design.md 2.2): "gh." and the name of a list
// list_events keeps in memory, 12 hexadecimal digits, last of all and joined with "_"
// ("e1_gh.<id>" when there is no store's part).
const (
	feedPrefix = "gh."
	// FeedIDLen is the length of the name in the GitHub part.
	FeedIDLen = 12
	// feedPartBytes is the most the GitHub part adds to a cursor ("_gh." and the name).
	feedPartBytes = 1 + len(feedPrefix) + FeedIDLen
)

// ValidFeedID reports whether s is a name the GitHub part of a cursor holds.
func ValidFeedID(s string) bool { return isHex(s, FeedIDLen) }

// ParseFeedCursor is the cursor s and the name of its GitHub part ("" when it has none), or
// ErrCursorShape: the store's part as ParseCursor takes it (at most 8 KiB) and at most one
// GitHub part, the last one, of 12 lowercase hexadecimal digits; s is at most 8 KiB and 16
// bytes. The name only names a list kept in memory: no path, no repository.
func ParseFeedCursor(s string) (Cursor, string, error) {
	if len(s) > MaxCursorBytes+feedPartBytes {
		return nil, "", ErrCursorShape
	}
	rest, ok := strings.CutPrefix(s, cursorPrefix)
	if !ok {
		return nil, "", ErrCursorShape
	}
	store, gh := s, ""
	i := strings.LastIndexByte(rest, '_')
	if last := rest[i+1:]; strings.HasPrefix(last, feedPrefix) {
		gh = last[len(feedPrefix):]
		if !ValidFeedID(gh) || i == 0 {
			// "e1__gh.<id>": an empty store's part before the joint.
			return nil, "", ErrCursorShape
		}
		store = cursorPrefix
		if i > 0 {
			store += rest[:i]
		}
	}
	c, err := parseStoreCursor(store)
	if err != nil {
		return nil, "", err
	}
	return c, gh, nil
}

// WithGitHub is the store's cursor with the GitHub part of the name gh ("" leaves cursor
// as it is). cursor has no GitHub part of its own ("" is the cursor of no store).
func WithGitHub(cursor, gh string) string {
	if gh == "" {
		return cursor
	}
	if cursor == "" || cursor == cursorPrefix {
		return cursorPrefix + feedPrefix + gh
	}
	return cursor + "_" + feedPrefix + gh
}

// ParseCursor is the cursor s, or ErrCursorShape: at most 8 KiB of [a-z0-9._] only, each
// key 8 and each epoch 12 hexadecimal digits, each seq a decimal of 0 to 2^63-1 without
// leading zeros, no key twice. Nothing in it names a path or a repository. A GitHub part
// (ParseFeedCursor) is taken and left out: the store's events never use it.
func ParseCursor(s string) (Cursor, error) {
	c, _, err := ParseFeedCursor(s)
	return c, err
}

// parseStoreCursor is ParseCursor of a cursor without a GitHub part.
func parseStoreCursor(s string) (Cursor, error) {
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
