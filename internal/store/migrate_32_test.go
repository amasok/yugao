package store

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 32 (#253): the threads and the plans there are read the same after it, and none
// is about the title or the body.
func TestMigration32BodyThreads(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 32 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:31])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
		t.Fatal(err)
	}
	at := "'" + fmtTime(t0) + "'"
	const line, whole, github = th1, "th_01J00000000000000000000002", "th_01J00000000000000000000003"
	for _, q := range []string{
		`INSERT INTO threads (id, change_id, state, path, side, start_line, line, commit_oid, base_oid, outdated, created_by, created_at, updated_at)
  VALUES ('` + line + `','` + chg1 + `','open','a.go','RIGHT',3,4,'` + oid("a") + `','` + oid("b") + `',1,'user:tui',` + at + `,` + at + `)`,
		`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at) VALUES ('` + whole + `','` + chg1 + `','resolved','user:tui',` + at + `,` + at + `)`,
		`INSERT INTO threads (id, change_id, state, origin, gh_node_id, gh_subject, created_by, created_at, updated_at)
  VALUES ('` + github + `','` + chg1 + `','open','github','PRRT_1','conversation','github',` + at + `,` + at + `)`,
		`INSERT INTO thread_plans (thread_id, change_id, body, written_by, version, state, created_at, updated_at)
  VALUES ('` + line + `','` + chg1 + `','対応案','agent:cli',2,'waiting',` + at + `,` + at + `)`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	s.Close()

	o.migs = all // (this build reads the columns added after 32 too)
	if s, err = o.openPath(ctx, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.View(ctx, func(tx *Tx) error {
		ths, err := tx.Threads(chg1)
		if err != nil {
			return err
		}
		if len(ths) != 3 {
			t.Fatalf("%d threads", len(ths))
		}
		for _, th := range ths {
			if th.About != nil {
				t.Errorf("%s is about %+v", th.ID, th.About)
			}
			want := anchor.Anchor{Path: "a.go", Side: anchor.Right, StartLine: 3, Line: 4, CommitOID: oid("a")}
			if string(th.ID) == line && (th.Anchor == nil || *th.Anchor != want || !th.Outdated) {
				t.Errorf("the line's thread = %+v", th)
			}
			if string(th.ID) != line && (th.Anchor != nil || th.Outdated) {
				t.Errorf("%s = %+v", th.ID, th)
			}
		}
		p, ok, err := tx.Plan(line)
		if err != nil || !ok || p.Body != "対応案" || p.Version != 2 || p.State != review.PlanWaiting {
			t.Errorf("the plan = %+v, %v, %v", p, ok, err)
		}
		if _, ok, err := tx.BodyTexts(chg1); ok || err != nil {
			t.Errorf("texts before the first thread: %v, %v", ok, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// A thread about the body is read as it was written, moved only by MoveBodyThread, and the
// texts of its lines are the last put.
func TestBodyThreadRoundTrip(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	const title, line = th1, "th_01J00000000000000000000002"
	const plain = "th_01J00000000000000000000003"
	mk := func(id string, p *review.BodyPlace) review.Thread {
		return review.Thread{ID: review.ThreadID(id), ChangeID: chg1, State: review.ThreadOpen, About: p, CreatedBy: actor.UserTUI, CreatedAt: t0, UpdatedAt: t0}
	}
	place := review.BodyPlace{Part: review.PartBody, StartLine: 2, Line: 3, Quote: "b\nc"}
	texts := review.BodyTexts{Title: "題", Body: "a\nb\nc"}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/a")); err != nil {
			return err
		}
		for _, th := range []review.Thread{mk(title, &review.BodyPlace{Part: review.PartTitle, Quote: "題"}), mk(line, &place), mk(plain, nil)} {
			if err := tx.InsertThread(th); err != nil {
				return err
			}
		}
		return tx.PutBodyTexts(chg1, texts, t0)
	}); err != nil {
		t.Fatal(err)
	}
	read := func(id string) review.Thread {
		t.Helper()
		var out review.Thread
		if err := s.View(ctx, func(tx *Tx) (err error) {
			out, err = tx.Thread(review.ThreadID(id))
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := read(line); !reflect.DeepEqual(got.About, &place) || got.Anchor != nil || got.Outdated {
		t.Fatalf("read %+v", got)
	}
	if got := read(title).About; got == nil || *got != (review.BodyPlace{Part: review.PartTitle, Quote: "題"}) {
		t.Fatalf("read %+v", got)
	}
	moved := review.BodyPlace{Part: review.PartBody, StartLine: 5, Line: 5, Quote: "other", Changed: true}
	now := review.BodyTexts{Title: "新", Body: "x"}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.MoveBodyThread(line, moved); err != nil {
			return err
		}
		return tx.PutBodyTexts(chg1, now, t0)
	}); err != nil {
		t.Fatal(err)
	}
	// Its state written, with a place carried by whoever read it before: the place stays.
	if err := s.Update(ctx, func(tx *Tx) error {
		th := mk(line, &place)
		th.State = review.ThreadResolved
		return tx.UpdateThread(th)
	}); err != nil {
		t.Fatal(err)
	}
	want := moved
	want.Quote = place.Quote // the text it was made on is never written again
	if got := read(line); got.State != review.ThreadResolved || !reflect.DeepEqual(got.About, &want) || got.Outdated {
		t.Errorf("after moving: %+v %+v", got, got.About)
	}
	if err := s.View(ctx, func(tx *Tx) error {
		got, ok, err := tx.BodyTexts(chg1)
		if !ok || got != now {
			t.Errorf("texts = %+v, %v", got, ok)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.MoveBodyThread(plain, moved) }); err == nil {
		t.Error("a thread on the whole change was moved")
	}
	// The store's own bounds.
	for _, p := range []review.BodyPlace{{Part: "x", Quote: "q"}, {Part: review.PartBody, Quote: strings.Repeat("あ", 1366)}} {
		if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertThread(mk("th_01J00000000000000000000009", &p)) }); err == nil {
			t.Errorf("a %s thread with a quote of %d bytes was written", p.Part, len(p.Quote))
		}
	}
	both := mk("th_01J00000000000000000000009", &place)
	both.Anchor = &anchor.Anchor{Path: "a.go", Side: anchor.Right, StartLine: 1, Line: 1, CommitOID: oid("a")}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertThread(both) }); err == nil {
		t.Error("a thread both on the diff and about the body was written")
	}
}
