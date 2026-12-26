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

// Migration 45 (#419, openspec/changes/archive/2026-12-26-send-all design-link.md 4 章): the table auto_links,
// empty, and no other table changed.
func TestMigration45AddsAutoLinks(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := openAt(44, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
		t.Fatal(err)
	}
	queries := []string{`SELECT * FROM changes`,
		`SELECT name, sql FROM sqlite_master WHERE tbl_name <> 'auto_links' ORDER BY name`}
	var before []string
	for _, q := range queries {
		before = append(before, rowsDump(t, s, q))
	}
	s.Close()
	if s, err = openAt(45, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for i, q := range queries {
		if after := rowsDump(t, s, q); after != before[i] {
			t.Errorf("%s:\n%s\nwas\n%s", q, after, before[i])
		}
	}
	if v := userVersion(t, s); v != 45 {
		t.Errorf("user_version = %d", v)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM auto_links`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d rows, %v", n, err)
	}
}

// linkedWithoutAsking is chg1 linked to pull request #1 without asking, in a new store.
func linkedWithoutAsking(t *testing.T) (*Store, review.AutoLink) {
	t.Helper()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	a := review.AutoLink{ChangeID: chg1, PRNodeID: "PR_1", PRNumber: 1, HeadOID: oid("a"), ProposedBy: actor.AgentCLI, LinkedAt: t0}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		if err := tx.SetPRLink(review.SignedPRLink{ChangeID: chg1, Number: 1, NodeID: "PR_1", URL: "u", Sig: "sig"}, t0); err != nil {
			return err
		}
		return tx.PutAutoLink(a)
	}); err != nil {
		t.Fatal(err)
	}
	return s, a
}

// The record is read back; taken off, it holds for every change until the user links the
// pull request.
func TestAutoLinkRows(t *testing.T) {
	t.Parallel()
	s, a := linkedWithoutAsking(t)
	if err := s.Update(ctx, func(tx *Tx) error {
		got, ok, err := tx.AutoLink(chg1, "PR_1")
		if err != nil || !ok || got != a || got.Undone() {
			t.Errorf("read = %+v %v %v", got, ok, err)
		}
		if _, ok, err := tx.AutoLink(chg1, "PR_2"); ok || err != nil {
			t.Errorf("another pull request: %v %v", ok, err)
		}
		if u, err := tx.AutoLinkUndone("PR_1"); u || err != nil {
			t.Errorf("undone before: %v %v", u, err)
		}
		if err := tx.UnlinkPR(a, t0.Add(time.Hour)); err != nil {
			return err
		}
		if got, ok, err := tx.AutoLink(chg1, "PR_1"); err != nil || !ok || !got.UndoneAt.Equal(t0.Add(time.Hour)) {
			t.Errorf("taken off = %+v %v %v", got, ok, err)
		}
		if u, err := tx.AutoLinkUndone("PR_1"); !u || err != nil {
			t.Errorf("undone after: %v %v", u, err)
		}
		if err := tx.UnlinkPR(a, t0); !errors.Is(err, review.ErrChangeClosed) {
			t.Errorf("taken off twice: %v", err)
		}
		if err := tx.ForgetAutoLinks("PR_1"); err != nil {
			return err
		}
		if u, err := tx.AutoLinkUndone("PR_1"); u || err != nil {
			t.Errorf("undone once forgotten: %v %v", u, err)
		}
		for name, bad := range map[string]func(*review.AutoLink){
			"number": func(b *review.AutoLink) { b.PRNumber = 0 }, "node": func(b *review.AutoLink) { b.PRNodeID = "" },
			"head": func(b *review.AutoLink) { b.HeadOID = "x" }, "time": func(b *review.AutoLink) { b.LinkedAt = time.Time{} },
			"undone": func(b *review.AutoLink) { b.UndoneAt = t0 },
		} {
			b := a
			bad(&b)
			if tx.PutAutoLink(b) == nil {
				t.Errorf("a record of a bad %s was written", name)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// UnlinkPR leaves an open change with nothing of the pull request, but the threads with
// work done here, marked gone; another change's rows are not touched.
func TestUnlinkPR(t *testing.T) {
	t.Parallel()
	s, a := linkedWithoutAsking(t)
	ts := fmtTime(t0)
	thread := func(n, change, node string) string {
		id := "th_01J0000000000000000000000" + n
		if _, err := s.db.Exec(`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin, gh_node_id, gh_subject,
  gh_awaiting, gh_can_reply, gh_can_resolve, resolve_on_send) VALUES (?,?,'open','github:rev',?,?,'github',?,'line',1,1,1,1)`, id, change, ts, ts, node); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`INSERT INTO comments (id, thread_id, author, state, body, created_at, updated_at, origin)
  VALUES (?,?,'github:rev','sent_local','b',?,?,'github')`, "cm_"+n+change[len(change)-1:], id, ts, ts); err != nil {
			t.Fatal(err)
		}
		return id
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg2, "feat/y")) }); err != nil {
		t.Fatal(err)
	}
	copied, comment, fixed := thread("A", chg1, "N1"), thread("B", chg1, "N2"), thread("C", chg1, "N3")
	said, asked, planned := thread("D", chg1, "N4"), thread("E", chg1, "N5"), thread("F", chg1, "N6")
	other := thread("G", chg2, "N7")
	local := "th_01J0000000000000000000000H"
	for _, q := range []string{
		`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at) VALUES ('` + local + `','` + chg1 + `','open','user:tui','` + ts + `','` + ts + `')`,
		`INSERT INTO comments (id, thread_id, author, state, body, created_at, updated_at) VALUES ('cm_x','` + comment + `','user:tui','sent_local','b','` + ts + `','` + ts + `')`,
		`INSERT INTO fix_links (thread_id, oid, source, linked_by, linked_at) VALUES ('` + fixed + `','` + oid("d") + `','explicit','agent:cli','` + ts + `')`,
		`INSERT INTO agent_messages (id, change_id, author, body, thread_id, created_at) VALUES ('msg_1','` + chg1 + `','user:tui','a','` + said + `','` + ts + `')`,
		`INSERT INTO agent_requests (id, change_id, kind, threads, head_oid, state, created_by, created_at, updated_at)
  VALUES ('req_1','` + chg1 + `','reply','["` + asked + `"]','o','done','user:tui','` + ts + `','` + ts + `')`,
		`INSERT INTO thread_plans (thread_id, change_id, body, written_by, version, state, created_at, updated_at)
  VALUES ('` + planned + `','` + chg1 + `','p','agent:cli',1,'waiting','` + ts + `','` + ts + `')`,
		`INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, state, created_at, updated_at)
  VALUES ('rp_1','` + chg1 + `','` + copied + `','r','user:tui','draft','` + ts + `','` + ts + `'),
         ('rp_2','` + chg2 + `','` + other + `','r','user:tui','draft','` + ts + `','` + ts + `')`,
		`INSERT INTO send_seen (change_id, item, digest, seen_at, mac) VALUES ('` + chg1 + `','push','d','` + ts + `','m'), ('` + chg2 + `','push','d','` + ts + `','m')`,
		`INSERT INTO artifact_drafts (change_id, name, body, proposed_by, created_at, updated_at) VALUES ('` + chg1 + `','n','b','agent:cli','` + ts + `','` + ts + `')`,
		`UPDATE changes SET stack_number = 3, stack_position = 1, stack_size = 2, proposed_reviewers = '["rev"]' WHERE id = '` + chg1 + `'`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	title := "直した題"
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.PutPRSnapshot(review.PRSnapshot{ChangeID: chg1, Number: 1, NodeID: "PR_1", State: review.PROpen, HeadOID: oid("a"), ReadAt: t0, SyncedAt: t0}); err != nil {
			return err
		}
		if err := tx.PutPREdit(review.PREdit{ChangeID: chg1, Title: &title, SeenTitle: review.TextDigest("前の題"), CreatedBy: actor.AgentCLI, CreatedAt: t0, UpdatedAt: t0}); err != nil {
			return err
		}
		return tx.UnlinkPR(a, t0.Add(time.Hour))
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.View(ctx, func(tx *Tx) error {
		c, err := tx.Change(chg1)
		if err != nil {
			return err
		}
		if c.State != review.StateOpen || c.PRNumber != 0 || c.PRNodeID != "" || c.PRURL != "" || c.PRLinkSig != "" || c.Stack != (review.StackRef{}) {
			t.Errorf("change = %+v", c)
		}
		if names, _, err := tx.ProposedReviewers(chg1); err != nil || len(names) != 0 {
			t.Errorf("reviewers = %v %v", names, err)
		}
		if _, err := tx.Thread(review.ThreadID(copied)); !errors.Is(err, review.ErrNotFound) {
			t.Errorf("a thread only copied stays: %v", err)
		}
		for _, id := range []string{comment, fixed, said, asked, planned} {
			th, err := tx.Thread(review.ThreadID(id))
			if err != nil {
				t.Errorf("%s: %v", id, err)
				continue
			}
			if !th.GH.Gone || th.GH.Awaiting || th.GH.CanReply || th.GH.CanResolve || th.ResolveOnSend {
				t.Errorf("%s = %+v", id, th)
			}
		}
		if th, err := tx.Thread(review.ThreadID(local)); err != nil || th.GH.Gone {
			t.Errorf("a local thread = %+v %v", th, err)
		}
		if th, err := tx.Thread(review.ThreadID(other)); err != nil || th.GH.Gone {
			t.Errorf("another change's thread = %+v %v", th, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"pr_snapshots", "pr_edits", "artifact_drafts"} {
		if got := rowsDump(t, s, `SELECT change_id FROM `+table); got != "" {
			t.Errorf("%s keeps %q", table, got)
		}
	}
	for _, table := range []string{"gh_replies", "send_seen"} {
		if got := rowsDump(t, s, `SELECT change_id FROM `+table); strings.Contains(got, chg1) || !strings.Contains(got, chg2) {
			t.Errorf("%s has %q", table, got)
		}
	}
}
