package readmodel

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// The very value of an approval's whole fingerprint (openspec/changes/archive/2026-12-25-approval-flow
// design.md 3 章の 1): the approvals recorded for the browser and `approval show` have it.
//
// It is a value the code gave on 2026-12-25. Do not write it again to make the test pass.
func TestGoldenApprovalFingerprint(t *testing.T) {
	ops := []outbox.Op{ // not in their order: the order is of Seq
		{Seq: 2, Kind: outbox.KindCreatePR, Digest: strings.Repeat("b", 64)},
		{Seq: 1, Kind: outbox.KindPush, Digest: strings.Repeat("a", 64)},
	}
	if got, want := ApprovalFingerprint(ops), "78241fce3c6493e91a9013509b2e03d380164e479c024d9aa2394243ef7dbc66"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
	if got := ApprovalFingerprint(nil); got != "" {
		t.Errorf("of nothing: %s", got)
	}
}
