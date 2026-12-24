package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 31 (#274): the threads get when an agent last wrote a proposal on them, of the
// rows before the last time known: of a proposal waiting, kept as a version or thrown away
// when it was written, of one taken when it was taken. The user's own count for nothing.
func TestMigration31ProposedAt(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 31 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:30])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
		t.Fatal(err)
	}
	at := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Minute) }
	ts := func(n int) string { return "'" + fmtTime(at(n)) + "'" }
	reply := func(th, id, by, state, updated, accepted string) string {
		return `INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, state, created_at, updated_at, accepted_at)
  VALUES ('` + id + `','` + chg1 + `','` + th + `','b','` + by + `',0,'` + state + `',` + ts(1) + `,` + updated + `,` + accepted + `)`
	}
	plan := func(th, by, state, updated, accepted string) string {
		return `INSERT INTO thread_plans (thread_id, change_id, body, written_by, version, state, created_at, updated_at, accepted_at)
  VALUES ('` + th + `','` + chg1 + `','p','` + by + `',1,'` + state + `',` + ts(1) + `,` + updated + `,` + accepted + `)`
	}
	id := func(c string) string { return "th_01J0000000000000000000000" + c }
	cases := []struct {
		name string
		row  string // ("" none)
		want time.Time
	}{
		{"none", "", time.Time{}},
		{"a reply waiting", reply(id("B"), "rp_b", "agent:cli", "draft", ts(5), "NULL"), at(5)},
		{"a reply taken", reply(id("C"), "rp_c", "agent:cli", "draft", ts(9), ts(7)), at(7)},
		{"a reply sent", reply(id("D"), "rp_d", "agent:cli", "posted", ts(9), ts(6)), at(6)},
		{"the user's draft", reply(id("E"), "rp_e", "user:tui", "draft", ts(5), "NULL"), time.Time{}},
		{"a plan accepted", plan(id("F"), "agent:cli", "accepted", ts(3), ts(8)), at(3)},
		{"a plan edited", plan(id("G"), "user:tui", "accepted", ts(8), ts(8)), at(8)},
		{"a version kept", `INSERT INTO proposal_versions (thread_id, kind, version, body, written_by, created_at)
  VALUES ('` + id("H") + `','reply',1,'b','agent:cli',` + ts(4) + `)`, at(4)},
		{"a record of an edit", `INSERT INTO agent_messages (id, change_id, author, kind, body, thread_id, created_at)
  VALUES ('msg_1','` + chg1 + `','agent:cli','edited','x','` + id("J") + `',` + ts(2) + `)`, at(2)},
	}
	ids := []string{id("A"), id("B"), id("C"), id("D"), id("E"), id("F"), id("G"), id("H"), id("J")}
	for i, c := range cases {
		if _, err := s.db.Exec(`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at) VALUES (?,?,'open','user:tui',?,?)`,
			ids[i], chg1, fmtTime(t0), fmtTime(t0)); err != nil {
			t.Fatal(err)
		}
		if c.row != "" {
			if _, err := s.db.Exec(c.row); err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
		}
	}
	s.Close()

	o.migs = all[:31]
	if s, err = o.openPath(ctx, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	proposed := func(th string) time.Time {
		t.Helper()
		var out time.Time
		if err := s.View(ctx, func(tx *Tx) error {
			talks, err := tx.ThreadTalks(chg1)
			out = talks[review.ThreadID(th)].ProposedAt
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	for i, c := range cases {
		if got := proposed(ids[i]); !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}

	// From now on the agents' writing alone moves it, and only forward (on the schema the
	// writing is of).
	s.Close()
	o.migs = all
	if s, err = o.openPath(ctx, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r := review.GHReply{ID: "rp_a", ChangeID: chg1, ThreadID: review.ThreadID(ids[0]), Body: "案", WrittenBy: actor.AgentCLI,
		State: review.ReplyDraft, Version: 1, CreatedAt: at(10), UpdatedAt: at(10)}
	p := review.ThreadPlan{ThreadID: r.ThreadID, ChangeID: chg1, Body: "対応案", WrittenBy: actor.AgentCLI, Version: 1,
		State: review.PlanWaiting, CreatedAt: at(12), UpdatedAt: at(12)}
	for _, step := range []struct {
		name string
		do   func(*Tx) error
		want time.Time
	}{
		{"proposed", func(tx *Tx) error { return tx.InsertReply(r) }, at(10)},
		{"a plan put", func(tx *Tx) error { return tx.InsertPlan(p) }, at(12)},
		{"the reply tied again", func(tx *Tx) error { return tx.UpdateReply(r) }, at(12)},
		{"the plan edited", func(tx *Tx) error {
			p.WrittenBy, p.State, p.AcceptedAt, p.UpdatedAt = actor.UserTUI, review.PlanAccepted, at(20), at(20)
			return tx.UpdatePlan(p)
		}, at(12)},
		{"the reply taken", func(tx *Tx) error {
			r.Picked, r.AcceptedAt, r.UpdatedAt = true, at(21), at(21)
			return tx.UpdateReply(r)
		}, at(12)},
		{"the reply deleted", func(tx *Tx) error { return tx.DeleteReply(r.ID) }, at(12)},
	} {
		if err := s.Update(ctx, step.do); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if got := proposed(ids[0]); !got.Equal(step.want) {
			t.Errorf("%s: %v, want %v", step.name, got, step.want)
		}
	}
}
