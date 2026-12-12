package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
)

func hexOID(i int) string { return fmt.Sprintf("%040x", i+1) }

// The commits kept for a theirs change are at most review.MaxKeepRefs, the newest threads'
// first, each once, whole oids only. The change's own head and base come first: the head
// ref may already be a newer fetch's.
func TestAttackKeepOIDsBounded(t *testing.T) {
	t.Parallel()
	t0 := time.Unix(1_700_000_000, 0)
	c := review.Change{HeadOID: hexOID(9999), BaseOID: hexOID(9996), ReviewedOID: hexOID(9998), StartOID: hexOID(9997)}
	var ths []review.Thread
	for i := range 200 {
		ths = append(ths, review.Thread{CreatedAt: t0.Add(time.Duration(i) * time.Minute), BaseOID: hexOID(100000 + i),
			Anchor: &anchor.Anchor{CommitOID: hexOID(i)}})
	}
	out := keepOIDs(c, ths)
	if len(out) != review.MaxKeepRefs {
		t.Fatalf("len = %d, want %d", len(out), review.MaxKeepRefs)
	}
	seen := map[string]bool{}
	for _, o := range out {
		if seen[o] {
			t.Errorf("%s twice", o)
		}
		seen[o] = true
	}
	if out[0] != c.HeadOID || out[1] != c.BaseOID || out[2] != c.ReviewedOID || out[3] != c.StartOID {
		t.Errorf("the head, base, reviewed and start come first: %v", out[:4])
	}
	// The newest thread is kept, the oldest is not.
	if !seen[hexOID(199)] {
		t.Error("the newest thread's commit was dropped")
	}
	if seen[hexOID(0)] {
		t.Error("the oldest thread's commit was kept past the bound")
	}
	// Oids of no form are never passed to git.
	bad := []review.Thread{{CreatedAt: t0, BaseOID: "--delete", Anchor: &anchor.Anchor{CommitOID: strings.Repeat("Z", 40)}},
		{CreatedAt: t0, BaseOID: "abc"}, {CreatedAt: t0}}
	if got := keepOIDs(review.Change{HeadOID: "-x"}, bad); len(got) != 0 {
		t.Errorf("kept %v", got)
	}
}
