package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

func writeOps(ws []fakegithub.Write) string {
	var s []string
	for _, w := range ws {
		s = append(s, w.Op)
	}
	return strings.Join(s, ",")
}

// The send mode on the screen to send the replies (openspec/changes/archive/2026-12-06-review-others
// design-pending.md 1・4 章): p stacks the replies on the pending review for this approval,
// and the progress and the end say so.
func TestSendPendingOnScreen(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	r := start(t, f.syncOptions())
	draftedOnScreen(t, f, r)
	r.key("S")
	r.waitFor("送るもの ─ octo/hello #1")
	r.waitFor("y 1 件を承認して送る  space 入れる/外す")
	r.key("p")
	r.waitFor("返信 1 件は GitHub の下書きに積みます (相手にはまだ見えません)")
	r.waitFor("Submit すると届きます")
	r.waitFor("y 1 件を承認 (1 件は下書きに積む)")
	r.yAgain()
	r.waitFor("1 件を送りました。返信は GitHub の下書きにあります")
	ws := f.pulls.Writes()
	if got := writeOps(ws); got != "AddPendingReview,AddThreadReply" {
		t.Fatalf("writes = %s", got)
	}
	if pr := f.pulls.PendingOf(1); pr == nil || ws[1].Review != pr.ID {
		t.Fatalf("pending = %+v, reply to %q", pr, ws[1].Review)
	}
	r.key("esc")
	r.waitFor("GitHub の下書きのレビューに積んだ (未提出)")
}

// The mode chosen with p holds when the screen is made again (the draft changed after it
// opened): y then still stacks, it does not send at once.
func TestSendPendingKeptWhenMadeAgain(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	r := start(t, f.syncOptions())
	draftedOnScreen(t, f, r)
	r.key("S")
	r.waitFor("y 1 件を承認して送る")
	r.key("p")
	r.waitFor("y 1 件を承認 (1 件は下書きに積む)")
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
	if _, err := f.other.Review.DraftReply(context.Background(), actor.UserTUI, id, "4 にしました"); err != nil {
		t.Fatal(err)
	}
	r.yAgain()
	r.waitFor("まだ送っていません")
	r.waitFor("4 にしました")
	r.waitFor("y 1 件を承認 (1 件は下書きに積む)")
	r.yAgain()
	r.waitFor("1 件を送りました。返信は GitHub の下書きにあります")
	if got := writeOps(f.pulls.Writes()); got != "AddPendingReview,AddThreadReply" {
		t.Fatalf("writes = %s", got)
	}
}

// A conversation's reply that cannot go on the pending review's body is put out when the
// screen is made (the settings' pending), and space may put it out but not in.
func TestSendPendingBodyBlockedUnpicked(t *testing.T) {
	t.Parallel()
	pv := readmodel.RespondPreview{SendMode: readmodel.SendPending,
		PendingReview: &readmodel.RespondPending{NodeID: "PRR_b", HasBody: true},
		Replies: []readmodel.RespondItem{
			{Kind: "reply_thread", Selected: true, CanSend: true},
			{Kind: "comment_pr", Selected: true, CanSend: true},
		}}
	pv.UnpickBlocked()
	if !pv.Replies[0].Selected || pv.Replies[1].Selected {
		t.Fatalf("selected = %v, %v", pv.Replies[0].Selected, pv.Replies[1].Selected)
	}
	pv.SendMode = readmodel.SendSubmit
	pv.Replies[1].Selected = true
	pv.UnpickBlocked()
	if !pv.Replies[1].Selected {
		t.Error("sent at once, the conversation's reply was put out")
	}
}

// The settings' "pending" opens the screen stacking; a pending review there is shown with
// its comments and commit. p sends at once, which a pending review of the viewer's stops
// (GitHub adds a reply without a review's id to it, #37): y is refused, nothing is sent.
func TestSendPendingFromSettings(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.tui.Publish.WithSendMode("pending")
	r := start(t, f.syncOptions())
	draftedOnScreen(t, f, r)
	f.pulls.SetPending(1, &fakegithub.Pending{ID: "PRR_b", Commit: "1a2b3c4d5e6f1a2b3c4d5e6f1a2b3c4d5e6f1a2b"})
	r.key("S")
	r.waitFor("y 1 件を承認 (1 件は下書きに積む)")
	r.key("p")
	r.waitFor("y 1 件を承認して送る")
	r.yAgain()
	r.waitFor("p で積むに切り替えるか")
	if ws := f.pulls.Writes(); len(ws) != 0 {
		t.Fatalf("writes = %s", writeOps(ws))
	}
	// Stacking goes.
	r.key("p")
	r.waitFor("y 1 件を承認 (1 件は下書きに積む)")
	r.yAgain()
	r.waitFor("1 件を送りました。返信は GitHub の下書きにあります")
	if ws := f.pulls.Writes(); writeOps(ws) != "AddThreadReply" || ws[0].Review != "PRR_b" {
		t.Fatalf("writes = %s / %+v", writeOps(ws), ws)
	}
}

// A conversation's reply cannot go on a pending review there already, even with an empty
// body (GitHub refuses to put a body on one made without it, #37): put out, with why.
func TestSendPendingEmptyBodyBlocked(t *testing.T) {
	t.Parallel()
	pv := readmodel.RespondPreview{SendMode: readmodel.SendPending,
		PendingReview: &readmodel.RespondPending{NodeID: "PRR_b"},
		Replies: []readmodel.RespondItem{
			{Kind: "reply_thread", Selected: true, CanSend: true},
			{Kind: "comment_pr", Selected: true, CanSend: true},
		}}
	pv.UnpickBlocked()
	if !pv.Replies[0].Selected || pv.Replies[1].Selected {
		t.Fatalf("selected = %v, %v", pv.Replies[0].Selected, pv.Replies[1].Selected)
	}
	if !strings.Contains(pv.BodyWhy(), "本文がないため、本文は積めません") {
		t.Errorf("why = %q", pv.BodyWhy())
	}
	pv.PendingReview.HasBody = true
	if pv.BodyWhy() != readmodel.PendingBodyWhy(&readmodel.RespondPending{HasBody: true}) {
		t.Errorf("why = %q", pv.BodyWhy())
	}
}

// The cursor's row of a dimmed line shows no part of its escape sequence (#37 L5): the
// first byte of "\x1b[2m" was cut, leaving "[2m" as text.
func TestCursorLineStyled(t *testing.T) {
	t.Parallel()
	got := selLine(stDim.Render(" [-] calc/calc.go:13  why"), 40, true)
	plain := ansi.Strip(got)
	if strings.Contains(plain, "[2m") || strings.Contains(plain, "\x1b") || !strings.HasPrefix(plain, "▌[-] calc/calc.go:13") {
		t.Fatalf("cursor line = %q", plain)
	}
	if w := ansi.StringWidth(got); w != 40 {
		t.Errorf("width = %d", w)
	}
}
