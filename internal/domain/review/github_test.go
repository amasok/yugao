package review

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
)

// A URL is taken apart and made again from the link's names (openspec/changes/archive/2026-12-04-review-response
// design.md 2.3).
func TestCheckURLs(t *testing.T) {
	for _, tc := range []struct {
		u, want string
	}{
		{"https://github.com/octo/hello/pull/3", "https://github.com/octo/hello/pull/3"},
		{"https://github.com/Octo/HELLO/pull/3", "https://github.com/octo/hello/pull/3"},
		{"https://github.com/octo/hello/pull/4", ""},
		{"https://github.com/octo/hello/pull/03", ""},
		{"https://github.com/octo/hello/pull/3/files", ""},
		{"https://github.com/octo/hello/pull/3?x=1", ""},
		{"https://github.com/octo/hello/pull/3#x", ""},
		{"https://user@github.com/octo/hello/pull/3", ""},
		{"https://github.com:443/octo/hello/pull/3", ""},
		{"https://github.com/octo/%2e%2e/pull/3", ""},
		{"https://github.com/octo/../pull/3", ""},
		{"http://github.com/octo/hello/pull/3", ""},
		{"https://github.com.evil/octo/hello/pull/3", ""},
		{"https://github.com/other/hello/pull/3", ""},
	} {
		if got := CheckPullURL(tc.u, "octo", "hello", 3); got != tc.want {
			t.Errorf("CheckPullURL(%q) = %q", tc.u, got)
		}
	}
	for _, tc := range []struct {
		u, want string
	}{
		{"https://github.com/octo/hello/pull/3#discussion_r12", "https://github.com/octo/hello/pull/3#discussion_r12"},
		{"https://github.com/octo/hello/pull/3#issuecomment-9", "https://github.com/octo/hello/pull/3#issuecomment-9"},
		{"https://github.com/octo/hello/pull/3#pullrequestreview-7", "https://github.com/octo/hello/pull/3#pullrequestreview-7"},
		{"https://github.com/octo/hello/pull/3#discussion_r12x", ""},
		{"https://github.com/octo/hello/pull/3", ""},
		{"https://github.com/octo/hello/pull/3?a#discussion_r12", ""},
		{"https://evil.example/octo/hello/pull/3#discussion_r12", ""},
	} {
		if got := CheckCommentURL(tc.u, "octo", "hello", 3); got != tc.want {
			t.Errorf("CheckCommentURL(%q) = %q", tc.u, got)
		}
	}
	if PullURL("-bad", "hello", 1) != "" || PullURL("octo", "..", 1) != "" || PullURL("octo", "hello", 0) != "" {
		t.Error("PullURL made a URL of bad parts")
	}
}

func TestGitHubActor(t *testing.T) {
	for login, want := range map[string]actor.Actor{
		"octocat": "github:octocat", "a-b": "github:a-b", "": "github:ghost", "x[bot]": "github:ghost",
		"-x": "github:ghost", "a b": "github:ghost", "● あなた": "github:ghost",
		"a234567890123456789012345678901234567890": "github:ghost",
	} {
		if got := GitHubActor(login); got != want {
			t.Errorf("GitHubActor(%q) = %q", login, got)
		}
	}
}

func ghComment(author string, kind, state, body string) Comment {
	return Comment{Author: actor.Actor(author), Body: body, Origin: OriginGitHub, GH: GHComment{Kind: kind, ReviewState: state, AuthorType: "User"}}
}

func TestAwaiting(t *testing.T) {
	th := Thread{State: ThreadOpen, Origin: OriginGitHub}
	bot := ghComment("github:ci", KindPRComment, "", "x")
	bot.GH.AuthorType = "Bot"
	for name, tc := range map[string]struct {
		th   Thread
		cs   []Comment
		want bool
	}{
		"other person last":  {th, []Comment{ghComment("github:me", KindReviewComment, "", "a"), ghComment("github:rev", KindReviewComment, "", "b")}, true},
		"viewer last":        {th, []Comment{ghComment("github:rev", KindReviewComment, "", "a"), ghComment("github:Me", KindReviewComment, "", "b")}, false},
		"bot last":           {th, []Comment{bot}, false},
		"ghost":              {th, []Comment{ghComment("github:ghost", KindPRComment, "", "x")}, true},
		"approval skipped":   {th, []Comment{ghComment("github:me", KindPRComment, "", "a"), ghComment("github:rev", KindReviewBody, "APPROVED", "ok")}, false},
		"empty body skipped": {th, []Comment{ghComment("github:rev", KindPRComment, "", "a"), ghComment("github:x", KindReviewBody, "COMMENTED", " ")}, true},
		"resolved":           {Thread{State: ThreadResolved, Origin: OriginGitHub}, []Comment{ghComment("github:rev", KindReviewComment, "", "b")}, false},
		"gone":               {Thread{State: ThreadOpen, Origin: OriginGitHub, GH: GHThread{Gone: true}}, []Comment{ghComment("github:rev", KindReviewComment, "", "b")}, false},
	} {
		if got := Awaiting(tc.th, tc.cs, "me"); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestSyncState(t *testing.T) {
	readAt := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	now := readAt.Add(time.Minute)
	th := Thread{State: ThreadAddressed}
	if !th.SyncState(false, true, readAt, now) || th.State != ThreadOpen {
		t.Errorf("addressed + a new comment = %s", th.State)
	}
	th = Thread{State: ThreadAddressed}
	if th.SyncState(false, false, readAt, now) || th.State != ThreadAddressed {
		t.Errorf("addressed, nothing new = %s", th.State)
	}
	th = Thread{State: ThreadOpen}
	if th.SyncState(true, false, readAt, now); th.State != ThreadResolved {
		t.Errorf("resolved on GitHub = %s", th.State)
	}
	th = Thread{State: ThreadResolved}
	if th.SyncState(false, false, readAt, now); th.State != ThreadOpen {
		t.Errorf("reopened on GitHub = %s", th.State)
	}
	// Resolved here after the reading began (the outbox): an older reading does not open it.
	th = Thread{State: ThreadResolved, GH: GHThread{LocalAt: readAt.Add(time.Second)}}
	if th.SyncState(false, false, readAt, now); th.State != ThreadResolved {
		t.Errorf("resolved after the reading = %s", th.State)
	}
}

// GitHub's comments are hidden from agents until the user hands them over; the user sees
// them all.
func TestGitHubCommentVisible(t *testing.T) {
	c := ghComment("github:rev", KindReviewComment, "", "x")
	c.State = SentLocal
	if !c.VisibleTo(actor.UserTUI) || c.VisibleTo(actor.AgentCLI) || c.VisibleTo(actor.AgentMCP("x")) {
		t.Error("an unhanded GitHub comment")
	}
	c.AgentVisible = true
	if !c.VisibleTo(actor.AgentMCP("x")) {
		t.Error("a handed GitHub comment")
	}
}

func TestGitHubRateLow(t *testing.T) {
	now := time.Now()
	if !(GitHubRate{Known: true, Limit: 5000, Remaining: 999, ResetAt: now.Add(time.Hour)}).Low(now) {
		t.Error("under a fifth")
	}
	if (GitHubRate{Known: true, Limit: 5000, Remaining: 1000, ResetAt: now.Add(time.Hour)}).Low(now) {
		t.Error("a fifth")
	}
	if (GitHubRate{Known: true, Limit: 5000, Remaining: 0, ResetAt: now.Add(-time.Second)}).Low(now) {
		t.Error("after the reset")
	}
}
