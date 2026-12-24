package store

import (
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 27 (openspec/changes/archive/2026-12-22-review-layout design-thread.md 6 章): thread_plans,
// proposal_versions, gh_replies.version and agent_messages' proposal_kind and
// proposal_version. The rows before it read as version 1 and as no kind.
func TestMigration27KeepsTheRows(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 27 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:26])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	ts := fmtTime(t0)
	th := review.PrefixThread + "01J0000000000000000000000A"
	rp := review.PrefixReply + "01J0000000000000000000000A"
	for _, q := range []string{
		`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at, origin, gh_node_id, gh_subject)
  VALUES ('` + th + `','` + chg1 + `','open','github:rev','` + ts + `','` + ts + `','github','PRRT_1','line')`,
		`INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, state, created_at, updated_at)
  VALUES ('` + rp + `','` + chg1 + `','` + th + `','b','agent:cli','draft','` + ts + `','` + ts + `')`,
		`INSERT INTO agent_messages (id, change_id, author, kind, body, created_at) VALUES ('msg_1','` + chg1 + `','agent:cli','discarded','x','` + ts + `')`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	s.Close()

	o.migs = all
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.View(ctx, func(tx *Tx) error {
		r, ok, err := tx.Reply(rp)
		if err != nil || !ok || r.Version != 1 {
			t.Errorf("reply after 27 = %+v %v %v", r, ok, err)
		}
		if _, ok, err := tx.Plan(review.ThreadID(th)); err != nil || ok {
			t.Errorf("a plan out of nothing: %v %v", ok, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var kind string
	var ver int
	if err := s.db.QueryRow(`SELECT coalesce(proposal_kind, ''), coalesce(proposal_version, 0) FROM agent_messages WHERE id = 'msg_1'`).Scan(&kind, &ver); err != nil {
		t.Fatal(err)
	}
	if kind != "" || ver != 0 {
		t.Errorf("message after 27: kind %q version %d", kind, ver)
	}
}
