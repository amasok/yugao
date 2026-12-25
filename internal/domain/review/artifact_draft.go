package review

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// The artifacts a change proposes to put on its own pull request (#387, openspec/changes/archive/
// 2026-12-25-pr-artifacts design-write.md 3 章): a name and a Markdown body kept beside the change,
// one for a name. Nothing of one reaches GitHub before the user approves it on its
// confirmation screen; an agent only puts one.

// The bounds of the proposals (design-write.md 3.2).
const (
	MaxArtifactDrafts    = 10    // of one change
	MaxArtifactDraftName = 200   // bytes: narrower than GitHub's 231 characters
	MaxArtifactDraftBody = 65536 // bytes: what GitHub takes of a comment (outbox.MaxSentBody)
)

var (
	// ErrArtifactDraftName is a proposal's name that is not of the form.
	ErrArtifactDraftName = i18n.Errorf(tArtDraftName, MaxArtifactDraftName)
	// ErrArtifactDraftDigits is a name of digits alone: GitHub reads it as a number.
	ErrArtifactDraftDigits = i18n.Errorf(tArtDraftDigits)
	// ErrArtifactDraftClash is a name that is another proposal's once folded.
	ErrArtifactDraftClash = i18n.Errorf(tArtDraftClash)
	// ErrArtifactDraftEmpty is a body with nothing written in it.
	ErrArtifactDraftEmpty = i18n.Errorf(tArtDraftEmpty)
	// ErrArtifactDraftLong is a body over MaxArtifactDraftBody bytes.
	ErrArtifactDraftLong = i18n.Errorf(tArtDraftLong, MaxArtifactDraftBody)
	// ErrArtifactDraftUnsafe is a body with characters the confirmation screen cannot show.
	ErrArtifactDraftUnsafe = i18n.Errorf(tArtDraftUnsafe)
	// ErrArtifactDraftMany is one more proposal than a change keeps.
	ErrArtifactDraftMany = i18n.Errorf(tArtDraftMany, MaxArtifactDrafts)
	// ErrArtifactDraftByUser is an agent replacing or withdrawing the user's proposal.
	ErrArtifactDraftByUser = i18n.Errorf(tArtDraftByUser)
	// ErrNoArtifactDraft is a proposal that is not there.
	ErrNoArtifactDraft = i18n.Errorf(tNoArtDraft)
	// ErrArtifactDraftMoved is a proposal that is no longer the one the user's screen
	// showed: nothing is written, and the user looks again.
	ErrArtifactDraftMoved = i18n.Errorf(tArtDraftMoved)
	// ErrArtifactRedraftInexact is a proposal started from a copy that is not GitHub's body
	// byte for byte: writing it back would lose what the copy has not.
	ErrArtifactRedraftInexact = i18n.Errorf(tArtRedraftInexact)
	// ErrArtifactRedraftOthers is a proposal started from an artifact that is not the
	// viewer's own: its text is another person's.
	ErrArtifactRedraftOthers = i18n.Errorf(tArtRedraftOther)
	// ErrArtifactPRNotOpen is a proposal on a pull request that is closed or merged.
	ErrArtifactPRNotOpen = i18n.Errorf(tArtPRNotOpen)
)

// ArtifactDraft is one proposal. SeenNumber and SeenSHA are the number and the body's
// SHA-256 of the viewer's artifact of the same name among the copies when it was written
// (0 and "": none): the confirmation screen opens only when GitHub's is still that one.
type ArtifactDraft struct {
	ChangeID   ChangeID
	Name       string
	Body       string
	ProposedBy actor.Actor // the last to write it: shown, never trusted
	SeenNumber int
	SeenSHA    string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Mark names this very version of the proposal: when it was last written, by whom, and its
// body's SHA-256. The user's screens hand back the one they showed, so that a proposal put
// in its place meanwhile (an agent's) is neither approved, written over nor thrown away
// unseen.
func (d ArtifactDraft) Mark() string {
	sum := sha256.Sum256([]byte(strings.Join([]string{"yugao artifact draft v1", d.Name, d.UpdatedAt.UTC().Format(time.RFC3339Nano),
		string(d.ProposedBy), ArtifactBodySHA(d.Body)}, "\x00")))
	return hex.EncodeToString(sum[:])
}

// ValidArtifactDraftName is nil when s may be a proposal's name (design-write.md 3.2),
// narrower than what GitHub takes: letters, digits, single spaces, '.', '-' and '_', the
// first and the last a letter or a digit, not digits alone, at most MaxArtifactDraftName
// bytes, and nothing safe (termsafe.Safe: the domain does not import it) would change. A
// combining mark is no letter: a name is written with its letters composed. fold is
// FoldArtifactName's (the digits of another form are digits once folded).
func ValidArtifactDraftName(s string, safe func(string) bool, fold func(string) string) error {
	if s == "" || len(s) > MaxArtifactDraftName || !utf8.ValidString(s) || !safe(s) || strings.Contains(s, "  ") {
		return ErrArtifactDraftName
	}
	alnum := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	for _, r := range s {
		if !alnum(r) && r != ' ' && r != '.' && r != '-' && r != '_' {
			return ErrArtifactDraftName
		}
	}
	first, _ := utf8.DecodeRuneInString(s)
	last, _ := utf8.DecodeLastRuneInString(s)
	if !alnum(first) || !alnum(last) {
		return ErrArtifactDraftName
	}
	digits := func(s string) bool { return strings.IndexFunc(s, func(r rune) bool { return !unicode.IsDigit(r) }) < 0 }
	if digits(s) || digits(fold(s)) {
		return ErrArtifactDraftDigits
	}
	return nil
}

// CheckArtifactDraftBody is body as a proposal keeps it (CRLF made LF), or why it may not
// be one: not UTF-8 or nothing but spaces, over MaxArtifactDraftBody bytes, or with a
// character safe would change (what is sent is what the screen showed).
func CheckArtifactDraftBody(body string, safe func(string) bool) (string, error) {
	// The size first: nothing longer is read through.
	if len(body) > 2*MaxArtifactDraftBody {
		return "", ErrArtifactDraftLong
	}
	body = NormalizeNL(body)
	switch {
	case len(body) > MaxArtifactDraftBody:
		return "", ErrArtifactDraftLong
	case !utf8.ValidString(body):
		return "", ErrArtifactDraftUnsafe
	case strings.TrimSpace(body) == "":
		return "", ErrArtifactDraftEmpty
	case !safe(body):
		return "", ErrArtifactDraftUnsafe
	}
	return body, nil
}

// CheckWriter is nil when by may replace or withdraw the proposal d (nil: none): the
// user's (user:*) may not be by an agent, as a rewrite's proposal (PREdit.CheckWriter).
// For the use only, not a guard: the writer is shown, never trusted.
func (d *ArtifactDraft) CheckWriter(by actor.Actor) error {
	if d != nil && d.ProposedBy.IsUser() && !by.IsUser() {
		return ErrArtifactDraftByUser
	}
	return nil
}

// ArtifactBefore is the artifact a proposal named name would replace, among the copies as
// of the reading made with the account viewer: the one of that very name the viewer made,
// whoever changed it last (false: none; with several, the newest number). GitHub's PUT
// replaces by the name and who made it.
func ArtifactBefore(copies []Artifact, name string, viewer int64) (Artifact, bool) {
	var out Artifact
	found := false
	for _, a := range copies {
		if viewer > 0 && a.CreatorID == viewer && a.Name == name && (!found || a.Number > out.Number) {
			out, found = a, true
		}
	}
	return out, found
}

// WriteArtifactDraft is the proposal named name with body, written by by at now on change
// id, whose proposals are cur and whose artifacts as copied are copies (read with the
// account viewer). It takes the place of the one of that name, when by may replace it. A
// name that is not of the form, that folds (fold: FoldArtifactName's) to another
// proposal's, or that is one more than a change keeps, and a body that may not be one,
// are refused.
func WriteArtifactDraft(cur []ArtifactDraft, id ChangeID, name, body string, by actor.Actor, copies []Artifact, viewer int64,
	now time.Time, safe func(string) bool, fold func(string) string) (ArtifactDraft, error) {
	if err := ValidArtifactDraftName(name, safe, fold); err != nil {
		return ArtifactDraft{}, err
	}
	body, err := CheckArtifactDraftBody(body, safe)
	if err != nil {
		return ArtifactDraft{}, err
	}
	out := ArtifactDraft{ChangeID: id, Name: name, CreatedAt: now}
	i := slices.IndexFunc(cur, func(d ArtifactDraft) bool { return d.Name == name })
	switch {
	case i >= 0:
		if err := cur[i].CheckWriter(by); err != nil {
			return ArtifactDraft{}, err
		}
		out.CreatedAt = cur[i].CreatedAt
	case slices.ContainsFunc(cur, func(d ArtifactDraft) bool { return fold(d.Name) == fold(name) }):
		return ArtifactDraft{}, ErrArtifactDraftClash
	case len(cur) >= MaxArtifactDrafts:
		return ArtifactDraft{}, ErrArtifactDraftMany
	}
	out.Body, out.ProposedBy, out.UpdatedAt = body, by, now
	if before, ok := ArtifactBefore(copies, name, viewer); ok {
		out.SeenNumber, out.SeenSHA = before.Number, before.BodySHA
	}
	return out, nil
}

// WithdrawArtifactDraft is nil when by may take away the proposal named name of cur: one
// that is there, and not the user's for an agent.
func WithdrawArtifactDraft(cur []ArtifactDraft, name string, by actor.Actor) error {
	i := slices.IndexFunc(cur, func(d ArtifactDraft) bool { return d.Name == name })
	if i < 0 {
		return ErrNoArtifactDraft
	}
	return cur[i].CheckWriter(by)
}

// RedraftFrom is nil when a proposal may start from a's name and body (design-write.md
// 3.3 の「付け直し」): the viewer's own (nobody else changed it), Markdown, and a copy that is
// GitHub's body byte for byte.
func (a Artifact) RedraftFrom(viewer int64) error {
	switch {
	case !a.Mine(viewer) || a.Type != ArtifactMarkdown:
		return ErrArtifactRedraftOthers
	case !a.BodyExact || a.BodyTruncated():
		return ErrArtifactRedraftInexact
	}
	return nil
}

// CheckArtifactTarget is nil when a proposal of an artifact may be put on c, whose pull
// request was last read as snap (ok false: never): one's own change with its pull request
// opened, not one of a fork, and the pull request open (design-write.md 2 章).
func CheckArtifactTarget(c *Change, snap PRSnapshot, ok bool) error {
	if err := c.CheckEditable(); err != nil {
		return err
	}
	switch {
	case !ok:
		return ErrEditNotRead
	case snap.Author != nil || c.HeadRepo != "":
		return ErrTheirs
	case snap.State != PROpen:
		return ErrArtifactPRNotOpen
	}
	return nil
}
