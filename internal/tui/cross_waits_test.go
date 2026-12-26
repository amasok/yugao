package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// ! opens the dashboard's section 4 from anywhere, and esc there comes back
// (openspec/changes/archive/2026-12-26-send-all design-entry.md 6 章).

const waitsChange = "chg_fake0000001"

// waitsReads is fakeQuery with the other ranges of the diff: the change's own, narrowed to
// its first hunk.
type waitsReads struct{ *fakeQuery }

func (q waitsReads) DiffRange(ctx context.Context, _ actor.Actor, in app.DiffInput) (readmodel.Diff, error) {
	d, err := q.Diff(ctx, in.Change, "")
	d.Range = in.Range
	d.Files = slices.Clone(d.Files[:1])
	return d, err
}

// waitsQuery is a change with something on every tab: threads of GitHub's and of one's own
// on the lines, one on the description, a Markdown file, an openspec change and artifacts.
func waitsQuery() waitsReads {
	q, c := specFixture()
	q.changes = append(q.changes, newFakeChange("chg_fake0000002", "feat/y", "二つ目", "", nil,
		[]readmodel.DiffFile{sampleFile()}, map[string]string{"a.go": ""}))
	c.diff.Files = c.diff.Files[:1]
	c.ov.ReviewedOID = fakeHeadOID
	c.diff.Files = append(c.diff.Files, readmodel.DiffFile{Path: "docs/a.md", Status: "modified", Hunks: sampleFile().Hunks})
	c.files["docs/a.md"] = "# A\n\none\n\ntwo\n\nthree\n"
	body := hintThread("th_body", 0)
	body.Anchor, body.About = nil, &readmodel.ThreadAbout{Part: string(review.PartTitle)}
	second := hintThread("th_two", 1)
	second.Anchor.Current.StartLine, second.Anchor.Current.Line = 4, 4
	c.ov.Threads = []readmodel.Thread{hintGHThread("th_gh", false, false), second, body}
	c.msgs = []readmodel.Message{{ID: "msg_1", Author: "agent:cli", AuthorKind: "agent", Kind: "say", Body: "全体の話"},
		{ID: "msg_2", Author: "agent:cli", AuthorKind: "agent", Kind: "say", Body: "ここの話", Thread: "th_two"}}
	c.arts = readmodel.Artifacts{Items: []readmodel.Artifact{{GHID: 1, Number: 1, Name: "plan.md"}, {GHID: 2, Number: 2, Name: "notes.md"}}}
	return waitsReads{q}
}

// waitsPump gives c what cmd brings back, the screen drawn after each, as it is between two
// messages.
func waitsPump(c *CrossModel, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case nil:
	case tea.BatchMsg:
		for _, x := range msg {
			waitsPump(c, x)
		}
	default:
		_, next := c.Update(msg)
		c.View()
		waitsPump(c, next)
	}
}

func waitsKeys(c *CrossModel, keys ...string) {
	for _, k := range keys {
		_, cmd := c.Update(keyMsg(k))
		c.View()
		if c.inner != nil && c.inner.mo.prefix != "" {
			continue // the first letter's timer
		}
		waitsPump(c, cmd)
	}
}

type waitsView struct {
	c              *CrossModel
	opened, closed atomic.Int32
	err            error // of the next ways in
}

// waitsCross is the view on the repository api, with q behind it: here the one it started
// in, else gone into from the registration; on R's page or on the dashboard.
func waitsCross(t *testing.T, q Reads, here, repos bool) *waitsView {
	t.Helper()
	v := &waitsView{}
	opt := reposOpts()
	in := Options{Review: noWrites{}, Query: q, Poll: -1, SyncPoll: -1}
	opt.Enter = func(context.Context, string, bool, int) (Options, func() error, error) {
		if v.err != nil {
			return Options{}, nil, v.err
		}
		v.opened.Add(1)
		return in, func() error { v.closed.Add(1); return nil }, nil
	}
	if here {
		cross := &hereCross{registered: &atomic.Bool{}, rows: []readmodel.CrossRow{waitsRow()}}
		opt.Cross, opt.Folder = cross, hereKeyAPI
		opt.Here = &HereRepo{Key: hereKeyAPI, Registered: func() bool { return true }, Options: in}
		v.c = NewCross(context.Background(), opt)
		v.c.width, v.c.height = 120, 40
		waitsPump(v.c, v.c.Init())
		if repos {
			waitsKeys(v.c, "R")
		}
	} else {
		cross := &hereCross{registered: &atomic.Bool{}, rows: []readmodel.CrossRow{waitsRow()}}
		opt.Cross = cross
		v.c = readModel(t, opt, 120, 40, []app.RegisteredRepo{{Key: hereKeyAPI, Name: "api", GitHub: "acme/api", Path: hereKeyAPI}},
			map[string]readmodel.CrossRepo{"api": {Key: hereKeyAPI, Name: "api", Status: readmodel.CrossOK, ReadAt: reposNow, Rows: []readmodel.CrossRow{waitsRow()}}}, repos)
	}
	return v
}

func waitsRow() readmodel.CrossRow {
	r := xrow("api", waitsChange, "user")
	r.Head = "feat/x"
	return r
}

// into goes into api: its list from R's page, the change's overview from the dashboard.
func (v *waitsView) into(t *testing.T) {
	t.Helper()
	req := enterReq{name: hereKeyAPI}
	if v.c.page == pageDash {
		req.change = waitsChange
	}
	waitsPump(v.c, v.c.enter(req))
	if v.c.inner == nil {
		t.Fatalf("did not go in: %q", v.c.status)
	}
}

func (v *waitsView) onSec4(t *testing.T) {
	t.Helper()
	if c := v.c; c.inner != nil || c.page != pageDash || c.dash.sec != readmodel.DashApprovals {
		t.Fatalf("not on section 4: inner %v, page %v, section %v, status %q", c.inner != nil, c.page, c.dash.sec, c.status)
	}
}

// From every screen ! shows section 4, and esc there shows the same screen again, line for
// line, where it was.
func TestWaitsBackToTheSameScreen(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		keys []string // from the change's overview
		top  string   // what the screen has on it
	}{
		{"overview", nil, "三と四を英語に"},
		{"comments", []string{"2", "j"}, "コメント"},
		{"comments, by time", []string{"2", "s", "j"}, "コメント"},
		{"diff, a line", []string{"d", "j", "j", "j", "j", "j"}, "three"},
		{"diff, a thread opened", []string{"d", "}", "z"}, "three"},
		{"diff, another file", []string{"d", "n", "j", "j"}, "docs/a.md"},
		{"diff, since the hand-off", []string{"d", "R", "j", "j", "j"}, "three"},
		{"diff, the spaces hidden", []string{"d", "w", "j", "j", "j"}, "three"},
		{"diff, with the talk", []string{"d", "A", "j", "j"}, "three"},
		{"diff, on the tree", []string{"d", "h", "j"}, "docs/"},
		{"diff, the files", []string{"d", "f", "f", "j"}, "a.md"},
		{"overview, down", []string{"j", "ctrl+d"}, "ファイル (2)"},
		{"comments, narrowed", []string{"2", "f", "j"}, "コメント"},
		{"preview", []string{"d", "n", "p", "j", "j"}, "two"},
		{"the files", []string{"d", "f", "j"}, "a.md"},
		{"openspec", []string{"4"}, "add-x"},
		{"openspec, a file", []string{"4", "j", "j", "enter", "j", "j"}, "1.2 b"},
		{"agent", []string{"5", "j"}, "agent"},
		{"thread", []string{"2", "j", "enter"}, ""},
		{"fixes", []string{"2", "j", "enter", "F", "j", "j"}, "three"},
		{"response", []string{"2", "enter"}, ""},
		{"title and body", []string{"c"}, ""},
		{"artifacts", []string{"a", "j"}, "notes.md"},
		{"an artifact", []string{"a", "j", "enter"}, "plan"},
	} {
		for _, here := range []bool{false, true} {
			q := waitsQuery()
			if strings.Contains(tc.name, "artifact") {
				q.changes[0].ov.State, q.changes[0].ov.PRNumber = "published", 7
			}
			v := waitsCross(t, q, here, false)
			if tc.name == "the files" {
				v.c.width = 80 // (no tree beside the diff)
			}
			if here && tc.name != "comments, by time" {
				// Scrolled. (By time the code of each thread comes after the list is drawn, and
				// where it is scrolled to may differ by it; the cursor stays on its thread.)
				v.c.height = 18
			}
			v.into(t)
			v.c.inner.syncNav() // (the overview, opened without a key)
			waitsKeys(v.c, tc.keys...)
			places := len(v.c.inner.nav.places)
			before := crossScreen(v.c)
			if !strings.Contains(before, tc.top) {
				t.Fatalf("%s: before:\n%s", tc.name, before)
			}
			waitsKeys(v.c, "!")
			v.onSec4(t)
			if s := crossScreen(v.c); !strings.Contains(s, "esc 戻る") {
				t.Errorf("%s: no way back shown:\n%s", tc.name, s)
			}
			waitsKeys(v.c, "esc")
			if v.c.inner == nil {
				t.Fatalf("%s: esc did not go back: %q", tc.name, v.c.status)
			}
			if after := crossScreen(v.c); after != before {
				t.Errorf("%s (here %v): before\n%s\nafter\n%s", tc.name, here, before, after)
			}
			if n := len(v.c.inner.nav.places); n != places {
				t.Errorf("%s: %d places, were %d", tc.name, n, places)
			}
			if v.c.waits.back != nil || v.c.waits.going != nil {
				t.Errorf("%s: a way back is left", tc.name)
			}
			// The keys after it act where they did.
			waitsKeys(v.c, "!", "H")
			if after := crossScreen(v.c); after != before {
				t.Errorf("%s (here %v): after H\n%s", tc.name, here, after)
			}
			if !here && v.opened.Load() != v.closed.Load()+1 {
				t.Errorf("%s: opened %d, closed %d", tc.name, v.opened.Load(), v.closed.Load())
			}
		}
	}
}

// From the list of changes, its filter and cursor kept, and from the repositories.
func TestWaitsFromTheLists(t *testing.T) {
	t.Parallel()
	for _, here := range []bool{false, true} {
		for _, keys := range [][]string{{"j"}, {"/", "y", "enter"}} {
			v := waitsCross(t, waitsQuery(), here, true)
			v.into(t)
			if !onTop[*listView](v.c.inner) {
				t.Fatalf("on %T", v.c.inner.top())
			}
			waitsKeys(v.c, keys...)
			before := crossScreen(v.c)
			waitsKeys(v.c, "!")
			v.onSec4(t)
			waitsKeys(v.c, "esc")
			if after := crossScreen(v.c); after != before {
				t.Errorf("here %v, %v: before\n%s\nafter\n%s", here, keys, before, after)
			}
			if v.c.page != pageRepos {
				t.Errorf("page %v", v.c.page)
			}
			for range len(keys) / 3 { // (the filter first)
				waitsKeys(v.c, "esc")
			}
			waitsKeys(v.c, "esc")
			if v.c.inner != nil || v.c.page != pageRepos {
				t.Errorf("esc on the list: inner %v, page %v", v.c.inner != nil, v.c.page)
			}
		}
		v := waitsCross(t, waitsQuery(), here, true)
		before := crossScreen(v.c)
		for _, back := range []string{"esc", "H"} {
			waitsKeys(v.c, "!")
			v.onSec4(t)
			waitsKeys(v.c, back)
			if after := crossScreen(v.c); after != before {
				t.Errorf("the repositories, %s: before\n%s\nafter\n%s", back, before, after)
			}
		}
	}
}

// In the dashboard ! is 4, and there is nowhere to go back to: esc and H do nothing.
func TestWaitsInTheDashboardIs4(t *testing.T) {
	t.Parallel()
	v := waitsCross(t, waitsQuery(), false, false)
	waitsKeys(v.c, "3", "4")
	want := crossScreen(v.c)
	for _, k := range []string{"esc", "H"} {
		waitsKeys(v.c, "3", "!", k)
		v.onSec4(t)
		if s := crossScreen(v.c); s != want || strings.Contains(s, "esc 戻る") {
			t.Errorf("%s:\n%s\nwant\n%s", k, s, want)
		}
	}
}

// The way back is section 4's: from another section esc does nothing, on 4 again it goes
// back; going into something from elsewhere leaves it, from section 4 it stays.
func TestWaitsWayBackIsSection4s(t *testing.T) {
	t.Parallel()
	v := waitsCross(t, waitsQuery(), false, false)
	v.into(t)
	waitsKeys(v.c, "d", "j", "j", "j")
	before := crossScreen(v.c)
	waitsKeys(v.c, "!", "3", "esc")
	if v.c.inner != nil || v.c.dash.sec != readmodel.DashLocal {
		t.Fatalf("esc on section 3: inner %v, section %v", v.c.inner != nil, v.c.dash.sec)
	}
	waitsKeys(v.c, "4")
	// Into a change from section 4, and there ! again: each esc is one step back.
	v.into(t)
	waitsKeys(v.c, "5")
	other := crossScreen(v.c)
	waitsKeys(v.c, "!", "esc")
	if s := crossScreen(v.c); s != other {
		t.Fatalf("back on the second:\n%s\nwant\n%s", s, other)
	}
	waitsKeys(v.c, "1", "esc")
	v.onSec4(t)
	waitsKeys(v.c, "esc")
	if s := crossScreen(v.c); s != before {
		t.Fatalf("back on the first:\n%s\nwant\n%s", s, before)
	}
	// Gone into from another section, the place before is not section 4's any more.
	waitsKeys(v.c, "!", "3")
	v.into(t)
	waitsKeys(v.c, "esc", "4", "esc")
	v.onSec4(t)
}

// Where a key is a letter or an answer, ! goes nowhere.
func TestWaitsNotOverInputs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		keys []string
		has  string // what the screen has after !
	}{
		{"a comment", []string{"d", "j", "j", "j", "j", "j", "c"}, "!"},
		{"the ask window", []string{"d", "j", "j", "j", "j", "j", "@"}, "!"},
		{"the diff's search", []string{"d", "/"}, "/!"},
		{"the diff's line", []string{"d", ":"}, ":"},
		{"a y/N", []string{"X"}, ""},
		{"the key list", []string{"?"}, ""},
	} {
		v := waitsCross(t, waitsQuery(), false, false)
		v.into(t)
		waitsKeys(v.c, tc.keys...)
		in, before := v.c.inner, crossScreen(v.c)
		waitsKeys(v.c, "!")
		if v.c.inner != in || v.c.waits.back != nil || v.c.waits.going != nil || in.waitsAsked {
			t.Errorf("%s: ! went away from\n%s", tc.name, before)
			continue
		}
		if s := crossScreen(v.c); !strings.Contains(s, tc.has) {
			t.Errorf("%s:\n%s", tc.name, s)
		}
	}
	// The list's filter takes it as a letter.
	v := waitsCross(t, waitsQuery(), false, true)
	v.into(t)
	waitsKeys(v.c, "/", "!")
	if v.c.inner == nil || v.c.inner.theList().filter != "!" {
		t.Error("the filter did not take !")
	}
	// So does the filter of the repositories, and the dashboard's.
	v = waitsCross(t, waitsQuery(), false, true)
	waitsKeys(v.c, "/", "!")
	if v.c.page != pageRepos || v.c.filter != "!" {
		t.Errorf("the repositories' filter %q, page %v", v.c.filter, v.c.page)
	}
	v = waitsCross(t, waitsQuery(), false, false)
	waitsKeys(v.c, "3", "/", "!")
	if v.c.dash.sec != readmodel.DashLocal || !strings.HasSuffix(v.c.dash.input, "!") {
		t.Errorf("the dashboard's filter %q, section %v", v.c.dash.input, v.c.dash.sec)
	}
	// What to send, whatever lies under it.
	m, _ := theirsDiff(i18n.Ja, 100, false)
	for _, top := range []view{&sendView{}, &sendItemView{}, &askView{}, &mergeView{}, &linkView{}, &setBaseView{}} {
		m.pushView(top)
		if m.canWaits() {
			t.Errorf("! works on %T", top)
		}
		m.pop()
	}
}

// While something is being sent ! stays, saying why as esc does; while a write is on its
// way the screen is left once it ends.
func TestWaitsWithWorkOnItsWay(t *testing.T) {
	t.Parallel()
	v := waitsCross(t, waitsQuery(), false, false)
	v.into(t)
	v.c.inner.sending = true
	waitsKeys(v.c, "!")
	if v.c.inner == nil || v.c.waits.going != nil || v.c.inner.status != tCrossLeaveSending.In(v.c.lang) {
		t.Fatalf("sending: inner %v, status %q", v.c.inner != nil, v.c.inner.status)
	}
	v.c.inner.sending = false
	waitsKeys(v.c, "d", "j", "j", "j")
	before := crossScreen(v.c)
	in := v.c.inner
	done := in.track(func() tea.Msg { return doneMsg{} })
	waitsKeys(v.c, "!")
	if v.c.inner != in || !v.c.into.leaving || v.c.waits.going == nil {
		t.Fatalf("a write: inner %v, leaving %v", v.c.inner != nil, v.c.into.leaving)
	}
	waitsPump(v.c, v.c.wrap(v.c.gen, done))
	v.onSec4(t)
	waitsKeys(v.c, "esc")
	if s := crossScreen(v.c); s != before {
		t.Errorf("back:\n%s\nwant\n%s", s, before)
	}
}

// The repository cannot be opened again: said on the page ! was pressed from.
func TestWaitsBackCannotOpen(t *testing.T) {
	t.Parallel()
	v := waitsCross(t, waitsQuery(), false, false)
	v.into(t)
	waitsKeys(v.c, "!")
	v.err = errors.New("no such folder")
	waitsKeys(v.c, "esc")
	if v.c.inner != nil || !strings.Contains(v.c.status, "no such folder") || !v.c.isErr || v.c.way.line != "" {
		t.Errorf("status %q, opening %q", v.c.status, v.c.way.line)
	}
}

// The line ! was pressed on is found again when the change was read otherwise meanwhile, and
// a thread gone shows no other.
func TestWaitsBackAfterAChange(t *testing.T) {
	t.Parallel()
	q := waitsQuery()
	v := waitsCross(t, q, false, false)
	v.into(t)
	waitsKeys(v.c, "d")
	onLine(t, v.c.inner, "5")
	waitsKeys(v.c, "!")
	q.write(waitsChange, func(c *fakeChange) {
		c.ov.Threads = nil // (the frames above it are gone)
	})
	waitsKeys(v.c, "esc")
	d := v.c.inner.dview
	if r := d.rows[d.cursor]; r.kind != rowLine || r.line.New != 5 {
		t.Errorf("on row %+v", r)
	}
}

// A bare repository is gone back into by its worktree.
func TestWaitsBackByWorktree(t *testing.T) {
	t.Parallel()
	v := waitsCross(t, waitsQuery(), false, false)
	var by []string
	v.c.opt.EnterWorktree = func(_ context.Context, name, wt string, _ WorktreeEnter) (Options, func() error, error) {
		by = append(by, name+" "+wt)
		return Options{Review: noWrites{}, Query: waitsQuery(), Poll: -1, SyncPoll: -1}, nil, nil
	}
	waitsPump(v.c, v.c.enter(enterReq{name: hereKeyAPI, change: waitsChange, wt: "/w/x"}))
	waitsKeys(v.c, "!", "esc")
	if v.c.inner == nil || !slices.Equal(by, []string{hereKeyAPI + " /w/x", hereKeyAPI + " /w/x"}) {
		t.Errorf("gone in by %q", by)
	}
}

// On real stores, the program running: from a line of the diff to section 4 and back on it.
func TestWaitsThroughStore(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	cf.register(t, "repo")
	r := startDash(t, cf.options())
	r.key("3")
	r.waitFor("feat/x")
	r.key("enter")
	r.waitModel("the change read", func(c *CrossModel) bool { return c.inner != nil && c.inner.ov != nil }) // (d does nothing before)
	r.key("d")
	r.waitFor("three")
	r.key("/")
	r.typeText("three")
	r.key("enter", "esc")
	on := func(s string) bool {
		return slices.ContainsFunc(strings.Split(s, "\n"), func(l string) bool { return strings.Contains(l, "▌        3 + three") })
	}
	r.waitUntil("the cursor on the line", screenWait, on)
	r.key("!")
	r.waitFor("esc 戻る")
	r.key("esc")
	r.waitUntil("back on the line", screenWait, on)
}

// From the diff a row of what to send was followed to: back on it, esc, H and S go back to
// what to send, on that row, with what was put in and taken out; also on a screen opened
// anew, as a repository's is.
func TestWaitsFromTheLineOfWhatToSend(t *testing.T) {
	t.Parallel()
	for _, fresh := range []bool{false, true} {
		for _, back := range []string{"esc", "H", "S"} {
			m, _, _ := toSendOpened(t, 120, 40, i18n.Ja, nil)
			v := sendTop(t, m)
			v.goTo(m, "thread:th_b", "")
			typ(m, "space")
			row, picked := v.sel, pickedKeys(v)
			typ(m, "enter", "enter")
			before := screenOf(m)
			if m.dview.fromSend == nil || !m.canWaits() {
				t.Fatalf("not on the diff from what to send:\n%s", before)
			}
			p, to := m.place(), m
			if fresh {
				to = New(context.Background(), m.opt)
				to.width, to.height = m.width, m.height
				to.board, to.boardOK = m.board, true
			}
			navPump(to, to.putBack(p))
			// But for the tabs' line, whose count of what to send is the fake overview's.
			same := func(s string) string {
				l := strings.Split(s, "\n")
				return strings.Join(slices.Delete(l, 2, 3), "\n")
			}
			if after := screenOf(to); same(after) != same(before) {
				t.Errorf("fresh %v: before\n%s\nafter\n%s", fresh, before, after)
			}
			typ(to, back)
			got, ok := to.top().(*sendView)
			if !ok {
				t.Errorf("fresh %v, %s: on %T:\n%s", fresh, back, to.top(), screenOf(to))
				continue
			}
			if got.sel != row || !slices.Equal(pickedKeys(got), picked) || got.unread {
				t.Errorf("fresh %v, %s: on %q picked %q, want %q %q (unread %v)", fresh, back, got.sel, pickedKeys(got), row, picked, got.unread)
			}
		}
	}
}

// Run without a dashboard, ! says so.
func TestWaitsWithNoDashboard(t *testing.T) {
	t.Parallel()
	m, _ := theirsDiff(i18n.Ja, 100, false)
	keyCmd(m, "!")
	if m.waitsAsked || m.status != tWaitsNoDash.In(m.lang) {
		t.Errorf("asked %v, status %q", m.waitsAsked, m.status)
	}
}
