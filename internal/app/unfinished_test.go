package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// #24: a refusal for an unfinished operation says which key moves on.
func TestUnfinishedErrNamesTheKey(t *testing.T) {
	op := func(kind outbox.ApprovalKind, st outbox.State) outbox.Op {
		return outbox.Op{ApprovalKind: kind, State: st}
	}
	stuck := func(ops ...outbox.Op) opsState { return opsState{stuck: ops, all: ops} }
	for _, tc := range []struct {
		name string
		s    opsState
		want string
	}{
		{"being sent", opsState{blocking: true}, "送り出しの途中です。送り終えてから F で取り込んでください (止まっているときは r で送る)"},
		{"a held merge", stuck(op(outbox.ApprovalMerge, outbox.Held)),
			"保留の merge があります。x で保留の merge を捨ててから F で取り込んでください"},
		{"a failed merge", stuck(op(outbox.ApprovalMerge, outbox.Failed)),
			"失敗した merge があります。x で失敗した merge を捨ててから F で取り込んでください"},
		{"a failed reply", stuck(op(outbox.ApprovalRespond, outbox.Failed)),
			"失敗した送り出しの操作があります。r でもう一度送るか、x で失敗した送り出しの操作を捨ててから F で取り込んでください"},
		{"held and failed replies", stuck(op(outbox.ApprovalRespond, outbox.Held), op(outbox.ApprovalRespond, outbox.Failed)),
			"保留・失敗の送り出しの操作があります。r でもう一度送るか、x で保留・失敗の送り出しの操作を捨ててから"},
		{"a held reply", stuck(op(outbox.ApprovalRespond, outbox.Held)),
			"保留の送り出しの操作があります。x で保留の送り出しの操作を捨ててから F で"},
	} {
		err := unfinishedErr(tc.s, " F で取り込んでください")
		if !errors.Is(err, ErrUnfinished) {
			t.Errorf("%s: %v is not ErrUnfinished", tc.name, err)
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %q, want %q", tc.name, err.Error(), tc.want)
		}
	}
}
