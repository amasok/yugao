package app

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// The sync copies the pull request's title and body to its snapshot (#166,
// openspec/changes/archive/2026-12-15-pr-edit design.md 3.3): NormalizeNL only (not made one line), the body
// cut at 65,536 bytes, text_read; one's own and another person's alike.

func snapshotOfPlan(t *testing.T, c review.Change, read review.PRRead) review.PRSnapshot {
	t.Helper()
	p, err := planSync(syncState{change: c}, read, nil, planNow, planIDs())
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range p.after {
		if op.kind == syncPutSnapshot {
			return op.snap
		}
	}
	t.Fatal("no snapshot written")
	return review.PRSnapshot{}
}

func TestPlanSyncCopiesTheTitleAndBody(t *testing.T) {
	t.Parallel()
	own := review.Change{ID: "CH", State: review.StatePublished, PRNumber: 7}
	read := review.PRRead{Complete: true, ReadAt: planReadAt, RawTitle: "  題\tの  まま ",
		RawBody: "本文\r\nです\n\n<!-- yugao:op=AAAAAAAAAAAAAAAAAAAAAA -->  \r\n"}
	s := snapshotOfPlan(t, own, read)
	if !s.TextRead || s.BodyCut || s.Title != "  題\tの  まま " || s.Body != "本文\nです\n\n<!-- yugao:op=AAAAAAAAAAAAAAAAAAAAAA -->  \n" {
		t.Errorf("copied: %+v", s)
	}
	// Another person's pull request too.
	theirs := review.Change{ID: "CH", Role: review.RoleTheirs, State: review.StateOpen, PRNumber: 7}
	if s := snapshotOfPlan(t, theirs, read); !s.TextRead || s.Body == "" {
		t.Errorf("theirs: %+v", s)
	}
	// An empty body is read too.
	read.RawBody = ""
	if s := snapshotOfPlan(t, own, read); !s.TextRead || s.Body != "" {
		t.Errorf("empty: %+v", s)
	}
}

func TestPlanSyncCutsALongBody(t *testing.T) {
	t.Parallel()
	own := review.Change{ID: "CH", State: review.StatePublished, PRNumber: 7}
	body := strings.Repeat("あ", review.MaxImportedBody/3+1) // 65,538 bytes
	s := snapshotOfPlan(t, own, review.PRRead{Complete: true, ReadAt: planReadAt, RawTitle: "題", RawBody: body})
	if !s.TextRead || !s.BodyCut || len(s.Body) > review.MaxImportedBody || !strings.HasPrefix(body, s.Body) ||
		len(s.Body)%3 != 0 {
		t.Errorf("cut: %v, %d bytes", s.BodyCut, len(s.Body))
	}
}
