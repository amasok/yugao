package wire

import (
	"strings"
	"testing"
)

// A reply approved in an English `yugao web` (stage 15 of #46, openspec/changes/archive/2026-12-20-i18n
// design-github.md 2 章): the approval is the process's language, as the TUI's is, so the
// reply's heading is English and its payload has no lang (an English approval's payload is
// the old one).
func TestWebEnglishRespondHeading(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	inEnglish(t)
	f, _, fix := fixed(t)
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	pv, err := f.s.Publish.PrepareRespond(ctx, web, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	url := "https://github.com/octo/hello/pull/1/commits/" + fix
	head := "2 にしました\n\nFixed in [" + fix[:7] + "](" + url + ")"
	if len(pv.Replies) == 0 || pv.Replies[0].Body.String() != head {
		t.Fatalf("replies = %+v, want %q", pv.Replies, head)
	}
	proof, _ := webApprove(t, f, newSoftKey(t), pv.Repo, pv)
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); err != nil {
		t.Fatalf("approve verified: %v", err)
	}
	var payload string
	if err := f.rawDB(t).QueryRow(`SELECT payload FROM outbox WHERE kind = 'reply_thread'`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(payload, `"lang"`) {
		t.Errorf("payload has lang: %s", payload)
	}
	if a := showApproval(t, f.repo.Dir, "feat/x"); a.Recorded == nil || a.Recorded.Lang != "" || a.Recorded.ApprovedBy != "user:web" {
		t.Errorf("recorded = %+v", a.Recorded)
	}
	res := f.send(t)
	if len(res.Responded) == 0 || res.Stopped != "" {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	ws := f.pulls.Writes()
	if len(ws) == 0 || ws[0].Op != "AddThreadReply" || !strings.HasPrefix(ws[0].Body, head+"\n\n<!-- yugao:op=") {
		t.Errorf("writes = %+v", ws)
	}
}
