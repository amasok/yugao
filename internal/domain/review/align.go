package review

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

// Taking the base GitHub changed a pull request to as the change's (#367,
// openspec/changes/archive/2026-12-25-stacked-prs design-base.md 4 章): what the user's approval is made on.

// AlignSeen are the values an approval of aligning the base is made on (design-base.md 4
// 章の 3): the pull request as GitHub was read again, the change in the store, and who
// approves.
type AlignSeen struct {
	Repo     string // owner/name, the registered one
	ChangeID ChangeID
	Number   int
	NodeID   string
	// HeadBranch is the head's name (of another person's pull request: as shown only).
	HeadBranch string
	// LocalOID is the head the change is read at here (one's own: the branch's; another
	// person's: the head fetched), GitHubOID the pull request's head on GitHub.
	LocalOID  string
	GitHubOID string
	// From is the base the change records, To the base GitHub has now.
	From, To string
	// ViewerID is who approves: GitHub's id of the token's user.
	ViewerID string
}

// alignFingerprintTag is the fixed first value of the fingerprint.
const alignFingerprintTag = "yugao-align-base/v1"

// AlignFingerprint is the SHA-256 (hex, 64 characters) of the JSON array
// ["yugao-align-base/v1", repo in lower case, change's id, number, node id, head, the head's
// oid here, the head's oid on GitHub, the base recorded, GitHub's base, viewer's id].
func AlignFingerprint(s AlignSeen) string {
	b, err := json.Marshal([]any{
		alignFingerprintTag, strings.ToLower(s.Repo), string(s.ChangeID), s.Number, s.NodeID, s.HeadBranch,
		s.LocalOID, s.GitHubOID, s.From, s.To, s.ViewerID,
	})
	if err != nil { // strings and an int always marshal
		panic(err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
