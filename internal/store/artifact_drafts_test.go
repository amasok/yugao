package store

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// artifactDraftsMigration is the migration that makes artifact_drafts (its number, from 1):
// the one place to change when the migrations are put in another order.
const artifactDraftsMigration = 39

func TestArtifactDraftsMigration(t *testing.T) {
	t.Parallel()
	if len(migrations) < artifactDraftsMigration || !strings.Contains(migrations[artifactDraftsMigration-1], "CREATE TABLE artifact_drafts (") {
		t.Fatalf("migration %d does not make artifact_drafts", artifactDraftsMigration)
	}
	for i, m := range migrations {
		if i != artifactDraftsMigration-1 && strings.Contains(m, "artifact_drafts") {
			t.Errorf("migration %d names artifact_drafts too", i+1)
		}
	}
	// A store of the migration before keeps its artifacts, and has the table after.
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := openAt(artifactDraftsMigration-1, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: []review.Artifact{art(11, 1, "report", "# ok\n")}}, artAt)
	const all = `SELECT change_id, gh_id, number, name, body, body_sha FROM pr_artifacts ORDER BY gh_id`
	before := rowsDump(t, s, all)
	if _, err := s.db.Exec(`SELECT name FROM artifact_drafts`); err == nil {
		t.Fatal("the store before has artifact_drafts")
	}
	s.Close()
	if s, err = openAt(artifactDraftsMigration, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if after := rowsDump(t, s, all); after != before || !strings.Contains(after, "report") {
		t.Errorf("the artifacts changed:\n%s\nwere:\n%s", after, before)
	}
	if ds := drafts(t, s, chg1); len(ds) != 0 {
		t.Errorf("proposals after the migration: %+v", ds)
	}
}

func draft(id review.ChangeID, name, body string, by actor.Actor, at time.Time) review.ArtifactDraft {
	return review.ArtifactDraft{ChangeID: id, Name: name, Body: body, ProposedBy: by, CreatedAt: at, UpdatedAt: at}
}

func drafts(t *testing.T, s *Store, id review.ChangeID) []review.ArtifactDraft {
	t.Helper()
	var out []review.ArtifactDraft
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		out, err = tx.ArtifactDrafts(id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func putArtDraft(t *testing.T, s *Store, d review.ArtifactDraft) {
	t.Helper()
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutArtifactDraft(d) }); err != nil {
		t.Fatal(err)
	}
}

// A proposal is kept by its change and name: written again it keeps when it was first
// put; deleted it is gone; another change's is not touched.
func TestArtifactDraftsKept(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	agent := actor.AgentMCP("claude-code")
	b := draft(chg1, "b-notes", "# b\n", agent, artAt)
	b.SeenNumber, b.SeenSHA = 4, review.ArtifactBodySHA("old")
	putArtDraft(t, s, b)
	putArtDraft(t, s, draft(chg1, "a report", "# a\n", actor.UserTUI, artAt))
	putArtDraft(t, s, draft(chg2, "b-notes", "# other\n", agent, artAt))
	got := drafts(t, s, chg1)
	if len(got) != 2 || got[0].Name != "a report" || got[1].Name != "b-notes" {
		t.Fatalf("drafts = %+v", got)
	}
	if d := got[1]; d != b {
		t.Errorf("read back %+v, want %+v", d, b)
	}
	if d := got[0]; d.SeenNumber != 0 || d.SeenSHA != "" || d.ProposedBy != actor.UserTUI {
		t.Errorf("a new one read back %+v", d)
	}
	// Written again, an hour later, with nothing seen now.
	later := draft(chg1, "b-notes", "# b2\n", actor.UserTUI, artAt.Add(time.Hour))
	putArtDraft(t, s, later)
	got = drafts(t, s, chg1)
	if d := got[1]; d.Body != "# b2\n" || d.ProposedBy != actor.UserTUI || !d.CreatedAt.Equal(artAt) || !d.UpdatedAt.Equal(artAt.Add(time.Hour)) || d.SeenNumber != 0 || d.SeenSHA != "" {
		t.Errorf("written again: %+v", d)
	}
	count := func(id review.ChangeID) (n int) {
		if err := s.View(ctx, func(tx *Tx) (err error) { n, err = tx.CountArtifactDrafts(id); return }); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count(chg1) != 2 || count(chg2) != 1 {
		t.Errorf("counts = %d, %d", count(chg1), count(chg2))
	}
	del := func(id review.ChangeID, name string) error {
		return s.Update(ctx, func(tx *Tx) error { return tx.DeleteArtifactDraft(id, name) })
	}
	if err := del(chg1, "b-notes"); err != nil {
		t.Fatal(err)
	}
	if err := del(chg1, "b-notes"); !errors.Is(err, review.ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
	if err := del(chg1, "B-notes"); !errors.Is(err, review.ErrNotFound) {
		t.Errorf("deleted by another name: %v", err)
	}
	if got := drafts(t, s, chg1); len(got) != 1 || got[0].Name != "a report" {
		t.Errorf("after deleting: %+v", got)
	}
	if got := drafts(t, s, chg2); len(got) != 1 || got[0].Body != "# other\n" {
		t.Errorf("the other change's: %+v", got)
	}
}

// What is not of a proposal's form is neither written nor, written from outside, read.
func TestArtifactDraftsNotOfTheirForm(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	agent := actor.AgentMCP("x")
	for name, d := range map[string]review.ArtifactDraft{
		"a name with a path":   draft(chg1, "a/b", "b", agent, artAt),
		"a name of digits":     draft(chg1, "123", "b", agent, artAt),
		"an empty body":        draft(chg1, "n", "", agent, artAt),
		"a body too long":      draft(chg1, "n", strings.Repeat("a", review.MaxArtifactDraftBody+1), agent, artAt),
		"a body with CRLF":     draft(chg1, "n", "a\r\nb", agent, artAt),
		"a body with ESC":      draft(chg1, "n", "a\x1b[2Jb", agent, artAt),
		"a writer of no kind":  draft(chg1, "n", "b", actor.Actor("github:me"), artAt),
		"a number with no sha": {ChangeID: chg1, Name: "n", Body: "b", ProposedBy: agent, SeenNumber: 3, CreatedAt: artAt, UpdatedAt: artAt},
		"a sha with no number": {ChangeID: chg1, Name: "n", Body: "b", ProposedBy: agent, SeenSHA: "abc", CreatedAt: artAt, UpdatedAt: artAt},
	} {
		if err := s.Update(ctx, func(tx *Tx) error { return tx.PutArtifactDraft(d) }); err == nil {
			t.Errorf("%s was written", name)
		}
	}
	if got := drafts(t, s, chg1); len(got) != 0 {
		t.Fatalf("written: %+v", got)
	}
	// Rows from outside the use case: the table's own checks refuse some, the reading
	// leaves out the rest.
	ins := func(name, body, by string) error {
		_, err := s.db.Exec(`INSERT INTO artifact_drafts (change_id, name, body, proposed_by, created_at, updated_at) VALUES (?,?,?,?,?,?)`,
			string(chg1), name, body, by, fmtTime(artAt), fmtTime(artAt))
		return err
	}
	if err := ins("", "b", "agent:cli"); err == nil {
		t.Error("the table took an empty name")
	}
	if err := ins("big", strings.Repeat("a", review.MaxArtifactDraftBody+1), "agent:cli"); err == nil {
		t.Error("the table took a body over the limit")
	}
	if err := ins(strings.Repeat("n", review.MaxArtifactDraftName+1), "b", "agent:cli"); err == nil {
		t.Error("the table took a name over the limit")
	}
	for _, row := range [][3]string{{"../etc", "b", "agent:cli"}, {"evil\x1b[2J", "b", "agent:cli"}, {"esc", "a\x1b]52;c;aGk=\x07b", "agent:cli"},
		{"who", "b", "root"}, {"777", "b", "agent:cli"}} {
		if err := ins(row[0], row[1], row[2]); err != nil {
			t.Fatalf("%q: %v", row[0], err)
		}
	}
	if err := ins("fine", "b", "agent:cli"); err != nil {
		t.Fatal(err)
	}
	// The body with control characters is read as every text of the store is, made safe
	// (the driver, termsafe_driver.go): what is shown, and later sent, has none.
	got := drafts(t, s, chg1)
	if len(got) != 2 || got[0].Name != "esc" || got[1].Name != "fine" {
		t.Fatalf("read: %+v", got)
	}
	if strings.ContainsAny(got[0].Body, "\x1b\x07") {
		t.Errorf("a body read with its control characters: %q", got[0].Body)
	}
}

// The counts for the overview are those of the list, without the bodies.
func TestArtifactCounts(t *testing.T) {
	t.Parallel()
	s := openAgentStore(t)
	theirs := art(12, 2, "theirs", "t")
	theirs.Creator, theirs.CreatorID = "hanako", 7
	handed := art(13, 3, "handed", "h")
	handed.Creator, handed.CreatorID = "hanako", 7
	changed := art(14, 4, "mine-changed", "c") // one's own that another changed: not one's own
	changed.Updater, changed.UpdaterID = "hanako", 7
	putArts(t, s, chg1, review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: []review.Artifact{art(11, 1, "mine", "m"), theirs, handed, changed}}, artAt)
	if err := s.Update(ctx, func(tx *Tx) error { return tx.SetArtifactHanded(chg1, 13, handed.HandMark(), artAt) }); err != nil {
		t.Fatal(err)
	}
	counts := func(id review.ChangeID, viewer int64) (total, not int) {
		if err := s.View(ctx, func(tx *Tx) (err error) { total, not, err = tx.ArtifactCounts(id, viewer); return }); err != nil {
			t.Fatal(err)
		}
		return
	}
	if total, not := counts(chg1, 1001); total != 4 || not != 2 {
		t.Errorf("counts = %d, %d not handed; want 4, 2", total, not)
	}
	// With no account known, nothing is one's own.
	if total, not := counts(chg1, 0); total != 4 || not != 3 {
		t.Errorf("with no viewer: %d, %d; want 4, 3", total, not)
	}
	if total, not := counts(chg2, 1001); total != 0 || not != 0 {
		t.Errorf("another change: %d, %d", total, not)
	}
	// They agree with the list.
	list, _, _ := arts(t, s, chg1)
	n := 0
	for _, a := range list {
		if !a.Mine(1001) && a.HandedMark == "" {
			n++
		}
	}
	if total, not := counts(chg1, 1001); total != len(list) || not != n {
		t.Errorf("counts %d/%d, the list %d/%d", total, not, len(list), n)
	}
}
