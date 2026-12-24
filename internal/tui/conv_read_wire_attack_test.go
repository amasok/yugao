package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
)

// Through wire: another connection's post_message (an agent's Say) shows on the open agent
// tab within seconds and is marked read there; with another tab on show it is not marked,
// and coming to the agent tab marks it (design-status.md 11.2・11.4).
func TestAttackConvReadAgentTabLiveWire(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	opt := f.options()
	opt.Seen = f.tui.Review // as cmd/yugao/tui.go does
	reads := countReads(&opt)
	r := start(t, opt)
	ctx := context.Background()
	r.waitFor("feat/x → main")
	r.key("enter")
	r.key("5")
	r.waitFor("agent")
	say := func(body string) {
		t.Helper()
		if _, err := f.other.Review.Say(ctx, agent, app.SayInput{Change: f.change, Body: body}); err != nil {
			t.Fatal(err)
		}
	}
	unread := func() (int, bool) {
		ov, err := f.tui.Query.Overview(ctx, me, f.change)
		if err != nil {
			t.Fatal(err)
		}
		return ov.Unread, !ov.ReadAt.IsZero()
	}
	say("一つ目の返事")
	r.waitFor("一つ目の返事")
	r.waitUntil("the first say marked read", slow(10*time.Second), func(string) bool {
		n, read := unread()
		return n == 0 && read
	})

	// Another tab on show: the next say stays unread.
	r.key("1")
	say("二つ目の返事")
	r.waitUntil("the second say counted unread", slow(10*time.Second), func(string) bool {
		n, _ := unread()
		return n == 1
	})
	r.polled(reads, reads.Load()+2) // two polls and what came of them: nothing marks it meanwhile
	r.settle()
	if n, _ := unread(); n != 1 {
		t.Fatalf("the overview's tab marked the conversation read: unread = %d", n)
	}
	// Coming to the agent tab marks it.
	r.key("5")
	r.waitFor("二つ目の返事")
	r.waitUntil("read on coming to the tab", slow(10*time.Second), func(string) bool {
		n, _ := unread()
		return n == 0
	})
}

// Through wire: an agent's say on another connection shows on the dashboard's row as ✉1,
// and the user's own say as ⏳ (design-status.md 11.3・11.4).
func TestAttackConvMarksDashboardLiveWire(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	cf.register(t, "repo", "web")
	r := startDash(t, cf.options())
	ctx := context.Background()
	r.waitFor("3 ローカルの変更 1")
	r.key("3")
	r.waitUntil("the change's row", slow(15*time.Second), func(s string) bool { return strings.Contains(s, "三と四を英語に") })
	// (section 3 shows the talk in its agent column, local-canvas design-dash.md 2.1: ● and …)
	if s := r.screen(); strings.Contains(s, "●1") || strings.Contains(s, "…1分未満") {
		t.Fatalf("marks before anything was said:\n%s", s)
	}
	if _, err := cf.f.other.Review.Say(ctx, agent, app.SayInput{Change: cf.f.change, Body: "見ました"}); err != nil {
		t.Fatal(err)
	}
	r.waitFor("●1")
	if _, err := cf.f.tui.Review.Say(ctx, me, app.SayInput{Change: cf.f.change, Body: "ありがとう"}); err != nil {
		t.Fatal(err)
	}
	r.waitFor("…1分未満")
	if _, err := cf.f.other.Review.Say(ctx, agent, app.SayInput{Change: cf.f.change, Body: "どういたしまして"}); err != nil {
		t.Fatal(err)
	}
	r.waitFor("●2")
	r.waitUntil("the wait ended", slow(10*time.Second), func(s string) bool { return !strings.Contains(s, "…1分未満") })
}
