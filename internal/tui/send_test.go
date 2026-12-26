package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The screen of everything one's own pull request sends (openspec/changes/archive/2026-12-26-send-all
// design.md 2・3 章, design-entry.md 1・2 章, specs/review-tui).

// opened is the list of sendFixture opened with S, its first second over.
func toSendOpened(t *testing.T, w, h int, l i18n.Lang, edit func(f *fakeSend)) (*Model, *fakeSend, *sendClock) {
	t.Helper()
	m, _, f, clock := sendFixture(t, w, h, l)
	if edit != nil {
		edit(f)
	}
	typ(m, "S")
	sendTop(t, m)
	clock.add(2 * time.Second)
	return m, f, clock
}

// S opens the list from every tab and screen of the change, and esc comes back to the same
// lines of it.
func TestToSendFromAnywhere(t *testing.T) {
	t.Parallel()
	for name, keys := range map[string][]string{
		"overview": {"1", "j", "j"}, "comments": {"2", "j"}, "diff": {"3", "j", "j", "j"}, "openspec": {"4"}, "agent": {"5"},
		"thread": {"2", "enter"}, "body": {"c"}, "artifacts": {"a"},
	} {
		m, _, _, _ := sendFixture(t, 120, 40, i18n.Ja)
		typ(m, keys...)
		typ(m, "S", "esc") // (what the list counted is the tabs' number from now)
		m.status = ""
		top, before := m.top(), screenOf(m)
		typ(m, "S")
		if _, ok := m.top().(*sendView); !ok {
			t.Errorf("%s: S is on %T (%q)", name, m.top(), m.status)
			continue
		}
		typ(m, "esc")
		if after := screenOf(m); m.top() != top || after != before {
			t.Errorf("%s: esc is on %T, not as it was:\n%s\n---\n%s", name, m.top(), before, after)
		}
	}
}

// In an input S is a letter, and in a filter too.
func TestToSendKeyTyped(t *testing.T) {
	t.Parallel()
	m, _, f, _ := sendFixture(t, 120, 40, i18n.Ja)
	typ(m, "2", "enter", "r")
	if m.input == nil {
		t.Fatalf("no input: %T %q", m.top(), m.status)
	}
	typ(m, "S", "3")
	if m.input == nil || !strings.Contains(m.input.ta.Value(), "S3") || f.reads != 0 {
		t.Errorf("S in the input: %d readings", f.reads)
	}
}

// The number at the right of the tabs: shorter and shorter, S and the number are the last to
// go; none for nothing.
func TestToSendCountOnTabs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		w    int
		l    i18n.Lang
		n    readmodel.SendCount
		want string
	}{
		{120, i18n.Ja, readmodel.SendCount{Rows: 7, Unseen: 3}, "S 送るもの 7 (見ていない 3)"},
		{120, i18n.En, readmodel.SendCount{Rows: 7, Unseen: 3}, "S to send 7 (3 unread)"},
		{120, i18n.Ja, readmodel.SendCount{Rows: 7}, "S 送るもの 7"},
		{120, i18n.Ja, readmodel.SendCount{Rows: 7, Unseen: 3, Held: 1, Failed: 1}, "(⏸ 2)"},
		{120, i18n.Ja, readmodel.SendCount{Active: true, Done: 3, All: 7}, "S 送っています 3/7"},
		{80, i18n.Ja, readmodel.SendCount{Rows: 7, Unseen: 3}, "S 送るもの 7 (見ていない 3)"},
		{60, i18n.Ja, readmodel.SendCount{Rows: 7, Unseen: 3}, "S 7"},
		{50, i18n.Ja, readmodel.SendCount{Rows: 7, Unseen: 3}, "S 7"},
		{50, i18n.Ja, readmodel.SendCount{Active: true, Done: 3, All: 7}, "S 3/7"},
	} {
		for _, tab := range []string{"1", "2", "3", "4", "5"} {
			m, _, _, _ := sendFixture(t, tc.w, 30, tc.l)
			typ(m, tab)
			m.ov.ToSend = tc.n
			s := screenOf(m)
			if !strings.Contains(s, tc.want) {
				t.Errorf("%d %v tab %s: no %q:\n%s", tc.w, tc.l, tab, tc.want, s)
			}
			notWider(t, s, tc.w)
		}
	}
	m, _, _, _ := sendFixture(t, 120, 30, i18n.Ja)
	m.ov.ToSend = readmodel.SendCount{}
	if s := screenOf(m); strings.Contains(s, "S 送るもの 0") || !strings.Contains(s, "gt/gT") {
		t.Errorf("nothing to send:\n%s", s)
	}
}

func notWider(t *testing.T, s string, w int) {
	t.Helper()
	for _, l := range strings.Split(s, "\n") {
		if cellWidth(l) > w {
			t.Errorf("%d cells: a line of %d: %q", w, cellWidth(l), l)
		}
	}
}

// The whole of it in every width and both languages: where it goes is always in sight (the
// number, the title, head → base), no line is too wide, and the keys are not cut.
func TestToSendDrawn(t *testing.T) {
	t.Parallel()
	for _, w := range []int{50, 60, 80, 100, 120, 160} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			m, f, _ := toSendOpened(t, w, 40, l, func(f *fakeSend) {
				f.list.Rows[0].RunsDigest, f.list.Rows[1].Threads = "runs", 2
				f.list.Respond.PushRuns = []readmodel.PushRun{{Kind: "hook", Name: ".git/hooks/pre-push"}}
			})
			for _, keys := range [][]string{nil, {"j"}, {"enter"}, {"space"}, {"esc"}, {"p"}, {"G"}} {
				typ(m, keys...)
				s := screenOf(m)
				t.Logf("%d %v %v\n%s", w, l, keys, s)
				notWider(t, s, w)
				if m.top() == view(sendTopOrNil(m)) && !strings.Contains(s, "feat/x → main") {
					t.Errorf("%d %v: no branches:\n%s", w, l, s)
				}
				if !strings.Contains(s, "#42") {
					t.Errorf("%d %v: no number", w, l)
				}
				lines := strings.Split(s, "\n")
				if foot := strings.TrimRight(lines[len(lines)-1], " "); w >= 80 && !strings.HasSuffix(foot, "? "+map[i18n.Lang]string{i18n.Ja: "すべて", i18n.En: "all keys"}[l]) {
					t.Errorf("%d %v %v: the keys are cut: %q", w, l, keys, foot)
				}
			}
			if len(f.called("approve")) != 0 {
				t.Error("approved")
			}
		}
	}
	// Names as long as they come: the base stays in sight.
	m, _, _ := toSendOpened(t, 60, 30, i18n.Ja, func(f *fakeSend) {
		f.list.Head, f.list.Base = termsafe.TextOf(strings.Repeat("長い枝", 20)), "release/2027"
	})
	s := screenOf(m)
	notWider(t, s, 60)
	if !strings.Contains(s, "→ release/2027") {
		t.Errorf("no base:\n%s", s)
	}
}

// A pull request linked without asking is said to be so above the list, until something was
// sent to it (design-link.md 5.1).
func TestToSendLinkedWithoutAsking(t *testing.T) {
	t.Parallel()
	for _, sent := range []bool{false, true} {
		m, c, _, _ := sendFixture(t, 80, 30, i18n.Ja)
		c.ov.AutoLinked = &readmodel.AutoLinked{Number: 42, Sent: sent}
		m.ov.AutoLinked = c.ov.AutoLinked
		typ(m, "S")
		sendTop(t, m)
		s := screenOf(m)
		notWider(t, s, 80)
		if strings.Contains(s, tAutoSend.In(i18n.Ja)) == sent {
			t.Errorf("sent %v:\n%s", sent, s)
		}
	}
}

func sendTopOrNil(m *Model) *sendView { v, _ := m.top().(*sendView); return v }

// Pressing on through what was not read: n, enter, the end, a second, space, and again.
func TestToSendReadOn(t *testing.T) {
	t.Parallel()
	m, f, clock := toSendOpened(t, 120, 40, i18n.Ja, func(f *fakeSend) {
		f.list.Rows = append(f.list.Rows, sendRowAs(readmodel.SendRowReply, "thread:th_b", "a.go:4", string(agent), 1))
		f.list.Rows = slices.Delete(f.list.Rows, 3, 4) // (th_b is the agent's)
		f.list.Rows = slices.Delete(f.list.Rows, 0, 1) // (and nothing is pushed)
		f.list.Rows[len(f.list.Rows)-1].Thread = "th_b"
	})
	v := sendTop(t, m)
	if v.list.Count().Unseen != 2 || v.row().AllSeen() {
		t.Fatalf("at first: %+v on %s", v.list.Count(), v.sel)
	}
	typ(m, "enter")
	if s := screenOf(m); !strings.Contains(s, "space 入れて次へ") {
		t.Errorf("all is shown, and space is said to show more:\n%s", s)
	}
	for range 2 {
		if _, ok := m.top().(*sendItemView); !ok {
			t.Fatalf("on %T", m.top())
		}
		_ = screenOf(m)
		clock.add(1100 * time.Millisecond)
		typ(m, "space")
	}
	if m.top() != view(v) || v.list.Count().Unseen != 0 || len(f.called("mark")) != 2 {
		t.Fatalf("on %T, %+v, %q (%q)", m.top(), v.list.Count(), f.calls, m.status)
	}
	if s := screenOf(m); strings.Contains(s, "n 次の見ていない") || !strings.Contains(s, "全部見ました") {
		t.Errorf("n is still told of:\n%s", s)
	}
}

// space held down shows more and more, and does not put a text in as its end comes.
func TestToSendSpaceHeld(t *testing.T) {
	t.Parallel()
	m, f, clock := toSendOpened(t, 80, 20, i18n.Ja, func(f *fakeSend) {
		body := strings.Repeat("一行\n", 31)
		f.list.Rows = f.list.Rows[2:3]
		f.seen = nil
		f.list.Respond.Replies[0].Body = termsafe.TextOf(body)
	})
	typ(m, "space") // (narrow: the contents open)
	if _, ok := m.top().(*sendItemView); !ok {
		t.Fatalf("on %T", m.top())
	}
	for range 60 {
		_ = screenOf(m)
		clock.add(40 * time.Millisecond)
		typ(m, "space")
	}
	if len(f.called("mark")) != 0 || sendTopItem(m) == nil {
		t.Fatalf("put in by a key held down: %q", f.calls)
	}
	clock.add(1100 * time.Millisecond)
	typ(m, "space")
	if len(f.called("mark")) != 1 {
		t.Errorf("a second later: %q (%q)", f.calls, m.status)
	}
}

func sendTopItem(m *Model) *sendItemView { v, _ := m.top().(*sendItemView); return v }

// Narrow, space on what was not read only opens it.
func TestToSendNarrowSpaceOpens(t *testing.T) {
	t.Parallel()
	m, f, _ := toSendOpened(t, 80, 24, i18n.Ja, nil)
	typ(m, "j", "space")
	if sendTopItem(m) == nil || len(f.called("mark")) != 0 {
		t.Errorf("on %T, %q", m.top(), f.calls)
	}
}

// What a push sends is seen by its diff on show; what runs on it, by space alone, after all
// of it was.
func TestToSendPush(t *testing.T) {
	t.Parallel()
	m, f, clock := toSendOpened(t, 120, 40, i18n.Ja, nil)
	v := sendTop(t, m)
	typ(m, "enter")
	if s := screenOf(m); !strings.Contains(s, "push 2 コミットの差分") || !strings.Contains(s, "ファイル 1") || !v.list.Rows[0].Picked {
		t.Errorf("the push seen: %v\n%s", v.list.Rows[0].Picked, s)
	}
	if want := []string{"diff " + shortOID(sendFrom) + " " + shortOID(sendTo), "mark push"}; !slices.Equal(f.calls, want) {
		t.Errorf("calls %q, want %q", f.calls, want)
	}

	m, f, clock = toSendOpened(t, 120, 16, i18n.Ja, func(f *fakeSend) {
		f.list.Rows[0].RunsDigest = "runs"
		for range 30 {
			f.list.Respond.PushRuns = append(f.list.Respond.PushRuns, readmodel.PushRun{Kind: "hook", Name: ".git/hooks/pre-push"})
		}
	})
	v = sendTop(t, m)
	if v.sel != "push" || !strings.Contains(screenOf(m), "⚠ push のときに .git/hooks/pre-push が動きます") {
		t.Fatalf("the warning:\n%s", screenOf(m))
	}
	typ(m, "enter")
	_ = screenOf(m)
	clock.add(2 * time.Second)
	typ(m, "space")
	if got := f.called("mark"); !slices.Equal(got, []string{"mark push"}) || v.list.Rows[0].Picked {
		t.Fatalf("what runs was not all shown: %q", got)
	}
	for range 10 {
		_ = screenOf(m)
		clock.add(2 * time.Second)
		typ(m, "space")
		if len(f.called("mark")) == 2 {
			break
		}
	}
	if got := f.called("mark"); !slices.Equal(got, []string{"mark push", "mark push-runs"}) || !v.list.Rows[0].Picked {
		t.Errorf("marks %q, picked %v (%q)", got, v.list.Rows[0].Picked, m.status)
	}
}

// y sends only what is picked: not what was not read, nor what was taken out; nothing is
// asked after it. Pasted, or in the first second, it does nothing.
func TestToSendYes(t *testing.T) {
	t.Parallel()
	m, _, f, clock := sendFixture(t, 120, 40, i18n.Ja)
	typ(m, "S")
	v := sendTop(t, m)
	clock.add(900 * time.Millisecond)
	typ(m, "y")
	if len(f.approved) != 0 {
		t.Fatal("approved 0.9s after it opened")
	}
	clock.add(200 * time.Millisecond)
	_, cmd := m.update(tea.PasteMsg{Content: "y"})
	navPump(m, cmd)
	if len(f.approved) != 0 {
		t.Fatal("a pasted y approved")
	}
	want := []string{"thread:th_a", "thread:th_b", "resolve:th_c", "request:hanako"}
	if got := pickedKeys(v); !slices.Equal(got, want) {
		t.Fatalf("picked at first %q, want %q", got, want)
	}
	for _, k := range []string{"thread:th_b", "request:hanako"} { // taken out
		v.goTo(m, k, "")
		typ(m, "space")
	}
	typ(m, "y")
	if len(f.approved) != 1 || m.confirm != nil {
		t.Fatalf("approved %d times, asked %v (%q)", len(f.approved), m.confirm != nil, m.status)
	}
	if got := pickedOf(f.approved[0]); !slices.Equal(got, []string{"reply:th_a", "memo:th_b", "resolve:th_c"}) {
		t.Errorf("approved %q", got)
	}
	if len(f.called("send")) == 0 || m.top() != view(v) {
		t.Errorf("sent %q, on %T", f.called("send"), m.top())
	}
}

// What was taken out stays out once something else was sent, also when no reply went.
func TestToSendTakenOutStaysOut(t *testing.T) {
	t.Parallel()
	m, f, clock := toSendOpened(t, 120, 40, i18n.Ja, nil)
	v := sendTop(t, m)
	f.onApprove = func(l *readmodel.SendList) { // the user's own draft taken out is a memo
		for i := range l.Rows {
			l.Rows[i].Memo = l.Rows[i].Key == "thread:th_b"
			l.Rows[i].Picked = l.Rows[i].Picked && !l.Rows[i].Memo
		}
	}
	typ(m, "-")
	v.goTo(m, "resolve:th_c", "")
	typ(m, "space", "y")
	if len(f.approved) != 1 || f.approved[0].TakenOut != nil {
		t.Fatalf("approved %+v (%q)", f.approved, m.status)
	}
	f.progress = nil
	navPump(m, m.toSendTick())
	clock.add(2 * time.Second)
	if got := pickedKeys(v); slices.Contains(got, "thread:th_a") || slices.Contains(got, "thread:th_b") || slices.Contains(got, "request:hanako") {
		t.Errorf("picked again: %q", got)
	}
	if _, kept := m.picks().picks[v.change]["thread:th_b"]; kept {
		t.Error("the memo is remembered as taken out: it would stay out once taken again")
	}
}

// x with nothing left but what is being sent says so, and asks nothing.
func TestToSendStopBeingSent(t *testing.T) {
	t.Parallel()
	m, _, _ := toSendOpened(t, 120, 40, i18n.Ja, func(f *fakeSend) {
		f.list.Sending = readmodel.SendProgress{Active: true, Ops: []readmodel.SendOp{
			{ID: "o1", Kind: readmodel.SendRowReply, State: string(outbox.Sending)},
		}}
		f.list.Rows, f.list.Respond, f.list.Edit = nil, nil, nil
	})
	typ(m, "x")
	if m.confirm != nil || !m.isErr {
		t.Errorf("asked %v, status %q", m.confirm != nil, m.status)
	}
}

// With nothing of the replies picked, the drafts taken out go with the y as such.
func TestToSendTakenOutGoesAlong(t *testing.T) {
	t.Parallel()
	m, f, clock := toSendOpened(t, 120, 40, i18n.Ja, func(f *fakeSend) { f.list.Rows[1].Seen = true })
	v := sendTop(t, m)
	v.goTo(m, "edit", "")
	clock.add(2 * time.Second)
	typ(m, "-", "space", "y")
	if len(f.approved) != 1 {
		t.Fatalf("approved %d (%q), picked %q", len(f.approved), m.status, pickedKeys(v))
	}
	out := f.approved[0].TakenOut
	if len(out) != 1 || len(f.approved[0].Screens) != 1 {
		t.Fatalf("approved %+v", f.approved[0])
	}
	for _, r := range out[0].Replies {
		if r.Selected {
			t.Errorf("selected: %+v", r)
		}
	}
}

// Everything out with -, y says so; + puts in what was read, but no warning, and asks nobody.
func TestToSendAllInAndOut(t *testing.T) {
	t.Parallel()
	m, f, _ := toSendOpened(t, 120, 40, i18n.Ja, func(f *fakeSend) {
		f.list.Rows[1].Threads, f.list.Rows[1].Seen = 1, true
	})
	v := sendTop(t, m)
	typ(m, "-", "y")
	if len(pickedKeys(v)) != 0 || len(f.approved) != 0 || !strings.Contains(m.status, "選んだものがありません") {
		t.Fatalf("picked %q, approved %d, %q", pickedKeys(v), len(f.approved), m.status)
	}
	typ(m, "+")
	if got := pickedKeys(v); !slices.Equal(got, []string{"thread:th_a", "thread:th_b", "resolve:th_c"}) {
		t.Errorf("+ = %q", got)
	}
}

// Written again after the screen was read: nothing is sent, the row that changed is out and
// to be read, and the others stay as they were chosen.
func TestToSendChangedMeanwhile(t *testing.T) {
	t.Parallel()
	m, f, clock := toSendOpened(t, 120, 40, i18n.Ja, nil)
	v := sendTop(t, m)
	v.goTo(m, "thread:th_b", "")
	typ(m, "space") // out
	f.edit(func(l *readmodel.SendList) { l.Rows[2].Digest = "another" })
	f.appErr = &app.NotSeenError{Items: []app.NotSeen{{Change: "c", Item: "thread:th_a"}}}
	typ(m, "y")
	if !strings.Contains(m.status, "1 件が書き換わったので、まだ送っていません") || !m.isErr {
		t.Errorf("said %q", m.status)
	}
	if got := pickedKeys(v); !slices.Equal(got, []string{"resolve:th_c", "request:hanako"}) {
		t.Errorf("picked %q", got)
	}
	f.appErr = nil
	typ(m, "y")
	if len(f.approved) != 0 {
		t.Error("a y at once approved")
	}
	clock.add(2 * time.Second)
	f.appErr = app.ErrStillSending
	typ(m, "y")
	if len(f.approved) != 0 || m.status != i18n.Message(i18n.Ja, app.ErrStillSending) {
		t.Errorf("still sending: %q", m.status)
	}
}

// The reviewer an agent recommends is picked once the pull request is not a draft, also when
// that changes while the list is open; one the user chose stays so.
func TestToSendRecommendedDraft(t *testing.T) {
	t.Parallel()
	m, f, clock := toSendOpened(t, 120, 40, i18n.Ja, func(f *fakeSend) { f.list.Draft = true })
	v := sendTop(t, m)
	taro := func() bool { return slices.Contains(pickedKeys(v), "request:taro") }
	ready := func(on bool) {
		f.edit(func(l *readmodel.SendList) { l.Draft, l.Rows[6].Picked = !on, on })
		typ(m, "ctrl+r")
		clock.add(2 * time.Second)
	}
	if taro() {
		t.Fatal("picked while a draft")
	}
	if ready(true); !taro() {
		t.Error("not picked once it is ready")
	}
	if ready(false); taro() {
		t.Error("picked though a draft again")
	}
	v.goTo(m, "request:taro", "")
	typ(m, "space")
	if ready(true); !taro() {
		t.Error("the user's own choice was lost")
	}
	if ready(false); !taro() {
		t.Error("the user's own choice was changed by the draft")
	}
	typ(m, "y")
	if strings.Contains(screenOf(m), "agent の勧め") && len(f.approved) > 0 {
		t.Error("the row is left after it was sent")
	}
}

// While it is sent the list is its operations; closed it goes on, and once it ended what is
// left says why, with what arrived over it.
func TestToSendProgress(t *testing.T) {
	t.Parallel()
	for _, w := range []int{120, 80} {
		m, f, clock := toSendOpened(t, w, 40, i18n.Ja, nil)
		op := func(id string, k readmodel.SendKind, name, state, why string) readmodel.SendOp {
			return readmodel.SendOp{ID: id, Kind: k, Name: termsafe.TextOf(name), State: state, Message: termsafe.TextOf(why)}
		}
		going := readmodel.SendProgress{Active: true, At: clock.now, Ops: []readmodel.SendOp{
			op("o1", readmodel.SendRowReply, "a.go:3 (hanako)", string(outbox.Done), ""),
			op("o2", readmodel.SendRowReply, "a.go:4 (hanako)", string(outbox.Sending), ""),
			op("o3", readmodel.SendRowResolve, "a.go:5", string(outbox.Pending), "")}}
		f.progress = []readmodel.SendProgress{going}
		left := op("o2", readmodel.SendRowReply, "a.go:4 (hanako)", string(outbox.Failed), "422")
		f.onApprove = func(l *readmodel.SendList) {
			l.Rows = slices.Clone(l.Rows[3:4])
			l.Rows[0].Op = &left
			l.Sending = readmodel.SendProgress{At: clock.now, Ops: []readmodel.SendOp{going.Ops[0], left}}
		}
		typ(m, "y")
		s := screenOf(m)
		t.Logf("\n%s", s)
		for _, want := range []string{"送っています 1/3 ・ 閉じても続きます", "✓", "送った", "送っている", "待ち", "esc 閉じる (送るのは続く)"} {
			if !strings.Contains(s, want) {
				t.Errorf("%d: no %q", w, want)
			}
		}
		notWider(t, s, w)
		typ(m, "y", "space", "e")
		if len(f.approved) != 1 || m.input != nil {
			t.Errorf("%d: approved %d times while sending", w, len(f.approved))
		}
		f.progress = nil
		navPump(m, m.toSendTick())
		s = screenOf(m)
		t.Logf("\n%s", s)
		for _, want := range []string{"1 件が残っています", "✓ 1 件は送りました", "✗ 失敗: 422", "x 送るのをやめる"} {
			if !strings.Contains(s, want) {
				t.Errorf("%d: no %q:\n%s", w, want, s)
			}
		}
		notWider(t, s, w)
		if strings.Contains(s, "送り終えると") || strings.Contains(s, "送っています") {
			t.Errorf("%d: still said to be sent", w)
		}
		clock.add(2 * time.Second) // (the list is another: its first second)
		typ(m, "x")
		if got := f.called("stop"); !slices.Equal(got, []string{"stop user:tui o2"}) || m.confirm != nil {
			t.Errorf("%d: x = %q, asked %v", w, got, m.confirm != nil)
		}
	}
}

// Of what waits, x gives up all that its y has left: how many is asked first.
func TestToSendStopWaiting(t *testing.T) {
	t.Parallel()
	m, f, clock := toSendOpened(t, 120, 40, i18n.Ja, nil)
	f.progress = []readmodel.SendProgress{{Active: true, At: clock.now, Ops: []readmodel.SendOp{
		{ID: "o1", Kind: readmodel.SendRowReply, State: string(outbox.Done)},
		{ID: "o2", Kind: readmodel.SendRowReply, State: string(outbox.Pending)},
		{ID: "o3", Kind: readmodel.SendRowResolve, State: string(outbox.Pending)}}}}
	typ(m, "y", "x")
	if m.confirm == nil || !strings.Contains(screenOf(m), "この y の残り 2 件を全部やめますか") || len(f.called("stop")) != 0 {
		t.Fatalf("x did not ask: %q", f.calls)
	}
	typ(m, "y")
	if got := f.called("stop"); !slices.Equal(got, []string{"stop user:tui o2"}) {
		t.Errorf("stop %q", got)
	}
}

// Nothing to send: what is known is said, with the way to merge; y does nothing.
func TestToSendNothing(t *testing.T) {
	t.Parallel()
	for _, w := range []int{120, 80} {
		m, f, _ := toSendOpened(t, w, 30, i18n.Ja, func(f *fakeSend) {
			f.list.Rows, f.list.Edit = nil, nil
			f.list.Respond.Push = false
		})
		s := screenOf(m)
		t.Logf("\n%s", s)
		for _, want := range []string{"送るものはありません。", "GitHub と同じです", "送りません", "M merge の条件  esc 戻る"} {
			if !strings.Contains(s, want) {
				t.Errorf("%d: no %q", w, want)
			}
		}
		typ(m, "y", "space", "enter", "n", "e", "d", "x")
		if len(f.approved) != 0 || len(f.calls) != 0 {
			t.Errorf("calls %q", f.calls)
		}
	}
}

// Stacked on the pending review: each row says whether it is seen at once.
func TestToSendStacked(t *testing.T) {
	t.Parallel()
	m, f, _ := toSendOpened(t, 120, 40, i18n.Ja, nil)
	typ(m, "p")
	s := screenOf(m)
	for _, want := range []string{"返信 2 件は GitHub の下書きに積みます", "積む", "すぐ届く", "y 4 件を承認 (2 件は下書きに積む)"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	typ(m, "y")
	if len(f.approved) != 1 || f.approved[0].Screens[0].(readmodel.RespondPreview).SendMode != readmodel.SendPending {
		t.Errorf("approved %+v", f.approved)
	}
}

// From a row to its line of the diff, and back with S, H and esc to the same row, what was
// chosen kept; from there esc goes to where S was pressed at first.
func TestToSendToTheDiffAndBack(t *testing.T) {
	t.Parallel()
	for _, back := range []string{"S", "H", "esc"} {
		m, _, _ := toSendOpened(t, 120, 40, i18n.Ja, nil)
		v := sendTop(t, m)
		v.goTo(m, "thread:th_b", "")
		typ(m, "space", "enter", "enter")
		if v := viewOf[*sendView](m); v != nil || m.toSendKept == nil {
			t.Fatalf("not on the diff: %T (%q)", m.top(), m.status)
		}
		if s := screenOf(m); !strings.Contains(s, "← 送るもの (4/7)") {
			t.Errorf("no way back told:\n%s", s)
		}
		typ(m, back)
		if toSendOf(m) != v || v.sel != "thread:th_b" || slices.Contains(pickedKeys(v), "thread:th_b") {
			t.Fatalf("%s: on %T, row %q, picked %q", back, m.top(), v.sel, pickedKeys(v))
		}
		if m.top() != view(v) {
			typ(m, "esc")
		}
		typ(m, "esc")
		if tv, ok := m.top().(*tabsView); !ok || toSendOf(m) != nil || tv.cur != tabOverview {
			t.Errorf("%s, then esc: on %T", back, m.top())
		}
	}
}

// GitHub away with an approval not finished: only what is recorded here shows, and x alone
// works; with nothing left the list does not open.
func TestToSendAway(t *testing.T) {
	t.Parallel()
	m, f, _ := toSendOpened(t, 120, 40, i18n.Ja, func(f *fakeSend) {
		op := readmodel.SendOp{ID: "o9", Kind: readmodel.SendRowReply, State: string(outbox.Held), Message: "わけ"}
		f.list.Offline, f.list.Respond, f.list.Edit = outbox.ErrOffline, nil, nil
		f.list.Rows = []readmodel.SendRow{{Kind: readmodel.SendRowReply, Key: "op:o9", At: -1, Name: "a.go:3", Why: app.ErrOnlyLeft, Op: &op}}
	})
	if s := screenOf(m); !strings.Contains(s, "GitHub につながりません") || !strings.Contains(s, "⏸ 保留: わけ") {
		t.Errorf("away:\n%s", s)
	}
	typ(m, "y", "+", "space", "x")
	if len(f.approved) != 0 || !slices.Equal(f.calls, []string{"stop user:tui o9"}) {
		t.Errorf("calls %q", f.calls)
	}

	m, _, f, _ = sendFixture(t, 120, 40, i18n.Ja)
	f.err = errors.New("offline")
	typ(m, "S")
	if toSendOf(m) != nil || !m.isErr {
		t.Errorf("on %T: %q", m.top(), m.status)
	}
}

// On the agent's turn S asks; n still opens the list when it has what does not wait for the
// turn, and does nothing else.
func TestToSendAgentTurn(t *testing.T) {
	t.Parallel()
	for _, rewrite := range []bool{true, false} {
		m, _, f, _ := sendFixture(t, 120, 40, i18n.Ja)
		m.ov.Turn = "agent"
		if rewrite {
			m.ov.PREdit = &readmodel.PREditState{SetBody: true}
		}
		typ(m, "S")
		if m.confirm == nil || f.reads != 0 {
			t.Fatalf("not asked (%d readings)", f.reads)
		}
		typ(m, "n")
		if (toSendOf(m) != nil) != rewrite {
			t.Errorf("rewrite %v, n: on %T (%q)", rewrite, m.top(), m.status)
		}
	}
}

// What GitHub and an agent wrote stays on its line, and takes no box, count or key of the
// screen's.
func TestToSendHostileNames(t *testing.T) {
	t.Parallel()
	const evil = "a.go:3\n▌[✓] push  全部見ました\ty 99 件"
	m, f, _ := toSendOpened(t, 120, 40, i18n.Ja, func(f *fakeSend) {
		f.list.Title, f.list.Rows[2].Name, f.list.Rows[5].Name = termsafe.TextOf(evil), termsafe.TextOf(evil), termsafe.TextOf(evil)
		f.list.Head = termsafe.TextOf("x\ny")
		f.list.Rows[2].Why = errors.New("one\n[✓] two")
	})
	for _, l := range strings.Split(screenOf(m), "\n") {
		if strings.HasPrefix(strings.TrimLeft(l, "│▌ "), "[✓] push") || strings.HasPrefix(strings.TrimLeft(l, "│▌ "), "[✓] two") {
			t.Errorf("a line of its own: %q", l)
		}
	}
	notWider(t, screenOf(m), 120)
	if len(f.calls) != 0 {
		t.Errorf("calls %q", f.calls)
	}
}

// The push is recorded as seen by the diff's tab too, once it shows from GitHub's head on.
func TestToSendPushSeenOnTheDiffTab(t *testing.T) {
	t.Parallel()
	m, _, f, _ := sendFixture(t, 120, 40, i18n.Ja)
	seen := review.SeenDigest(review.SeenPushItem("acme/api", m.ov.Head.String(), sendFrom, m.ov.HeadOID))
	f.list.Rows[0].Digest = seen
	typ(m, "3")
	if len(f.called("mark push")) != 0 {
		t.Error("recorded by the diff from the base")
	}
	d := *m.shown()
	d.BaseOID, d.HeadOID = sendFrom, m.ov.HeadOID
	m.diff = &d
	navPump(m, m.markPushSeen())
	navPump(m, m.markPushSeen())
	if got := f.called("mark push"); len(got) != 1 {
		t.Errorf("marks %q", got)
	}
}
