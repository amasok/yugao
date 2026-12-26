package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// Whose terminal, whether now, and the waiting (#433, openspec/changes/archive/2026-12-26-agent-nudge design.md
// 4.3, design-agents.md). The terminal is fakePanes, and the clock is the test's.

type fakePanes struct {
	server  string
	panes   []Pane
	fronts  map[string]PaneFront // by the screen's terminal (default: group 100+, no shell)
	partial bool
	listErr error
	lookErr error
	putErr  error
	// onLook and onFront run before each answer.
	onLook  func()
	calls   []string
	looks   int
	puts    []string
	onPut   func()
	onFront func()
}

func (f *fakePanes) at(id string) *Pane {
	for i := range f.panes {
		if f.panes[i].ID == id {
			return &f.panes[i]
		}
	}
	return nil
}

func (f *fakePanes) List(context.Context, bool) (PaneList, error) {
	f.calls = append(f.calls, "list")
	if f.listErr != nil {
		return PaneList{}, f.listErr
	}
	return PaneList{Server: f.server, Panes: slices.Clone(f.panes), Whole: !f.partial}, nil
}

func (f *fakePanes) Look(_ context.Context, _, id string) (Pane, error) {
	f.looks++
	if f.onLook != nil {
		f.onLook()
	}
	p := f.at(id)
	switch {
	case f.lookErr != nil:
		return Pane{}, f.lookErr
	case p == nil || p.Agent == "":
		return Pane{}, ErrPaneGone
	}
	return *p, nil
}

func (f *fakePanes) Front(_ context.Context, _, id string) (PaneFront, error) {
	if f.onFront != nil {
		f.onFront()
	}
	p := f.at(id)
	if p == nil {
		return PaneFront{}, ErrPaneGone
	}
	if fr, ok := f.fronts[p.Terminal]; ok {
		return fr, nil
	}
	return PaneFront{Group: 100}, nil
}

func (f *fakePanes) put(how, server, id, text string) error {
	f.puts = append(f.puts, how+" "+server+" "+id+" "+text)
	if f.onPut != nil {
		f.onPut()
	}
	return f.putErr
}

func (f *fakePanes) Paste(_ context.Context, server, id, text string) error {
	return f.put("paste", server, id, text)
}

func (f *fakePanes) Submit(_ context.Context, server, id, text string) error {
	return f.put("submit", server, id, text)
}

// fakePlaces: /src/api and below is the repository, but /src/api/inner; /bad cannot be told.
type fakePlaces struct{}

func (fakePlaces) InRepo(_, folder string) (bool, error) {
	if strings.HasPrefix(folder, "/bad") {
		return false, errors.New("unreadable")
	}
	return strings.HasPrefix(folder, "/src/api") && !strings.HasPrefix(folder, "/src/api/inner"), nil
}

func (fakePlaces) Within(dir, folder string) bool { return strings.HasPrefix(folder, dir) }

type memTargets map[review.ChangeID]NudgeTarget

func (m memTargets) Target(c review.ChangeID) (NudgeTarget, bool, error) {
	t, ok := m[c]
	return t, ok, nil
}
func (m memTargets) Set(t NudgeTarget) error        { m[t.Change] = t; return nil }
func (m memTargets) Forget(c review.ChangeID) error { delete(m, c); return nil }
func (m memTargets) All() []NudgeTarget {
	var out []NudgeTarget
	for _, t := range m {
		out = append(out, t)
	}
	return out
}

type deskFix struct {
	*NudgeDesk
	t       *testing.T
	panes   *fakePanes
	targets memTargets
	clock   *fakeClock
	watches []Watch
	look    map[review.ChangeID]NudgeLook
	seeErr  error
}

func (f *deskFix) see(_ context.Context, a NudgeAsk) (NudgeLook, error) {
	return f.look[a.Change], f.seeErr
}

const ownPane = 777

// pane is an agent's screen n of tab t in workspace w, in the repository.
func pane(id string, change ...func(*Pane)) Pane {
	w, rest, _ := strings.Cut(id, ":")
	tab, _, _ := strings.Cut(rest, "p")
	p := Pane{ID: id, Terminal: "term-" + strings.ReplaceAll(id, ":", "-"), Tab: w + ":" + tab, Workspace: w, Agent: "claude", Status: PaneIdle,
		Cwd: "/src/api", FrontCwd: "/src/api"}
	for _, c := range change {
		c(&p)
	}
	return p
}

func status(s PaneStatus) func(*Pane) { return func(p *Pane) { p.Status = s } }
func in(front, cwd string) func(*Pane) {
	return func(p *Pane) { p.FrontCwd, p.Cwd = front, cwd }
}
func noAgent(p *Pane) { p.Agent, p.Status = "", PaneUnknown }

// newDesk is a desk of a yugao on the screen w1:t1p0, with the screens ps.
func newDesk(t *testing.T, change func(*NudgeDeskOptions), ps ...Pane) *deskFix {
	t.Helper()
	me := pane("w1:t1p0", noAgent)
	f := &deskFix{t: t, targets: memTargets{}, clock: newClock(nudgeT0), look: map[review.ChangeID]NudgeLook{},
		panes: &fakePanes{server: "/run/h.sock", panes: append([]Pane{me}, ps...), fronts: map[string]PaneFront{me.Terminal: {Group: ownPane}}}}
	o := NudgeDeskOptions{Kind: "herdr", Panes: f.panes, Places: fakePlaces{}, Targets: f.targets, Alone: true,
		Self: NudgeSelf{Inside: true, Pane: me.ID, Group: ownPane}, Watches: func() []Watch { return f.watches }, Clock: f.clock}
	if change != nil {
		change(&o)
	}
	f.NudgeDesk = NewNudgeDesk(o)
	return f
}

// tick is the news of one Tick after d, as "why pane".
func (f *deskFix) tick(d time.Duration) string {
	f.t.Helper()
	f.clock.add(d)
	var out []string
	for _, n := range f.Tick(context.Background()) {
		s := strings.TrimSpace(string(n.Why) + " " + n.Pane.ID.String())
		if !n.Done {
			s += " ..."
		}
		out = append(out, s)
	}
	return strings.Join(out, ", ")
}

func (f *deskFix) want(name, got, want string) {
	f.t.Helper()
	if got != want {
		f.t.Errorf("%s: %q, want %q", name, got, want)
	}
}

func outside(o *NudgeDeskOptions) { o.Self = NudgeSelf{} }

// Which screen the line goes to by itself, or why to none.
func TestNudgeAim(t *testing.T) {
	t.Parallel()
	web := in("/src/web", "/src/web")
	for name, tc := range map[string]struct {
		change func(*NudgeDeskOptions)
		ps     []Pane
		fake   func(*fakePanes)
		want   string
	}{
		"one in the tab, three in others":       {ps: []Pane{pane("w1:t2p1"), pane("w1:t1p1"), pane("w1:t2p2"), pane("w1:t3p1")}, want: "pasted w1:t1p1"},
		"one in another tab":                    {ps: []Pane{pane("w1:t2p1"), pane("w2:t1p1")}, want: "pasted w1:t2p1"},
		"two in the tab":                        {ps: []Pane{pane("w1:t1p1"), pane("w1:t1p2"), pane("w1:t2p1")}, want: "many"},
		"two in other tabs":                     {ps: []Pane{pane("w1:t3p1"), pane("w1:t2p1")}, want: "many"},
		"only in another workspace":             {ps: []Pane{pane("w2:t1p1")}, want: "nobody"},
		"none":                                  {want: "nobody"},
		"another repository's in the tab":       {ps: []Pane{pane("w1:t1p1", web), pane("w1:t2p1")}, want: "pasted w1:t2p1"},
		"a repository inside, in the tab":       {ps: []Pane{pane("w1:t1p1", in("/src/api/inner", "/src/api/inner")), pane("w1:t2p1")}, want: "pasted w1:t2p1"},
		"not known to be an agent, in the tab":  {ps: []Pane{pane("w1:t1p1", noAgent), pane("w1:t2p1")}, want: "pasted w1:t2p1"},
		"the near one waits for an answer":      {ps: []Pane{pane("w1:t1p1", status(PaneBlocked)), pane("w1:t2p1")}, want: "blocked w1:t1p1"},
		"the near one is not known":             {ps: []Pane{pane("w1:t1p1", status(PaneUnknown)), pane("w1:t2p1")}, want: "unknown w1:t1p1"},
		"the near one is of an odd state":       {ps: []Pane{pane("w1:t1p1", status("pondering")), pane("w1:t2p1")}, want: "unknown w1:t1p1"},
		"the near one works":                    {ps: []Pane{pane("w1:t1p1", status(PaneWorking)), pane("w1:t2p1")}, want: "working w1:t1p1 ..."},
		"the person is on it":                   {ps: []Pane{pane("w1:t1p1", func(p *Pane) { p.Focused = true }), pane("w1:t2p1")}, want: "focused w1:t1p1"},
		"done":                                  {ps: []Pane{pane("w1:t1p1", status(PaneDone))}, want: "pasted w1:t1p1"},
		"away for a while, alone":               {ps: []Pane{pane("w1:t1p1", in("/tmp", "/src/api")), pane("w1:t2p1")}, want: "folder_out w1:t1p1"},
		"away for a while, one of two":          {ps: []Pane{pane("w1:t1p1", in("/tmp", "/src/api")), pane("w1:t1p2")}, want: "many"},
		"away and at work":                      {ps: []Pane{pane("w1:t1p1", in("/tmp", "/src/api"), status(PaneWorking))}, want: "working w1:t1p1 ..."},
		"a folder that cannot be told":          {ps: []Pane{pane("w1:t1p1", in("/bad", "/bad")), pane("w1:t2p1")}, want: "unread"},
		"no folder":                             {ps: []Pane{pane("w1:t1p1", in("", "")), pane("w1:t1p2")}, want: "unread"},
		"one folder outside, one not told":      {ps: []Pane{pane("w1:t1p1", in("/bad", "/tmp")), pane("w1:t2p1")}, want: "unread"},
		"only the screen's folder is known":     {ps: []Pane{pane("w1:t1p1", in("", "/src/api/x"))}, want: "pasted w1:t1p1"},
		"a list not whole":                      {ps: []Pane{pane("w1:t1p1")}, fake: func(p *fakePanes) { p.partial = true }, want: "not_whole"},
		"a shell in front":                      {ps: []Pane{pane("w1:t1p1")}, fake: func(p *fakePanes) { p.fronts["term-w1-t1p1"] = PaneFront{Group: 9, Shell: true} }, want: "shell w1:t1p1"},
		"what is in front is not known":         {ps: []Pane{pane("w1:t1p1")}, fake: func(p *fakePanes) { p.fronts["term-w1-t1p1"] = PaneFront{} }, want: "shell w1:t1p1"},
		"outside the terminal":                  {change: outside, ps: []Pane{pane("w1:t1p1")}, want: "unpicked"},
		"its own id is another screen's now":    {ps: []Pane{pane("w1:t1p1")}, fake: func(p *fakePanes) { p.fronts["term-w1-t1p0"] = PaneFront{Group: 5} }, want: "no_place"},
		"its own id is no more":                 {change: func(o *NudgeDeskOptions) { o.Self.Pane = "w9:t1p1" }, ps: []Pane{pane("w1:t1p1")}, want: "no_place"},
		"its own group is not known":            {change: func(o *NudgeDeskOptions) { o.Self.Group = 0 }, fake: func(p *fakePanes) { p.fronts["term-w1-t1p0"] = PaneFront{} }, ps: []Pane{pane("w1:t1p1")}, want: "no_place"},
		"no server":                             {fake: func(p *fakePanes) { p.listErr = ErrNoPaneServer }, want: "no_server"},
		"no program":                            {fake: func(p *fakePanes) { p.listErr = ErrNoPaneProgram }, want: "no_program"},
		"it cannot be read":                     {fake: func(p *fakePanes) { p.listErr = errors.New("x") }, want: "failed"},
		"no terminal":                           {change: func(o *NudgeDeskOptions) { o.Panes, o.Missing = nil, NudgeNoTerminal }, want: "no_terminal"},
		"two terminals":                         {change: func(o *NudgeDeskOptions) { o.Panes, o.Missing = nil, NudgeTwo }, want: "two"},
		"it began to wait for an answer after":  {ps: []Pane{pane("w1:t1p1")}, fake: func(p *fakePanes) { p.onLook = func() { p.at("w1:t1p1").Status = PaneBlocked } }, want: "blocked w1:t1p1"},
		"the person came to it after":           {ps: []Pane{pane("w1:t1p1")}, fake: func(p *fakePanes) { p.onLook = func() { p.at("w1:t1p1").Focused = true } }, want: "focused w1:t1p1"},
		"another agent is there after":          {ps: []Pane{pane("w1:t1p1")}, fake: func(p *fakePanes) { p.onLook = func() { p.at("w1:t1p1").Agent = "codex" } }, want: "gone w1:t1p1"},
		"another screen has the id after":       {ps: []Pane{pane("w1:t1p1")}, fake: func(p *fakePanes) { p.onLook = func() { p.at("w1:t1p1").Terminal = "term-x" } }, want: "gone w1:t1p1"},
		"blocked, says the terminal at the end": {ps: []Pane{pane("w1:t1p1")}, fake: func(p *fakePanes) { p.putErr = ErrPaneBlocked }, want: "blocked w1:t1p1"},
		"it may have been put":                  {ps: []Pane{pane("w1:t1p1")}, fake: func(p *fakePanes) { p.putErr = ErrPaneUnsure }, want: "maybe w1:t1p1"},
		"by the user's hand only":               {change: func(o *NudgeDeskOptions) { o.Alone = false }, ps: []Pane{pane("w1:t1p1")}, want: "by_hand w1:t1p1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newDesk(t, tc.change, tc.ps...)
			if tc.fake != nil {
				tc.fake(f.panes)
			}
			f.Start(nudgeHanded(), f.see)
			f.want("news", f.tick(0), tc.want)
			why, id, _ := strings.Cut(tc.want, " ")
			wantPut := why == "pasted" || why == "maybe" || f.panes.putErr != nil
			if n := len(f.panes.puts); wantPut && n != 1 || !wantPut && n != 0 {
				t.Errorf("put: %q", f.panes.puts)
			}
			if why == "pasted" {
				if want := "paste /run/h.sock " + id + " レビューの指摘を yugao の wait_for_review で受け取って対応して: 変更 " + string(nudgeChange) + " PR 42 "; f.panes.puts[0] != want {
					t.Errorf("put %q, want %q", f.panes.puts[0], want)
				}
			}
			if !strings.HasSuffix(tc.want, "...") {
				// It is over: nothing more is done, whatever the terminal says later.
				f.want("later", f.tick(time.Hour), "")
				if n := len(f.panes.puts); n > 1 {
					t.Errorf("put again: %q", f.panes.puts)
				}
			}
		})
	}
}

// NudgeAlone is true, as the user chose for "paste": whoever turns it off has to change this
// test, and the documents (docs/agents.md, design-checked.md 2 章).
func TestNudgeAloneIsOn(t *testing.T) {
	t.Parallel()
	if !NudgeAlone {
		t.Error("yugao does not put the line by itself: see design-checked.md 2 章")
	}
}

// With "submit" the line is put by the user's y alone, once, and Enter pressed.
func TestNudgeSubmit(t *testing.T) {
	t.Parallel()
	enter := func(o *NudgeDeskOptions) { o.Alone, o.Enter = true, true }
	f := newDesk(t, enter, pane("w1:t1p1"))
	f.Start(requested(), f.see)
	f.want("news", f.tick(0), "by_hand w1:t1p1")
	f.want("later", f.tick(time.Hour), "")
	if len(f.panes.puts) != 0 {
		t.Fatalf("put with no y: %q", f.panes.puts)
	}
	shown := f.View(context.Background(), requested())
	if n, _ := f.Paste(context.Background(), shown, f.see); !shown.Enter || n.Why != NudgeSent {
		t.Errorf("y: %+v, shown %+v", n, shown)
	}
	f.want("after y", f.tick(time.Hour), "")
	if len(f.panes.puts) != 1 || !strings.HasPrefix(f.panes.puts[0], "submit ") || !strings.HasSuffix(f.panes.puts[0], "PR 42") {
		t.Errorf("put %q", f.panes.puts)
	}
	// On a screen whose state is not known the user may put it, and Enter is not pressed.
	f = newDesk(t, enter, pane("w1:t1p1", status(PaneUnknown)))
	v := f.View(context.Background(), nudgeHanded())
	if v.Why != NudgeReady || !v.Unsure || v.Enter {
		t.Fatalf("view = %+v", v)
	}
	if n, _ := f.Paste(context.Background(), v, f.see); n.Why != NudgePasted || !strings.HasPrefix(f.panes.puts[0], "paste ") {
		t.Errorf("%+v, put %q", n, f.panes.puts)
	}
}

// Nothing is run, nor put, while an agent may take it, and nothing after it did.
func TestNudgeHoldsForAWait(t *testing.T) {
	t.Parallel()
	f := newDesk(t, nil, pane("w1:t1p1"))
	f.watches = []Watch{waits(WatchViaReview, nudgeAt(-30), nil)}
	f.Start(nudgeHanded(), f.see)
	f.want("held", f.tick(0), "held ...")
	f.want("still", f.tick(5*time.Second), "")
	if len(f.panes.calls) != 0 {
		t.Errorf("the terminal was run: %q", f.panes.calls)
	}
	f.look[nudgeChange] = NudgeLook{Over: true, Got: true}
	f.want("taken", f.tick(5*time.Second), "received")

	// One that does not take it: 10 seconds, to the second.
	f.look = map[review.ChangeID]NudgeLook{}
	a := nudgeHanded()
	a.At = f.clock.Now()
	f.Start(a, f.see)
	f.want("held", f.tick(0), "held ...")
	f.want("9 s", f.tick(9*time.Second), "")
	f.want("10 s", f.tick(time.Second), "pasted w1:t1p1")

	// One that just ended is expected for two minutes.
	f = newDesk(t, nil, pane("w1:t1p1"))
	f.watches = []Watch{waits(WatchViaReview, nudgeAt(-30), endedAt(nudgeAt(-1), true))}
	f.Start(nudgeHanded(), f.see)
	f.want("soon", f.tick(0), "soon ...")
	f.want("118 s", f.tick(118*time.Second), "")
	f.want("119 s", f.tick(time.Second), "pasted w1:t1p1")

	// What became of it cannot be read: nothing is put.
	f = newDesk(t, nil, pane("w1:t1p1"))
	f.seeErr = errors.New("x")
	f.Start(nudgeHanded(), f.see)
	f.want("not read", f.tick(0)+f.tick(time.Hour), "")
}

// Waiting for a working agent (design-agents.md 2 章).
func TestNudgeWaitsForAWorkingAgent(t *testing.T) {
	t.Parallel()
	const five = 5 * time.Second
	type step struct {
		do   func(f *deskFix)
		want string
	}
	set := func(s PaneStatus) func(f *deskFix) {
		return func(f *deskFix) { f.panes.at("w1:t1p1").Status = s }
	}
	stay := func(*deskFix) {}
	for name, steps := range map[string][]step{
		"free twice in a row":         {{set(PaneIdle), ""}, {set(PaneDone), "pasted w1:t1p1"}},
		"free, at work, free":         {{set(PaneIdle), ""}, {set(PaneWorking), ""}, {set(PaneIdle), ""}, {stay, "pasted w1:t1p1"}},
		"blocked, then free":          {{set(PaneBlocked), "blocked w1:t1p1 ..."}, {set(PaneIdle), ""}, {stay, ""}, {stay, ""}},
		"blocked, at work, then free": {{set(PaneBlocked), "blocked w1:t1p1 ..."}, {set(PaneWorking), "working w1:t1p1 ..."}, {set(PaneIdle), ""}, {stay, "pasted w1:t1p1"}},
		"not known between":           {{set(PaneIdle), ""}, {set(PaneUnknown), ""}, {set(PaneIdle), ""}, {stay, "pasted w1:t1p1"}},
		"the person is on it":         {{func(f *deskFix) { set(PaneIdle)(f); f.panes.at("w1:t1p1").Focused = true }, ""}, {stay, ""}, {stay, ""}, {func(f *deskFix) { f.panes.at("w1:t1p1").Focused = false }, ""}, {stay, "pasted w1:t1p1"}},
		"another agent on the screen": {{func(f *deskFix) { f.panes.at("w1:t1p1").Agent = "codex" }, "gone w1:t1p1"}},
		"started again":               {{func(f *deskFix) { set(PaneIdle)(f); f.panes.fronts["term-w1-t1p1"] = PaneFront{Group: 200} }, ""}, {stay, "gone w1:t1p1"}},
		"it went to its shell": {{func(f *deskFix) {
			set(PaneIdle)(f)
			f.panes.fronts["term-w1-t1p1"] = PaneFront{Group: 100, Shell: true}
		}, ""}, {stay, "shell w1:t1p1"}},
		"the screen is gone":   {{func(f *deskFix) { f.panes.panes = f.panes.panes[:1] }, ""}, {stay, ""}, {stay, "gone w1:t1p1"}},
		"moved to another tab": {{func(f *deskFix) { p := f.panes.at("w1:t1p1"); p.ID, p.Tab, p.Status = "w2:t4p9", "w2:t4", PaneIdle }, ""}, {stay, ""}, {stay, ""}, {stay, ""}, {stay, "pasted w2:t4p9"}},
		"it cannot be read": {{func(f *deskFix) { set(PaneIdle)(f); f.panes.lookErr = errors.New("x") }, ""}, {stay, ""}, {func(f *deskFix) { f.panes.listErr = errors.New("x") }, ""}, {stay, ""},
			{func(f *deskFix) { f.panes.lookErr, f.panes.listErr = nil, nil }, ""}, {stay, "pasted w1:t1p1"}},
		"it left the folder":   {{func(f *deskFix) { set(PaneIdle)(f); f.panes.at("w1:t1p1").FrontCwd = "/tmp" }, ""}, {stay, "folder_out w1:t1p1"}},
		"another comes nearer": {{func(f *deskFix) { set(PaneIdle)(f); f.panes.panes = append(f.panes.panes, pane("w1:t1p5")) }, ""}, {stay, "pasted w1:t1p1"}},
		"taken":                {{func(f *deskFix) { f.look[nudgeChange] = NudgeLook{Over: true} }, "received"}},
		"an agent begins to wait": {{func(f *deskFix) {
			set(PaneIdle)(f)
			f.watches = []Watch{waits(WatchViaReview, f.clock.Now().Add(five), nil)}
		}, "held ..."},
			{stay, ""}, {stay, ""}, {stay, "pasted w1:t1p1"}},
		"the user stops it": {{func(f *deskFix) { set(PaneIdle)(f); f.Cancel(nudgeChange, NudgeHandOff) }, ""}, {stay, ""}, {stay, ""}},
		"the TUI ends":      {{func(f *deskFix) { set(PaneIdle)(f); f.Stop() }, ""}, {stay, ""}, {stay, ""}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newDesk(t, nil, pane("w1:t1p1", status(PaneWorking)), pane("w1:t2p1"))
			f.Start(nudgeHanded(), f.see)
			f.want("start", f.tick(0), "working w1:t1p1 ...")
			for i, s := range steps {
				s.do(f)
				f.want(fmt.Sprintf("step %d", i), f.tick(five), s.want)
			}
			last := steps[len(steps)-1].want
			if n := len(f.panes.puts); strings.HasPrefix(last, "pasted") != (n == 1) || n > 1 {
				t.Errorf("put %q", f.panes.puts)
			}
		})
	}
}

func TestNudgeWaitEnds(t *testing.T) {
	t.Parallel()
	f := newDesk(t, nil, pane("w1:t1p1", status(PaneWorking)))
	f.Start(nudgeHanded(), f.see)
	f.want("start", f.tick(0), "working w1:t1p1 ...")
	if _, until, ok := f.Waiting(nudgeChange, NudgeHandOff); !ok || !until.Equal(nudgeAt(30*60)) {
		t.Errorf("until %v, %v", until, ok)
	}
	// A wait of an agent's in between does not begin the 30 minutes anew.
	f.watches = []Watch{waits(WatchViaReview, nudgeAt(20*60), nil)}
	f.want("held", f.tick(20*time.Minute), "held ...")
	f.want("back", f.tick(5*time.Minute), "working w1:t1p1 ...")
	f.panes.at("w1:t1p1").Status = PaneIdle
	f.want("29:55, free once", f.tick(5*time.Minute-5*time.Second), "")
	f.want("30:00, free twice", f.tick(5*time.Second), "timed_out w1:t1p1")
	if len(f.panes.puts) != 0 {
		t.Errorf("put %q", f.panes.puts)
	}
}

func nudgeNumbered(n int) NudgeAsk {
	a := nudgeHanded()
	a.Change = review.ChangeID(fmt.Sprintf("chg_01JGZ3K7W2QX5N8R4T6V9Y%04d", n))
	a.At = nudgeAt(n)
	return a
}

// Many changes that wait for one screen look at it once, and 20 wait at most.
func TestNudgeSharedLookAndFull(t *testing.T) {
	t.Parallel()
	f := newDesk(t, nil, pane("w1:t1p1", status(PaneWorking)))
	for n := range 21 {
		f.Start(nudgeNumbered(n), f.see)
	}
	got := strings.Split(f.tick(time.Minute), ", ")
	if len(got) != 21 || got[0] != "working w1:t1p1 ..." || got[20] != "full w1:t1p1" || slices.Contains(got[:20], "full w1:t1p1") {
		t.Errorf("news = %q", got)
	}
	f.panes.looks = 0
	f.tick(5 * time.Second)
	if f.panes.looks != 1 {
		t.Errorf("%d looks at one screen, want 1", f.panes.looks)
	}
}

// Lines on the same screen go one at a time: the next waits until the one before was taken,
// or the agent was seen at work.
func TestNudgeOneAtATime(t *testing.T) {
	t.Parallel()
	const five = 5 * time.Second
	start := func(t *testing.T) *deskFix {
		f := newDesk(t, nil, pane("w1:t1p1"))
		f.Start(nudgeNumbered(1), f.see)
		f.want("first", f.tick(time.Minute), "pasted w1:t1p1")
		f.Start(nudgeNumbered(2), f.see)
		f.want("second", f.tick(five), "queued w1:t1p1 ...")
		f.want("second waits", f.tick(five)+f.tick(five)+f.tick(five), "")
		return f
	}
	f := start(t)
	f.look[nudgeNumbered(1).Change] = NudgeLook{Over: true, Got: true}
	f.want("taken", f.tick(five), "")
	f.want("taken, free twice", f.tick(five), "pasted w1:t1p1")
	f = start(t)
	f.panes.at("w1:t1p1").Status = PaneWorking
	f.want("at work", f.tick(five), "working w1:t1p1 ...")
	f.panes.at("w1:t1p1").Status = PaneIdle
	f.want("free", f.tick(five)+f.tick(five), "pasted w1:t1p1")
	if len(f.panes.puts) != 2 {
		t.Errorf("put %q", f.panes.puts)
	}
}

// The same is not told twice by itself while the first line is not taken; the user may.
func TestNudgeUnanswered(t *testing.T) {
	t.Parallel()
	for _, putErr := range []error{nil, ErrPaneUnsure} {
		f := newDesk(t, nil, pane("w1:t1p1"))
		f.panes.putErr = putErr
		f.Start(nudgeHanded(), f.see)
		f.tick(0)
		f.look[nudgeChange] = NudgeLook{Over: true} // (taken back, and handed over again:)
		f.clock.add(time.Minute)
		a := nudgeHanded()
		a.Round, a.At = 2, f.clock.Now()
		f.Start(a, func(context.Context, NudgeAsk) (NudgeLook, error) { return NudgeLook{}, nil })
		f.want("again", f.tick(0), "unanswered w1:t1p1")
		if v := f.View(context.Background(), a); v.Why != NudgeReady || !v.Before {
			t.Errorf("view = %+v", v)
		}
		// Once an agent was given it, the next is told again.
		f.watches = []Watch{waits(WatchViaReview, nudgeAt(-600), func(w *Watch) { w.Got = nudgeAt(30) })}
		f.Start(a, func(context.Context, NudgeAsk) (NudgeLook, error) { return NudgeLook{}, nil })
		f.panes.putErr = nil
		f.want("after it was taken", f.tick(five()), "pasted w1:t1p1")
		if n := len(f.panes.puts); n != 2 {
			t.Errorf("put %d times", n)
		}
	}
}

func five() time.Duration { return 5 * time.Second }

func (f *deskFix) pick(id string) {
	f.t.Helper()
	ctx := context.Background()
	for _, p := range f.Choices(ctx, nudgeHanded(), true).Panes {
		if p.ID.String() == id {
			if _, err := f.ChoosePane(ctx, nudgeHanded(), p); err != nil {
				f.t.Fatal(err)
			}
			return
		}
	}
	f.t.Fatalf("%s is not among the choices", id)
}

// The user's choice comes first, and when it is no more the nearest is not taken instead.
func TestNudgePicked(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		change func(*NudgeDeskOptions)
		do     func(f *deskFix)
		want   string
	}{
		"as it was":                {want: "pasted w2:t1p1"},
		"outside the terminal":     {change: outside, want: "pasted w2:t1p1"},
		"moved":                    {do: func(f *deskFix) { f.panes.at("w2:t1p1").ID = "w1:t7p7" }, want: "pasted w1:t7p7"},
		"gone":                     {do: func(f *deskFix) { f.panes.panes = f.panes.panes[:2] }, want: "gone"},
		"gone, from a part":        {do: func(f *deskFix) { f.panes.panes, f.panes.partial = f.panes.panes[:2], true }, want: "not_whole"},
		"another kind":             {do: func(f *deskFix) { f.panes.at("w2:t1p1").Agent = "codex" }, want: "gone w2:t1p1"},
		"started again":            {do: func(f *deskFix) { f.panes.fronts["term-w2-t1p1"] = PaneFront{Group: 200} }, want: "gone w2:t1p1"},
		"another server":           {do: func(f *deskFix) { f.panes.server = "/run/other.sock" }, want: "gone"},
		"another program's":        {do: func(f *deskFix) { x := f.targets[nudgeChange]; x.Kind = "rex"; f.targets[nudgeChange] = x }, want: "gone"},
		"another folder":           {do: func(f *deskFix) { f.panes.at("w2:t1p1").FrontCwd = "/src/web" }, want: "gone w2:t1p1"},
		"another of its worktrees": {do: func(f *deskFix) { f.panes.at("w2:t1p1").FrontCwd = "/src/api/wt" }, want: "pasted w2:t1p1"},
		"blocked":                  {do: func(f *deskFix) { f.panes.at("w2:t1p1").Status = PaneBlocked }, want: "blocked w2:t1p1"},
		"forgotten":                {do: func(f *deskFix) { _ = f.Forget(nudgeChange) }, want: "pasted w1:t1p1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newDesk(t, tc.change, pane("w1:t1p1"), pane("w2:t1p1"))
			f.pick("w2:t1p1")
			if tc.do != nil {
				tc.do(f)
			}
			f.Start(nudgeHanded(), f.see)
			f.want("news", f.tick(0), tc.want)
			if put := len(f.panes.puts) > 0; put != strings.HasPrefix(tc.want, "pasted") {
				t.Errorf("put %q", f.panes.puts)
			}
		})
	}
	// A wrapped agent's screen may be chosen, and is written to by the user's hand only.
	f := newDesk(t, nil, pane("w1:t1p1", noAgent, in("/home", "/home")), pane("w1:t2p1"))
	f.pick("w1:t1p1")
	f.Start(nudgeHanded(), f.see)
	f.want("a wrapped one", f.tick(0), "unknown w1:t1p1")
	v := f.View(context.Background(), nudgeHanded())
	if n, _ := f.Paste(context.Background(), v, f.see); n.Why != NudgePasted || !v.Unsure {
		t.Errorf("by hand: %+v of %+v", n, v)
	}
	// Choosing another ends the wait for the one before; a closed change's choice is forgotten.
	f = newDesk(t, nil, pane("w1:t1p1", status(PaneWorking)), pane("w1:t2p1"))
	f.Start(nudgeHanded(), f.see)
	f.tick(0)
	f.pick("w1:t2p1")
	if _, _, ok := f.Waiting(nudgeChange, NudgeHandOff); ok {
		t.Error("still waiting for the one before")
	}
	f.look[nudgeChange] = NudgeLook{Over: true, Closed: true}
	f.Start(nudgeHanded(), f.see)
	f.want("closed", f.tick(five()), "received")
	if f.Picked(nudgeChange) {
		t.Error("the closed change's choice is kept")
	}
}

// The user's y: what may be put, and nothing when it is not what was shown.
// tookIt is a wait that was given what nudgeHanded handed over, by its record.
func tookIt(f *deskFix) {
	f.watches = []Watch{waits(WatchViaReview, nudgeAt(-30), func(w *Watch) { w.Got = f.clock.Now() })}
}

func TestNudgePasteByHand(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, tc := range map[string]struct {
		p      Pane
		before func(f *deskFix) // after the view, before y
		view   NudgeWhy
		want   NudgeWhy
	}{
		"idle":                     {p: pane("w1:t1p1"), view: NudgeReady, want: NudgePasted},
		"at work":                  {p: pane("w1:t1p1", status(PaneWorking)), view: NudgeReady, want: NudgePasted},
		"on it":                    {p: pane("w1:t1p1", func(p *Pane) { p.Focused = true }), view: NudgeReady, want: NudgePasted},
		"not known":                {p: pane("w1:t1p1", status(PaneUnknown)), view: NudgeReady, want: NudgePasted},
		"blocked":                  {p: pane("w1:t1p1", status(PaneBlocked)), view: NudgeBlocked, want: NudgeChanged},
		"blocked meanwhile":        {p: pane("w1:t1p1"), before: func(f *deskFix) { f.panes.at("w1:t1p1").Status = PaneBlocked }, view: NudgeReady, want: NudgeBlocked},
		"blocked at the last look": {p: pane("w1:t1p1"), before: func(f *deskFix) { f.panes.onLook = func() { f.panes.at("w1:t1p1").Status = PaneBlocked } }, view: NudgeReady, want: NudgeBlocked},
		"at work meanwhile":        {p: pane("w1:t1p1"), before: func(f *deskFix) { f.panes.at("w1:t1p1").Status = PaneWorking }, view: NudgeReady, want: NudgeChanged},
		"another screen":           {p: pane("w1:t1p1"), before: func(f *deskFix) { f.panes.panes[1] = pane("w1:t1p2") }, view: NudgeReady, want: NudgeChanged},
		"started again":            {p: pane("w1:t1p1"), before: func(f *deskFix) { f.panes.fronts["term-w1-t1p1"] = PaneFront{Group: 200} }, view: NudgeReady, want: NudgeChanged},
		"a second came":            {p: pane("w1:t1p1"), before: func(f *deskFix) { f.panes.panes = append(f.panes.panes, pane("w1:t1p2")) }, view: NudgeReady, want: NudgeMany},
		"a shell":                  {p: pane("w1:t1p1"), before: func(f *deskFix) { f.panes.fronts["term-w1-t1p1"] = PaneFront{Group: 100, Shell: true} }, view: NudgeReady, want: NudgeShell},
		"the TUI ended":            {p: pane("w1:t1p1"), before: func(f *deskFix) { f.Stop() }, view: NudgeReady, want: NudgeChanged},
		"it fails":                 {p: pane("w1:t1p1"), before: func(f *deskFix) { f.panes.putErr = ErrPaneGone }, view: NudgeReady, want: NudgeGone},
		// The round is still open (see says nothing): only the waits' record has it.
		"taken by a wait":                  {p: pane("w1:t1p1"), before: tookIt, view: NudgeReady, want: NudgeReceived},
		"taken by a wait at the last look": {p: pane("w1:t1p1"), before: func(f *deskFix) { f.panes.onLook = func() { tookIt(f) } }, view: NudgeReady, want: NudgeReceived},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newDesk(t, func(o *NudgeDeskOptions) { o.Alone = false }, tc.p)
			v := f.View(ctx, nudgeHanded())
			if v.Why != tc.view {
				t.Fatalf("view = %+v", v)
			}
			if tc.before != nil {
				tc.before(f)
			}
			n, _ := f.Paste(ctx, v, f.see)
			if n.Why != tc.want {
				t.Errorf("news = %+v, want %s", n, tc.want)
			}
			if put := len(f.panes.puts) == 1; put != (tc.want == NudgePasted || tc.want == NudgeGone) {
				t.Errorf("put %q", f.panes.puts)
			}
		})
	}
	// Taken before the window opened: y is not offered at all.
	g := newDesk(t, nil, pane("w1:t1p1"))
	tookIt(g)
	if v := g.View(ctx, nudgeHanded()); v.Why != NudgeReceived {
		t.Errorf("the view of one taken: %s", v.Why)
	}
	// It ends what was under way for the same.
	f := newDesk(t, nil, pane("w1:t1p1", status(PaneWorking)))
	f.Start(nudgeHanded(), f.see)
	f.tick(0)
	if n, _ := f.Paste(ctx, f.View(ctx, nudgeHanded()), f.see); n.Why != NudgePasted {
		t.Fatalf("%+v", n)
	}
	f.panes.at("w1:t1p1").Status = PaneIdle
	f.want("after", f.tick(five())+f.tick(five())+f.tick(five()), "")
	if len(f.panes.puts) != 1 {
		t.Errorf("put %q", f.panes.puts)
	}
}

func choiceIDs(c NudgeChoices) string {
	var out []string
	for _, p := range c.Panes {
		s := p.ID.String()
		if p.Got {
			s += "*"
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func TestNudgeChoices(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	web := in("/src/web", "/src/web")
	f := newDesk(t, nil, pane("w2:t1p1"), pane("w2:t1p2", web), pane("w1:t2p1"), pane("w1:t1p1", func(p *Pane) { p.Label, p.Title = "a\x1b[31mb", "t\nu" }),
		pane("w1:t1p2"), pane("w1:t1p3", noAgent))
	c := f.Choices(ctx, nudgeHanded(), false)
	f.want("near", choiceIDs(c), "w1:t1p1 w1:t1p2")
	if !c.Near || c.More != 4 || !c.Whole {
		t.Errorf("choices = %+v", c)
	}
	if p := c.Panes[0]; strings.ContainsAny(p.Name.String()+p.Title.String(), "\x1b\n") {
		t.Errorf("not safe to show: %+v", p)
	}
	f.want("wide", choiceIDs(f.Choices(ctx, nudgeHanded(), true)), "w1:t1p1 w1:t1p2 w1:t2p1 w2:t1p1 w2:t1p2 w1:t1p3")
	// The agents' word puts a mark, and decides nothing.
	mark := func(id, socket string, s int) Watch {
		return waits(WatchViaReview, nudgeAt(-600), func(w *Watch) { w.Pane, w.Socket, w.Got = id, socket, nudgeAt(s) })
	}
	f.watches = []Watch{mark("w1:t1p1", "/run/h.sock", -50), mark("w1:t1p2", "/run/h.sock", -40), mark("w1:t1p1", "/run/other.sock", -1), mark("w9:t1p1", "/run/h.sock", -1)}
	f.want("marked", choiceIDs(f.Choices(ctx, nudgeHanded(), false)), "w1:t1p2* w1:t1p1")
	f.Start(nudgeHanded(), f.see)
	f.want("still the user's to choose", f.tick(0), "many")
	// Outside: all, the change's own work tree first.
	a := nudgeHanded()
	a.Worktree = "/src/api/wt"
	f = newDesk(t, outside, pane("w1:t1p1", web), pane("w1:t1p2"), pane("w1:t1p3", in("/src/api/wt", "/src/api/wt")))
	f.want("outside", choiceIDs(f.Choices(ctx, a, false)), "w1:t1p3 w1:t1p2 w1:t1p1")
	// Another change's choice is shown.
	f.targets[otherChange] = NudgeTarget{Change: otherChange, Kind: "herdr", Server: "/run/h.sock", Terminal: "term-w1-t1p2"}
	if c := f.Choices(ctx, a, false); !slices.Equal(c.Panes[1].PickedFor, []review.ChangeID{otherChange}) {
		t.Errorf("chosen for %v", c.Panes[1].PickedFor)
	}
}

// Stopped while the terminal is looked at: nothing is put after.
func TestNudgeStoppedMeanwhile(t *testing.T) {
	t.Parallel()
	for name, stop := range map[string]func(f *deskFix){
		"cancel": func(f *deskFix) { f.Cancel(nudgeChange, NudgeHandOff) },
		"stop":   func(f *deskFix) { f.Stop() },
		"again":  func(f *deskFix) { f.Start(nudgeHanded(), f.see) },
	} {
		f := newDesk(t, nil, pane("w1:t1p1"))
		f.panes.onLook = func() { f.panes.onLook = nil; stop(f) }
		f.Start(nudgeHanded(), f.see)
		f.want(name, f.tick(0), "")
		if len(f.panes.puts) != 0 {
			t.Errorf("%s: put %q", name, f.panes.puts)
		}
	}
	// Taken while the screen is decided.
	f := newDesk(t, nil, pane("w1:t1p1"))
	f.panes.onFront = func() { f.look[nudgeChange] = NudgeLook{Over: true, Got: true} }
	f.Start(nudgeHanded(), f.see)
	f.want("taken", f.tick(0), "received")
	if len(f.panes.puts) != 0 {
		t.Errorf("put %q", f.panes.puts)
	}
}
