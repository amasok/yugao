package tui

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// X on a published change (issue #18, design.md 4.1, 5.2).

func (f *pubFixture) rawStore(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(f.repo.Dir, ".git", "yugao", "yugao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// While the pull request is open, X does not close the change, and asks nothing.
func TestAttackCloseRefusedWhilePROpen(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	f := newPubFixture(t)
	f.publishedBefore(t)
	f.pulls.EditReview(1, func(d *fakegithub.ReviewData) { d.HeadOID = f.repo.OID("feat/x") })
	r := start(t, f.syncOptions())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("─ GitHub ─ 取り込んだ")
	r.key("X")
	r.waitFor("PR が閉じられたときだけ閉じられます")
	r.key("y")
	sum, err := f.tui.Query.Summary(context.Background(), me, f.change)
	if err != nil || sum.State != "published" {
		t.Fatalf("summary = %+v, %v", sum, err)
	}
}

// A merged pull request with an operation held or failed: X discards it, then closes, and
// the closer is the user's.
func TestAttackCloseMergedDiscardsHeldOps(t *testing.T) {
	for _, state := range []string{"held", "failed"} {
		t.Run(state, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			f := newPubFixture(t)
			f.publishedBefore(t)
			f.pulls.EditReview(1, func(d *fakegithub.ReviewData) { d.HeadOID = f.repo.OID("feat/x") })
			f.pulls.SetState(1, "MERGED")
			if _, err := f.rawStore(t).Exec(`UPDATE outbox SET state = ? WHERE kind = 'push_branch'`, state); err != nil {
				t.Fatal(err)
			}
			r := start(t, f.syncOptions())
			r.waitFor("feat/x → main")
			r.key("enter")
			r.waitFor("PR は閉じられています (X で変更を閉じる)")
			r.key("X")
			r.waitFor("送れていない操作を捨てて、この変更を閉じます (y/N)")
			r.key("y")
			r.waitFor("閉じました")
			sum, err := f.tui.Query.Summary(context.Background(), me, f.change)
			if err != nil || sum.State != "closed" || sum.ClosedBy != string(me) {
				t.Fatalf("summary = %+v, %v", sum, err)
			}
			var n int
			if err := f.rawStore(t).QueryRow(`SELECT count(*) FROM outbox WHERE state IN ('held','failed')`).Scan(&n); err != nil || n != 0 {
				t.Errorf("%d operations left (%v)", n, err)
			}
		})
	}
}
