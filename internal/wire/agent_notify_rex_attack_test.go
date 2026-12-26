//go:build unix

package wire

import (
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/testsupport/fakeherdr"
)

// rexAsk is a change handed over, a desk on a fake rex in which block 2 (a claude) was
// chosen by the user.
type rexAsk struct {
	f    *fakeherdr.Fake
	desk *app.NudgeDesk
	ask  app.NudgeAsk
	see  app.NudgeSee
	dir  string
}

func rexAsked(t *testing.T, mode string) rexAsk {
	t.Helper()
	r, s := setup(t)
	c := start(t, s)
	comment(t, s, user, c, "直してください")
	if _, err := s.Review.HandOff(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	ask, err := s.Query.NudgeHandOff(ctx, string(c.ID))
	if err != nil {
		t.Fatal(err)
	}
	ask.Repo = s.NudgeRepo()
	writeConfig(t, "[agent]\nnotify = \""+mode+"\"\n")
	cfg, _ := config.Load(tenv(t))
	f, e := fakeRexIn(t, r.Dir)
	// (two claudes are near, so nothing goes by itself before the choice)
	f.Answer("session inspect", rexSession(1, []int{1, 2, 3}))
	desk, refused := NudgeDesk(ctx, r.Dir, cfg, WithEnv(e), withNudge(func(o *app.NudgeDeskOptions) { o.Alone = true }))
	if desk == nil || refused != "" {
		t.Fatalf("no desk: %q", refused)
	}
	return rexAsk{f: f, desk: desk, ask: ask, see: s.Query.NudgeLook, dir: r.Dir}
}

func (a rexAsk) choose(t *testing.T, block int) {
	t.Helper()
	for _, p := range a.desk.Choices(ctx, a.ask, false).Panes {
		if p.Terminal == rexID("block", block) {
			if _, err := a.desk.ChoosePane(ctx, a.ask, p); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("block %d is not among the choices", block)
}

// Between what the user was shown and the y, the screen becomes another: nothing is put.
func TestAttackRexNudgeChangedBeforeY(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]func(a rexAsk){
		"the server started again": func(a rexAsk) { a.f.Answer("whoami", rexWhoami(rexHost)) },
		"another claude is on it":  func(a rexAsk) { rexRuns(a.f, 2, 9999, "claude", a.dir, "idle") },
		"the shell came back":      func(a rexAsk) { rexRuns(a.f, 2, 77, "zsh", a.dir, "") },
		"codex is on it":           func(a rexAsk) { rexRuns(a.f, 2, 4242, "codex", a.dir, "idle") },
		"it waits for an answer":   func(a rexAsk) { rexRuns(a.f, 2, 4242, "claude", a.dir, "blocked") },
		"it began to work":         func(a rexAsk) { rexRuns(a.f, 2, 4242, "claude", a.dir, "working") },
		"the block was closed": func(a rexAsk) {
			a.f.Answer("block call -b "+rexID("block", 2)+" process", fakeherdr.Answer{Code: 3})
		},
		"the list is broken": func(a rexAsk) { a.f.Answer("session inspect", fakeherdr.Answer{Out: `{"session_id":1}`}) },
		"rex does not run":   func(a rexAsk) { a.f.Answer("whoami", fakeherdr.Answer{Code: 4}) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := rexAsked(t, "submit")
			a.choose(t, 2)
			shown := a.desk.View(ctx, a.ask)
			if shown.Why != app.NudgeReady || !shown.Enter {
				t.Fatalf("shown %+v", shown)
			}
			tc(a)
			news, _ := a.desk.Paste(ctx, shown, a.see)
			if news.Why == app.NudgeSent || news.Why == app.NudgePasted || news.Why == app.NudgeMaybe {
				t.Errorf("news %+v", news)
			}
			if puts := rexPuts(a.f); len(puts) != 0 {
				t.Errorf("put %q", puts)
			}
		})
	}
}

// y pressed by several at once, and the desk's own turn with it: one line.
func TestAttackRexNudgeOnceAtOnce(t *testing.T) {
	t.Parallel()
	a := rexAsked(t, "submit")
	a.choose(t, 2)
	shown := a.desk.View(ctx, a.ask)
	a.desk.Start(a.ask, a.see)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { a.desk.Paste(ctx, shown, a.see) })
		wg.Go(func() { a.desk.Tick(ctx) })
		wg.Go(func() { a.desk.Choices(ctx, a.ask, true) })
	}
	wg.Wait()
	if puts := rexPuts(a.f); len(puts) != 1 {
		t.Errorf("put %d times: %q", len(puts), puts)
	}
}

// A block told in two sessions (moved between the reads) leaves the list not whole, and
// nothing goes by itself.
func TestAttackRexNudgeSameBlockTwice(t *testing.T) {
	t.Parallel()
	a := rexAsked(t, "paste")
	a.f.Answer("ls", rexSessions(2))
	a.f.Answer("session inspect "+rexID("session", 1), rexSession(1, []int{1, 2}))
	a.f.Answer("session inspect "+rexID("session", 2), rexSession(2, []int{2}))
	ch := a.desk.Choices(ctx, a.ask, true)
	seen := 0
	for _, p := range ch.Panes {
		if p.Terminal == rexID("block", 2) {
			seen++
		}
	}
	if seen != 1 || ch.Whole {
		t.Errorf("choices %+v", ch)
	}
	a.desk.Start(a.ask, a.see)
	news := a.desk.Tick(ctx)
	if len(news) != 1 || news[0].Why != app.NudgeNotWhole || len(rexPuts(a.f)) != 0 {
		t.Errorf("news %+v, put %q", news, rexPuts(a.f))
	}
}

// What one screen's program makes rex answer (arguments or reports past the bound) does not
// take all the other screens away: it is one that cannot be read.
func TestAttackRexListOneTooLarge(t *testing.T) {
	t.Parallel()
	for _, method := range []string{"process", "program_status"} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			f, e := fakeRexIn(t, "/src")
			f.Answer("block call -b "+rexID("block", 3)+" "+method, fakeherdr.Answer{Out: `{}`, Big: 2 << 20})
			l, err := testRex(e).List(ctx, false)
			if err != nil || l.Whole || len(l.Panes) != 3 || l.Panes[1].Agent != "claude" || l.Panes[2].Agent != "" {
				t.Errorf("%+v, %v", l, err)
			}
		})
	}
}
