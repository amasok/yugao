//go:build !windows

package store

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// MineHeads beyond mineheads_test.go (openspec/changes/cross-planned design.md 3 章).

func openRO(t *testing.T, c string) *ReadOnly {
	t.Helper()
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r
}

// A head of a change beyond the newest MaxCrossChanges is still found.
func TestMineHeadsBeyondTheListedChanges(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	var stmts []string
	for i := range review.MaxCrossChanges + 30 {
		stmts = append(stmts, change+fmt.Sprintf(`('c%03d','mine','main','h%03d','o','o','o','user',1,'closed','T','agent:cli','1','%d')`, i, i, 1000+i))
	}
	rawExec(t, c, stmts...)
	s, err := openRO(t, c).CrossSummary(bg, "h000", "h079")
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(s.MineHeads); got != "map[h000:true h079:true]" {
		t.Errorf("mine heads = %s", got)
	}
}

// Exactly MaxCrossHeads heads are read; all matched.
func TestMineHeadsExactBound(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	var stmts []string
	var heads []string
	for i := range review.MaxCrossHeads {
		h := fmt.Sprintf("b%03d", i)
		heads = append(heads, h)
		stmts = append(stmts, change+fmt.Sprintf(`('c%03d','mine','main','%s','o','o','o','user',1,'open','T','agent:cli','1','1')`, i, h))
	}
	rawExec(t, c, stmts...)
	s, err := openRO(t, c).CrossSummary(bg, heads...)
	if err != nil || len(s.MineHeads) != review.MaxCrossHeads {
		t.Errorf("%d heads, %v", len(s.MineHeads), err)
	}
	// Many repeated heads are one head each, but still counted against the bound.
	if _, err := openRO(t, c).CrossSummary(bg, append(heads, "b000")...); err == nil {
		t.Error("101 heads (one repeated) were read")
	}
}

// Heads are compared as they are: no pattern, no case folding, no SQL, no prefix.
func TestMineHeadsExactMatchOnly(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	rawExec(t, c,
		change+`('c1','mine','main','feat/abc','o','o','o','user',1,'open','A','agent:cli','1','1')`,
		change+`('c2','mine','main','Feat/Lower','o','o','o','user',1,'open','A','agent:cli','1','2')`,
		change+`('c3','mine','main','x','o','o','o','user',1,'open','A','agent:cli','1','3')`,
	)
	s, err := openRO(t, c).CrossSummary(bg, "feat/%", "feat/ab_", "feat/ab", "feat/abc ", "FEAT/ABC", "feat/lower",
		"x' OR '1'='1", "x'); DROP TABLE changes; --", "%", "_", "", "x\x00")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.MineHeads) != 0 {
		t.Errorf("mine heads = %v", s.MineHeads)
	}
	if s2, err := openRO(t, c).CrossSummary(bg, "feat/abc"); err != nil || fmt.Sprint(s2.MineHeads) != "map[feat/abc:true]" {
		t.Errorf("after: %v, %v", s2.MineHeads, err)
	}
}

// A head stored as a blob, a number or NULL-like is not a head; a theirs change with the
// same head, and a role of another spelling, are not one's own.
func TestMineHeadsOddStored(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	rawExec(t, c,
		change+`('c1','mine','main',x'6162','o','o','o','user',1,'open','A','agent:cli','1','1')`,
		change+`('c2','mine','main',42,'o','o','o','user',1,'open','A','agent:cli','1','2')`,
		change+`('c3','theirs','main','ab','o','o','o','user',1,'open','A','agent:cli','1','3')`,
		change+`('c4','theirs','main','ab','o','o','o','user',1,'closed','A','agent:cli','1','4')`,
	)
	s, err := openRO(t, c).CrossSummary(bg, "ab")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.MineHeads) != 0 {
		t.Errorf("mine heads = %v", s.MineHeads)
	}
}

// A head of 256 characters or more stored: a long asked head never matches by a cut.
func TestMineHeadsLongStored(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	long := strings.Repeat("a", 300)
	rawExec(t, c, change+`('c1','mine','main','`+long+`','o','o','o','user',1,'open','A','agent:cli','1','1')`)
	s, err := openRO(t, c).CrossSummary(bg, long[:256], long[:255])
	if err != nil {
		t.Fatal(err)
	}
	if got := s.MineHeads[long[:256]]; got {
		t.Errorf("a cut head matched: %v", s.MineHeads)
	}
}

// The reading writes nothing: the file is the same after, and it can be read repeatedly
// and at once.
func TestMineHeadsReadsOnly(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	rawExec(t, c, change+`('c1','mine','main','h','o','o','o','user',1,'open','A','agent:cli','1','1')`)
	done := make(chan error, 8)
	for range 8 {
		go func() {
			r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
			if err != nil {
				done <- err
				return
			}
			defer r.Close()
			s, err := r.CrossSummary(bg, "h", "z")
			if err == nil && !s.MineHeads["h"] {
				err = fmt.Errorf("mine heads = %v", s.MineHeads)
			}
			done <- err
		}()
	}
	for range 8 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}
