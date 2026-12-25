package ghsync

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Reading a pull request's artifacts (openspec/changes/archive/2026-12-25-pr-artifacts design.md 2・7 章):
// the bounds of one reading, and what GitHub's answers become.

func artifactPages(f *fakegithub.Server) []string {
	var out []string
	for _, r := range f.Requests() {
		if strings.HasSuffix(r.String(), "/artifacts") {
			out = append(out, r.Query.Get("per_page")+"/"+r.Query.Get("page"))
		}
	}
	return out
}

func TestReadArtifacts(t *testing.T) {
	t.Parallel()
	imp, f, pulls, link := newImporter(t)
	pulls.AddArtifact(link.Number, fakegithub.Artifact{Name: "test-report", Body: "# ok\n", CommitOID: goodOID})
	pulls.AddArtifact(link.Number, fakegithub.Artifact{Name: "page", Type: "embedded_html", Body: "<script>x</script>", Creator: "rev", CreatorID: 7})
	pulls.AddArtifact(link.Number, fakegithub.Artifact{Name: "clip", Type: "video", Body: "x\x1b]52;c;aGk=\x07y"})
	pulls.AddArtifact(link.Number, fakegithub.Artifact{Name: "bad\nname"})
	got, err := imp.ReadArtifacts(context.Background(), link)
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != review.ArtifactsOK || !got.Complete() || len(got.Items) != 3 || got.Skipped != 1 || got.More {
		t.Fatalf("%+v", got)
	}
	a, h, o := got.Items[0], got.Items[1], got.Items[2]
	if a.Name != "test-report" || a.Type != review.ArtifactMarkdown || a.Body != "# ok\n" || a.BodyBytes != 5 || !a.BodyExact ||
		a.BodySHA != review.ArtifactBodySHA("# ok\n") || a.CommitOID != goodOID || a.CreatorID != pulls.ViewerDatabaseID() || !a.Mine(pulls.ViewerDatabaseID()) {
		t.Errorf("first = %+v", a)
	}
	if h.Type != review.ArtifactHTML || h.Body != "<script>x</script>" || h.Creator != "rev" || h.Mine(pulls.ViewerDatabaseID()) {
		t.Errorf("html = %+v", h)
	}
	// A type yugao does not know is other; a body the terminal's filter changes is not exact.
	if o.Type != review.ArtifactOther || o.BodyExact {
		t.Errorf("other = %+v", o)
	}
	if p := artifactPages(f); len(p) != 1 || p[0] != "50/1" {
		t.Errorf("asked %v", p)
	}
}

// A body over the bound is cut on a character, with the size and the SHA-256 of the whole.
func TestReadArtifactsCutsTheBody(t *testing.T) {
	t.Parallel()
	imp, _, pulls, link := newImporter(t)
	long := strings.Repeat("あ", review.MaxArtifactBody/3+100)
	pulls.AddArtifact(link.Number, fakegithub.Artifact{Name: "long", Body: long})
	pulls.AddArtifact(link.Number, fakegithub.Artifact{Name: "edge", Body: strings.Repeat("a", review.MaxArtifactBody)})
	got, err := imp.ReadArtifacts(context.Background(), link)
	if err != nil || len(got.Items) != 2 {
		t.Fatalf("%+v, %v", got, err)
	}
	a := got.Items[0]
	if len(a.Body) > review.MaxArtifactBody || !strings.HasPrefix(long, a.Body) || a.BodyBytes != len(long) || !a.BodyTruncated() ||
		a.BodyExact || a.BodySHA != review.ArtifactBodySHA(long) {
		t.Errorf("long: %d bytes kept of %d, exact %v", len(a.Body), a.BodyBytes, a.BodyExact)
	}
	if e := got.Items[1]; len(e.Body) != review.MaxArtifactBody || e.BodyTruncated() || !e.BodyExact {
		t.Errorf("edge: %d bytes, exact %v", len(e.Body), e.BodyExact)
	}
}

// More than the bound: the first fifty in the order of their numbers, and More.
func TestReadArtifactsKeepsFifty(t *testing.T) {
	t.Parallel()
	imp, f, pulls, link := newImporter(t)
	for i := 1; i <= review.MaxArtifacts+3; i++ {
		pulls.AddArtifact(link.Number, fakegithub.Artifact{Name: fmt.Sprintf("a%d", i)})
	}
	got, err := imp.ReadArtifacts(context.Background(), link)
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != review.ArtifactsOK || len(got.Items) != review.MaxArtifacts || !got.More || got.Complete() ||
		got.Items[0].Name != "a1" || got.Items[review.MaxArtifacts-1].Name != fmt.Sprintf("a%d", review.MaxArtifacts) {
		t.Fatalf("%d items, more %v", len(got.Items), got.More)
	}
	if p := artifactPages(f); len(p) != 1 {
		t.Errorf("asked %v", p)
	}
}

// A page too large is asked again from the first page at half the size, and the pages
// then read give every artifact once.
func TestReadArtifactsHalvesThePage(t *testing.T) {
	t.Parallel()
	imp, f, pulls, link := newImporter(t)
	for i := 1; i <= 30; i++ {
		pulls.AddArtifact(link.Number, fakegithub.Artifact{Name: fmt.Sprintf("a%d", i)})
	}
	pulls.FailArtifacts(link.Number, &fakegithub.ArtifactsFault{LargeOver: 12})
	got, err := imp.ReadArtifacts(context.Background(), link)
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != review.ArtifactsOK || len(got.Items) != 30 || got.More || !got.Complete() {
		t.Fatalf("%+v items %d", got.Outcome, len(got.Items))
	}
	seen := map[string]bool{}
	for _, a := range got.Items {
		if seen[a.Name] {
			t.Errorf("%s twice", a.Name)
		}
		seen[a.Name] = true
	}
	if p := strings.Join(artifactPages(f), " "); p != "50/1 25/1 12/1 12/2 12/3" {
		t.Errorf("asked %s", p)
	}
}

// Eight requests and no more: a reading that needs more failed, and is not a part of the
// list taken for the whole.
func TestReadArtifactsStopsAtEightRequests(t *testing.T) {
	t.Parallel()
	imp, f, pulls, link := newImporter(t)
	for i := 1; i <= 20; i++ {
		pulls.AddArtifact(link.Number, fakegithub.Artifact{Name: fmt.Sprintf("a%d", i)})
	}
	pulls.FailArtifacts(link.Number, &fakegithub.ArtifactsFault{LargeOver: 1})
	got, err := imp.ReadArtifacts(context.Background(), link)
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != review.ArtifactsFailed || len(got.Items) != 0 || got.Reason == "" || got.Complete() {
		t.Fatalf("%+v", got)
	}
	if p := artifactPages(f); len(p) != artifactsAsks {
		t.Errorf("asked %d times: %v", len(p), p)
	}
}

// What GitHub answers becomes an outcome; only a 401 and its asking to wait are errors.
func TestReadArtifactsOutcomes(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		fault   fakegithub.ArtifactsFault
		outcome review.ArtifactOutcome
		http    int
	}{
		"not found":      {fakegithub.ArtifactsFault{Status: 404, Message: "Not Found"}, review.ArtifactsRefused, 404},
		"forbidden":      {fakegithub.ArtifactsFault{Status: 403, Message: "Resource not accessible"}, review.ArtifactsRefused, 403},
		"a server error": {fakegithub.ArtifactsFault{Status: 500, Message: "oops \x1b[2J"}, review.ArtifactsFailed, 500},
		"unprocessable":  {fakegithub.ArtifactsFault{Status: 422, Message: "no"}, review.ArtifactsFailed, 422},
		"not a list":     {fakegithub.ArtifactsFault{Body: `{"artifacts":[]}`}, review.ArtifactsChanged, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			imp, _, pulls, link := newImporter(t)
			pulls.AddArtifact(link.Number, fakegithub.Artifact{Name: "a"})
			pulls.FailArtifacts(link.Number, &c.fault)
			got, err := imp.ReadArtifacts(context.Background(), link)
			if err != nil {
				t.Fatal(err)
			}
			if got.Outcome != c.outcome || got.HTTP != c.http || len(got.Items) != 0 || got.Complete() || strings.Contains(got.Reason, "\x1b") {
				t.Errorf("%+v", got)
			}
		})
	}
	t.Run("unauthorized", func(t *testing.T) {
		t.Parallel()
		imp, _, pulls, link := newImporter(t)
		pulls.FailArtifacts(link.Number, &fakegithub.ArtifactsFault{Status: 401, Message: "Bad credentials"})
		if _, err := imp.ReadArtifacts(context.Background(), link); err == nil {
			t.Error("a 401 is an outcome")
		}
	})
	t.Run("asked to wait", func(t *testing.T) {
		t.Parallel()
		imp, _, pulls, link := newImporter(t)
		pulls.FailArtifacts(link.Number, &fakegithub.ArtifactsFault{Status: 429, Header: map[string]string{"Retry-After": "60"}})
		var rl *review.RateLimitedError
		if _, err := imp.ReadArtifacts(context.Background(), link); !errors.As(err, &rl) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("the caller gave up", func(t *testing.T) {
		t.Parallel()
		imp, _, pulls, link := newImporter(t)
		pulls.AddArtifact(link.Number, fakegithub.Artifact{Name: "a"})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		got, err := imp.ReadArtifacts(ctx, link)
		if err != nil || got.Outcome != review.ArtifactsFailed || len(got.Items) != 0 {
			t.Errorf("%+v, %v", got, err)
		}
	})
}

// The sync's reading of the pull request tells who reads, for whose artifacts are whose.
func TestReadPRGivesTheViewersDatabaseID(t *testing.T) {
	t.Parallel()
	imp, _, pulls, link := newImporter(t)
	got, _, err := imp.ReadPR(context.Background(), link)
	if err != nil || got.ViewerDBID != pulls.ViewerDatabaseID() || got.ViewerDBID <= 0 {
		t.Fatalf("viewer = %d, %v", got.ViewerDBID, err)
	}
}
