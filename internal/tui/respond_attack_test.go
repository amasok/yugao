package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// A draft changed (from another process) after the screen opened is not sent as the screen
// showed it: y fails, the screen opens again with the new text, and nothing goes to GitHub
// until y is pressed on that.
func TestSendRepliesChangedAfterOpening(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	f := newPubFixture(t)
	r := start(t, f.syncOptions())
	draftedOnScreen(t, f, r)
	f.pulls.EditReview(1, func(d *fakegithub.ReviewData) {
		d.Latest = []fakegithub.Review{{Author: "rev", Association: "MEMBER", State: "CHANGES_REQUESTED"}}
	})
	r.key("S")
	r.waitFor("返信を送る ─ octo/hello PR #1")
	r.waitFor("[//]: # (secret)")
	ths, err := f.other.Query.Threads(context.Background(), actor.UserTUI, "feat/x", app.ThreadFilter{State: "all", Origin: "github"})
	if err != nil {
		t.Fatal(err)
	}
	id := ""
	for _, th := range ths {
		if th.ReplyDraft != nil {
			id = th.ID
		}
	}
	if id == "" {
		t.Fatal("no thread with a reply draft")
	}
	if _, err := f.other.Review.DraftReply(context.Background(), actor.UserTUI, id, "全然違う本文"); err != nil {
		t.Fatal(err)
	}
	r.key("y")
	r.waitFor("出し直しました")
	r.waitFor("全然違う本文")
	if n := len(f.pulls.Writes()); n != 0 {
		t.Fatalf("sent before the user saw the new text: %+v", f.pulls.Writes())
	}
	r.key("y")
	r.waitFor("返信を送りました")
	ws := f.pulls.Writes()
	if len(ws) == 0 || ws[0].Op != "AddThreadReply" || !strings.HasPrefix(ws[0].Body, "全然違う本文") {
		t.Fatalf("writes = %+v", ws)
	}
}
