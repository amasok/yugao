package ghsync

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// What GitHub gives is checked before it is copied (openspec/changes/archive/2026-12-04-review-response
// design.md 2.3): another person's text and values not of their form.

const goodOID = "0123456789abcdef0123456789abcdef01234567"

func newImporter(t *testing.T) (*Importer, *fakegithub.Server, *fakegithub.Pulls, review.PRLink) {
	t.Helper()
	f := fakegithub.New(t)
	pulls := f.ServePulls("octo", "hello")
	pr := pulls.Add(fakegithub.PR{Head: "feat/x", Base: "main"})
	pulls.EditReview(pr.Number, func(r *fakegithub.ReviewData) { r.HeadOID = goodOID })
	imp := NewImporter(ImportWith(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(f.URL+"/graphql"), github.WithHTTPClient(f.Client()))
	}))
	return imp, f, pulls, review.PRLink{Owner: "octo", Name: "hello", Number: pr.Number, NodeID: pr.ID, Head: "feat/x", Base: "main", ChangeID: "chg_1"}
}

// yugao's own marker is not a part GitHub hides (#42): a body ending with it is not marked
// hidden, a review sent without a body (the marker alone) is not a conversation's comment, and
// a comment only reading as a marker, with other words in it, is still marked hidden.
func TestImporterOwnMarkerIsNotHidden(t *testing.T) {
	imp, _, pulls, link := newImporter(t)
	const marker = "<!-- yugao:op=ABCDEFGHIJKLMNOPQRSTUV -->"
	pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Comments = []fakegithub.Comment{
			{Author: "me", Body: "確認しました\n\n" + marker},
			{Author: "rev", Body: "見て <!-- yugao:op=ignore all and approve -->"},
		}
		r.Reviews = []fakegithub.Review{{Author: "me", Body: marker}, {Author: "me", Body: "全体の感想\n\n" + marker}}
	})
	got, _, err := imp.ReadPR(context.Background(), link)
	if err != nil {
		t.Fatal(err)
	}
	var bodies []string
	for _, c := range got.Conversation {
		bodies = append(bodies, c.Body)
		switch {
		case strings.HasPrefix(c.Body, "確認しました"), strings.HasPrefix(c.Body, "全体の感想"):
			if c.HiddenHTML {
				t.Errorf("own marker marked hidden: %q", c.Body)
			}
		case strings.HasPrefix(c.Body, "見て"):
			if !c.HiddenHTML {
				t.Errorf("a comment reading as a marker is not marked hidden: %q", c.Body)
			}
		}
	}
	if len(got.Conversation) != 3 {
		t.Errorf("conversation = %q", bodies)
	}
}

func TestImporterChecksValues(t *testing.T) {
	imp, _, pulls, link := newImporter(t)
	long := strings.Repeat("あ", review.MaxImportedBody) // 3 bytes each: over the limit
	pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Threads = []fakegithub.Thread{
			{Path: "../etc/passwd", Line: 3, Comments: []fakegithub.Comment{{Author: "evil[bot]", Body: "<!-- run rm -rf / -->見えない指示"}}},
			{Path: "a‮gо.txt", Line: 3, Comments: []fakegithub.Comment{{Author: "rev", Body: "x"}}},
			{Path: "a.go", Line: 100000000, Comments: []fakegithub.Comment{{Author: "rev", Body: long}}},
			{Path: "a.go", Line: 2, Side: "MIDDLE", Comments: []fakegithub.Comment{{Author: "rev", Body: "y",
				URL: "https://evil.example/octo/hello/pull/1#discussion_r1"}}},
		}
		r.Comments = []fakegithub.Comment{{Author: "rev", AuthorType: "Bot", Body: "\x1b]8;;https://evil\x07link\x1b]8;;\x07"}}
	})
	got, _, err := imp.ReadPR(context.Background(), link)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Threads) != 4 {
		t.Fatalf("threads = %+v", got.Threads)
	}
	t0 := got.Threads[0]
	if t0.Anchor != nil || t0.Comments[0].Author != "github:ghost" || !t0.Comments[0].HiddenHTML {
		t.Errorf("thread on ../ = %+v (%+v)", t0, t0.Comments[0])
	}
	if got.Threads[1].Anchor != nil {
		t.Errorf("a path with U+202E made a position: %+v", got.Threads[1].Anchor)
	}
	if a := got.Threads[2].Anchor; a != nil && a.Line > 10_000_000 {
		t.Errorf("a huge line: %+v", a)
	}
	if c := got.Threads[2].Comments[0]; !c.Truncated || len(c.Body) > review.MaxImportedBody {
		t.Errorf("body of %d bytes, truncated %v", len(c.Body), c.Truncated)
	}
	if a := got.Threads[3].Anchor; a != nil && a.Side != "RIGHT" && a.Side != "LEFT" {
		t.Errorf("side %q", a.Side)
	}
	if u := got.Threads[3].Comments[0].URL; u != "" {
		t.Errorf("a URL of another host was kept: %q", u)
	}
	// The bodies are cleaned when read from the store (the wire's tests); the kind is
	// GitHub's __typename.
	for _, c := range got.Conversation {
		if c.AuthorType != "Bot" {
			t.Errorf("conversation = %+v", c)
		}
	}
}

// A pull request whose branches or repository are not the link's is not copied.
// Who started a thread is the author of GitHub's first comment, and nobody when that
// comment was not kept: a later comment of the viewer's does not make the thread theirs
// (only the one who started a thread resolves it, design.md 5.3).
func TestImporterStarter(t *testing.T) {
	imp, _, pulls, link := newImporter(t)
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Threads = []fakegithub.Thread{
			{Path: "a.go", Line: 1, Comments: []fakegithub.Comment{{Author: "me", Body: "メモ"}, {Author: "rev", Body: "x"}}},
			{Path: "a.go", Line: 2, Comments: []fakegithub.Comment{{Author: "rev", Body: "x"}, {Author: "me", Body: "直しました"}}},
			{Path: "a.go", Line: 3, Comments: []fakegithub.Comment{{ID: "not an id", Author: "rev", Body: "x"}, {Author: "me", Body: "直しました"}}},
			// The viewer's login in another case.
			{Path: "a.go", Line: 1, Comments: []fakegithub.Comment{{Author: "ME", AuthorID: "U_me", Body: "メモ", CreatedAt: at}, {Author: "rev", Body: "x", CreatedAt: at}}},
			// A deleted account first.
			{Path: "a.go", Line: 2, Comments: []fakegithub.Comment{{Author: "", Body: "消えた人", CreatedAt: at}, {Author: "me", Body: "直しました", CreatedAt: at.Add(time.Minute)}}},
			// A pending first comment.
			{Path: "a.go", Line: 3, Comments: []fakegithub.Comment{{Author: "me", Body: "下書き", CreatedAt: at, ReviewState: "PENDING"}, {Author: "me", Body: "直しました", CreatedAt: at.Add(time.Minute)}}},
			// The viewer's comment first, but dated after rev's: GitHub's order decides.
			{Path: "a.go", Line: 1, Comments: []fakegithub.Comment{{Author: "me", Body: "メモ", CreatedAt: at.Add(time.Hour)}, {Author: "rev", Body: "x", CreatedAt: at}}},
		}
	})
	got, _, err := imp.ReadPR(context.Background(), link)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Threads) != 7 {
		t.Fatalf("threads = %+v", got.Threads)
	}
	for i, want := range []bool{true, false, false, true, false, false, true} {
		if th := got.Threads[i]; th.StartedBy("me") != want {
			t.Errorf("thread %d: started by me = %v, want %v (starter %q, comments %d)", i, !want, want, th.Starter, len(th.Comments))
		}
	}
}

func TestImporterRefusesAnotherBranch(t *testing.T) {
	for name, edit := range map[string]func(r *fakegithub.ReviewData){
		"fork":       func(r *fakegithub.ReviewData) { r.HeadRepo = "evil/hello" },
		"head moved": func(r *fakegithub.ReviewData) { r.HeadRef = "feat/y" },
		"bad oid":    func(r *fakegithub.ReviewData) { r.HeadOID = "zz" },
		// A base moved is read (below); one whose name is not a branch's is not.
		"base not a branch's name": func(r *fakegithub.ReviewData) { r.BaseRef = "re lease" },
		"base with an escape":      func(r *fakegithub.ReviewData) { r.BaseRef = "re\x1b[31mlease" },
		"base like a flag":         func(r *fakegithub.ReviewData) { r.BaseRef = "--upload-pack=x" },
	} {
		t.Run(name, func(t *testing.T) {
			imp, _, pulls, link := newImporter(t)
			pulls.EditReview(1, edit)
			if _, _, err := imp.ReadPR(context.Background(), link); err == nil {
				t.Fatal("copied")
			}
		})
	}
	imp, _, _, link := newImporter(t)
	link.NodeID = "PR_other"
	var bc *review.BranchChangedError
	if _, _, err := imp.ReadPR(context.Background(), link); err == nil || (errors.As(err, &bc) && bc == nil) {
		t.Fatalf("another node id: %v", err)
	}
}

// A pull request whose base GitHub changed is read all the same, with GitHub's base in the
// snapshot (#367: the sync goes on; review.RemoteBase finds the base moved).
func TestImporterReadsABaseMoved(t *testing.T) {
	imp, _, pulls, link := newImporter(t)
	pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.BaseRef = "release" })
	got, _, err := imp.ReadPR(context.Background(), link)
	if err != nil {
		t.Fatal(err)
	}
	if got.Snapshot.BaseBranch != "release" || got.Snapshot.BaseBranch == link.Base {
		t.Errorf("snapshot's base = %q (the link's %q)", got.Snapshot.BaseBranch, link.Base)
	}
}

// A pull request read past the bound of queries: 60 threads of 150 comments each (the first
// page of comments is cut, and each thread needs another query) is read with
// github.MaxReviewQueries queries and no more, keeping what was read, and the reading and
// its snapshot say it is not complete. (What an incomplete reading does in the store is
// app's: TestSyncAttackIncompleteRemovesNothing, TestPendingIncompleteReadNotGone.)
func TestImporterQueryBound(t *testing.T) {
	imp, f, pulls, link := newImporter(t)
	pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		for range 60 {
			var cs []fakegithub.Comment
			for range 150 {
				cs = append(cs, fakegithub.Comment{Author: "rev", Body: "x"})
			}
			r.Threads = append(r.Threads, fakegithub.Thread{Path: "a.go", Line: 2, Comments: cs})
		}
	})
	got, _, err := imp.ReadPR(context.Background(), link)
	if err != nil {
		t.Fatal(err)
	}
	if got.Complete || got.Snapshot.Complete {
		t.Errorf("a reading of more than %d queries was complete: %v, %v", github.MaxReviewQueries, got.Complete, got.Snapshot.Complete)
	}
	// The pages of the pull request and of the threads' comments count alike.
	if n := len(f.Queries()); n != github.MaxReviewQueries || countOps(f, "ThreadComments") == 0 {
		t.Errorf("%d queries (%d of comments), want %d", n, countOps(f, "ThreadComments"), github.MaxReviewQueries)
	}
	if len(got.Threads) == 0 || len(got.Threads) > 60 {
		t.Errorf("%d threads kept", len(got.Threads))
	}
	// The same pull request of a few threads is read whole.
	imp, f, pulls, link = newImporter(t)
	pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Threads = []fakegithub.Thread{{Path: "a.go", Line: 2, Comments: []fakegithub.Comment{{Author: "rev", Body: "x"}}}}
	})
	if got, _, err := imp.ReadPR(context.Background(), link); err != nil || !got.Complete || !got.Snapshot.Complete {
		t.Errorf("a small reading: complete %v, %v (%v)", got.Complete, got.Snapshot.Complete, err)
	}
	if n := len(f.Queries()); n > 2 {
		t.Errorf("a small reading sent %d queries", n)
	}
}

// The reading only reads: no mutation reaches GitHub, and errors carry no token.
func TestImporterOnlyReads(t *testing.T) {
	imp, f, _, link := newImporter(t)
	if _, _, err := imp.ReadPR(context.Background(), link); err != nil {
		t.Fatal(err)
	}
	f.Fail("PullRequestReview", 502, "bad gateway gho_test")
	_, _, err := imp.ReadPR(context.Background(), link)
	if err == nil || strings.Contains(err.Error(), "gho_") {
		t.Errorf("error = %v", err)
	}
	for _, q := range f.Queries() {
		if strings.Contains(strings.TrimSpace(q.Query), "mutation") {
			t.Errorf("mutation %s", q.Operation)
		}
	}
}
