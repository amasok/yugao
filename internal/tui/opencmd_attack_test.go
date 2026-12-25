package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on the overview's O (#395, openspec/changes/archive/2026-12-25-open-command design.md 3・4・7 章).

func openBusy(o *OpenCommand) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.busy
}

// O of another tab, and of the dashboard, starts nothing.
func TestAttackOpenCommandOnlyOnTheOverview(t *testing.T) {
	t.Parallel()
	for _, tab := range []string{"d", "t", "2", "3", "4", "5"} {
		_, oc := newFakeOpen()
		_, m := openTheirs(t, 120, "acme/api", oc)
		m.ov.PRNumber = 52
		press(m, tab)
		tabs, ok := m.stack[len(m.stack)-1].(*tabsView)
		if !ok || tabs.cur == tabOverview {
			t.Fatalf("%q did not leave the overview", tab)
		}
		press(m, "O")
		if openBusy(oc) {
			t.Errorf("after %q: O ran the command", tab)
		}
	}
	c, log, _ := remoteModel(t, func(o *CrossOptions) { _, o.OpenCommand = newFakeOpen() })
	press2(c, "O")
	if openBusy(c.opt.OpenCommand) || len(log.got()) != 0 {
		t.Error("O on the dashboard ran the command")
	}
}

// A place given from outside (yugao tui open) opens, and nothing is run.
func TestAttackOpenCommandNotFromOutside(t *testing.T) {
	t.Parallel()
	for _, tab := range []string{"", "agent"} {
		c, log, _ := remoteModel(t, func(o *CrossOptions) { _, o.OpenCommand = newFakeOpen() })
		got, cmd := giveTab(c, remoteChange, tab, "cli")
		runAll(c, cmd)
		if got.state != remoteOpened || len(log.got()) != 1 {
			t.Fatalf("tab %q: %+v, went into %v", tab, got, log.got())
		}
		if openBusy(c.opt.OpenCommand) {
			t.Errorf("tab %q: the command was run", tab)
		}
	}
}

// The view is made again (ErrMove) while the command runs: the new one is told its end,
// even with the old one's wait still there.
func TestAttackOpenCommandResultReachesTheNewView(t *testing.T) {
	t.Parallel()
	for i := range 100 {
		f, oc := newFakeOpen()
		ctx, cancel := context.WithCancel(context.Background())
		old := NewCross(ctx, CrossOptions{OpenCommand: oc})
		oldWait := old.openWait()
		oldGot := make(chan any, 1)
		if i%2 == 0 {
			go func() { oldGot <- oldWait() }() // (waiting before the view closes)
		}
		if !oc.start("acme/api", 52, "acme/api#52", "running") {
			t.Fatal("busy")
		}
		<-f.calls
		cancel()
		old.Close()
		if i%2 != 0 {
			go func() { oldGot <- oldWait() }() // (run late, after it closed)
		}
		next := NewCross(context.Background(), CrossOptions{OpenCommand: oc})
		newGot := make(chan any, 1)
		wait := next.openWait()
		go func() { newGot <- wait() }()
		f.end <- OpenResult{Kind: OpenFailed, Code: 3}
		bound := time.NewTimer(10 * time.Second)
		select {
		case m := <-newGot:
			if d, ok := m.(openDoneMsg); !ok || d.res.Code != 3 {
				t.Fatalf("round %d: the new view got %#v", i, m)
			}
		case <-bound.C:
			t.Fatalf("round %d: the new view was not told the command's end", i)
		}
		bound.Stop()
		if m := <-oldGot; m != nil {
			t.Fatalf("round %d: the closed view got %#v", i, m)
		}
		next.Close()
	}
}

// Without a command to run there is nothing to wait for.
func TestAttackOpenCommandNoWait(t *testing.T) {
	t.Parallel()
	for _, oc := range []*OpenCommand{nil, RefusedOpenCommand("why")} {
		if oc.next(context.Background()) != nil {
			t.Errorf("%+v: a wait", oc)
		}
	}
}

// A run's end does not take away another line, on any screen; a refusal made of hostile
// letters is one line without control characters.
func TestAttackOpenCommandLines(t *testing.T) {
	t.Parallel()
	f, oc := newFakeOpen()
	c, m := openTheirs(t, 120, "acme/api", oc)
	m.ov.PRNumber = 52
	press(m, "O")
	<-f.calls
	m.status, m.isErr = "ほかのエラー", true
	f.done(t, c, OpenResult{Kind: OpenDone})
	if m.status != "ほかのエラー" || !m.isErr {
		t.Errorf("status %q (err %v)", m.status, m.isErr)
	}
	why := RefusedOpenCommand("a\x1b[31m\nb\u202e" + strings.Repeat("x", 1000)).refused
	if strings.ContainsAny(why, "\x1b\n\u202e") || len([]rune(why)) > 300 {
		t.Errorf("refused %q", why)
	}
}

// Every line in English, the dynamic parts in their places.
func TestAttackOpenCommandEnglish(t *testing.T) {
	t.Parallel()
	f, oc := newFakeOpen()
	c, m := openTheirs(t, 200, "acme/api", oc)
	m.ov.PRNumber = 52
	m.lang, c.lang = i18n.En, i18n.En
	press(m, "O")
	<-f.calls
	if m.status != "running my-explain… (acme/api#52)" {
		t.Errorf("running: %q", m.status)
	}
	press(m, "O")
	if m.status != "still running: my-explain" {
		t.Errorf("busy: %q", m.status)
	}
	f.done(t, c, OpenResult{Kind: OpenDone})
	for _, tc := range []struct {
		res  OpenResult
		want string
	}{
		{OpenResult{Kind: OpenFailed, Code: 2, Stderr: termsafe.TextOf("100% broken %s")}, "my-explain failed (exit 2, acme/api#52): 100% broken %s"},
		{OpenResult{Kind: OpenFailed, Code: 1}, "my-explain failed (exit 1, acme/api#52)"},
		{OpenResult{Kind: OpenSignaled}, "my-explain was stopped by a signal (acme/api#52)"},
		{OpenResult{Kind: OpenNotFound}, "my-explain was not found (check PATH)"},
		{OpenResult{Kind: OpenNotStarted, Err: "permission denied"}, "my-explain could not be run (acme/api#52): permission denied"},
		{OpenResult{Kind: OpenWaiting}, "my-explain is still running; no longer waiting for it (acme/api#52)"},
		{OpenResult{Kind: OpenNoHome}, "the home folder is not known: nothing was run (set HOME to an absolute path)"},
		{OpenResult{Kind: OpenBadTarget}, "the pull request's repository (owner/name) is not known: nothing was run"},
	} {
		if got := oc.doneText(i18n.En, openDoneMsg{target: "acme/api#52", res: tc.res}); got != tc.want {
			t.Errorf("%+v: %q", tc.res, got)
		}
	}
}
