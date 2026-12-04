package ghsync

import (
	"context"
	"testing"
)

// The reading reports GitHub's points as the answer gave them (the agents' syncs stop on
// them: design.md 2.1).
func TestImporterReportsRate(t *testing.T) {
	imp, _, pulls, link := newImporter(t)
	pulls.SetRate(5000, 900)
	_, r, err := imp.ReadPR(context.Background(), link)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Known || r.Limit != 5000 || r.Remaining != 900 || !r.Low(imp.Now()) {
		t.Errorf("rate = %+v", r)
	}
}
