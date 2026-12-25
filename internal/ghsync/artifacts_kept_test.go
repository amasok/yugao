package ghsync

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// What a reading that left artifacts out says of them, so that their copies are not taken
// for gone (openspec/changes/archive/2026-12-25-pr-artifacts design.md 6 章).

// Every element lacks a required field (the preview changed its form): the outcome is
// changed, and the copies are kept.
func TestReadArtifactsAllElementsOfAnotherForm(t *testing.T) {
	t.Parallel()
	imp, _, pulls, link := newImporter(t)
	pulls.AddArtifact(link.Number, fakegithub.Artifact{Name: "a", Omit: []string{"body"}})
	pulls.AddArtifact(link.Number, fakegithub.Artifact{Name: "b", Omit: []string{"body"}})
	got, err := imp.ReadArtifacts(context.Background(), link)
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != review.ArtifactsChanged || got.Complete() || len(got.Items) != 0 {
		t.Errorf("outcome %s, %d items, %d skipped", got.Outcome, len(got.Items), got.Skipped)
	}
}

// Some are not of their form: those whose id can be read are named as still on GitHub, and
// one whose id cannot be read makes the reading not one that saw every artifact.
func TestReadArtifactsNamesWhatItLeftOut(t *testing.T) {
	t.Parallel()
	imp, _, pulls, link := newImporter(t)
	good := pulls.AddArtifact(link.Number, fakegithub.Artifact{Name: "good"})
	noBody := pulls.AddArtifact(link.Number, fakegithub.Artifact{Name: "no-body", Omit: []string{"body"}})
	hidden := pulls.AddArtifact(link.Number, fakegithub.Artifact{Name: "a\u3164\u3164"})
	got, err := imp.ReadArtifacts(context.Background(), link)
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != review.ArtifactsOK || len(got.Items) != 1 || got.Items[0].GHID != int64(good.ID) || got.Skipped != 2 || got.Unknown != 0 || !got.Complete() {
		t.Fatalf("%+v", got)
	}
	kept := map[int64]bool{}
	for _, id := range got.Kept {
		kept[id] = true
	}
	if !kept[int64(noBody.ID)] || !kept[int64(hidden.ID)] || len(kept) != 2 {
		t.Errorf("kept = %v, want %d and %d", got.Kept, noBody.ID, hidden.ID)
	}

	pulls.AddArtifact(link.Number, fakegithub.Artifact{Name: "no-id", Extra: map[string]any{"id": "x"}})
	got, err = imp.ReadArtifacts(context.Background(), link)
	if err != nil || got.Outcome != review.ArtifactsOK || got.Unknown != 1 || got.Complete() || len(got.Items) != 1 {
		t.Fatalf("with one without an id: %+v, %v", got, err)
	}
}

// body_exact is "not one byte different from GitHub's": reading the JSON puts U+FFFD for
// bytes that are not UTF-8 and for half a surrogate pair.
func TestReadArtifactsBodyExactOfInvalidUTF8(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{"invalid bytes": "a\xffb", "a lone surrogate": `a\ud800b`, "the mark itself": "a\uFFFDb"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			imp, _, pulls, link := newImporter(t)
			pulls.FailArtifacts(link.Number, &fakegithub.ArtifactsFault{Body: `[{"id":1,"number":1,"name":"a","type":"generic","body":"` + body +
				`","creator":{"login":"me","id":1001},"created_at":"2031-05-05T11:00:00Z","updated_at":"2031-05-05T11:00:00Z"}]`})
			got, err := imp.ReadArtifacts(context.Background(), link)
			if err != nil || len(got.Items) != 1 {
				t.Fatalf("%+v, %v", got, err)
			}
			if got.Items[0].BodyExact {
				t.Errorf("exact: %q", got.Items[0].Body)
			}
		})
	}
}

type beforePage struct {
	next http.RoundTripper
	page string
	do   func()
	done *bool
}

func (b beforePage) RoundTrip(r *http.Request) (*http.Response, error) {
	if !*b.done && r.URL.Query().Get("page") == b.page {
		*b.done = true
		b.do()
	}
	return b.next.RoundTrip(r)
}

// One is deleted on GitHub between two pages: the one that moved to the page before is
// passed over. The reading says it took more than one page, so that the store deletes a
// copy only when two readings in a row had it not (store's
// TestPutArtifactsPagedDeletesAtTheSecondMiss). A reading of one page does not say so.
func TestReadArtifactsDeletedBetweenPages(t *testing.T) {
	t.Parallel()
	_, f, pulls, link := newImporter(t)
	for i := 1; i <= 30; i++ {
		pulls.AddArtifact(link.Number, fakegithub.Artifact{Name: fmt.Sprintf("a%d", i)})
	}
	pulls.FailArtifacts(link.Number, &fakegithub.ArtifactsFault{LargeOver: 12})
	done := false
	imp := NewImporter(ImportWith(func(context.Context) (*github.Client, error) {
		hc := f.Client()
		cp := *hc
		cp.Transport = beforePage{next: hc.Transport, page: "2", done: &done, do: func() { pulls.RemoveArtifact(link.Number, 1) }}
		return github.New("gho_test", github.WithEndpoint(f.URL+"/graphql"), github.WithHTTPClient(&cp))
	}))
	got, err := imp.ReadArtifacts(context.Background(), link)
	if err != nil || got.Outcome != review.ArtifactsOK {
		t.Fatalf("%+v, %v", got.Outcome, err)
	}
	seen := map[string]bool{}
	for _, a := range got.Items {
		seen[a.Name] = true
	}
	if seen["a13"] {
		t.Fatal("a13 was read: the test no longer passes one over")
	}
	if !got.Paged {
		t.Errorf("a13 is on GitHub, not read, and the reading does not say it took pages (%d items)", len(got.Items))
	}

	pulls.FailArtifacts(link.Number, nil)
	one, _, _, link2 := newImporter(t)
	if got, err := one.ReadArtifacts(context.Background(), link2); err != nil || got.Paged {
		t.Errorf("a reading of one page: paged %v, %v", got.Paged, err)
	}
}
