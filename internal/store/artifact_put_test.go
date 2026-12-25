//go:build !windows

package store

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// The copy of the one just put is written beside the others, for its change only; one not
// of its form is refused.
func TestPutArtifactCopy(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: []review.Artifact{art(11, 1, "a", "one"), art(12, 2, "b", "two")}}, artAt)
	_, before, _ := arts(t, s, chg1)
	put := func(a review.Artifact) error {
		return s.Update(ctx, func(tx *Tx) error { return tx.PutArtifactCopy(chg1, a) })
	}
	if err := put(art(12, 2, "b", "two, again")); err != nil {
		t.Fatal(err)
	}
	if err := put(art(13, 3, "c", "three")); err != nil {
		t.Fatal(err)
	}
	got, st, ok := arts(t, s, chg1)
	if names(got) != "a,b,c" && names(got) != "c,b,a" {
		t.Fatalf("copies = %s", names(got))
	}
	for _, a := range got {
		if want := map[string]string{"a": "one", "b": "two, again", "c": "three"}[a.Name]; a.Body != want {
			t.Errorf("%s = %q, want %q", a.Name, a.Body, want)
		}
	}
	if !ok || st != before {
		t.Errorf("the last reading = %+v, was %+v", st, before)
	}
	if got, _, _ := arts(t, s, chg2); len(got) != 0 {
		t.Errorf("another change has %s", names(got))
	}
	bad := art(14, 0, "d", "x")
	if err := put(bad); err == nil {
		t.Error("one without a number was written")
	}
}

// The cross-repository summary counts the artifacts to put on one's own open pull request.
func TestCrossSummaryCountsArtifacts(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	mine := func(id, state, updated string) string {
		return change + `('` + id + `','mine','main','b` + id + `','o','o','h` + id + `','agent',1,'` + state + `','A','agent:cli','x','` + updated + `')`
	}
	draft := func(id, name string) string {
		return `INSERT INTO artifact_drafts (change_id, name, body, proposed_by, created_at, updated_at) VALUES ('` + id + `','` + name + `','p','agent:cli','x','x')`
	}
	op := func(n, id, kind, state string) string {
		return artOpIn + `('` + n + `','` + id + `','a` + n + `','` + kind + `',1,'put_artifact','{}','d','user:tui','x','U','me','` + state + `','1','1')`
	}
	rawExec(t, c,
		mine(apC1, "published", "2026-01-03"), mine(apC2, "published", "2026-01-02"), mine(apC3, "open", "2026-01-01"),
		draft(apC1, "a"), draft(apC1, "b"), draft(apC2, "a"), draft(apC3, "a"),
		op("o1", apC1, "artifact_pr", "pending"), op("o2", apC1, "artifact_pr", "sending"), op("o3", apC1, "artifact_pr", "held"),
		op("o4", apC1, "artifact_pr", "failed"), op("o5", apC1, "artifact_pr", "done"),
		strings.Replace(op("o6", apC1, "respond_pr", "held"), "put_artifact", "reply_thread", 1),
		op("o7", apC2, "artifact_pr", "held"),
		`INSERT INTO pr_snapshots (`+snapshotCols12Names+`) VALUES ('`+apC2+`',2,'PR_2','MERGED',0,'x','main',NULL,NULL,NULL,'[]',
  '{"state":"","items":[]}','[]','U','me',1,'x','x','')`,
	)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatal(err)
	}
	type counts = struct{ Drafts, Waiting, Held, Failed int64 }
	want := map[string]counts{
		apC1: {Drafts: 2, Waiting: 2, Held: 1, Failed: 1},
		apC2: {}, // merged: nothing is put any more
		apC3: {}, // no pull request yet
	}
	seen := 0
	for _, ch := range s.Changes {
		if w, ok := want[ch.ID]; ok {
			seen++
			if ch.Artifacts != w {
				t.Errorf("%s = %+v, want %+v", ch.ID, ch.Artifacts, w)
			}
		}
	}
	if seen < 2 {
		t.Errorf("%d of the changes in the summary: %+v", seen, s.Changes)
	}
}
