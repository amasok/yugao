package review

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// The proposal of linking a change to the user's own pull request (#169,
// openspec/changes/archive/2026-12-15-link-own-pr design.md 2・3・4 章): an agent that is asked to review the
// user's own pull request (start_review {pr}) puts it; nothing is linked until the user
// approves it on the confirmation screen link_pr, made from GitHub read again. The row is
// not trusted (it can be written from the sandbox): it only says which pull request to
// read.

// LinkProposal is a row of link_proposals (one a change). Approved* and Fingerprint are
// empty while it is not approved; after it is approved the row stays as the record.
type LinkProposal struct {
	ChangeID   ChangeID
	Repo       string // owner/name, as GitHub gave it
	Number     int
	NodeID     string
	HeadBranch string
	BaseBranch string
	HeadOID    string // the head's oid when it was proposed
	Author     string // the pull request's author's login (shown only)
	Title      string // the pull request's title (shown only, not trusted)
	ProposedBy actor.Actor
	ProposedAt time.Time
	// ApprovalID, ApprovedBy, ApprovedAt and Fingerprint are all set or all empty.
	ApprovalID  string
	ApprovedBy  actor.Actor
	ApprovedAt  time.Time
	Fingerprint string
}

// Approved reports whether the proposal was approved.
func (p LinkProposal) Approved() bool { return p.ApprovedBy != "" }

// Live reports whether p is a proposal waiting for the user's approval on c (its change):
// c is open and p is not approved. The one place this is decided (design.md 2 章): a
// proposal of a closed or published change, or an approved one, is a record only.
func (p LinkProposal) Live(c Change) bool {
	return !p.Approved() && c.ID == p.ChangeID && c.State == StateOpen
}

// LinkProposalIn is what a proposal is made of: GitHub's reading of the pull request and
// who proposes it when.
type LinkProposalIn struct {
	Repo       string
	Number     int
	NodeID     string
	HeadBranch string
	BaseBranch string
	HeadOID    string
	Author     string
	Title      string
	By         actor.Actor
	At         time.Time
}

// NewLinkProposal checks the form of in (design.md 3.2, before any value is given to git)
// and makes the proposal of change id: the writer may propose a link (an agent), the
// repository is owner/name, the number in range, the node id, branches, oid and author's
// login of their forms. The title is cut to MaxPRTitle characters (made valid UTF-8 and
// one line); its characters are made safe when shown (the store's driver).
func NewLinkProposal(id ChangeID, in LinkProposalIn) (LinkProposal, error) {
	if err := actor.Check(in.By, actor.OpProposeLink); err != nil {
		return LinkProposal{}, err
	}
	if !ValidID(PrefixChange, string(id)) || !ValidRepoName(in.Repo) || !ValidPRNumber(in.Number) ||
		!ValidNodeID(in.NodeID) || !ValidRef(in.HeadBranch) || !ValidRef(in.BaseBranch) ||
		!ValidOID(in.HeadOID) || !ValidLogin(in.Author) || in.At.IsZero() {
		return LinkProposal{}, ErrLinkBadValue
	}
	return LinkProposal{
		ChangeID: id, Repo: in.Repo, Number: in.Number, NodeID: in.NodeID,
		HeadBranch: in.HeadBranch, BaseBranch: in.BaseBranch, HeadOID: in.HeadOID,
		Author: in.Author, Title: CutLinkTitle(in.Title), ProposedBy: in.By, ProposedAt: in.At,
	}, nil
}

// CutLinkTitle is a pull request's title as a proposal keeps it: valid UTF-8, line breaks
// and tabs made spaces, at most MaxPRTitle characters.
func CutLinkTitle(s string) string {
	s = strings.ToValidUTF8(s, "�")
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		return r
	}, s)
	if utf8.RuneCountInString(s) > MaxPRTitle {
		s = string([]rune(s)[:MaxPRTitle])
	}
	return s
}

// maxRef is the most bytes of a branch's name (internal/github's).
const maxRef = 255

// ValidRef reports whether s is a branch's name of the form yugao gives git: 1-255 bytes of
// valid UTF-8, not starting with '-' or '/', not "@", no "..", "@{", "//", no part starting
// with '.' or ending with ".lock", none of space ~ ^ : ? * [ \, not ending with '/' or '.',
// and no character a terminal would not show as it is (hiddenRefRune). It is never wider
// than internal/github's ValidRef (whose characters are termsafe's): a name it keeps reads
// back from the store as written. A reader that gives the domain a branch checks it with
// this too (ghsync), so the narrower rule here is the one that holds.
func ValidRef(s string) bool {
	if s == "" || len(s) > maxRef || s[0] == '-' || s == "@" || !utf8.ValidString(s) ||
		strings.Contains(s, "..") || strings.Contains(s, "@{") || strings.Contains(s, "//") ||
		strings.HasSuffix(s, "/") || strings.HasSuffix(s, ".") || strings.HasPrefix(s, "/") {
		return false
	}
	for _, r := range s {
		if r <= ' ' || r == 0x7f || strings.ContainsRune("~^:?*[\\", r) || hiddenRefRune(r) {
			return false
		}
	}
	for _, part := range strings.Split(s, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

// hiddenRefRune: a character not kept in a branch's name: the controls (C0, DEL, C1), the
// format characters (direction marks, zero width ones, ZWJ and ZWNJ too), the line and
// paragraph separators, every variation selector, the tags and the blocks around them, the
// Hangul fillers, the combining grapheme joiner, the Khmer inherent vowels, the Mongolian
// selectors, the specials (U+FFF0-FFFF, U+FFFD included), the private use areas and the
// noncharacters. A superset of what internal/termsafe drops (its hiddenRune and controls).
func hiddenRefRune(r rune) bool {
	switch {
	case r < 0xa0:
		return r < 0x20 || r >= 0x7f // ASCII's visible characters and space are the caller's
	case unicode.IsControl(r), unicode.Is(unicode.Cf, r), unicode.Is(unicode.Co, r):
	case r == 0x2028 || r == 0x2029:
	case r >= 0xfe00 && r <= 0xfe0f, r >= 0xe0000 && r <= 0xe0fff: // selectors, tags and around them
	case r >= 0x180b && r <= 0x180f:
	case r == 0x115f || r == 0x1160 || r == 0x3164 || r == 0xffa0:
	case r == 0x034f, r == 0x17b4 || r == 0x17b5:
	case r >= 0x2060 && r <= 0x206f: // the invisible operators' block, unassigned ones too
	case r >= 0xfff0 && r <= 0xffff:
	case r >= 0xfdd0 && r <= 0xfdef, r&0xfffe == 0xfffe: // noncharacters
	default:
		return false
	}
	return true
}

// LinkRead is one reading of a pull request for the confirmation screen link_pr
// (design.md 4.1): every value checked for its form by the reader (internal/github), the
// title cut and made safe.
type LinkRead struct {
	ViewerID        string
	ViewerLogin     string
	Repo            string // the repository's nameWithOwner
	Number          int
	NodeID          string
	State           string // OPEN, CLOSED or MERGED
	Title           string
	HeadBranch      string
	BaseBranch      string
	HeadOID         string
	CrossRepository bool
	ViewerDidAuthor bool
	AuthorLogin     string // "" when not of a login's form (a deleted account)
	Commits         int
	BaseOID         string // the base branch's head now ("" when GitHub gave none): only what is fetched, not shown
	// DefaultBranch is the repository's default branch now ("" when not read, or not of a
	// branch's form): which bases may be taken in with no one asked (#419).
	DefaultBranch string
}

// Seen is what the user sees of r on change id: the values of the fingerprint.
func (r LinkRead) Seen(id ChangeID) LinkSeen {
	return LinkSeen{
		Repo: r.Repo, Number: r.Number, NodeID: r.NodeID, HeadBranch: r.HeadBranch,
		BaseBranch: r.BaseBranch, HeadOID: r.HeadOID, ViewerDidAuthor: r.ViewerDidAuthor,
		ViewerID: r.ViewerID, ChangeID: id,
	}
}

// LinkSeen are the values a link_pr approval is made on (design.md 4.3): from GitHub's
// reading and the change in the store, never from the proposal's row.
type LinkSeen struct {
	Repo            string
	Number          int
	NodeID          string
	HeadBranch      string
	BaseBranch      string
	HeadOID         string
	ViewerDidAuthor bool
	ViewerID        string
	ChangeID        ChangeID
}

// linkFingerprintTag is the fixed first value of the fingerprint.
const linkFingerprintTag = "yugao-link-pr/v1"

// LinkFingerprint is the SHA-256 (hex, 64 characters) of the JSON array
// ["yugao-link-pr/v1", repo in lower case, number, node id, head, base, head's oid,
// viewerDidAuthor, viewer's id, change's id] (design.md 4.3).
func LinkFingerprint(s LinkSeen) string {
	b, err := json.Marshal([]any{
		linkFingerprintTag, strings.ToLower(s.Repo), s.Number, s.NodeID, s.HeadBranch,
		s.BaseBranch, s.HeadOID, s.ViewerDidAuthor, s.ViewerID, string(s.ChangeID),
	})
	if err != nil { // strings, an int and a bool always marshal
		panic(err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// ValidFingerprint reports whether s is of a fingerprint's form (64 lower hex).
func ValidFingerprint(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
			return false
		}
	}
	return true
}

// Why a link proposal is not made, opened or approved (design.md 3.2・3.3・4.2).
var (
	// ErrLinkBadValue is a reading of the pull request whose values are not of their form.
	ErrLinkBadValue = i18n.Errorf(tLinkBadValue)
	// ErrLinkFork is a pull request from a fork (or a fork that is gone), or of another
	// repository than the registered one.
	ErrLinkFork = i18n.Errorf(tLinkFork)
	// ErrLinkSameBranch is a pull request whose head and base are the same branch.
	ErrLinkSameBranch = i18n.Errorf(tLinkSameBranch)
	// ErrLinkNotYours is a pull request whose author is not the token's account.
	ErrLinkNotYours = i18n.Errorf(tLinkNotYours)
	// ErrLinkPRChanged is a pull request that is not as it was proposed (node id, head or
	// base).
	ErrLinkPRChanged = i18n.Errorf(tLinkPRChanged)
	// ErrLinkAwaiting is a change whose link proposal waits for the user's approval:
	// sync_reviews and publishing are refused until then.
	ErrLinkAwaiting = i18n.Errorf(tLinkAwaiting)
	// ErrLinkProposedElsewhere is a pull request (or a head) another change's live
	// proposal points at.
	ErrLinkProposedElsewhere = i18n.Errorf(tLinkProposedElsewhere)
	// ErrLinkHeadLinked is a head whose change is already linked to a pull request.
	ErrLinkHeadLinked = i18n.Errorf(tLinkHeadLinked)
	// ErrLinkBaseDiffers is a head whose open change has another base than the pull
	// request's (LinkBaseDiffers says which).
	ErrLinkBaseDiffers = i18n.Errorf(tLinkBaseDiffers)
	// ErrLinkCannotStart is a pull request whose head a change cannot be made of
	// (LinkCannotStart says why).
	ErrLinkCannotStart = i18n.Errorf(tLinkCannotStart)
	// ErrNoLinkProposal is a change with no live link proposal.
	ErrNoLinkProposal = i18n.Errorf(tNoLinkProposal)
)

// LinkBaseDiffers is ErrLinkBaseDiffers with the change's base and the pull request's
// (branch names of ValidRef's form).
func LinkBaseDiffers(changeBase, prBase string) error {
	return i18n.Errorf(tLinkBaseDiffersAt, ErrLinkBaseDiffers, changeBase, prBase)
}

// LinkCannotStart is ErrLinkCannotStart of pull request number's head (a branch name of
// ValidRef's form), wrapping why (errors.Is sees both).
func LinkCannotStart(number int, head string, why error) error {
	return i18n.Errorf(tLinkCannotStartAt, ErrLinkCannotStart, number, head, why)
}
