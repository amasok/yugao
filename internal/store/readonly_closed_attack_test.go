//go:build !windows

package store

import (
	"fmt"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// The dashboard's is:closed reads one's own closed changes, the newest 20, and nothing
// else: not the open ones, not other people's (role theirs), not more than the limit.
func TestCrossSummaryClosedNewest20(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	id := func(n int) string { return fmt.Sprintf("chg_01J0000000000000000%07d", n) }
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var stmts []string
	for i := 1; i <= review.MaxCrossClosed+5; i++ {
		stmts = append(stmts, change+fmt.Sprintf(`('%s','mine','main','feat/c%d','o','o','o','user',1,'closed','Closed %d','agent:cli','x','%s')`,
			id(i), i, i, base.Add(time.Duration(i)*time.Hour).Format(time.RFC3339)))
	}
	stmts = append(stmts,
		change+`('`+id(900)+`','mine','main','feat/open','o','o','o','user',1,'open','Open','agent:cli','x','2026-06-01T00:00:00Z')`,
		change+`('`+id(901)+`','theirs','main','feat/their','o','o','o','user',1,'closed','Theirs','agent:cli','x','2026-06-01T00:00:00Z')`,
	)
	rawExec(t, c, stmts...)
	s := attackSummary(t, c)
	if len(s.Closed) != review.MaxCrossClosed {
		t.Fatalf("closed = %d, want %d", len(s.Closed), review.MaxCrossClosed)
	}
	if s.Closed[0].ID != id(review.MaxCrossClosed+5) || s.Closed[len(s.Closed)-1].ID != id(6) {
		t.Errorf("closed is not the newest 20, newest first: first %s last %s", s.Closed[0].ID, s.Closed[len(s.Closed)-1].ID)
	}
	for _, ch := range s.Closed {
		if ch.State != "closed" || ch.ID == id(900) || ch.ID == id(901) {
			t.Errorf("closed has %+v", ch)
		}
	}
	for _, ch := range s.Changes {
		if ch.State == "closed" {
			t.Errorf("a closed change is in Changes: %+v", ch)
		}
	}
	if len(s.Changes) != 1 || s.Changes[0].ID != id(900) {
		t.Errorf("changes = %+v, want the one open change", s.Changes)
	}
}

// A store with no closed change reads no Closed, and one whose pr_number is not an integer
// still reads (the number is 0).
func TestCrossSummaryClosedNoneAndOddPR(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	if s := attackSummary(t, c); len(s.Closed) != 0 {
		t.Errorf("closed = %+v", s.Closed)
	}
	rawExec(t, c, change+`('chg_01J0000000000000000000ZZZZ','mine','main','feat/z','o','o','o','user',1,'closed','Z','agent:cli','x','2026-02-01T00:00:00Z')`,
		`UPDATE changes SET pr_number = 'seven' WHERE id = 'chg_01J0000000000000000000ZZZZ'`)
	s := attackSummary(t, c)
	if len(s.Closed) != 1 || s.Closed[0].PRNumber != 0 || s.Closed[0].Title != "Z" {
		t.Errorf("closed = %+v", s.Closed)
	}
}
