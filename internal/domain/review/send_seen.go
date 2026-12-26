package review

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// What the user has seen of what is to be sent to GitHub (openspec/changes/archive/2026-12-26-send-all
// design-approve.md 1 章): one record a thing (send_seen), of the digest of its content
// (SeenDigest), signed with a key of its own (SeenMessage). What a screen shows and what an
// approval sends both go through SendItem and SeenDigest, so that a record stands only for
// the very content that was shown. The store is not trusted: a record whose signature does
// not check out, or of another content, is no record.

// SendItemName names one thing to send of a change: a constant below, or a thread's or an
// artifact's (ThreadItemName, ArtifactItemName).
type SendItemName string

const (
	SendPush     SendItemName = "push"      // the commits pushed
	SendPushRuns SendItemName = "push-runs" // what runs on this computer on the push
	SendPublish  SendItemName = "publish"   // the pull request made: its branches, title and body
	SendEdit     SendItemName = "edit"      // the rewrite of the pull request's title and body
	SendReview   SendItemName = "review"    // the body of the review of another person's pull request
	SendVerdict  SendItemName = "verdict"   // that review's kind, as the agent proposes it

	threadItemPrefix   = "thread:"
	artifactItemPrefix = "artifact:"
)

// ThreadItemName names the reply or the line comment of thread id.
func ThreadItemName(id ThreadID) SendItemName { return SendItemName(threadItemPrefix + string(id)) }

// ArtifactItemName names the artifact named name.
func ArtifactItemName(name string) SendItemName { return SendItemName(artifactItemPrefix + name) }

// Thread is the thread n names (false when it names none).
func (n SendItemName) Thread() (ThreadID, bool) {
	s, ok := strings.CutPrefix(string(n), threadItemPrefix)
	if !ok {
		return "", false
	}
	id, err := ParseThreadID(s)
	return id, err == nil
}

// Artifact is the name of the artifact n names (false when it names none).
func (n SendItemName) Artifact() (string, bool) {
	s, ok := strings.CutPrefix(string(n), artifactItemPrefix)
	return s, ok && s != ""
}

// SendItem is one thing to send with the content the user is to see: made by the Seen…Item
// functions only, one for each kind, so that a field is not left out by who makes it.
type SendItem struct {
	name   SendItemName
	fields []string
}

// Name is the item's name.
func (i SendItem) Name() SendItemName { return i.name }

// SeenPushItem is the push of branch of repo ("owner/name") to oid, its diff shown from the
// commit from: GitHub's now or, before the pull request, the base's.
func SeenPushItem(repo, branch, from, oid string) SendItem {
	return SendItem{SendPush, []string{strings.ToLower(repo), branch, from, oid}}
}

// SeenPushRunsItem is what runs on the push, by its digest (outbox.PushRunsDigest).
func SeenPushRunsItem(digest string) SendItem {
	return SendItem{SendPushRuns, []string{digest}}
}

// SeenPublishItem is the pull request made on repo from head into base.
func SeenPublishItem(repo, base, head, title, body string) SendItem {
	return SendItem{SendPublish, []string{strings.ToLower(repo), base, head, title, body}}
}

// SeenChange is a field a rewrite changes, from GitHub's to what is sent.
type SeenChange struct{ Before, After string }

// SeenEditItem is the rewrite of pull request prNodeID: title and body, each nil when it is
// not changed.
func SeenEditItem(prNodeID string, title, body *SeenChange) SendItem {
	f := []string{prNodeID}
	for _, c := range []*SeenChange{title, body} {
		if c == nil {
			f = append(f, "", "", "")
			continue
		}
		f = append(f, "set", c.Before, c.After)
	}
	return SendItem{SendEdit, f}
}

// SeenReplyItem is body, the reply to thread id, GitHub's threadNodeID. The links of the
// fix commits yugao adds are no part of it.
func SeenReplyItem(id ThreadID, threadNodeID, body string) SendItem {
	return SendItem{ThreadItemName(id), []string{"thread", threadNodeID, body}}
}

// SeenCommentItem is body, a comment on the conversation (thread id) of one's own pull
// request prNodeID.
func SeenCommentItem(id ThreadID, prNodeID, body string) SendItem {
	return SendItem{ThreadItemName(id), []string{"conversation", prNodeID, body}}
}

// SeenLineItem is body, a comment on the lines start to line of side of path in pull request
// prNodeID (thread id). A start of 0 is line.
func SeenLineItem(id ThreadID, prNodeID, path, side string, start, line int, body string) SendItem {
	if start == 0 {
		start = line
	}
	return SendItem{ThreadItemName(id), []string{"line", prNodeID, path, side, strconv.Itoa(start), strconv.Itoa(line), body}}
}

// SeenReviewItem is body, the body of the review of another person's pull request prNodeID.
func SeenReviewItem(prNodeID, body string) SendItem {
	return SendItem{SendReview, []string{prNodeID, body}}
}

// SeenVerdictItem is the agent's proposal p of how to review pull request prNodeID.
func SeenVerdictItem(prNodeID string, p ReviewProposal) SendItem {
	return SendItem{SendVerdict, []string{prNodeID, p.Event, p.SendMode, p.Reason}}
}

// SeenArtifactItem is the artifact named name put on pull request prNodeID with body, in the
// place of GitHub's number whose body's SHA-256 is sha (0 and "": none is there). The commit
// it is bound to is no part of it.
func SeenArtifactItem(prNodeID, name, body string, number int, sha string) SendItem {
	return SendItem{ArtifactItemName(name), []string{prNodeID, name, body, strconv.Itoa(number), sha}}
}

// SeenDigest is the SHA-256 (hex) of i's name and content, each field with its length.
func SeenDigest(i SendItem) string {
	sum := sha256.Sum256(framed("yugao-seen-digest-v1", append([]string{string(i.name)}, i.fields...)...))
	return hex.EncodeToString(sum[:])
}

// SendSeen is a record that the user saw item, of the content digest is of.
type SendSeen struct {
	ChangeID ChangeID
	Item     SendItemName
	Digest   string
	SeenAt   time.Time // shown only: not signed
	MAC      string
}

// SeenV1 begins the message of a record's signature: no other thing yugao signs begins so.
const SeenV1 = "yugao-seen-v1"

// SeenMessage is what the signature of s, a record of repo ("owner/name") is made over: each
// field with its length, so that none can take a part of the next.
func SeenMessage(repo string, s SendSeen) []byte {
	return framed(SeenV1, strings.ToLower(repo), string(s.ChangeID), string(s.Item), s.Digest)
}

// framed is head and a NUL, then each of fields after its length (8 bytes).
func framed(head string, fields ...string) []byte {
	b := append([]byte(head), 0)
	for _, f := range fields {
		b = binary.BigEndian.AppendUint64(b, uint64(len(f)))
		b = append(b, f...)
	}
	return b
}
