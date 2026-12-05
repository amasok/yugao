package review

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
)

// On another person's pull request, 返事あり is only the viewer's threads someone answered,
// and 新しい push a viewer's thread made on another commit than the head
// (openspec/changes/archive/2026-12-06-review-others design-review.md 4.1).
func TestAwaitingOfTheirs(t *testing.T) {
	theirs := Change{ID: "chg_1", Role: RoleTheirs}
	mine := Change{ID: "chg_2", Role: RoleMine}
	th := ghThread()
	viewersAnswered := []Comment{ghc("me", 0, nil), ghc("octocat", 1, nil)}
	othersAnswered := []Comment{ghc("alice", 0, nil), ghc("octocat", 1, nil)}
	if !AwaitingOf(theirs, th, viewersAnswered, "me") {
		t.Error("the viewer's thread answered is not awaiting")
	}
	if AwaitingOf(theirs, th, othersAnswered, "me") {
		t.Error("alice's thread is awaiting on another's pull request")
	}
	if !AwaitingOf(mine, th, othersAnswered, "me") {
		t.Error("one's own pull request changed")
	}
	if AwaitingOf(theirs, th, []Comment{ghc("me", 0, nil)}, "me") {
		t.Error("the viewer's last word is awaiting")
	}
	conv := th
	conv.GH.Subject = SubjectConversation
	if AwaitingOf(theirs, conv, viewersAnswered, "me") {
		t.Error("the conversation is awaiting")
	}
}

func TestNewPushSince(t *testing.T) {
	first, head := strings.Repeat("a", 40), strings.Repeat("b", 40)
	th := ghThread()
	th.Anchor = &anchor.Anchor{Path: "b.go", Side: anchor.Right, StartLine: 1, Line: 1, CommitOID: first}
	cms := []Comment{ghc("me", 0, nil), ghc("octocat", 1, nil)}
	if !NewPushSince(th, cms, "me", head) {
		t.Error("a push after the viewer's thread is not seen")
	}
	if NewPushSince(th, cms, "me", first) {
		t.Error("no push is a new push")
	}
	if NewPushSince(th, []Comment{ghc("alice", 0, nil)}, "me", head) {
		t.Error("alice's thread is marked")
	}
	resolved := th
	resolved.State = ThreadResolved
	if NewPushSince(resolved, cms, "me", head) {
		t.Error("a resolved thread is marked")
	}
	noCommit := th
	noCommit.Anchor = &anchor.Anchor{Path: "b.go", Side: anchor.Right, StartLine: 1, Line: 1}
	if NewPushSince(noCommit, cms, "me", head) {
		t.Error("a thread without its commit is marked")
	}
}
