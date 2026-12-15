package ghsync

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attack tests of ReadLinkPR (#169 a).

// A pull request GitHub reads that the domain would refuse is refused by the reader: the
// reader's form of a branch name is never wider than the domain's, whatever the name.
func TestAttackLinkReaderFormsAreNotWiderThanTheDomain(t *testing.T) {
	cands := []string{
		"main", "a/b", "a.b", "a@b", "feat/日本語", "a b", "a\x00b", "a\x1bb", "a\x7fb", "a\u0085b", "a\u00adb",
		"a\u200bb", "a\u200db", "a\u200eb", "a\u202eb", "a\u2028b", "a\u2029b", "a\u2066b", "a\u061cb", "a\ufeffb",
		"a\U000e0001b", "a\U000e0041b", "ab", "a\U000f0000b", "a﷐b", "a￾b", "a￿b", "a�b",
		"àb", "a　b", "a b", "a b", "a᠎b", "a⁠b", "a⁡b", "a⁪b", "a￹b",
		"a\U0001d173b", "a\xffb", "-a", "@", "a..b", "a//b", "a.lock", "", strings.Repeat("a", 255), strings.Repeat("a", 256),
	}
	for _, s := range cands {
		if review.ValidRef(s) && !github.ValidRef(s) {
			t.Errorf("review.ValidRef(%q) is true, github.ValidRef is false: a proposal is made that a reading refuses", s)
		}
		if !github.ValidRef(s) || review.ValidRef(s) {
			continue
		}
		// internal/github keeps what the domain refuses (ZWJ, U+FFFD, …): the reader
		// (ReadLinkPR) refuses it, so no screen shows a branch a proposal would refuse.
		imp, f, _, _ := newImporter(t)
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		f.Answer("LinkPR", `{"viewer":{"id":"U_me","login":"me"},"repository":{"nameWithOwner":"octo/hello","pullRequest":{
  "id":"PR_1","number":1,"state":"OPEN","title":"t","headRefName":`+string(b)+`,"baseRefName":"main",
  "headRefOid":"`+goodOID+`","isCrossRepository":false,"viewerDidAuthor":true,"author":{"login":"me"},"commits":{"totalCount":1}}}}`)
		if got, _, err := imp.ReadLinkPR(context.Background(), "octo", "hello", 1); err == nil {
			t.Errorf("ReadLinkPR kept head %q, which review.ValidRef refuses: %+v", s, got)
		}
	}
}

// The login of an author: the domain's proposal (no "[bot]") and the reader's.
func TestAttackLinkReaderLoginForms(t *testing.T) {
	for _, s := range []string{"me", "a-b", "-a", "a_b", "", strings.Repeat("a", 39), strings.Repeat("a", 40), "app[bot]", "[bot]", "a b", "a\n"} {
		g, r := github.ValidLogin(s), review.ValidLogin(s)
		if g && !r && !strings.HasSuffix(s, "[bot]") {
			t.Errorf("%q: github keeps, domain refuses", s)
		}
		if r && !g {
			t.Errorf("%q: domain keeps, github refuses", s)
		}
	}
}

func TestAttackReadLinkPRFailures(t *testing.T) {
	for _, tc := range []struct {
		status int
		check  func(error) bool
		what   string
	}{
		{http.StatusTooManyRequests, func(err error) bool { var r *review.RateLimitedError; return errors.As(err, &r) }, "RateLimitedError"},
		{http.StatusUnauthorized, func(err error) bool { return err != nil }, "an error"},
		{http.StatusInternalServerError, func(err error) bool { return err != nil }, "an error"},
		{http.StatusBadGateway, func(err error) bool { return err != nil }, "an error"},
	} {
		imp, f, _, _ := newImporter(t)
		f.Fail("LinkPR", tc.status, "boom \x1b[31m\u202e token gho_test")
		got, _, err := imp.ReadLinkPR(context.Background(), "octo", "hello", 1)
		if !tc.check(err) || got != (review.LinkRead{}) {
			t.Errorf("%d: want %s, got %+v %v", tc.status, tc.what, got, err)
			continue
		}
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			msg := i18n.Message(l, err)
			if strings.ContainsAny(msg, "\x1b\u202e") {
				t.Errorf("%d: %q", tc.status, msg)
			}
			if strings.Contains(msg, "gho_test") {
				t.Errorf("%d: the token in %q", tc.status, msg)
			}
		}
	}
}

// The 429 gives the same error the other readings do, with the same wait.
func TestAttackReadLinkPRRateLimitedLikeReadPR(t *testing.T) {
	imp, f, _, link := newImporter(t)
	f.Fail("LinkPR", http.StatusTooManyRequests, "slow")
	f.Fail("PullRequestReview", http.StatusTooManyRequests, "slow")
	var a, b *review.RateLimitedError
	_, _, errA := imp.ReadLinkPR(context.Background(), "octo", "hello", 1)
	_, _, errB := imp.ReadPR(context.Background(), link)
	if !errors.As(errA, &a) {
		t.Fatalf("link: %v", errA)
	}
	if errors.As(errB, &b) && !a.Until.IsZero() && !b.Until.IsZero() {
		if d := a.Until.Sub(b.Until); d > 5e9 || d < -5e9 {
			t.Errorf("waits differ: %v and %v", a.Until, b.Until)
		}
	}
}

// Whatever a pull request looks like, the read gives its values or an error, never a
// half: and what it gives passes the domain's own forms (NewLinkProposal).
func TestAttackReadLinkPRGivesWhatTheDomainTakes(t *testing.T) {
	imp, _, pulls, link := newImporter(t)
	pulls.EditReview(link.Number, func(r *fakegithub.ReviewData) {
		r.HeadRef, r.BaseRef, r.HeadOID, r.Commits = "feat/long-"+strings.Repeat("x", 200), "release/1.0", strings.Repeat("f", 40), 1
	})
	got, _, err := imp.ReadLinkPR(context.Background(), "octo", "hello", link.Number)
	if err != nil {
		t.Fatal(err)
	}
	p, err := review.NewLinkProposal("chg_01HZZZZZZZZZZZZZZZZZZZZZZZ", review.LinkProposalIn{
		Repo: got.Repo, Number: got.Number, NodeID: got.NodeID, HeadBranch: got.HeadBranch, BaseBranch: got.BaseBranch,
		HeadOID: got.HeadOID, Author: got.AuthorLogin, Title: got.Title, By: "agent:cli", At: imp.Now(),
	})
	if err != nil {
		t.Fatalf("the domain refuses what the reader gave: %v (%+v)", err, got)
	}
	if p.Title != got.Title {
		t.Errorf("the title changes between the reader and the proposal: %q and %q", got.Title, p.Title)
	}
}

// A pull request with no author (a deleted account) is read with no login, and is not the
// viewer's.
func TestAttackReadLinkPRDeletedAuthor(t *testing.T) {
	imp, _, pulls, link := newImporter(t)
	pulls.SetAuthor(link.Number, "")
	got, _, err := imp.ReadLinkPR(context.Background(), "octo", "hello", link.Number)
	if err != nil {
		t.Fatal(err)
	}
	if got.AuthorLogin != "" || got.ViewerDidAuthor {
		t.Errorf("%+v", got)
	}
}

// A pull request of another viewer, a fork and a closed one are READ as they are (the caller
// decides); the reader does not hide them.
func TestAttackReadLinkPRReportsWhatIsNotLinkable(t *testing.T) {
	imp, _, pulls, link := newImporter(t)
	pulls.SetAuthor(link.Number, "someone")
	pulls.SetCross(link.Number, true)
	pulls.SetState(link.Number, "MERGED")
	got, _, err := imp.ReadLinkPR(context.Background(), "octo", "hello", link.Number)
	if err != nil {
		t.Fatal(err)
	}
	if got.ViewerDidAuthor || got.AuthorLogin != "someone" || !got.CrossRepository || got.State != review.PRMerged {
		t.Errorf("%+v", got)
	}
}

// The numbers refused before GitHub is asked.
func TestAttackReadLinkPRNumbers(t *testing.T) {
	for _, n := range []int{0, -1, review.MaxPRNumber + 1, int(^uint(0) >> 1)} {
		imp, f, _, _ := newImporter(t)
		if _, _, err := imp.ReadLinkPR(context.Background(), "octo", "hello", n); !errors.Is(err, review.ErrBadPRNumber) {
			t.Errorf("%d: %v", n, err)
		}
		if len(f.Queries()) != 0 {
			t.Errorf("%d asked GitHub", n)
		}
	}
	// Another repository than the fake's is not found, not a value of the fake's.
	imp, _, _, _ := newImporter(t)
	if _, _, err := imp.ReadLinkPR(context.Background(), "other", "repo", 1); err == nil {
		t.Error("another repository was read")
	}
	// Names that are not a repository's never reach GitHub.
	for _, in := range [][2]string{{"", "hello"}, {"octo", ""}, {"octo", ".."}, {"-octo", "hello"}, {"octo", "a b"}} {
		imp, f, _, _ := newImporter(t)
		if _, _, err := imp.ReadLinkPR(context.Background(), in[0], in[1], 1); err == nil {
			t.Errorf("%q read", in)
		}
		if len(f.Queries()) != 0 {
			t.Errorf("%q asked GitHub", in)
		}
	}
}

// The reader only reads: one query a call, no mutation, and no matter how often.
func TestAttackReadLinkPROnlyReads(t *testing.T) {
	imp, f, _, link := newImporter(t)
	for i := 0; i < 3; i++ {
		if _, _, err := imp.ReadLinkPR(context.Background(), "octo", "hello", link.Number); err != nil {
			t.Fatal(err)
		}
	}
	q := f.Queries()
	if len(q) != 3 {
		t.Fatalf("%d queries", len(q))
	}
	for _, x := range q {
		if x.Operation != "LinkPR" || strings.Contains(x.Query, "mutation") {
			t.Errorf("%+v", x)
		}
	}
}
