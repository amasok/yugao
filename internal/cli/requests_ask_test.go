package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The text of agent requests and agent wait names a change before its PR (a request in
// one line, #243) by its id, never as pr:0.
func TestWriteRequestsBeforePR(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	rs := []readmodel.Request{
		{ID: "req_1", ChangeID: "chg_local", Kind: "ask", State: "queued", CreatedAt: at},
		{ID: "req_2", ChangeID: "chg_pr", PR: 61, Kind: "reply", State: "queued", Threads: []string{"th_1"}, CreatedAt: at, Origin: readmodel.OriginAuto},
	}
	var b strings.Builder
	writeRequests(&b, i18n.Ja, rs, false)
	out := b.String()
	// The one yugao asked by the user's setting says so (#257), the user's does not.
	if strings.Count(out, "(自動)") != 1 || !strings.Contains(out, "対象のスレッド 1 (自動)") {
		t.Errorf("who asked:\n%s", out)
	}
	if strings.Contains(out, "pr:0") || !strings.Contains(out, " ask chg_local queued") || !strings.Contains(out, " reply pr:61 queued") {
		t.Errorf("out:\n%s", out)
	}
}
