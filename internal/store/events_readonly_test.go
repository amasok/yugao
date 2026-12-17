//go:build !windows

package store

import (
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// The read-only store reads the events, and its data_version moves when another writes.
func TestReadOnlyEvents(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	v0, err := r.DataVersion(bg)
	if err != nil {
		t.Fatal(err)
	}
	rawExec(t, c, `INSERT INTO events (at, kind, change_id, count, by) VALUES ('`+fmtTime(t0)+`', 'thread_handed', '`+chg1+`', 1, 'agent')`)
	v1, err := r.DataVersion(bg)
	if err != nil {
		t.Fatal(err)
	}
	if v1 == v0 {
		t.Errorf("data_version stayed %d", v0)
	}
	var got []Event
	var epoch string
	var maxSeq int64
	if err := r.View(bg, func(tx *ReadTx) error {
		var err error
		if got, _, err = tx.Events(0, 10); err != nil {
			return err
		}
		if epoch, err = tx.EventEpoch(); err != nil {
			return err
		}
		maxSeq, err = tx.MaxEventSeq()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].By != review.EventByAgent || len(epoch) != 12 || maxSeq != 1 {
		t.Errorf("%+v %q %d", got, epoch, maxSeq)
	}
}
