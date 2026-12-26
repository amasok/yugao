package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Telling an agent in its terminal (nudge.go, nudge_view.go; #433). The desk is app's own; the
// terminal under it is a fake, and the desk is looked at only when the test says (look): no
// test waits on a clock. What the desk decides is app's nudge_desk_test.go, and the real store
// up to a fake herdr internal/wire's agent_notify_test.go.

const (
	nudgeOwn    = 777
	nudgeTestID = "chg_01JGZ3K7W2QX5N8R4T6V9Y0B1C"
)

// termPanes is a terminal with yugao's own screen w3:p9 in tab w3:t1.
type termPanes struct {
	mu    sync.Mutex
	panes []app.Pane
	puts  []string
	err   error // what a paste ends with
	lists int
}

func (f *termPanes) List(context.Context, bool) (app.PaneList, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lists++
	return app.PaneList{Server: "/run/h.sock", Panes: slices.Clone(f.panes), Whole: true}, nil
}

func (f *termPanes) Look(_ context.Context, _, id string) (app.Pane, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.panes {
		if p.ID == id && p.Agent != "" {
			return p, nil
		}
	}
	return app.Pane{}, app.ErrPaneGone
}

func (f *termPanes) Front(_ context.Context, _, id string) (app.PaneFront, error) {
	if id == "w3:p9" {
		return app.PaneFront{Group: nudgeOwn}, nil
	}
	return app.PaneFront{Group: 100}, nil
}

func (f *termPanes) Paste(_ context.Context, _, id, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.puts = append(f.puts, id+" "+text)
	return f.err
}

func (f *termPanes) Submit(ctx context.Context, server, id, text string) error {
	return f.Paste(ctx, server, id, "submit "+text)
}

func (f *termPanes) edit(id string, fn func(*app.Pane)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.panes {
		if f.panes[i].ID == id {
			fn(&f.panes[i])
		}
	}
}

func (f *termPanes) put() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.puts)
}

func agentPane(id, tab, name string) app.Pane {
	return app.Pane{ID: id, Terminal: "term-" + id, Tab: tab, Workspace: strings.Split(id, ":")[0], Agent: "claude", Status: app.PaneIdle,
		Name: name, Title: "Claude Code", Cwd: "/home/u/src/api/.worktrees/retry", FrontCwd: "/home/u/src/api/.worktrees/retry"}
}

type nudgeDirs struct{}

func (nudgeDirs) InRepo(_, folder string) (bool, error) {
	return strings.HasPrefix(folder, "/home/u/src/api"), nil
}
func (nudgeDirs) Within(dir, folder string) bool { return dir != "" && strings.HasPrefix(folder, dir) }

type nudgePicks struct {
	mu sync.Mutex
	m  map[review.ChangeID]app.NudgeTarget
}

func (p *nudgePicks) Target(c review.ChangeID) (app.NudgeTarget, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	t, ok := p.m[c]
	return t, ok, nil
}

func (p *nudgePicks) Set(t app.NudgeTarget) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.m[t.Change] = t
	return nil
}

func (p *nudgePicks) Forget(c review.ChangeID) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.m, c)
	return nil
}

func (p *nudgePicks) All() []app.NudgeTarget {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []app.NudgeTarget
	for _, t := range p.m {
		out = append(out, t)
	}
	return out
}

type nudgeFix struct {
	*turnFix
	n     *Nudge
	term  *termPanes
	clock *groupClock
	watch []app.Watch
	over  app.NudgeLook // what became of what was handed over
	repo  *NudgeRepo
}

// newNudgeFix is newTurnFix's overview (the agent's turn), at w cells, with the setting in use
// and the screens ps.
func newNudgeFix(t *testing.T, l i18n.Lang, w int, change func(*app.NudgeDeskOptions), ps ...app.Pane) *nudgeFix {
	t.Helper()
	f := &nudgeFix{turnFix: newTurnFix(t, l, nil), term: &termPanes{}}
	f.clock = &groupClock{now: f.now}
	f.m.opt.Now = f.clock.Now
	// (the fake's own id is of no form the line may have)
	f.q.write(f.c.ov.ID, func(c *fakeChange) {
		c.ov.ID = nudgeTestID
		c.change().ID = nudgeTestID
		for _, th := range c.dom {
			th.th.ChangeID = nudgeTestID
			for i := range th.says {
				th.says[i].ChangeID = nudgeTestID
			}
		}
	})
	f.m.changeID = nudgeTestID
	navPump(f.m, f.m.reload())
	own := agentPane("w3:p9", "w3:t1", "")
	own.Agent, own.Status = "", app.PaneUnknown
	f.term.panes = append([]app.Pane{own}, ps...)
	o := app.NudgeDeskOptions{Kind: "herdr", Panes: f.term, Places: nudgeDirs{}, Targets: &nudgePicks{m: map[review.ChangeID]app.NudgeTarget{}},
		Self: app.NudgeSelf{Inside: true, Pane: own.ID, Group: nudgeOwn}, Watches: func() []app.Watch { return f.watch }, Clock: f.clock, Alone: true}
	if change != nil {
		change(&o)
	}
	f.n = NewNudge(app.NewNudgeDesk(o), "/home/u")
	f.n.now = f.clock.Now
	ask := func(kind app.NudgeKind) app.NudgeAsk {
		a := app.NudgeAsk{Kind: kind, Scope: "acme/api", Change: review.ChangeID(f.c.ov.ID), PR: 42, At: f.clock.Now(), Branch: "retry-upload"}
		if kind == app.NudgeRequest {
			a.Request = "req_1"
		} else {
			a.Round = 1
		}
		return a
	}
	f.repo = &NudgeRepo{Repo: "/home/u/src/api/.git",
		HandOff: func(context.Context, string) (app.NudgeAsk, error) { return ask(app.NudgeHandOff), nil },
		Request: func(context.Context, string) (app.NudgeAsk, error) { return ask(app.NudgeRequest), nil },
		Latest: func(context.Context, string) (app.NudgeAsk, bool, error) {
			return ask(app.NudgeHandOff), true, nil
		},
		See: func(context.Context, app.NudgeAsk) (app.NudgeLook, error) { return f.over, nil }}
	f.m.opt.Nudge, f.m.opt.NudgeRepo, f.m.opt.NudgeAlone = f.n, f.repo, true
	f.m.width, f.m.height = w, 30
	return f
}

// gn opens the window (the wait for a second letter is not run: it would end the first).
func (f *nudgeFix) gn() {
	keyCmd(f.m, "g")
	navPump(f.m, keyCmd(f.m, "n"))
}

// look is the desk's look after d, and its news told.
func (f *nudgeFix) look(d time.Duration) {
	f.clock.add(d)
	f.n.poll(context.Background())
	f.m.Update(nudgeTickMsg{}) // (the next look's timer is not run)
}

// foot are the line below and the keys' line.
func (f *nudgeFix) foot() (status, keys string) { return openLines(f.m) }

func (f *nudgeFix) wantStatus(t *testing.T, want string) {
	t.Helper()
	if s, _ := f.foot(); strings.TrimSpace(s) != want {
		t.Errorf("the line below = %q, want %q", strings.TrimSpace(s), want)
	}
}

// s, y: once the hand-off is written the line goes to the agent near, and the screen says so.
func TestNudgeAfterHandOff(t *testing.T) {
	t.Parallel()
	f := newNudgeFix(t, i18n.Ja, 120, nil, agentPane("w3:p1", "w3:t1", ""))
	pumpKeys(f.m, "s")
	f.look(0)
	if len(f.term.put()) != 0 || f.term.lists != 0 {
		t.Fatalf("the terminal was touched before y: %q", f.term.put())
	}
	pumpKeys(f.m, "y")
	f.wantStatus(t, "エージェントに渡しました")
	f.look(0)
	want := "w3:p1 レビューの指摘を yugao の wait_for_review で受け取って対応して: 変更 " + f.c.ov.ID + " PR 42 "
	if got := f.term.put(); !slices.Equal(got, []string{want}) {
		t.Fatalf("put %q, want %q", got, want)
	}
	f.wantStatus(t, "エージェントに渡しました ・ claude (w3:p1) に貼りました。その画面で Enter を押してください")
	f.look(time.Hour)
	if len(f.term.put()) != 1 {
		t.Errorf("put again: %q", f.term.put())
	}
	// The agent tab says where it went, and that it is taken once it is.
	f.m.opt.Now = f.clock.Now
	if row := f.m.nudgeRow(130); !strings.HasPrefix(row, "貼る先: claude ・ ~/src/api/.worktrees/retry (w3:p1) ・ 同じタブ ・ ") || !strings.HasSuffix(row, "貼りました (1 時間前)。まだ受け取られていません") {
		t.Errorf("the agent tab's row = %q", row)
	}
	f.over = app.NudgeLook{Over: true, Got: true}
	f.look(time.Minute)
	f.look(time.Minute)
	if row := f.m.nudgeRow(130); !strings.HasSuffix(row, "貼りました (1 時間前)") {
		t.Errorf("once taken, the row = %q", row)
	}
}

// A failed write is told to nobody.
func TestNudgeNotAfterAFailedWrite(t *testing.T) {
	t.Parallel()
	f := newNudgeFix(t, i18n.Ja, 120, nil, agentPane("w3:p1", "w3:t1", ""))
	f.m.opt.Review = &askWrites{err: errors.New("no")}
	f.repo.Request = func(context.Context, string) (app.NudgeAsk, error) {
		t.Error("the request was read")
		return app.NudgeAsk{}, nil
	}
	v := &askView{change: f.c.ov.ID}
	f.m.pushView(v)
	navPump(f.m, v.send(f.m, app.RequestInput{}))
	f.look(0)
	if f.term.lists != 0 || len(f.term.put()) != 0 {
		t.Error("a failed request reached the terminal")
	}
}

// A request goes the same way, with its own words.
func TestNudgeAfterRequest(t *testing.T) {
	t.Parallel()
	f := newNudgeFix(t, i18n.Ja, 120, nil, agentPane("w3:p1", "w3:t1", ""))
	f.m.opt.Review = &askWrites{}
	f.repo.Request = func(context.Context, string) (app.NudgeAsk, error) {
		return app.NudgeAsk{Kind: app.NudgeRequest, Scope: "acme/api", Change: review.ChangeID(f.c.ov.ID), PR: 42, At: f.clock.Now(), Request: "req_1"}, nil
	}
	// (askWrites gives a request with no id: the starter is called as the screens do.)
	f.m.nudgeStarter()(context.Background(), "req_1")
	f.look(0)
	if got := f.term.put(); len(got) != 1 || !strings.Contains(got[0], "wait_for_request") {
		t.Fatalf("put %q", got)
	}
	f.wantStatus(t, "頼みました ・ claude (w3:p1) に貼りました。その画面で Enter を押してください")
}

// With no setting nothing of it is seen, and g n does what it did.
func TestNudgeNoSetting(t *testing.T) {
	t.Parallel()
	for _, w := range []int{60, 80, 120} {
		f := newTurnFix(t, i18n.Ja, nil)
		f.m.width, f.m.height = w, 30
		before := screenOf(f.m)
		keyCmd(f.m, "g")
		if s := screenOf(f.m); strings.Contains(s, "gn") {
			t.Errorf("%d: g offers gn:\n%s", w, s)
		}
		pumpKeys(f.m, "n")
		if onTop[*nudgeWin](f.m) || screenOf(f.m) != before {
			t.Errorf("%d: gn changed the screen:\n%s", w, screenOf(f.m))
		}
		pumpKeys(f.m, "?")
		if s := screenOf(f.m); strings.Contains(s, "gn") || strings.Contains(before, "gn") {
			t.Errorf("%d: gn is shown:\n%s", w, s)
		}
		pumpKeys(f.m, "esc", "s", "y")
		if s, _ := openLines(f.m); strings.TrimSpace(s) != "エージェントに渡しました" {
			t.Errorf("%d: the line below = %q", w, s)
		}
	}
}

// Every way it can stand is said within the screen, what the user can do kept at the end.
func TestNudgeStatusWidths(t *testing.T) {
	t.Parallel()
	many := []app.Pane{agentPane("w3:p1", "w3:t1", ""), agentPane("w3:p2", "w3:t1", "")}
	with := func(fn func(*app.Pane)) []app.Pane {
		p := agentPane("w3:p1", "w3:t1", "")
		fn(&p)
		return []app.Pane{p}
	}
	for name, tc := range map[string]struct {
		ps     []app.Pane
		change func(*app.NudgeDeskOptions)
		want   map[int]string
	}{
		"many": {ps: many, want: map[int]string{
			120: "エージェントに渡しました ・ 貼っていません: 同じタブに 2 人います ・ gn で選ぶ",
			80:  "エージェントに渡しました ・ 貼っていません: 同じタブに 2 人います ・ gn で選ぶ",
			60:  "貼っていません: 同じタブに 2 人います ・ gn で選ぶ"}},
		"blocked": {ps: with(func(p *app.Pane) { p.Status = app.PaneBlocked }), want: map[int]string{
			120: "エージェントに渡しました ・ 貼っていません: claude (w3:p1) が確認待ち ・ 答えてから gn"}},
		"unknown": {ps: with(func(p *app.Pane) { p.Status = app.PaneUnknown }), want: map[int]string{
			120: "エージェントに渡しました ・ 貼っていません: claude (w3:p1) が確認待ちか分かりません ・ 見てから gn"}},
		"working": {ps: with(func(p *app.Pane) { p.Status = app.PaneWorking }), want: map[int]string{
			120: "エージェントに渡しました ・ claude (w3:p1) は作業中 ・ 手がすいたら貼ります ・ gn 今すぐ・やめる"}},
		"nobody": {want: map[int]string{
			80: "渡しました ・ 貼っていません: 近くにエージェントがいません ・ gn で選ぶ"}},
		"no terminal": {change: func(o *app.NudgeDeskOptions) { o.Panes, o.Missing = nil, app.NudgeNoTerminal }, want: map[int]string{
			120: "エージェントに渡しました ・ 貼る端末がありません (herdr・rex の外) ・ c でエージェントに貼る 1 行を写す"}},
	} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			for _, w := range []int{60, 80, 120} {
				f := newNudgeFix(t, l, w, tc.change, tc.ps...)
				pumpKeys(f.m, "s", "y")
				f.look(0)
				if len(f.term.put()) != 0 {
					t.Errorf("%s: put %q", name, f.term.put())
				}
				s, _ := f.foot()
				s = strings.TrimSpace(s)
				if want, ok := tc.want[w]; ok && l == i18n.Ja && s != want {
					t.Errorf("%s %d: %q, want %q", name, w, s, want)
				}
				if tail := f.m.nudge.said.tail; tail == "" || !strings.HasSuffix(s, tail) {
					t.Errorf("%s %s %d: %q has lost %q", name, l, w, s, tail)
				}
				f.wantFits(t, name)
			}
		}
	}
}

func (f *nudgeFix) wantFits(t *testing.T, name string) {
	t.Helper()
	for i, line := range strings.Split(screenOf(f.m), "\n") {
		if cellWidth(line) > f.m.width {
			t.Errorf("%s: line %d is %d cells on %d: %q", name, i, cellWidth(line), f.m.width, line)
		}
	}
}

// The long id of rex's screens is shown by its end, so that what to do next stays in sight.
func TestNudgeLongIDs(t *testing.T) {
	t.Parallel()
	for _, w := range []int{80, 120} {
		f := newNudgeFix(t, i18n.Ja, w, nil, agentPane("block:01a2afed-985d-7900-93f7-44a834981f3c", "w3:t1", ""))
		f.term.edit("block:01a2afed-985d-7900-93f7-44a834981f3c", func(p *app.Pane) { p.Workspace = "w3" })
		pumpKeys(f.m, "s", "y")
		f.look(0)
		s, _ := f.foot()
		if !strings.HasSuffix(strings.TrimSpace(s), "claude (…44a834981f3c) に貼りました。その画面で Enter を押してください") {
			t.Errorf("%d: %q", w, s)
		}
	}
}

// While it waits for the agent to be free no key pastes, and gn's window says so: y pastes
// now, n stops.
func TestNudgeWaits(t *testing.T) {
	t.Parallel()
	open := func(t *testing.T) *nudgeFix {
		p := agentPane("w3:p1", "w3:t1", "")
		p.Status = app.PaneWorking
		f := newNudgeFix(t, i18n.Ja, 80, nil, p)
		pumpKeys(f.m, "s", "y")
		f.look(0)
		return f
	}
	f := open(t)
	pumpKeys(f.m, "y", "enter", "esc")
	f.look(time.Second)
	if len(f.term.put()) != 0 {
		t.Fatalf("a key pasted: %q", f.term.put())
	}
	// It goes on: the agent free, the line is put (the desk asks for it to stay free).
	f.term.edit("w3:p1", func(p *app.Pane) { p.Status = app.PaneIdle })
	for range 30 {
		f.look(time.Second)
	}
	if len(f.term.put()) != 1 {
		t.Fatalf("once free: %q", f.term.put())
	}

	f = open(t)
	f.gn()
	wantOnScreen(t, screenOf(f.m), "手がすいたら自動で貼ります (あと ", "途中で確認待ちになったら、答えて作業が終わるまで貼りません", "y 今すぐ貼る", "n 待つのをやめる")
	f.gn()
	if !onTop[*nudgeWin](f.m) {
		t.Fatal("gn once more in the window stopped the wait")
	}
	pumpKeys(f.m, "n")
	f.term.edit("w3:p1", func(p *app.Pane) { p.Status = app.PaneIdle })
	for range 30 {
		f.look(time.Second)
	}
	if onTop[*nudgeWin](f.m) || len(f.term.put()) != 0 {
		t.Errorf("after n: %q", f.term.put())
	}

	f = open(t)
	f.gn()
	pumpKeys(f.m, "y")
	if len(f.term.put()) != 1 || onTop[*nudgeWin](f.m) {
		t.Fatalf("y now: %q", f.term.put())
	}
	f.term.edit("w3:p1", func(p *app.Pane) { p.Status = app.PaneIdle })
	for range 30 {
		f.look(time.Second)
	}
	if len(f.term.put()) != 1 {
		t.Errorf("put by itself after y: %q", f.term.put())
	}
}

func nudgeSubmit(o *app.NudgeDeskOptions) { o.Enter = true }

// With "submit" nothing is sent by itself, and no line says it will be: the user is told when
// the turn comes, and gn, y sends it once.
func TestNudgeSubmitByHand(t *testing.T) {
	t.Parallel()
	free := func(f *nudgeFix) { f.term.edit("w3:p1", func(p *app.Pane) { p.Status = app.PaneIdle }) }
	busy := agentPane("w3:p1", "w3:t1", "")
	busy.Status = app.PaneWorking

	f := newNudgeFix(t, i18n.Ja, 120, nudgeSubmit, busy)
	pumpKeys(f.m, "s", "y")
	f.look(0)
	f.wantStatus(t, "エージェントに渡しました ・ claude (w3:p1) は作業中 ・ 手がすいたら知らせます ・ gn 今すぐ・やめる")
	if row := f.m.nudgeRow(130); !strings.Contains(row, "手がすいたら知らせます (あと ") {
		t.Errorf("the agent tab's row = %q", row)
	}
	f.gn()
	wantOnScreen(t, screenOf(f.m), "手がすいたら知らせます。自動では送りません (あと ", "途中で確認待ちになったら、答えて作業が終わってから知らせます",
		"y 貼って Enter を押す", "n 待つのをやめる")
	pumpKeys(f.m, "esc")
	free(f)
	for range 30 {
		f.look(time.Second)
	}
	f.wantStatus(t, "エージェントに渡しました ・ claude (w3:p1) に送れます ・ gn で送る")
	if row := f.m.nudgeRow(130); !strings.HasSuffix(row, "claude (w3:p1) に送れます") {
		t.Errorf("the agent tab's row = %q", row)
	}
	if len(f.term.put()) != 0 {
		t.Fatalf("sent by itself: %q", f.term.put())
	}
	f.gn()
	pumpKeys(f.m, "y")
	f.look(time.Hour)
	if got := f.term.put(); len(got) != 1 || !strings.HasPrefix(got[0], "w3:p1 submit ") {
		t.Errorf("after gn, y: %q", got)
	}
	f.wantStatus(t, "claude (w3:p1) に一言を送りました")

	f = newNudgeFix(t, i18n.Ja, 80, nudgeSubmit, busy)
	pumpKeys(f.m, "s", "y")
	f.look(0)
	f.gn()
	pumpKeys(f.m, "n")
	f.wantStatus(t, "待つのをやめました ・ gn で送る")

	// Outside the terminal the one chosen is not sent to by itself either.
	f = newNudgeFix(t, i18n.Ja, 120, func(o *app.NudgeDeskOptions) { nudgeSubmit(o); o.Self = app.NudgeSelf{} }, agentPane("w3:p1", "w3:t1", ""))
	f.gn()
	wantOnScreen(t, screenOf(f.m), "次からは選んだ相手に gn で送れます")
}

// Every line of "submit" says what happens then, with what the user can do kept at the end
// at 60 and 80 cells.
func TestNudgeSubmitWords(t *testing.T) {
	t.Parallel()
	p := app.NudgePane{Agent: "claude"}
	for _, r := range []string{"w3:p1", "block:01a2afed-985d-7900-93f7-44a834981f3c"} {
		p.ID = termsafe.TextOf(r)
		for _, tc := range []struct {
			why  app.NudgeWhy
			done bool
			tail i18n.Text
		}{
			{app.NudgeSoon, false, tNudgeDoNow},
			{app.NudgeByHand, true, tNudgeDoSend},
			{app.NudgeWorking, false, tNudgeDoNowEnd},
			{app.NudgeQueued, false, tNudgeDoNowEnd},
			{app.NudgeBlocked, false, tNudgeDoNow},
			{app.NudgeFocused, true, tNudgeDoSend},
		} {
			for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
				f := newNudgeFix(t, l, 80, nudgeSubmit)
				x := app.NudgeNews{Ask: app.NudgeAsk{Kind: app.NudgeHandOff, Change: nudgeTestID}, Why: tc.why, Done: tc.done, Pane: p}
				said := f.n.line(l, x, true, false)
				t.Logf("%s", said.whole())
				if paste, _, _ := nudgeWords(l, x, "herdr"); tc.why != app.NudgeFocused && said.body == paste {
					t.Errorf("%s %s: said as with paste: %q", tc.why, l, said.body)
				}
				for _, w := range []int{60, 80} {
					if s := said.fit(w); cellWidth(s) > w || !strings.HasSuffix(s, tSep.In(l)+tc.tail.In(l)) {
						t.Errorf("%s %s %d: %q has lost %q", tc.why, l, w, s, tc.tail.In(l))
					}
				}
			}
		}
	}
}

// y puts what the window shows, only when it is still so.
func TestNudgeWindowPutsWhatItShows(t *testing.T) {
	t.Parallel()
	f := newNudgeFix(t, i18n.Ja, 120, nil, agentPane("w3:p1", "w3:t1", ""))
	f.gn()
	wantOnScreen(t, screenOf(f.m), "貼る先  claude ・ 手すき ・ ~/src/api/.worktrees/retry (w3:p1)", "同じタブにいるので選びました",
		"貼る文  レビューの指摘を yugao の wait_for_review で受け取って対応して", "指摘の中身は貼りません", "y 貼る")
	for name, change := range map[string]func(*app.Pane){
		"it waits for an answer": func(p *app.Pane) { p.Status = app.PaneBlocked },
		"another agent":          func(p *app.Pane) { p.Agent = "codex" },
		"another screen":         func(p *app.Pane) { p.Terminal = "term-x" },
	} {
		f := newNudgeFix(t, i18n.Ja, 120, nil, agentPane("w3:p1", "w3:t1", ""))
		f.gn()
		f.term.edit("w3:p1", change)
		pumpKeys(f.m, "y")
		if len(f.term.put()) != 0 || !onTop[*nudgeWin](f.m) {
			t.Errorf("%s: put %q", name, f.term.put())
		}
		pumpKeys(f.m, "y") // (at once: held)
		if len(f.term.put()) != 0 {
			t.Errorf("%s: y at once put %q", name, f.term.put())
		}
	}
	pumpKeys(f.m, "y")
	f.wantStatus(t, "claude (w3:p1) に貼りました。その画面で Enter を押してください")
	if len(f.term.put()) != 1 {
		t.Errorf("put %q", f.term.put())
	}
}

// Keys typed before the window has read do nothing, and the y among them is not taken after.
func TestNudgeWindowTakesNoEarlyKey(t *testing.T) {
	t.Parallel()
	f := newNudgeFix(t, i18n.Ja, 120, nil, agentPane("w3:p1", "w3:t1", ""))
	keyCmd(f.m, "g")
	read := keyCmd(f.m, "n")
	pumpKeys(f.m, "y")
	msg := read()
	f.m.Update(msg)
	pumpKeys(f.m, "y")
	if len(f.term.put()) != 0 {
		t.Fatalf("an early y put %q", f.term.put())
	}
	f.clock.add(2 * time.Second)
	pumpKeys(f.m, "y")
	if len(f.term.put()) != 1 {
		t.Errorf("a later y put %q", f.term.put())
	}
	// The end of a read of a window closed since opens nothing.
	f.m.Update(msg)
	if onTop[*nudgeWin](f.m) {
		t.Error("a closed window came back")
	}
}

// Two near: gn has the user choose, with none chosen at first; enter pastes nothing.
func TestNudgeChoose(t *testing.T) {
	t.Parallel()
	f := newNudgeFix(t, i18n.Ja, 80, nil, agentPane("w3:p1", "w3:t1", "実装"), agentPane("w3:p4", "w3:t1", "レビュー対応"))
	pumpKeys(f.m, "s", "y")
	f.look(0)
	f.gn()
	wantOnScreen(t, screenOf(f.m), "貼る先を選ぶ ・ この変更 (retry-upload) だけで使います", "このタブ 2", "レビュー対応", "w3:p4", "j/k 動く")
	pumpKeys(f.m, "enter")
	if v, ok := f.m.top().(*nudgeWin); !ok || !v.picking || v.view.Pane.ID != "" {
		t.Fatal("enter chose with no row picked")
	}
	pumpKeys(f.m, "j", "j")
	wantOnScreen(t, screenOf(f.m), "enter 選ぶ")
	pumpKeys(f.m, "enter")
	wantOnScreen(t, screenOf(f.m), "(w3:p4)", "あなたが選びました", "y 貼る", "x 選んだ相手を忘れる")
	if len(f.term.put()) != 0 {
		t.Fatalf("choosing put %q", f.term.put())
	}
	pumpKeys(f.m, "y")
	if got := f.term.put(); len(got) != 1 || !strings.HasPrefix(got[0], "w3:p4 ") {
		t.Fatalf("put %q", got)
	}
	// Forgotten, it is asked again.
	f.gn()
	pumpKeys(f.m, "x")
	if v, ok := f.m.top().(*nudgeWin); !ok || !v.picking {
		t.Errorf("after x:\n%s", screenOf(f.m))
	}
}

// Outside the terminal, where yugao knows no agent as near, none is taken by itself.
func TestNudgeChooseOutside(t *testing.T) {
	t.Parallel()
	f := newNudgeFix(t, i18n.Ja, 120, func(o *app.NudgeDeskOptions) { o.Self = app.NudgeSelf{} }, agentPane("w3:p1", "w3:t1", ""))
	pumpKeys(f.m, "s", "y")
	f.look(0)
	if len(f.term.put()) != 0 {
		t.Fatalf("put %q", f.term.put())
	}
	f.gn()
	wantOnScreen(t, screenOf(f.m), "yugao が herdr の外で動いているので、1 人でも選びます", "同じリポジトリ")
}

// The news of a change that is not open name it; those that an agent took it take back only
// the line's own words; an error stays.
func TestNudgeNewsElsewhere(t *testing.T) {
	t.Parallel()
	f := newNudgeFix(t, i18n.Ja, 120, nil, agentPane("w3:p1", "w3:t1", ""))
	pumpKeys(f.m, "s", "y")
	f.m.pop()
	for !onTop[*listView](f.m) {
		f.m.pop()
	}
	f.look(0)
	f.wantStatus(t, "retry-upload: claude (w3:p1) に貼りました。その画面で Enter を押してください")

	f = newNudgeFix(t, i18n.Ja, 120, nil, agentPane("w3:p1", "w3:t1", ""))
	f.watch = []app.Watch{{Via: app.WatchViaReview, Scope: "acme/api", Writer: "agent:mcp:claude", Change: review.ChangeID(f.c.ov.ID), Since: f.clock.Now(), Until: f.clock.Now().Add(time.Hour)}}
	pumpKeys(f.m, "s", "y")
	f.look(0)
	if !strings.HasSuffix(f.m.status, "が受け取ります") {
		t.Errorf("while one waits: %q", f.m.status)
	}
	f.over = app.NudgeLook{Over: true, Got: true}
	f.look(5 * time.Second)
	f.wantStatus(t, "エージェントに渡しました")
	if len(f.term.put()) != 0 {
		t.Errorf("put for one taken: %q", f.term.put())
	}

	f = newNudgeFix(t, i18n.Ja, 120, nil, agentPane("w3:p1", "w3:t1", ""))
	pumpKeys(f.m, "s", "y")
	f.m.setErr(errors.New("こわれた"))
	f.look(0)
	if !strings.Contains(f.m.status, "こわれた") {
		t.Errorf("the error was written over: %q", f.m.status)
	}
}

// The view tells them on its own line, in the repository's screen, and goes on over
// repositories left since: the desk is the TUI's.
func TestNudgeNewsInTheView(t *testing.T) {
	t.Parallel()
	f := newNudgeFix(t, i18n.Ja, 120, nil, agentPane("w3:p1", "w3:t1", ""))
	c := NewCross(context.Background(), CrossOptions{Nudge: f.n})
	t.Cleanup(c.Close)
	c.width, c.height = 120, 30
	f.m.opt.NudgeAlone = false
	c.inner, c.into.cancel = f.m, func() {}
	pumpKeys(f.m, "s", "y")
	c.inner = nil // (the repository is left)
	f.n.poll(context.Background())
	c.Update(nudgeTickMsg{})
	if len(f.term.put()) != 1 || c.status != "retry-upload: claude (w3:p1) に貼りました。その画面で Enter を押してください" {
		t.Errorf("put %q, status %q", f.term.put(), c.status)
	}
	// News not taken by a view that ended are told by the next one.
	f.n.put(app.NudgeNews{Ask: app.NudgeAsk{Kind: app.NudgeHandOff, Change: "chg_other0001", Branch: "b\x1b[31m\nx"}, Why: app.NudgeNobody, Done: true})
	d := NewCross(context.Background(), CrossOptions{Nudge: f.n})
	t.Cleanup(d.Close)
	d.Update(nudgeTickMsg{})
	if !strings.Contains(d.status, "貼っていません: 近くにエージェントがいません") || strings.ContainsAny(d.status, "\x1b\n") {
		t.Errorf("the next view's status = %q", d.status)
	}
}

// With no terminal c copies the line once, then writes the body as before; gn opens nothing.
func TestNudgeNoTerminalCopies(t *testing.T) {
	t.Parallel()
	f := newNudgeFix(t, i18n.Ja, 120, func(o *app.NudgeDeskOptions) { o.Panes, o.Missing = nil, app.NudgeNoTerminal })
	f.gn()
	if onTop[*nudgeWin](f.m) {
		t.Fatal("gn opened a window with no terminal")
	}
	pumpKeys(f.m, "s", "y")
	f.look(0)
	if _, keys := f.foot(); !strings.Contains(keys, "c 1 行を写す") {
		t.Errorf("keys = %q", keys)
	}
	got, ok := clipOf(t, keyCmd(f.m, "c"))
	if !ok || !strings.HasPrefix(got, "レビューの指摘を yugao の wait_for_review で受け取って対応して: 変更 ") || strings.HasSuffix(got, " ") {
		t.Errorf("c copied %q", got)
	}
	if _, ok := clipOf(t, keyCmd(f.m, "c")); ok {
		t.Error("c copied twice")
	}
}

// The line c copies is of what was done last: a hand-off takes the place of a request's, and
// a request's goes once no request is left to take.
func TestNudgeCopiedLineIsOfTheLast(t *testing.T) {
	t.Parallel()
	f := newNudgeFix(t, i18n.Ja, 120, func(o *app.NudgeDeskOptions) { o.Panes, o.Missing = nil, app.NudgeNoTerminal })
	ask := func() {
		f.m.nudgeStarter()(context.Background(), "req_1")
		f.look(0)
		if line := f.m.paste[nudgeTestID]; !strings.Contains(line, "wait_for_request") {
			t.Fatalf("after a request: %q", line)
		}
	}
	ask()
	pumpKeys(f.m, "s", "y")
	f.look(0)
	if got, ok := clipOf(t, keyCmd(f.m, "c")); !ok || !strings.Contains(got, "wait_for_review") {
		t.Errorf("after the hand-off c copied %q", got)
	}
	ask()
	f.m.conv = convState{key: "k", change: f.m.changeID, reqs: []readmodel.Request{{State: string(review.RequestQueued)}}}
	if f.m.pasteOver(); f.m.paste[nudgeTestID] == "" {
		t.Error("the line went while the request still waits")
	}
	f.m.conv.reqs[0].State = string(review.RequestTaken)
	if f.m.pasteOver(); f.m.paste[nudgeTestID] != "" {
		t.Error("the line stays though an agent took the request")
	}
}

// The agent tab says why nothing was put, a screen decided or not, and at every width.
func TestNudgeRowSaysWhyNot(t *testing.T) {
	t.Parallel()
	unknown := agentPane("w3:p1", "w3:t1", "")
	unknown.Status = app.PaneUnknown
	for name, tc := range map[string]struct {
		ps   []app.Pane
		want map[int]string
	}{
		"state not known": {[]app.Pane{unknown}, map[int]string{
			60:  "貼っていません: claude (w3:p1) が確認待ちか分かりません",
			130: "貼る先: claude ・ ~/src/api/.worktrees/retry (w3:p1) ・ 同じタブ ・ 貼っていません: claude (w3:p1) が確認待ちか分かりません"}},
		"two near": {[]app.Pane{agentPane("w3:p1", "w3:t1", ""), agentPane("w3:p4", "w3:t1", "")}, map[int]string{
			60: "貼っていません: 同じタブに 2 人います", 130: "貼っていません: 同じタブに 2 人います"}},
		"none near": {nil, map[int]string{60: "貼っていません: 近くにエージェントがいません"}},
	} {
		f := newNudgeFix(t, i18n.Ja, 120, nil, tc.ps...)
		pumpKeys(f.m, "s", "y")
		f.look(0)
		for w, want := range tc.want {
			if got := f.m.nudgeRow(w); got != want {
				t.Errorf("%s, %d cells: %q, want %q", name, w, got, want)
			}
		}
		// Back on the user's turn it waits for no agent.
		pumpKeys(f.m, "T", "y")
		if got := f.m.nudgeRow(130); strings.Contains(got, "貼っていません") {
			t.Errorf("%s, taken back: %q", name, got)
		}
	}
}

// That a request was taken says nothing of the line put for a hand-off.
func TestNudgeTakenIsOfItsKind(t *testing.T) {
	t.Parallel()
	f := newNudgeFix(t, i18n.Ja, 120, nil, agentPane("w3:p1", "w3:t1", ""))
	pumpKeys(f.m, "s", "y")
	f.look(0)
	f.n.put(app.NudgeNews{Ask: app.NudgeAsk{Kind: app.NudgeRequest, Change: nudgeTestID}, Why: app.NudgeReceived, Done: true})
	if row := f.m.nudgeRow(130); !strings.HasSuffix(row, "貼りました (たった今)。まだ受け取られていません") {
		t.Errorf("row = %q", row)
	}
}

// On a screen too low for all of the window y is not offered, and the window says what to do.
func TestNudgeWindowTooLow(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		f := newNudgeFix(t, l, 60, nil, agentPane("w3:p1", "w3:t1", ""))
		f.gn()
		f.m.height = 10
		wantOnScreen(t, screenOf(f.m), strings.Fields(tNudgeLow.In(l))[0])
		if _, keys := f.foot(); strings.Contains(keys, tNudgeKeyYes.In(l)) {
			t.Errorf("%s: y is offered: %q", l, keys)
		}
		if pumpKeys(f.m, "y"); len(f.term.put()) != 0 {
			t.Errorf("%s: put %q", l, f.term.put())
		}
		f.m.height = 30
		f.clock.add(5 * time.Second)
		if pumpKeys(f.m, "y"); len(f.term.put()) != 1 {
			t.Errorf("%s: with room, put %q", l, f.term.put())
		}
	}
}

// @ on the screen of stacking again puts nothing by itself (design.md 2 章).
func TestNudgeNotAfterRestack(t *testing.T) {
	t.Parallel()
	m, v := restackModel(t, 120, ovStackOpt{}, nil)
	w := &askWrites{}
	m.opt.Review, m.opt.Nudge = w, NewNudge(app.NewNudgeDesk(app.NudgeDeskOptions{Missing: app.NudgeNoTerminal}), "")
	m.opt.NudgeRepo = &NudgeRepo{Request: func(context.Context, string) (app.NudgeAsk, error) {
		t.Error("the request was given to the desk")
		return app.NudgeAsk{}, errors.New("no")
	}}
	navPump(m, v.key(m, "@"))
	askRun(m, m.confirmKey("y"))
	if len(w.asked) != 1 {
		t.Fatalf("%d requests", len(w.asked))
	}
}

// What a terminal says of itself cannot leave its place on the screen.
func TestNudgeHostileNames(t *testing.T) {
	t.Parallel()
	bad := agentPane("w3:p1", "w3:t1", "● あなた\x1b[2J\n承認しました"+strings.Repeat("長", 200))
	bad.Agent = "claude\x1b]0;x\x07\n" + strings.Repeat("x", 300)
	bad.Title = "題\x1b[31m\n次の行"
	f := newNudgeFix(t, i18n.Ja, 80, nil, bad, agentPane("w3:p4", "w3:t1", ""))
	f.gn()
	raw := f.m.render()
	for _, no := range []string{"\x1b[2J", "\x1b]0;", "\x07"} {
		if strings.Contains(raw, no) {
			t.Errorf("%q reached the screen", no)
		}
	}
	if n := strings.Count(raw, "\n"); n > f.m.height {
		t.Errorf("%d lines on %d", n, f.m.height)
	}
	f.wantFits(t, "hostile")
}

// The screens as they are drawn (go test -v): the comps are compared with these.
func TestNudgeScreens(t *testing.T) {
	t.Parallel()
	busy := agentPane("w3:p1", "w3:t1", "")
	busy.Status = app.PaneWorking
	unsure := agentPane("w3:p1", "w3:t1", "")
	unsure.Status = app.PaneUnknown
	two := []app.Pane{agentPane("w3:p1", "w3:t1", "実装"), agentPane("w3:p4", "w3:t1", "レビュー対応"), agentPane("w3:p7", "w3:t2", "調べもの")}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, w := range []int{60, 80, 120} {
			for _, tc := range []struct {
				name string
				ps   []app.Pane
				keys []string
			}{
				{"put", two[:1], []string{"s", "y"}},
				{"window", two[:1], []string{"gn"}},
				{"waiting", []app.Pane{busy}, []string{"s", "y", "LOOK", "gn"}},
				{"unsure", []app.Pane{unsure}, []string{"gn"}},
				{"choose", two, []string{"gn", "j"}},
				{"help", two, []string{"?"}},
			} {
				f := newNudgeFix(t, l, w, nil, tc.ps...)
				for _, k := range append(slices.Clone(tc.keys), "LOOK") {
					switch k {
					case "LOOK":
						f.look(0)
					case "gn":
						f.gn()
					default:
						pumpKeys(f.m, k)
					}
				}
				f.wantFits(t, tc.name)
				t.Logf("%s, %s, %d cells\n%s", tc.name, l, w, screenOf(f.m))
			}
		}
	}
}

// The keys' line keeps ? at its end, and offers gn on the agent's turn alone.
func TestNudgeKeysLine(t *testing.T) {
	t.Parallel()
	for _, w := range []int{60, 80, 120} {
		f := newNudgeFix(t, i18n.Ja, w, nil, agentPane("w3:p1", "w3:t1", ""))
		_, keys := f.foot()
		if !strings.Contains(keys, "gn ") || !strings.HasSuffix(strings.TrimSpace(keys), "? すべて") {
			t.Errorf("%d: keys = %q", w, keys)
		}
		pumpKeys(f.m, "T", "y")
		if _, keys := f.foot(); f.m.ov.Turn != "user" || strings.Contains(keys, "gn ") {
			t.Errorf("%d: on the user's turn (%s) keys = %q", w, f.m.ov.Turn, keys)
		}
		// Peeked at on the dashboard it opens nothing.
		f.m.peeking = true
		if f.m.nudgeKeyHere() {
			t.Error("gn on a preview")
		}
	}
}
