package app

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// Above the store an operation of no approval kind is no publish_pr's: it is not sent, and
// is no sending (#340; the store reads the first stage's rows as publish_pr's).
func TestEmptyApprovalKindIsRefused(t *testing.T) {
	t.Parallel()
	s := &sender{handlers: opHandlers}
	for _, k := range allKinds {
		if _, ok := s.handlerOf(outbox.Op{Kind: k}); ok {
			t.Errorf("%s of no approval kind has a handler", k)
		}
	}
	if s.approvalKnown("") {
		t.Error("no approval kind is known")
	}
	push := outbox.Op{ApprovalID: "apv_1", Kind: outbox.KindPush, State: outbox.Done, UpdatedAt: minuteAt(1),
		Push: &outbox.PushPayload{OID: strings.Repeat("a", 40)}}
	if got := sendingsOf([]outbox.Op{push}); len(got) != 0 {
		t.Errorf("sendings = %+v", got)
	}
	if got := headsSent([]outbox.Op{push}, ""); len(got) != 0 {
		t.Errorf("heads = %+v", got)
	}
	push.ApprovalKind = outbox.ApprovalPublish
	if len(sendingsOf([]outbox.Op{push})) != 1 || len(headsSent([]outbox.Op{push}, "")) != 1 {
		t.Error("publish_pr's push is no sending")
	}
}
