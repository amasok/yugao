package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Following GitHub with no one asked, on the fakes (#419, openspec/changes/archive/2026-12-26-send-all
// design-follow.md 1・2・4〜6 章). The use case is tested in internal/app, and the way from
// the store to these screens in internal/wire.

// followModel is publishedModel with a sync, whose base GitHub changed.
func followModel(t *testing.T) (*Model, *fakeHub) {
	t.Helper()
	var opened []string
	m := publishedModel(t, "", &opened)
	q, _ := fakeFixture()
	h := q.hub()
	m.opt.Sync = &fakeSync{h: h}
	m.gh.init()
	return m, h
}

var toMain = &readmodel.BaseMoved{From: "feat/lower", To: "main"}

// asks runs what followCmd starts, and gives back what it asked for (nil: nothing).
func asks(m *Model, h *fakeHub) []string {
	n := len(h.followed)
	cmd := m.followCmd()
	if cmd == nil {
		return nil
	}
	if msg, ok := cmd().(trackedMsg).msg.(followedMsg); ok {
		m.inflight--
		m.gotFollowed(msg)
	}
	return slices.Concat(h.followed[n:]...)
}

func TestFollowOnTheScreen(t *testing.T) {
	t.Parallel()
	q, c := fakeFixture()
	h := q.hub()
	id := c.ov.ID
	h.follow = func(ids []string) []app.AutoFollowed {
		h.q.write(id, func(c *fakeChange) {
			c.ov.Base, c.ov.BaseMoved = "main", nil
			c.ov.Followed = []readmodel.AutoFollow{{ID: 1, Kind: "base", From: "feat/lower", To: "main", At: time.Now()}}
		})
		return []app.AutoFollowed{{ChangeID: ids[0], Number: 1, From: "feat/lower", To: "main", Aligned: true}}
	}
	r := start(t, h.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	h.publish(id)
	r.waitFor("S 送るもの")
	h.moveBase(id)
	r.waitFor("PR #1 の base が main に変わったので合わせました (前は feat/lower)")
	r.waitFor("yugao が合わせたもの")
	r.waitFor("base を feat/lower から main に")
}

// Every sync that finds the base moved has it tried; an overview read again, once a base.
func TestFollowIsAskedOncePerBase(t *testing.T) {
	t.Parallel()
	m, h := followModel(t)
	if got := asks(m, h); got != nil {
		t.Fatalf("asked with nothing moved: %v", got)
	}
	m.gotSync(syncMsg{id: "chg_1", res: readmodel.SyncResult{Fresh: true, BaseMoved: toMain}})
	if got := asks(m, h); !slices.Equal(got, []string{"chg_1"}) {
		t.Fatalf("asked %v", got)
	}
	m.followDueFor("chg_1", toMain, false)
	if got := asks(m, h); got != nil {
		t.Errorf("the overview read again asks %v", got)
	}
	m.followDueFor("chg_1", &readmodel.BaseMoved{From: "feat/lower", To: "dev"}, false)
	if got := asks(m, h); len(got) != 1 {
		t.Errorf("another base asks %v", got)
	}
	m.gotSync(syncMsg{id: "chg_1", res: readmodel.SyncResult{Fresh: true, BaseMoved: toMain}})
	if got := asks(m, h); len(got) != 1 {
		t.Errorf("the next sync asks %v", got)
	}
	// One that did not move, or moved back, is not asked for; a skipped sync read nothing.
	m.gotSync(syncMsg{id: "chg_1", res: readmodel.SyncResult{Fresh: true, BaseMoved: toMain}})
	m.gotSync(syncMsg{id: "chg_1", res: readmodel.SyncResult{Skipped: true}})
	if len(m.gh.follow.due) != 1 {
		t.Error("a skipped sync takes it out")
	}
	m.gotSync(syncMsg{id: "chg_1", res: readmodel.SyncResult{Fresh: true}})
	if got := asks(m, h); got != nil {
		t.Errorf("moved back: %v", got)
	}
}

// Nothing starts while a screen to confirm, a question or an input is open, a sync or a
// write runs; it starts once that ended.
func TestFollowWaits(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ on, off func(m *Model) }{
		"a screen to confirm": {func(m *Model) { m.pushView(&mergeView{pv: mergePreview("chg_1")}) }, func(m *Model) { m.pop() }},
		"under the diff": {func(m *Model) { m.pushView(&mergeView{pv: mergePreview("chg_1")}); m.pushView(m.dview) },
			func(m *Model) { m.pop(); m.pop() }},
		"stacking again":    {func(m *Model) { m.pushView(&restackView{change: "chg_1"}) }, func(m *Model) { m.pop() }},
		"what to send":      {func(m *Model) { m.pushView(newSendView("chg_1")) }, func(m *Model) { m.pop() }},
		"a question":        {func(m *Model) { m.confirm = &confirmState{} }, func(m *Model) { m.confirm = nil }},
		"an input":          {func(m *Model) { m.input = &inputState{} }, func(m *Model) { m.input = nil }},
		"a write":           {func(m *Model) { m.inflight++ }, func(m *Model) { m.inflight-- }},
		"a sending":         {func(m *Model) { m.sending = true }, func(m *Model) { m.sending = false }},
		"another sync":      {func(m *Model) { m.gh.syncing["chg_2"] = true }, func(m *Model) { delete(m.gh.syncing, "chg_2") }},
		"GitHub's limit":    {func(m *Model) { m.gh.paused = m.opt.Now().Add(time.Hour) }, func(m *Model) { m.gh.paused = time.Time{} }},
		"one on its way":    {func(m *Model) { m.gh.follow.busy = true }, func(m *Model) { m.gh.follow.busy = false }},
		"a screen to start": {func(m *Model) { m.lateScr = &lateScreen{} }, func(m *Model) { m.lateScr = nil }},
	} {
		t.Run(name, func(t *testing.T) {
			m, h := followModel(t)
			tc.on(m)
			m.followDueFor("chg_1", toMain, true)
			if got := asks(m, h); got != nil {
				t.Fatalf("started: %v", got)
			}
			tc.off(m)
			if got := asks(m, h); len(got) != 1 {
				t.Errorf("after it: %v", got)
			}
		})
	}
}

// What is said: one line, by the pull request; an error on show stays.
func TestFollowWords(t *testing.T) {
	t.Parallel()
	a := app.AutoFollowed{Number: 3, From: "feat/a", To: "main", Aligned: true}
	mixed := a
	mixed.Mixed = true
	drops := app.AutoFollowed{Number: 3, From: "feat/a", To: "main", Approvals: 2}
	stop := app.AutoFollowed{Number: 3, From: "feat/a", To: "main", Err: app.ErrAlignUnregistered}
	for _, tc := range []struct {
		got    []app.AutoFollowed
		ja, en string
	}{
		{[]app.AutoFollowed{a}, "PR #3 の base が main に変わったので合わせました (前は feat/a)", "the base of PR #3 changed to main, and was aligned (it was feat/a)"},
		{[]app.AutoFollowed{mixed}, "積み直しが要ります (b)", "stacked again (b)"},
		{[]app.AutoFollowed{drops}, "合わせると承認した 2 件を捨てます (b で見る)", "throws away 2 approvals (b shows them)"},
		{[]app.AutoFollowed{stop}, "合わせていません: " + i18n.Message(i18n.Ja, app.ErrAlignUnregistered), i18n.Message(i18n.En, app.ErrAlignUnregistered)},
		{[]app.AutoFollowed{a, a, a}, "3 つの PR を GitHub に合わせました", "3 pull requests were aligned with GitHub"},
		{[]app.AutoFollowed{a, stop, a}, "2 つの PR を GitHub に合わせました ・ 1 つは合わせていません", "aligned with GitHub: 2 · not aligned: 1"},
		{[]app.AutoFollowed{drops, stop}, "2 つの PR の base が GitHub で変わりましたが、合わせていません", "bases of 2 pull requests changed"},
	} {
		if s := followWords(i18n.Ja, tc.got); !strings.Contains(s, tc.ja) || strings.Contains(s, "\n") {
			t.Errorf("ja: %q, want %q", s, tc.ja)
		}
		if s := followWords(i18n.En, tc.got); !strings.Contains(s, tc.en) || strings.Contains(s, "\n") {
			t.Errorf("en: %q, want %q", s, tc.en)
		}
	}
	m, _ := followModel(t)
	m.setErr(errors.New("shown"))
	m.gotFollowed(followedMsg{got: []app.AutoFollowed{a}})
	if !m.isErr || !strings.Contains(m.status, "shown") {
		t.Errorf("status = %q", m.status)
	}
	m.setStatus("before")
	m.gotFollowed(followedMsg{err: errors.New("offline")})
	if m.status != "before" {
		t.Errorf("a failure is said: %q", m.status)
	}
}

// The overview lists the newest three; the row under them, which j goes to after the
// threads, shows them all.
func TestFollowedOnTheOverview(t *testing.T) {
	t.Parallel()
	m, _ := followModel(t)
	add := func(n int) {
		m.ov.Followed = nil
		for i := n; i > 0; i-- {
			m.ov.Followed = append(m.ov.Followed, readmodel.AutoFollow{ID: int64(i), Kind: string(review.FollowBase),
				From: termsafe.Text(fmt.Sprintf("b%d", i-1)), To: termsafe.Text(fmt.Sprintf("b%d", i)), At: m.opt.Now().Add(-time.Hour)})
		}
	}
	text := func() string { return ansi.Strip(strings.Join(m.overviewLines(m.oview, 110), "\n")) }
	if strings.Contains(text(), "yugao が合わせたもの") {
		t.Error("a part of nothing")
	}
	add(3)
	if s := text(); !strings.Contains(s, "base を b0 から b1 に") || strings.Contains(s, "enter で全部") || m.overviewRows() != 1 {
		t.Errorf("three: %s", s)
	}
	add(5)
	s := text()
	if !strings.Contains(s, "base を b4 から b5 に") || !strings.Contains(s, "base を b2 から b3 に") || strings.Contains(s, "base を b1 から b2 に") ||
		!strings.Contains(s, "ほか 2 件 (enter で全部)") {
		t.Fatalf("five: %s", s)
	}
	if m.oview.sel != 0 {
		t.Fatalf("sel = %d", m.oview.sel)
	}
	press(m, "j")
	text()
	if m.oview.sel != 1 || m.oview.selLine < 0 {
		t.Fatalf("j: sel %d, line %d", m.oview.sel, m.oview.selLine)
	}
	press(m, "enter")
	if s := text(); !strings.Contains(s, "base を b0 から b1 に") || !strings.Contains(s, "新しい 3 件だけにする (enter)") {
		t.Errorf("enter: %s", s)
	}
	press(m, "enter")
	if s := text(); strings.Contains(s, "base を b0 から b1 に") {
		t.Errorf("enter again: %s", s)
	}
	press(m, "k")
	if m.oview.sel != 0 {
		t.Errorf("k: sel %d", m.oview.sel)
	}
	m.ov.Followed[0].From = termsafe.Text(strings.Repeat("長い名前", 40))
	for _, w := range []int{40, 80, 160} {
		ls, last := m.followLines(w)
		for _, l := range append(ls, cut(last, w)) {
			if ansi.StringWidth(l) > w {
				t.Errorf("width %d: %q", w, ansi.Strip(l))
			}
		}
	}
}

// What is approved while a base is fetched (which holds the send lock) is sent at its end,
// whatever that is; the send counts as under way till then.
func TestSendWaitsForAFollow(t *testing.T) {
	t.Parallel()
	for name, msg := range map[string]followedMsg{
		"aligned": {got: []app.AutoFollowed{{ChangeID: "chg_1", Number: 1, From: "a", To: "b", Aligned: true}}},
		"nothing": {},
		"failed":  {err: errors.New("no store")},
	} {
		t.Run(name, func(t *testing.T) {
			m, h := followModel(t)
			m.opt.Publish = &fakePublish{h: h}
			m.followDueFor("chg_1", toMain, true)
			if m.followCmd() == nil {
				t.Fatal("not started")
			}
			if cmd := m.send(); cmd != nil || !m.sending {
				t.Fatalf("sent with the lock held (sending %v)", m.sending)
			}
			m.inflight--
			if m.gotFollowed(msg) == nil || !m.sending || m.gh.follow.send {
				t.Fatalf("not sent after it (sending %v)", m.sending)
			}
			m.gotSend(sendMsg{})
			if m.sending || m.send() == nil {
				t.Error("the next send does not go")
			}
		})
	}
}

// The screen to merge warns of the base taken by itself the first time only, the stack's
// screen too.
func TestMergeWarnsOfTheBaseFollowed(t *testing.T) {
	t.Parallel()
	const warn = "⚠ base が feat/a から main に変わっています"
	m, _ := followModel(t)
	pv := mergePreview("chg_1")
	pv.BaseFollowed = &readmodel.AutoFollow{ID: 7, Kind: "base", From: "feat/a", To: "main"}
	show := func(pv readmodel.MergePreview) string {
		ms := &mergeView{pv: pv, moved: m.firstOnBase(pv)}
		all, _ := ms.all(i18n.Ja, 100)
		return ansi.Strip(strings.Join(all, "\n"))
	}
	if s := show(pv); !strings.Contains(s, warn) {
		t.Errorf("the first: %s", s)
	}
	if s := show(pv); strings.Contains(s, "変わっています") {
		t.Errorf("the second: %s", s)
	}
	st := stackPV("chg_1")
	st.BaseFollowed = &readmodel.AutoFollow{ID: 8, Kind: "base", From: "feat/a", To: "main"}
	if s := show(st); !strings.Contains(s, warn) {
		t.Errorf("a stack's: %s", s)
	}
}
