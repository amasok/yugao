package app

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// A reply a look found on GitHub is sent: its record goes as one yugao saw answered.
func TestAttackSendSeenRecordFoundDrops(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, line, _ := fixed(t)
	item := review.ThreadItemName(review.ThreadID(line.ID))
	if _, err := f.review.DraftReply(ctx, pubUser, line.ID, "自分で"); err != nil {
		t.Fatal(err)
	}
	f.approveRespond(t, false)
	id := f.query1(t, `SELECT id FROM outbox WHERE kind = 'reply_thread'`)
	var op outbox.Op
	if err := (testStore{f.st}).View(ctx, func(tx ReadTx) error {
		var err error
		op, err = tx.Op(id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	found := []outbox.FoundOp{{Op: op, Result: outbox.Result{At: f.clock.Now()}}}
	if err := f.publish.sender().recordFound(ctx, found); err != nil {
		t.Fatal(err)
	}
	if got := f.query1(t, `SELECT state FROM outbox WHERE id = ?`, id); got != "done" {
		t.Fatalf("the op is %s", got)
	}
	if n := f.seenRows(t, item); n != 0 {
		t.Errorf("%d records of a reply found sent", n)
	}
}
