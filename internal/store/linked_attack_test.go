//go:build !windows

package store

import (
	"fmt"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on CrossSummary.Linked (openspec/changes/archive/2026-12-10-cross-organize/design-read.md 2.2):
// DISTINCT filtering, closed changes, hostile/non-integer/out-of-range pr_number values,
// 1000/1001 boundary, and concurrent reads.

func readCrossSummary(t *testing.T, c string) (review.CrossSummary, error) {
	t.Helper()
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		return review.CrossSummary{}, err
	}
	defer r.Close()
	return r.CrossSummary(bg)
}

func TestAttackCrossSummaryLinkedBoundaryAndHostilePRNumbers(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	// Insert 999 distinct valid pr_numbers (1..999) + 2147483647 (max int32) = 1000 valid.
	// Also insert noise that MUST NOT count toward the 1000 limit or enter Linked:
	// - duplicate pr_number = 500
	// - closed changes with pr_number = 5001..5020
	// - invalid pr_number: NULL, 0, -1, 2147483648 (over int32), '1001' (text), 1002.5 (real)
	rawExec(t, c,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 999)
INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state, title,
  pr_number, created_by, created_at, updated_at)
SELECT 'c'||i, 'mine', 'main', 'b'||i, 'o','o','o','user',0,'published','t', i, 'agent:cli','x','x' FROM n`,
		change+`('cmax','mine','main','bmax','o','o','o','user',0,'published','t','agent:cli','x','x')`,
		`UPDATE changes SET pr_number = 2147483647 WHERE id = 'cmax'`,
		change+`('cdup','mine','main','bdup','o','o','o','user',0,'open','t','agent:cli','x','x')`,
		`UPDATE changes SET pr_number = 500 WHERE id = 'cdup'`,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i <= 20)
INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state, title,
  pr_number, created_by, created_at, updated_at)
SELECT 'closed'||i, 'mine', 'main', 'bc'||i, 'o','o','o','user',0,'closed','t', 5000+i, 'agent:cli','x','x' FROM n`,
		change+`('cnull','mine','main','bn','o','o','o','user',0,'open','t','agent:cli','x','x')`,
		change+`('czero','mine','main','bz','o','o','o','user',0,'open','t','agent:cli','x','x')`,
		`UPDATE changes SET pr_number = 0 WHERE id = 'czero'`,
		change+`('cneg','mine','main','bneg','o','o','o','user',0,'open','t','agent:cli','x','x')`,
		`UPDATE changes SET pr_number = -7 WHERE id = 'cneg'`,
		change+`('cbig','mine','main','bbig','o','o','o','user',0,'open','t','agent:cli','x','x')`,
		`UPDATE changes SET pr_number = 2147483648 WHERE id = 'cbig'`,
		change+`('ctext','mine','main','btext','o','o','o','user',0,'open','t','agent:cli','x','x')`,
		`UPDATE changes SET pr_number = '1001x' WHERE id = 'ctext'`,
		change+`('creal','mine','main','breal','o','o','o','user',0,'open','t','agent:cli','x','x')`,
		`UPDATE changes SET pr_number = 1002.5 WHERE id = 'creal'`,
	)

	s, err := readCrossSummary(t, c)
	if err != nil {
		t.Fatal(err)
	}
	if s.LinkedFull {
		t.Fatalf("LinkedFull = true at 1000 distinct valid PRs (len=%d)", len(s.Linked))
	}
	if len(s.Linked) != review.MaxCrossLinked {
		t.Fatalf("len(Linked) = %d, want %d", len(s.Linked), review.MaxCrossLinked)
	}
	if !s.Linked[1] || !s.Linked[500] || !s.Linked[2147483647] {
		t.Errorf("missing expected linked PRs: 1=%v 500=%v max=%v", s.Linked[1], s.Linked[500], s.Linked[2147483647])
	}
	for _, bad := range []int{0, -7, 1001, 1002, 5001} {
		if s.Linked[bad] {
			t.Errorf("unexpected PR %d in Linked", bad)
		}
	}

	// Adding one more distinct valid unclosed PR (1001st) flips LinkedFull to true and clears Linked.
	rawExec(t, c,
		change+`('c1001','mine','main','b1001','o','o','o','user',0,'open','t','agent:cli','x','x')`,
		`UPDATE changes SET pr_number = 1001 WHERE id = 'c1001'`,
	)
	s2, err := readCrossSummary(t, c)
	if err != nil {
		t.Fatal(err)
	}
	if !s2.LinkedFull || s2.Linked != nil {
		t.Fatalf("at 1001: LinkedFull=%v Linked=%v", s2.LinkedFull, s2.Linked)
	}
}

func TestAttackCrossSummaryLinkedConcurrent(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	rawExec(t, c,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 50)
INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state, title,
  pr_number, created_by, created_at, updated_at)
SELECT 'c'||i, 'mine', 'main', 'b'||i, 'o','o','o','user',0,'published','t', i, 'agent:cli','x','x' FROM n`,
	)

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := readCrossSummary(t, c)
			if err != nil {
				errs <- err
				return
			}
			if s.LinkedFull || len(s.Linked) != 50 {
				errs <- fmt.Errorf("linked = %d, full = %v", len(s.Linked), s.LinkedFull)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
