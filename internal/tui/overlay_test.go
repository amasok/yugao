package tui

import (
	"context"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// overlayAnswers is what each place that asks "is something over the screen" answers: true
// when the place is stopped (it does not go back, does not open, does not take the paste).
type overlayAnswers struct {
	atTop      bool // esc on the list does not go back to the cross-repo view
	atOverview bool // nor esc and q on the review screen
	letters    bool // a late question waits
	covered    bool // a late screen waits
	asking     bool // a place given from outside is only kept
	unsaved    bool // `yugao tui quit` does not close it
	help       bool // the footer does not offer ?
	card       bool // the thread under the cursor is not marked seen
	conv       bool // nor the conversation read
	paste      bool // what is pasted is not the search's word
	keyEnds    bool // a key ends the line after : begun
}

// overlayProbes ask one place each: stopped is its answer with set done to a screen where
// the place is not stopped otherwise.
var overlayProbes = []struct {
	name    string
	stopped func(t *testing.T, set func(*Model)) bool
	want    func(overlayAnswers) bool
}{
	{"atTop", func(_ *testing.T, set func(*Model)) bool {
		m := New(context.Background(), Options{})
		set(m)
		return !m.atTop()
	}, func(a overlayAnswers) bool { return a.atTop }},
	{"atOverview", func(_ *testing.T, set func(*Model)) bool {
		m := New(context.Background(), Options{})
		m.stack = append(m.stack, &overviewView{})
		set(m)
		return !m.atOverview()
	}, func(a overlayAnswers) bool { return a.atOverview }},
	{"lettersTaken", func(_ *testing.T, set func(*Model)) bool {
		m := New(context.Background(), Options{})
		set(m)
		return m.lettersTaken()
	}, func(a overlayAnswers) bool { return a.letters }},
	{"covered", func(_ *testing.T, set func(*Model)) bool {
		m := New(context.Background(), Options{})
		set(m)
		return m.covered()
	}, func(a overlayAnswers) bool { return a.covered }},
	{"asking", func(_ *testing.T, set func(*Model)) bool {
		m := New(context.Background(), Options{})
		set(m)
		return m.asking()
	}, func(a overlayAnswers) bool { return a.asking }},
	{"helpReachable", func(_ *testing.T, set func(*Model)) bool {
		m := New(context.Background(), Options{})
		set(m)
		return !m.helpReachable()
	}, func(a overlayAnswers) bool { return a.help }},
	{"seeCard", func(t *testing.T, set func(*Model)) bool {
		m := cardModel(t)
		set(m)
		return m.seeCard() == nil
	}, func(a overlayAnswers) bool { return a.card }},
	{"unsaved", func(_ *testing.T, set func(*Model)) bool {
		m := New(context.Background(), Options{})
		set(m)
		return m.unsaved()
	}, func(a overlayAnswers) bool { return a.unsaved }},
	{"readConv", func(t *testing.T, set func(*Model)) bool {
		m, _, _, _ := convReadModel(t, tabOverview)
		m.stack[len(m.stack)-1].(*tabsView).cur = tabAgent
		set(m)
		return m.readConv() == nil
	}, func(a overlayAnswers) bool { return a.conv }},
	{"paste", func(_ *testing.T, set func(*Model)) bool {
		m := searchModel()
		m.mo.slash = true
		set(m)
		m.Update(tea.PasteMsg{Content: "x"})
		return m.mo.word == ""
	}, func(a overlayAnswers) bool { return a.paste }},
	{"key", func(_ *testing.T, set func(*Model)) bool {
		m := New(context.Background(), Options{})
		m.mo.colon = true
		set(m)
		m.key(keyMsg("5"))
		return !m.mo.colon
	}, func(a overlayAnswers) bool { return a.keyEnds }},
}

// cardModel is the diff with the cursor on an agent's thread not seen yet: seeCard marks it.
func cardModel(t *testing.T) *Model {
	t.Helper()
	q, ch := fakeFixture()
	ch.ov.Threads = []readmodel.Thread{fakeLineThread("th_agent", "a.go", "RIGHT", 3, 3,
		fakeComment("cm_1", actor.Actor("agent:mcp:claude"), "x"))}
	m := fakeModel(q, ch)
	th := &m.ov.Threads[0]
	th.Role, th.Unseen, th.Talk = "agent", true, &readmodel.ThreadTalk{State: "open"}
	m.opt.Seen = &fakeSeen{q: q}
	m.dview.build(m)
	for i, r := range m.dview.rows {
		if r.inThread() {
			m.dview.cursor = i
			return m
		}
	}
	t.Fatal("no thread in the diff")
	return nil
}

// overlayCases are the kinds of what can be over a screen, and what the places answer to
// each, in the order of the kinds (overlay.go).
var overlayCases = []struct {
	name   string
	set    func(*Model)
	screen bool // a screen of the stack, not something over it
	want   overlayAnswers
}{
	{"input", func(m *Model) { m.input = &inputState{} }, false,
		overlayAnswers{atTop: true, atOverview: true, letters: true, covered: true, asking: true, unsaved: true, help: true, card: true, paste: true, keyEnds: true}},
	{"question", func(m *Model) { m.confirm = &confirmState{} }, false,
		overlayAnswers{atTop: true, atOverview: true, letters: true, covered: true, asking: true, unsaved: true, help: true, card: true, conv: true, paste: true, keyEnds: true}},
	{"late question", func(m *Model) { m.confirm = &confirmState{late: true} }, false,
		overlayAnswers{atTop: true, atOverview: true, covered: true, asking: true, unsaved: true, help: true, card: true, conv: true, paste: true, keyEnds: true}},
	{"web keys", func(m *Model) { m.wk = &webKeys{} }, false,
		overlayAnswers{atTop: true, atOverview: true, letters: true, covered: true, asking: true, unsaved: true, help: true, card: true, conv: true, paste: true, keyEnds: true}},
	// (closing the TUI under the keys' list loses nothing: tui-quit design.md 3.1)
	{"key list", func(m *Model) { m.help = true }, false,
		overlayAnswers{atTop: true, atOverview: true, letters: true, covered: true, asking: true, help: true, card: true, conv: true, paste: true, keyEnds: true}},
	{"N's choice", func(m *Model) { m.gh.pick = &pickState{prs: []review.OpenPR{{}}} }, false,
		overlayAnswers{atTop: true, atOverview: true, letters: true, covered: true, asking: true, unsaved: true, help: true, card: true, conv: true, paste: true, keyEnds: true}},
	{"O's choice", func(m *Model) { m.others = &othersPick{} }, false,
		overlayAnswers{atTop: true, atOverview: true, letters: true, covered: true, asking: true, unsaved: true, help: true, card: true, conv: true, paste: true, keyEnds: true}},
	{"line after :", func(m *Model) { m.mo.colon = true }, false,
		overlayAnswers{letters: true, covered: true, asking: true, unsaved: true, help: true}},
	{"word after /", func(m *Model) { m.mo.slash = true }, false,
		overlayAnswers{letters: true, covered: true, asking: true, unsaved: true, help: true}},
	{"the view's question", func(m *Model) { m.outAsk = true }, false,
		overlayAnswers{letters: true, covered: true, card: true, conv: true, paste: true}},
	// The screens: the list, the overview and the diff are not on top under them.
	{"screen typed in", func(m *Model) { m.stack = append(m.stack, &refsView{}) }, true,
		overlayAnswers{atTop: true, atOverview: true, letters: true, covered: true, asking: true, unsaved: true, help: true, card: true, conv: true, paste: true}},
	{"screen typed in, under another", func(m *Model) { m.stack = append(m.stack, &refsView{}, &historyView{}) }, true,
		overlayAnswers{atTop: true, atOverview: true, asking: true, unsaved: true, card: true, conv: true, paste: true}},
	{"approval's screen", func(m *Model) { m.stack = append(m.stack, &mergeView{}) }, true,
		overlayAnswers{atTop: true, atOverview: true, asking: true, unsaved: true, card: true, conv: true, paste: true}},
}

// Every kind has its row in overlays and here: a kind added without one fails.
func TestOverlayKindsAllTold(t *testing.T) {
	t.Parallel()
	if len(overlayCases) != int(overlayKinds) {
		t.Errorf("%d kinds, %d told of in overlayCases", overlayKinds, len(overlayCases))
	}
	for k, o := range overlays {
		if o.on == nil || o.stops == 0 {
			t.Errorf("kind %d has no row in overlays", k)
			continue
		}
		if k >= len(overlayCases) {
			continue
		}
		m := New(context.Background(), Options{})
		if o.on(m) {
			t.Errorf("kind %d is there with nothing over the screen", k)
		}
		overlayCases[k].set(m)
		if !o.on(m) {
			t.Errorf("kind %d is not there under %s", k, overlayCases[k].name)
		}
	}
}

// Each place answers to each kind as the table says, and to nothing over it that it goes on.
func TestOverlayAnswers(t *testing.T) {
	t.Parallel()
	for _, p := range overlayProbes {
		if p.stopped(t, func(*Model) {}) {
			t.Errorf("%s: stopped with nothing over it", p.name)
		}
		for _, o := range overlayCases {
			if got, want := p.stopped(t, o.set), p.want(o.want); got != want {
				t.Errorf("%s under %s: stopped %v, want %v", p.name, o.name, got, want)
			}
		}
	}
}

// The input takes no paste while its Markdown is drawn; the word after / does not either.
func TestOverlayPasteUnderPreview(t *testing.T) {
	t.Parallel()
	m := searchModel()
	m.openInput(inputState{})
	m.mo.slash, m.input.preview = true, true
	m.Update(tea.PasteMsg{Content: "x"})
	if m.mo.word != "" {
		t.Errorf("pasted under the input: %q", m.mo.word)
	}
}

// Two at once stop what either stops: a late question over a screen typed in still leaves
// the letters taken. (The two questions are one field, and two screens cover each other.)
func TestOverlayAnswersOfTwo(t *testing.T) {
	t.Parallel()
	for _, p := range overlayProbes {
		for i, a := range overlayCases {
			for _, b := range overlayCases[i+1:] {
				if a.screen && b.screen || a.name == "question" && b.name == "late question" {
					continue
				}
				got := p.stopped(t, func(m *Model) { a.set(m); b.set(m) })
				if want := p.want(a.want) || p.want(b.want); got != want {
					t.Errorf("%s under %s and %s: stopped %v, want %v", p.name, a.name, b.name, got, want)
				}
			}
		}
	}
}
