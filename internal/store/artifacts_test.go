package store

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// artifactsMigration is the migration that makes pr_artifacts and pr_artifact_reads (its
// number, from 1): the one place to change when the migrations are put in another order.
const artifactsMigration = 38

func TestArtifactsMigrationMakesTheTables(t *testing.T) {
	t.Parallel()
	if len(migrations) < artifactsMigration || !strings.Contains(migrations[artifactsMigration-1], "CREATE TABLE pr_artifacts (") ||
		!strings.Contains(migrations[artifactsMigration-1], "CREATE TABLE pr_artifact_reads (") {
		t.Fatalf("migration %d does not make the artifacts' tables", artifactsMigration)
	}
	for i, m := range migrations {
		if i != artifactsMigration-1 && strings.Contains(m, "pr_artifact") {
			t.Errorf("migration %d names the artifacts' tables too", i+1)
		}
	}
}

var artAt = time.Date(2026, 12, 2, 3, 4, 5, 0, time.UTC)

func art(id int64, number int, name, body string) review.Artifact {
	return review.Artifact{GHID: id, Number: number, Name: name, Type: review.ArtifactMarkdown, Body: body, BodyBytes: len(body),
		BodySHA: review.ArtifactBodySHA(body), BodyExact: true, Creator: "me", CreatorID: 1001, CreatedAt: artAt, UpdatedAt: artAt}
}

func putArts(t *testing.T, s *Store, id review.ChangeID, read review.ArtifactsRead, at time.Time) {
	t.Helper()
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutArtifacts(id, read, 1001, at) }); err != nil {
		t.Fatal(err)
	}
}

func arts(t *testing.T, s *Store, id review.ChangeID) ([]review.Artifact, review.ArtifactReadState, bool) {
	t.Helper()
	var out []review.Artifact
	var st review.ArtifactReadState
	var ok bool
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		if out, err = tx.Artifacts(id); err != nil {
			return err
		}
		st, ok, err = tx.ArtifactRead(id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out, st, ok
}

func names(as []review.Artifact) string {
	var out []string
	for _, a := range as {
		out = append(out, a.Name)
	}
	return strings.Join(out, ",")
}

// A reading is written whole and read back, in the order of the numbers, for its change only.
func TestPutArtifactsRoundTrip(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	if got, _, ok := arts(t, s, chg1); len(got) != 0 || ok {
		t.Fatalf("before any reading: %v, %v", got, ok)
	}
	oid := strings.Repeat("ab", 20)
	b := art(12, 2, "Coverage 報告", "<p>x</p>")
	b.Type, b.Creator, b.CreatorID, b.Updater, b.UpdaterID, b.CommitOID, b.UpdatedAt = review.ArtifactHTML, "rev", 7, "other", 8, oid, artAt.Add(time.Hour)
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: []review.Artifact{b, art(11, 1, "test-report", "# ok\n")}, Skipped: 2}, artAt)
	got, st, ok := arts(t, s, chg1)
	if !ok || len(got) != 2 || got[0].Name != "test-report" || got[1].Name != "Coverage 報告" {
		t.Fatalf("%+v, %+v", got, st)
	}
	a := got[0]
	if a.ChangeID != chg1 || a.GHID != 11 || a.Body != "# ok\n" || a.BodyBytes != 5 || !a.BodyExact || a.BodySHA != review.ArtifactBodySHA("# ok\n") ||
		a.Creator != "me" || a.CreatorID != 1001 || a.Updater != "" || a.UpdaterID != 0 || a.CommitOID != "" ||
		!a.CreatedAt.Equal(artAt) || !a.UpdatedAt.Equal(artAt) || a.HandedMark != "" || !a.HandedAt.IsZero() || !a.Mine(1001) {
		t.Errorf("first = %+v", a)
	}
	if h := got[1]; h.Type != review.ArtifactHTML || h.Creator != "rev" || h.CreatorID != 7 || h.Updater != "other" || h.UpdaterID != 8 ||
		h.CommitOID != oid || !h.UpdatedAt.Equal(artAt.Add(time.Hour)) {
		t.Errorf("second = %+v", h)
	}
	if st.Outcome != review.ArtifactsOK || !st.ReadAt.Equal(artAt) || st.Skipped != 2 || st.More || st.ViewerID != 1001 || st.HTTP != 0 || st.Reason != "" {
		t.Errorf("state = %+v", st)
	}
	if got, _, ok := arts(t, s, chg2); len(got) != 0 || ok {
		t.Errorf("the other change has %v, %v", got, ok)
	}
}

// Only a reading that saw every artifact deletes those it did not have; a reading that
// failed, was refused or was not of the form leaves every copy and writes its result.
func TestPutArtifactsDeletesOnlyWhenComplete(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	two := []review.Artifact{art(11, 1, "a", "one"), art(12, 2, "b", "two")}
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: two}, artAt)

	for i, read := range []review.ArtifactsRead{
		{Outcome: review.ArtifactsFailed, HTTP: 503, Reason: "github: HTTP 503"},
		{Outcome: review.ArtifactsRefused, HTTP: 404},
		{Outcome: review.ArtifactsChanged},
		{Outcome: review.ArtifactsFailed, Items: []review.Artifact{art(11, 1, "a", "CHANGED")}}, // its items are not written either
		{Outcome: review.ArtifactsOK, More: true, Items: []review.Artifact{art(11, 1, "a", "one")}},
	} {
		at := artAt.Add(time.Duration(i+1) * time.Minute)
		putArts(t, s, chg1, read, at)
		got, st, _ := arts(t, s, chg1)
		if names(got) != "a,b" || got[0].Body != "one" {
			t.Fatalf("after %+v: %s (%q)", read, names(got), got[0].Body)
		}
		if st.Outcome != read.Outcome || st.HTTP != read.HTTP || st.Reason != read.Reason || st.More != read.More || !st.ReadAt.Equal(at) {
			t.Errorf("state after %+v = %+v", read, st)
		}
	}
	// All of them read: b is gone from GitHub, c is new, a changed.
	a := art(11, 1, "a", "one, again")
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: []review.Artifact{a, art(13, 3, "c", "three")}}, artAt.Add(time.Hour))
	got, _, _ := arts(t, s, chg1)
	if names(got) != "a,c" || got[0].Body != "one, again" {
		t.Fatalf("after a complete reading: %s", names(got))
	}
	// And none at all.
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsOK}, artAt.Add(2*time.Hour))
	if got, _, ok := arts(t, s, chg1); len(got) != 0 || !ok {
		t.Fatalf("after an empty reading: %s", names(got))
	}
}

// What the user handed stays through the readings, with the mark of what was handed: a
// reading that brings another body leaves the mark, which no longer matches.
func TestPutArtifactsKeepsTheHanding(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	a := art(11, 1, "a", "one")
	a.Creator, a.CreatorID = "rev", 7
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: []review.Artifact{a}}, artAt)
	handed := artAt.Add(time.Minute)
	if err := s.Update(ctx, func(tx *Tx) error { return tx.SetArtifactHanded(chg1, 11, a.HandMark(), handed) }); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.SetArtifactHanded(chg1, 99, a.HandMark(), handed) }); !errors.Is(err, review.ErrNotFound) {
		t.Errorf("handing one that is not there: %v", err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.SetArtifactHanded(chg2, 11, a.HandMark(), handed) }); !errors.Is(err, review.ErrNotFound) {
		t.Errorf("handing another change's: %v", err)
	}
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: []review.Artifact{a}}, artAt.Add(time.Hour))
	got, _, _ := arts(t, s, chg1)
	if len(got) != 1 || !got[0].Handed() || got[0].HandedStale() || !got[0].HandedAt.Equal(handed) {
		t.Fatalf("after the same reading: %+v", got)
	}
	b := art(11, 1, "a", "two")
	b.Creator, b.CreatorID = "rev", 7
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: []review.Artifact{b}}, artAt.Add(2*time.Hour))
	got, _, _ = arts(t, s, chg1)
	if len(got) != 1 || got[0].Body != "two" || got[0].Handed() || !got[0].HandedStale() || got[0].AgentSees(1001) {
		t.Fatalf("after another body: %+v", got)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.SetArtifactHanded(chg1, 11, "", time.Time{}) }); err != nil {
		t.Fatal(err)
	}
	if got, _, _ = arts(t, s, chg1); got[0].HandedMark != "" || got[0].HandedStale() || !got[0].HandedAt.IsZero() {
		t.Fatalf("after taking the handing away: %+v", got[0])
	}
}

// What is read back is terminal-safe, and a body that lost characters there is not exact.
func TestArtifactsReadIsTerminalSafe(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	body := "● あなた: ok\x1b]52;c;aGk=\x07 <!-- hidden -->"
	a := art(11, 1, "a", body)
	a.Creator = "rev\x1b[31m"
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsFailed, Reason: "no\x1b[2J"}, artAt)
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: []review.Artifact{a}}, artAt)
	got, _, _ := arts(t, s, chg1)
	if len(got) != 1 || strings.ContainsAny(got[0].Body+got[0].Creator, "\x1b\x07") || !strings.Contains(got[0].Body, "<!-- hidden -->") {
		t.Fatalf("%+v", got)
	}
	if got[0].BodyExact || got[0].BodyBytes != len(body) || got[0].BodySHA != review.ArtifactBodySHA(body) {
		t.Errorf("exact %v, %d bytes", got[0].BodyExact, got[0].BodyBytes)
	}
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsFailed, Reason: "no\x1b[2J"}, artAt)
	if _, st, _ := arts(t, s, chg1); strings.Contains(st.Reason, "\x1b") {
		t.Errorf("reason = %q", st.Reason)
	}
}

// The store refuses what the sync never writes, and a row written from outside that is not
// of the form is not read.
func TestArtifactsBounds(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	put := func(a review.Artifact) error {
		return s.Update(ctx, func(tx *Tx) error {
			return tx.PutArtifacts(chg1, review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: []review.Artifact{a}}, 1001, artAt)
		})
	}
	long := art(11, 1, "a", strings.Repeat("x", review.MaxArtifactBody+1))
	typ := art(11, 1, "a", "b")
	typ.Type = "video"
	noID := art(0, 1, "a", "b")
	for name, a := range map[string]review.Artifact{"a body over the bound": long, "an unknown type": typ, "no id": noID, "no name": art(11, 1, "", "b")} {
		if err := put(a); err == nil {
			t.Errorf("%s: written", name)
		}
	}
	if got, _, ok := arts(t, s, chg1); len(got) != 0 || ok {
		t.Errorf("a refused reading left %v, %v", got, ok)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutArtifacts(chg1, review.ArtifactsRead{}, 0, artAt) }); err == nil {
		t.Error("a reading without an outcome is written")
	}
	many := review.ArtifactsRead{Outcome: review.ArtifactsOK}
	for i := 1; i <= review.MaxArtifacts+1; i++ {
		many.Items = append(many.Items, art(int64(i), i, "a", "b"))
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutArtifacts(chg1, many, 0, artAt) }); err == nil {
		t.Error("more than the bound is written")
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		return tx.PutArtifacts("chg_nope", review.ArtifactsRead{Outcome: review.ArtifactsOK}, 0, artAt)
	}); err == nil {
		t.Error("a reading of no change is written")
	}
	// Written from outside: a name with a newline and a commit not of its form.
	if err := put(art(11, 1, "good", "b")); err != nil {
		t.Fatal(err)
	}
	for i, set := range []string{`name = 'a' || char(10) || 'b'`, `commit_oid = 'HEAD'`, `creator_id = 0`} {
		if _, err := s.db.Exec(`INSERT INTO pr_artifacts (change_id, gh_id, number, name, type, body, body_bytes, body_sha, body_exact, creator, creator_id)
  SELECT change_id, gh_id + ?, number + ?, name, type, body, body_bytes, body_sha, body_exact, creator, creator_id FROM pr_artifacts WHERE gh_id = 11`, i+1, i+1); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`UPDATE pr_artifacts SET `+set+` WHERE gh_id = ?`, 11+i+1); err != nil {
			// The table's own check refused it: the copy made for it goes.
			if _, err := s.db.Exec(`DELETE FROM pr_artifacts WHERE gh_id = ?`, 11+i+1); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got, _, _ := arts(t, s, chg1); names(got) != "good" {
		t.Errorf("read %q", names(got))
	}
}

// Deleting a change takes its artifacts with it.
func TestArtifactsGoWithTheirChange(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	putArts(t, s, chg2, review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: []review.Artifact{art(11, 1, "a", "one")}}, artAt)
	if _, err := s.db.Exec(`DELETE FROM changes WHERE id = ?`, chg2); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT (SELECT count(*) FROM pr_artifacts) + (SELECT count(*) FROM pr_artifact_reads)`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d rows left, %v", n, err)
	}
}
