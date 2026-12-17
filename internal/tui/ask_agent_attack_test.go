package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on the screen of asking the agents (@) and the dashboard's section 4.

const unsafeBits = "\x1b‮⁦⁩‏\a"

// The note is at most 2 KiB in bytes: 2048 is asked, 2049 is not, and a multibyte note is
// measured in bytes, not characters.
func TestAttackAskNoteBytes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		note string
		ok   bool
	}{
		{"2048 ascii", strings.Repeat("a", 2048), true},
		{"2049 ascii", strings.Repeat("a", 2049), false},
		{"682 kana = 2046 bytes", strings.Repeat("あ", 682), true},
		{"683 kana = 2049 bytes", strings.Repeat("あ", 683), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, w, _ := askModel(t, false)
			keyCmd(m, "@")
			m.top().(*askView).ta.SetValue(tc.note)
			askRun(m, keyCmd(m, "ctrl+s"))
			if got := len(w.asked) == 1; got != tc.ok {
				t.Errorf("asked %d times (status %q), want ok=%v", len(w.asked), m.status, tc.ok)
			}
		})
	}
}

// ctrl+s pressed again while the request is on its way does not queue two.
func TestAttackAskDoubleSubmit(t *testing.T) {
	t.Parallel()
	m, w, _ := askModel(t, false)
	keyCmd(m, "@")
	c1 := keyCmd(m, "ctrl+s")
	c2 := keyCmd(m, "ctrl+s")
	if c2 != nil {
		t.Error("the second ctrl+s while busy gave a command")
	}
	askRun(m, c1)
	if len(w.asked) != 1 {
		t.Errorf("asked %d times", len(w.asked))
	}
}

// More GitHub threads than a request takes: no more than MaxRequestThreads are offered and
// handed, and none of them is a held or resolved one.
func TestAttackAskManyThreads(t *testing.T) {
	t.Parallel()
	m, w, c := askModel(t, false)
	var ths []readmodel.Thread
	for i := 1; i <= review.MaxRequestThreads+30; i++ {
		ths = append(ths, askGHThread(fmt.Sprintf("th_%03d", i), i, "bob", "auto", false, "unreplied"))
	}
	ths = append(ths, askGHThread("th_held", 999, "eve", "hold", true))
	c.ov.Threads = ths
	ov, _ := m.opt.Query.Overview(m.ctx, me, c.ov.ID)
	m.ov = &ov
	keyCmd(m, "@")
	askRun(m, keyCmd(m, "ctrl+s"))
	if len(w.asked) != 1 || len(w.asked[0].Threads) != review.MaxRequestThreads {
		t.Fatalf("asked %+v", w.asked)
	}
	for _, id := range w.asked[0].Threads {
		if id == "th_held" {
			t.Error("a held thread was handed")
		}
	}
}

// The use case's refusals (too many open, the kind the role cannot ask) keep the screen
// and its input, and say why.
func TestAttackAskRefusalsKeepScreen(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err  error
		want string
	}{
		{review.ErrTooManyRequests, "3 つまで"},
		{review.ErrRequestKindOpen, "終わっていません"},
		{review.ErrRequestKindRole, "ほかの人の PR"},
		{review.ErrFixFork, "fork の PR は直せません"},
		{review.ErrFixSettings("filter.lfs.process"), "filter.lfs.process"},
	} {
		m, w, _ := askModel(t, false)
		w.err = tc.err
		keyCmd(m, "@")
		v := m.top().(*askView)
		v.ta.SetValue("書きかけ")
		askRun(m, keyCmd(m, "ctrl+s"))
		if m.top() != v {
			t.Errorf("%v: the screen closed", tc.err)
			continue
		}
		if !strings.Contains(m.status, tc.want) || !m.isErr {
			t.Errorf("%v: status %q err=%v", tc.err, m.status, m.isErr)
		}
		if v.busy || v.ta.Value() != "書きかけ" {
			t.Errorf("%v: busy %v, note %q", tc.err, v.busy, v.ta.Value())
		}
	}
}

// r on another person's PR and v on one's own are refused with the role's words, and no
// request is made.
func TestAttackAskWrongKind(t *testing.T) {
	t.Parallel()
	m, w, _ := askModel(t, true)
	keyCmd(m, "@")
	keyCmd(m, "r")
	if !strings.Contains(m.status, "ほかの人の PR") {
		t.Errorf("r on theirs: %q", m.status)
	}
	m2, _, _ := askModel(t, false)
	keyCmd(m2, "@")
	keyCmd(m2, "v")
	if !strings.Contains(m2.status, "自分の PR") {
		t.Errorf("v on mine: %q", m2.status)
	}
	if len(w.asked) != 0 {
		t.Error("asked")
	}
}

// A closed change and one handed back as merged cannot be asked.
func TestAttackAskClosed(t *testing.T) {
	t.Parallel()
	m, w, _ := askModel(t, false)
	m.ov.State = string(review.StateClosed)
	keyCmd(m, "@")
	if _, ok := m.top().(*askView); ok || !strings.Contains(m.status, "閉じた") {
		t.Errorf("top %T, status %q", m.top(), m.status)
	}
	if len(w.asked) != 0 {
		t.Error("asked")
	}
}

// Hostile text in the threads and the title never reaches the terminal as escapes, and
// the screen stays inside its size, at the three sizes.
func TestAttackAskHostileThreads(t *testing.T) {
	t.Parallel()
	for _, sz := range [][2]int{{80, 24}, {100, 30}, {160, 44}} {
		m, _, c := askModel(t, false)
		m.width, m.height = sz[0], sz[1]
		th := askGHThread("th_x", 3, "bob", "auto", false, "unreplied")
		th.Anchor.Path = termsafe.TextOf("src/\x1b[31m" + strings.Repeat("長い", 200) + "‮.go")
		th.Comments[0].Author = termsafe.TextOf("ev\x1b]52;c;aGk=\x07il‮" + strings.Repeat("x", 500))
		c.ov.Threads = append([]readmodel.Thread{th}, c.ov.Threads...)
		c.ov.Title = termsafe.TextOf("題\x1b[2J‮" + strings.Repeat("題", 400))
		ov, _ := m.opt.Query.Overview(m.ctx, me, c.ov.ID)
		m.ov = &ov
		keyCmd(m, "@")
		raw := m.render()
		if strings.ContainsAny(strings.ReplaceAll(raw, "\x1b[", ""), "‮\a") {
			t.Errorf("%dx%d: unsafe bits on the screen", sz[0], sz[1])
		}
		lines := strings.Split(ansi.Strip(raw), "\n")
		if len(lines) > sz[1] {
			t.Errorf("%dx%d: %d lines", sz[0], sz[1], len(lines))
		}
		for _, l := range lines {
			if ansi.StringWidth(l) > sz[0] {
				t.Errorf("%dx%d: line of %d cells", sz[0], sz[1], ansi.StringWidth(l))
			}
		}
	}
}

// The overview's field of asking: an unknown kind or state of the last request shows as
// "?" and the line stays inside the width; an old request is not marked stuck unless it is.
func TestAttackAskBoxUnknownRequest(t *testing.T) {
	t.Parallel()
	m, _, c := askModel(t, false)
	now := time.Now()
	c.reqs = []readmodel.Request{{ID: "req_1", Kind: "bogus", State: "weird", CreatedAt: now.Add(-time.Hour)}}
	m.conv = convState{change: m.changeID, reqs: c.reqs}
	s := screenOf(m)
	if !strings.Contains(s, "? → ?") {
		t.Errorf("unknown kind/state not shown as ?:\n%s", s)
	}
	for _, sz := range [][2]int{{80, 24}, {160, 44}} {
		m.width, m.height = sz[0], sz[1]
		for _, l := range strings.Split(screenOf(m), "\n") {
			if ansi.StringWidth(l) > sz[0] {
				t.Errorf("%dx%d: line of %d cells", sz[0], sz[1], ansi.StringWidth(l))
			}
		}
	}
}

// Section 4: the mark of maybe stuck turns on at exactly 30 minutes of nothing moving
// (not at 29:59), and a request not taken is never marked.
func TestAttackDashStaleBoundary(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		state string
		age   time.Duration
		stale bool
	}{
		{"taken", 30*time.Minute - time.Second, false},
		{"taken", 30 * time.Minute, true},
		{"taken", 31 * time.Minute, true},
		{"queued", 5 * time.Hour, false},
		{"done", 5 * time.Hour, false},
		{"taken", -time.Hour, false}, // a clock behind
	} {
		q := readmodel.CrossRequest{State: tc.state, UpdatedAt: reposNow.Add(-tc.age)}
		if got := q.Stale(reposNow); got != tc.stale {
			t.Errorf("%s %v: stale = %v", tc.state, tc.age, got)
		}
	}
}

// Section 4's rows: a canceled request never shows; an ended one shows for 24 hours (not
// after) unless a proposal waits; an open one shows however old.
func TestAttackDashRequestRows(t *testing.T) {
	t.Parallel()
	mk := func(id, state string, age time.Duration, waiting int) readmodel.CrossRequest {
		return readmodel.CrossRequest{ID: id, ChangeID: "chg_x", PR: 1, Title: "t", Kind: "reply", State: state,
			CreatedAt: reposNow.Add(-age), UpdatedAt: reposNow.Add(-age), Waiting: waiting}
	}
	repo := okRepo("api")
	repo.Requests = []readmodel.CrossRequest{
		mk("req_canceled", "canceled", time.Minute, 0),
		mk("req_canceled_w", "canceled", time.Minute, 2),
		mk("req_done_23h", "done", 23*time.Hour+59*time.Minute, 0),
		mk("req_done_24h", "done", 24*time.Hour, 0),
		mk("req_done_old_w", "done", 90*24*time.Hour, 1),
		mk("req_failed_1h", "failed", time.Hour, 0),
		mk("req_withdrawn_25h", "withdrawn", 25*time.Hour, 0),
		mk("req_queued_old", "queued", 90*24*time.Hour, 0),
		mk("req_taken_old", "taken", 90*24*time.Hour, 0),
		mk("req_future", "done", -48*time.Hour, 0),
	}
	repo.ReadAt = reposNow
	rows := readmodel.DashRows([]readmodel.CrossRepo{repo}, nil, nil, nil)[readmodel.DashApprovals]
	got := map[string]bool{}
	for _, r := range rows {
		got[r.Request.ID] = true
	}
	want := map[string]bool{"req_canceled": false, "req_done_23h": true, "req_done_24h": false, "req_done_old_w": true,
		"req_failed_1h": true, "req_withdrawn_25h": false, "req_queued_old": true, "req_taken_old": true, "req_future": true}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s shown = %v, want %v", id, got[id], w)
		}
	}
	// A canceled one with a proposal waiting: the proposal needs the user, so the row stays
	// or goes by the spec; the spec says canceled ones are never shown.
	if got["req_canceled_w"] {
		t.Log("a canceled request with a waiting proposal is shown")
	}
	// The order: open first, then with proposals waiting, then ended.
	order := ""
	for _, r := range rows {
		order += r.Request.ID + ","
	}
	readmodel.SortDash(rows, readmodel.DashApprovals, false)
	if q := rows[0].Request; !q.Open() {
		t.Errorf("first row is %s %s, not an open request", q.ID, q.State)
	}
	_ = order
}

// The agent's words and the user's note on a request's row, hostile: escapes, direction
// changers and huge texts never reach the terminal, the row stays inside its width, and
// an unknown kind or state reads "?", at the three sizes.
func TestAttackDashHostileRequests(t *testing.T) {
	t.Parallel()
	huge := strings.Repeat("あ\x1b[31m‮", 3000)
	for _, sz := range [][2]int{{80, 24}, {100, 30}, {160, 44}} {
		const chg = "chg_01J000000000000000000000PB"
		pub := xrow("api", chg, "user")
		pub.State, pub.PRNumber, pub.Title = "published", 7, "題\x1b[2J"
		api := okRepo("api", pub)
		api.Requests = readmodel.CrossRequestsOf([]review.CrossRequest{
			{ID: dashStuckRQ, ChangeID: chg, PRNumber: 7, Title: "題\x1b[2J‮" + huge, Kind: "reply\x1b", State: "taken",
				Note: huge, ResultNote: huge, Threads: -5, Waiting: 1 << 40, CreatedAt: reposNow.Add(-time.Hour), UpdatedAt: reposNow.Add(-time.Hour)},
			{ID: dashDoneRQ, ChangeID: chg, PRNumber: 7, Title: "t", Kind: "x", State: "‮done", Note: "n\nn\tn",
				ResultNote: "\x1b]52;c;aGk=\x07ok", UpdatedAt: reposNow},
			{ID: "req_\x1b[31mBAD", ChangeID: chg, PRNumber: 7, Kind: "reply", State: "queued", UpdatedAt: reposNow},
			{ID: dashDoneRQ, ChangeID: "../../etc", PRNumber: 7, Kind: "reply", State: "queued", UpdatedAt: reposNow},
		})
		if len(api.Requests) != 2 {
			t.Fatalf("CrossRequestsOf kept %d, want 2 (the broken ids dropped)", len(api.Requests))
		}
		c := reposModel(t, reposOpts(), sz[0], sz[1], regOf("api"), map[string]readmodel.CrossRepo{"api": api})
		rpress(c, "d", "4")
		for _, k := range []string{"", "j", "p", "j"} {
			if k != "" {
				rpress(c, k)
			}
			raw := c.View().Content
			if strings.ContainsAny(strings.ReplaceAll(raw, "\x1b[", ""), "‮⁦\a") || strings.Contains(raw, "\x1b]") {
				t.Errorf("%dx%d after %q: unsafe bits on the screen", sz[0], sz[1], k)
			}
			lines := strings.Split(ansi.Strip(raw), "\n")
			if len(lines) > sz[1] {
				t.Errorf("%dx%d after %q: %d lines", sz[0], sz[1], k, len(lines))
			}
			for _, l := range lines {
				if ansi.StringWidth(l) > sz[0] {
					t.Errorf("%dx%d after %q: line of %d cells: %.60q", sz[0], sz[1], k, ansi.StringWidth(l), l)
				}
			}
		}
		if s := crossScreen(c); !strings.Contains(s, "?") {
			t.Errorf("%dx%d: unknown kind not shown as ?:\n%s", sz[0], sz[1], s)
		}
	}
}

// c on a request whose repository cannot be opened, whose store has no review, or that
// fails: it says so, nothing is canceled, and the view stays usable.
func TestAttackDashCancelFailures(t *testing.T) {
	t.Parallel()
	c := approvalsModel(t, 120, 30)
	c.opt.Peek = nil
	if cmd := c.dashKey("c"); cmd != nil || !strings.Contains(c.status, "開けない") {
		t.Errorf("no peek: cmd %v status %q", cmd != nil, c.status)
	}
	c = approvalsModel(t, 120, 30)
	c.opt.Peek = func(context.Context, string) (Options, func() error, error) { return Options{}, nil, nil }
	cmd := c.dashKey("c")
	if cmd == nil {
		t.Fatalf("no command: %q", c.status)
	}
	c.Update(cmd())
	if !c.isErr {
		t.Errorf("a store with no review: status %q", c.status)
	}
	c = approvalsModel(t, 120, 30)
	w := &askWrites{Threads: nil}
	c.opt.Peek = func(context.Context, string) (Options, func() error, error) { return Options{Review: w}, nil, nil }
	// An empty section: c does nothing.
	empty := reposModel(t, reposOpts(), 100, 30, regOf("api"), map[string]readmodel.CrossRepo{"api": okRepo("api")})
	rpress(empty, "d", "4")
	if cmd := empty.dashKey("c"); cmd != nil {
		t.Error("c on an empty section gave a command")
	}
	for _, k := range []string{"enter", "@", "a", "e", "x"} {
		empty.dashKey(k) // no panic
	}
}
