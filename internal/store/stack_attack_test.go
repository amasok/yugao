//go:build !windows

package store

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Another person's change with the columns the stacks read in no form at all: the summary
// is still read, and what is read is cut or nothing.
func TestCrossSummaryLayersHostileAttack(t *testing.T) {
	t.Parallel()
	a, b := oid("a"), oid("b")
	const id = "chg_01J0000000000000000000000D"
	huge := strings.Repeat("h", 1<<20)
	c := gitDir(t, true)
	rawExec(t, c,
		change+`('`+id+`','theirs','main','feat/d','`+b+`','`+b+`','`+a+`','user',1,'open','T','agent:cli','2031-01-02T00:00:00Z','2031-01-02T00:00:00Z')`,
		`UPDATE changes SET pr_number = 12, head_branch = '`+huge+`', base_branch = x'1b5b324a', created_at = x'00',
  under_oid = '`+huge+`', base_oid = 7, stack_number = 'x', stack_position = x'01', stack_size = 9223372036854775807`,
		`INSERT INTO pr_snapshots (`+snapshotCols12Names+`) VALUES ('`+id+`',12,'PR_1','OPEN',0,'`+a+`','main','`+huge+`',NULL,'`+huge+`','[]',
  'not json','[]','U','me',1,'x','x','')`,
	)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.TheirsOpen) != 1 {
		t.Fatalf("%d of other people's", len(s.TheirsOpen))
	}
	th := s.TheirsOpen[0]
	l := th.Layer
	if l.UnderOID != "" || l.BaseOID != "" || l.Stack != (review.StackRef{}) || !l.CreatedAt.IsZero() || th.Checks != "" {
		t.Errorf("theirs: %+v", l)
	}
	for name, v := range map[string]string{"head": th.HeadBranch, "decision": th.ReviewDecision, "merge state": l.MergeState} {
		if len(v) > maxCrossText {
			t.Errorf("%s of %d bytes", name, len(v))
		}
	}
}
