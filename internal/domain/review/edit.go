package review

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// The rewriting of a pull request's title and body after it is opened (#166,
// openspec/changes/archive/2026-12-15-pr-edit design.md 3 章): a proposal (PREdit) is put by an agent or the
// user without sending anything; the user approves it on the confirmation screen.

// PREdit is the proposal of rewriting a published change's pull request (pr_edits, one a
// change). A nil field keeps GitHub's. SeenTitle and SeenBody are TextDigest of the
// copy's (pr_snapshots) title and body the field was made on: "" for a field it does not
// change.
type PREdit struct {
	ChangeID             ChangeID
	Title, Body          *string
	SeenTitle, SeenBody  string
	CreatedBy            actor.Actor // the last to write it
	CreatedAt, UpdatedAt time.Time
}

// CheckWriter is nil when by may replace or discard the proposal e (nil: none): the
// user's (user:*) may not be by an agent, as a reply's draft (design.md 3.1・3.2).
func (e *PREdit) CheckWriter(by actor.Actor) error {
	if e != nil && e.CreatedBy.IsUser() && !by.IsUser() {
		return ErrEditByUser
	}
	return nil
}

// Stale tells, of each field e changes, whether the copy snap has changed since e was
// made on it (design.md 4.2 の 1 on the store's copy): its TextDigest is not e's seen.
// Nothing is stale on a copy whose text was not read.
func (e PREdit) Stale(snap PRSnapshot) (title, body bool) {
	if !snap.TextRead {
		return false, false
	}
	title = e.Title != nil && TextDigest(snap.Title) != e.SeenTitle
	body = e.Body != nil && TextDigest(snap.Body) != e.SeenBody
	return title, body
}

// Empty reports whether e changes nothing (it is deleted then).
func (e PREdit) Empty() bool { return e.Title == nil && e.Body == nil }

// MaxSnapshotTitleBytes is the most bytes of a pull request's title copied (GitHub's are
// at most 256 characters: never reached but by a reading that is not GitHub's).
const MaxSnapshotTitleBytes = 4 * MaxPRTitle

// NormalizeNL makes every "\r\n" "\n" (design.md 4.3): a body edited on GitHub's screen
// has them, and they are the same text. Any other "\r" is left (and is not safe to show).
func NormalizeNL(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

// TextDigest is the SHA-256 (hex) of NormalizeNL(s): what a proposal keeps of the title or
// body it was made on.
func TextDigest(s string) string {
	sum := sha256.Sum256([]byte(NormalizeNL(s)))
	return hex.EncodeToString(sum[:])
}

// markerRE matches anything that reads as yugao's marker of a pull request's body, of any
// token, spaces and case (outbox.StripMarkers).
var markerRE = regexp.MustCompile(`(?is)<!--\s*yugao\s*:\s*op\s*=.*?-->`)

// exactMarkerRE matches only a marker as yugao writes it (outbox.Marker).
var exactMarkerRE = regexp.MustCompile(`<!-- yugao:op=[A-Za-z0-9]{22} -->`)

// StripMarkers takes every marker out of body, once (a marker a body brings is not
// yugao's). CanonBody takes them out until none is left.
func StripMarkers(body string) string { return markerRE.ReplaceAllString(body, "") }

// StripOwnMarkers takes out of body only the markers written as yugao writes them.
func StripOwnMarkers(body string) string { return exactMarkerRE.ReplaceAllString(body, "") }

// OwnMarkers are the markers of body written as yugao writes them, in their order.
func OwnMarkers(body string) []string { return exactMarkerRE.FindAllString(body, -1) }

// CanonBody is a pull request's body as a proposal and the copy are compared and shown
// (design.md 4.4): without anything that reads as a marker (taken out again so that taking
// one out does not make another), without the white space at its end. See CanonBodyOK.
func CanonBody(b string) string {
	s, _ := CanonBodyOK(b)
	return s
}

// maxStripRounds is how many times the markers are taken out again: markers nested
// deeper than this (made to cost time, each round taking out one level) are not read.
const maxStripRounds = 8

// CanonBodyOK is CanonBody and whether the markers came out within maxStripRounds. When
// they did not (ok false: a body made to nest them), every "<" is taken out as well, so
// that nothing reads as a marker; a proposal of such a body is refused (ApplyEdit).
func CanonBodyOK(b string) (string, bool) {
	ok := false
	for range maxStripRounds {
		s := StripMarkers(StripOwnMarkers(b))
		if s == b {
			ok = true
			break
		}
		b = s
	}
	if !ok {
		b = strings.ReplaceAll(b, "<", "")
	}
	return strings.TrimRight(b, " \t\r\n"), ok
}

// CopyPRText is GitHub's title and body (raw, as read) as the sync copies them
// (design.md 3.3): NormalizeNL only, not made one line (a seen digest would not match
// GitHub's then); the body cut at MaxImportedBody bytes (cut), the title at
// MaxSnapshotTitleBytes. Text that is not UTF-8 is made so.
func CopyPRText(rawTitle, rawBody string) (title, body string, cut bool) {
	title, _ = cutBytes(NormalizeNL(strings.ToValidUTF8(rawTitle, "�")), MaxSnapshotTitleBytes)
	body, cut = cutBytes(NormalizeNL(strings.ToValidUTF8(rawBody, "�")), MaxImportedBody)
	return title, body, cut
}

// cutBytes cuts s to at most n bytes at the start of a character.
func cutBytes(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n], true
}

var (
	// ErrEditUnsafe is a proposal with characters the confirmation screen cannot show.
	ErrEditUnsafe = i18n.Errorf(tEditUnsafe)
	// ErrEditByUser is an agent replacing or discarding the user's proposal.
	ErrEditByUser = i18n.Errorf(tEditByUser)
	// ErrEditSending is a proposal written while the approved rewrite is being sent.
	ErrEditSending = i18n.Errorf(tEditSending)
	// ErrEditNotRead is a proposal on a pull request whose title and body are not copied yet.
	ErrEditNotRead = i18n.Errorf(tEditNotRead)
	// ErrEditTooLong is a body proposed on a pull request whose body was cut when copied.
	ErrEditTooLong = i18n.Errorf(tEditTooLong)
)

// CheckEditable is nil when c's pull request's title and body may be rewritten: a
// published change of one's own.
func (c *Change) CheckEditable() error {
	switch {
	case c.IsTheirs():
		return ErrTheirs
	case c.State == StateOpen:
		return ErrNotPublished
	case c.State == StatePublished:
		return nil
	}
	return ErrChangeClosed
}

// ApplyEdit is the proposal cur (nil: none) with the fields given (title, body; nil keeps
// cur's) written by by on the copy snap at now (design.md 3.1). A body is NormalizeNL'd,
// then CanonBody'd (the markers taken out), then checked; a title is checked as it is. A
// field the same as the copy's (CanonBody for the body) is nil: it changes nothing. safe
// is termsafe.Safe (the domain does not import it): a field it refuses is ErrEditUnsafe.
// An agent may not replace the user's proposal (ErrEditByUser): for the use only, not a
// guard (design.md 7 章: the writer is shown, never trusted).
func ApplyEdit(cur *PREdit, title, body *string, by actor.Actor, snap PRSnapshot, now time.Time,
	safe func(string) bool) (PREdit, error) {
	if err := cur.CheckWriter(by); err != nil {
		return PREdit{}, err
	}
	if !snap.TextRead {
		return PREdit{}, ErrEditNotRead
	}
	if body != nil && snap.BodyCut {
		return PREdit{}, ErrEditTooLong
	}
	out := PREdit{ChangeID: snap.ChangeID, CreatedAt: now}
	if cur != nil {
		out = *cur
		out.ChangeID = snap.ChangeID
	}
	out.CreatedBy, out.UpdatedAt = by, now
	if title != nil {
		t := *title
		if err := ValidateTitle(t); err != nil {
			return PREdit{}, err
		}
		if safe == nil || !safe(t) {
			return PREdit{}, ErrEditUnsafe
		}
		out.Title, out.SeenTitle = nil, ""
		if t != snap.Title {
			out.Title, out.SeenTitle = &t, TextDigest(snap.Title)
		}
	}
	if body != nil {
		b, canon := CanonBodyOK(NormalizeNL(*body))
		if err := ValidateDescription(b); err != nil {
			return PREdit{}, err
		}
		if !canon || safe == nil || !safe(b) {
			return PREdit{}, ErrEditUnsafe
		}
		out.Body, out.SeenBody = nil, ""
		if b != CanonBody(snap.Body) {
			out.Body, out.SeenBody = &b, TextDigest(snap.Body)
		}
	}
	return out, nil
}
