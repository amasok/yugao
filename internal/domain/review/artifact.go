package review

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The artifacts of a pull request (openspec/changes/archive/2026-12-25-pr-artifacts design.md 3 章): documents
// GitHub keeps beside a pull request, written by anyone who may write to it. yugao copies
// them with the sync and shows an agent only its user's own and those the user handed.

// The bounds of what is copied (design.md 7 章).
const (
	MaxArtifacts       = 50    // of one pull request
	MaxArtifactBody    = 65536 // bytes of a body kept; a longer one is cut
	MaxArtifactName    = 231   // characters, GitHub's bound
	ArtifactMarkdown   = "generic"
	ArtifactHTML       = "embedded_html"
	ArtifactOther      = "other" // a type yugao does not know: shown as its source only
	artifactNumberMax  = 1_000_000_000
	artifactAutoGapMin = 5
)

// ArtifactAutoGap is how long the TUI's own syncs leave between two readings of a pull
// request's artifacts (design.md 2 章).
const ArtifactAutoGap = artifactAutoGapMin * time.Minute

// ArtifactOutcome is how the last reading of a pull request's artifacts ended (design.md 6 章).
type ArtifactOutcome string

const (
	ArtifactsOK      ArtifactOutcome = "ok"
	ArtifactsRefused ArtifactOutcome = "refused" // 404 or 403: the preview is off, no permission, or no such endpoint
	ArtifactsChanged ArtifactOutcome = "changed" // the answer is not of the form yugao knows
	ArtifactsFailed  ArtifactOutcome = "failed"  // another status, the network, the time, too many pages
)

// ValidArtifactOutcome reports whether o is one of the four.
func ValidArtifactOutcome(o ArtifactOutcome) bool {
	return o == ArtifactsOK || o == ArtifactsRefused || o == ArtifactsChanged || o == ArtifactsFailed
}

// Artifact is one artifact as copied.
type Artifact struct {
	ChangeID ChangeID
	GHID     int64 // GitHub's id
	Number   int   // its number in the pull request
	Name     string
	Type     string // ArtifactMarkdown, ArtifactHTML or ArtifactOther
	// Body is at most MaxArtifactBody bytes; BodyBytes is the length before the cut, and
	// BodySHA the SHA-256 of the whole body as GitHub gave it.
	Body      string
	BodyBytes int
	BodySHA   string
	// BodyExact: Body is, byte for byte, GitHub's body (not cut, nothing dropped for the
	// terminal).
	BodyExact  bool
	Creator    string // a login, or "ghost"
	CreatorID  int64
	Updater    string // "" when GitHub named nobody
	UpdaterID  int64  // 0 when GitHub named nobody
	CommitOID  string // "": bound to no commit
	CreatedAt  time.Time
	UpdatedAt  time.Time
	HandedMark string // HandMark as it was when the user handed it to the agent ("": not handed)
	HandedAt   time.Time
}

// ArtifactsRead is one reading of a pull request's artifacts. Items are those of their
// form, at most MaxArtifacts, without ChangeID and the handing.
type ArtifactsRead struct {
	Outcome ArtifactOutcome
	HTTP    int    // the status GitHub refused with (0: none)
	Reason  string // why it failed, terminal-safe and cut ("" otherwise)
	Items   []Artifact
	Skipped int  // those not copied for not being of their form
	More    bool // there are more on GitHub than were read
	// Kept are the ids of those on GitHub that were not copied (not of their form): the
	// copies made of them before stay. Unknown counts those not copied whose id could not
	// be read: with any, the reading cannot tell which copy is gone.
	Kept    []int64
	Unknown int
	// Paged: the reading took more than one page. One deleted on GitHub between two pages
	// moves the rest, so one may have been passed over: a copy is gone only when two
	// readings in a row did not have it.
	Paged bool
}

// ArtifactReadState is the last reading of a change's artifacts, as kept.
type ArtifactReadState struct {
	ChangeID ChangeID
	ReadAt   time.Time
	// OKAt is when a reading last succeeded: the time of the copies (zero: never).
	OKAt    time.Time
	Outcome ArtifactOutcome
	HTTP    int
	Reason  string
	Skipped int
	More    bool
	// ViewerID is the database id of the account the reading was made with (0: not known,
	// and nothing is then the viewer's own).
	ViewerID int64
}

// ArtifactTarget is a pull request as the confirmation screen of putting an artifact reads
// it on GitHub (openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 4 章), with every artifact the
// viewer made on it.
type ArtifactTarget struct {
	Found           bool // the pull request
	NodeID          string
	State           string // PROpen, PRClosed or PRMerged, or another word
	HeadOID         string // "" when not of its form
	CrossRepository bool   // of a fork
	AuthorIsViewer  bool
	ViewerID        string // GraphQL's node id
	ViewerLogin     string
	ViewerDBID      int64 // the REST API's id (0: not known)
	// Mine are the artifacts whose creator is the viewer, whoever changed them last, as the
	// sync would copy them (Body is whole only with BodyExact, but its "\r\n" line ends are
	// made "\n").
	Mine   []Artifact
	ReadAt time.Time // GitHub's time
}

// Complete reports whether the reading saw every artifact of the pull request: only then
// is one that was in neither Items nor Kept gone from GitHub.
func (r ArtifactsRead) Complete() bool {
	return r.Outcome == ArtifactsOK && !r.More && r.Unknown == 0
}

// ValidArtifactName reports whether s is an artifact's name of GitHub's form: 1 to
// MaxArtifactName characters, each a letter, a digit, a combining mark, a space, '.', '-'
// or '_', the first a letter or a digit. Upper and lower case are different names.
func ValidArtifactName(s string) bool {
	if s == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > MaxArtifactName {
		return false
	}
	for i, r := range s {
		alnum := unicode.IsLetter(r) || unicode.IsDigit(r)
		if i == 0 && !alnum {
			return false
		}
		if !alnum && !unicode.IsMark(r) && r != ' ' && r != '.' && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

// ArtifactTypeOf is t when yugao knows it, else ArtifactOther.
func ArtifactTypeOf(t string) string {
	if t == ArtifactMarkdown || t == ArtifactHTML {
		return t
	}
	return ArtifactOther
}

// ValidArtifactNumber reports whether n can be an artifact's number.
func ValidArtifactNumber(n int) bool { return n >= 1 && n <= artifactNumberMax }

// ValidArtifactCommit reports whether s is what GitHub binds an artifact to: 40 or 64
// hexadecimal digits in lower case. GitHub does not check that such a commit exists.
func ValidArtifactCommit(s string) bool { return ValidOID(s) }

// CutArtifactBody is body cut at MaxArtifactBody bytes (on a character), and whether it
// was cut.
func CutArtifactBody(body string) (string, bool) { return cutBytes(body, MaxArtifactBody) }

// ArtifactBodySHA is the SHA-256 of a whole body, in hexadecimal.
func ArtifactBodySHA(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

// BodyTruncated reports whether the body kept is a cut one.
func (a Artifact) BodyTruncated() bool { return a.BodyBytes > MaxArtifactBody }

// OnHead reports whether a is bound to head, the pull request's head as last read.
func (a Artifact) OnHead(head string) bool { return a.CommitOID != "" && a.CommitOID == head }

// Mine reports whether a is the viewer's own: the viewer made it, and either the viewer
// changed it last or nobody changed it (GitHub names no one and the two times are the
// same). viewer is the database id of the account (0: not known, nothing is its own). One
// the viewer made and someone else changed is not: its text is another person's.
func (a Artifact) Mine(viewer int64) bool {
	if viewer <= 0 || a.CreatorID != viewer {
		return false
	}
	if a.UpdaterID != 0 || a.Updater != "" {
		return a.UpdaterID == viewer
	}
	return !a.CreatedAt.IsZero() && a.CreatedAt.Equal(a.UpdatedAt)
}

// HandMark is what handing a to the agent records: the SHA-256 of its name, type and
// body's SHA-256. It changes when any of the three does.
func (a Artifact) HandMark() string {
	sum := sha256.Sum256([]byte(strings.Join([]string{"yugao artifact v1", a.Name, a.Type, a.BodySHA}, "\x00")))
	return hex.EncodeToString(sum[:])
}

// Handed reports whether the user handed a to the agent as it is now.
func (a Artifact) Handed() bool { return a.HandedMark != "" && a.HandedMark == a.HandMark() }

// HandedStale reports whether a was handed and its name, type or body changed since: the
// agent sees neither the old nor the new until the user hands it again.
func (a Artifact) HandedStale() bool { return a.HandedMark != "" && a.HandedMark != a.HandMark() }

// AgentSees reports whether an agent may read a's name and body: the viewer's own, or one
// handed as it is now (design.md 5 章).
func (a Artifact) AgentSees(viewer int64) bool { return a.Mine(viewer) || a.Handed() }
