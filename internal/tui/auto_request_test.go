package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The dashboard's words of what yugao asks by itself (#257, openspec/changes/archive/2026-12-23-pr-followup
// design-respond.md 2.5).

// autoModel is the dashboard with two pull requests of the user's, an agent watching the
// lane of the first, and yugao's own request on it.
func autoModel(t *testing.T, w, h int, auto *bool) *CrossModel {
	t.Helper()
	row := func(repo, id, title string, n int, ago time.Duration) readmodel.CrossRow {
		r := xrow(repo, id, "user")
		r.Head, r.Title, r.Updated = "feat/x", termsafe.TextOf(title), reposNow.Add(-ago)
		r.PRNumber, r.State, r.PRState = n, "published", "OPEN"
		return r
	}
	due := row("tasknote", localDue, "期限のないタスクを最後に並べる", 31, 4*time.Minute)
	due.Lane, due.Proposals, due.Plans = "tasknote", 3, 1
	due.ThreadStates = readmodel.ThreadStateCounts{New: 2, Unreplied: 2}
	limiter := row("api-gw", localLimiter, "ログインの失敗を数える", 88, 2*time.Hour)
	tasknote := okRepo("tasknote", due)
	tasknote.Requests = []readmodel.CrossRequest{{ID: "req_01J00000000000000000000001", ChangeID: localDue, PR: 31, Kind: "reply",
		State: "queued", Title: due.Title, Threads: 2, Origin: readmodel.OriginAuto, CreatedAt: reposNow.Add(-2 * time.Minute),
		UpdatedAt: reposNow.Add(-2 * time.Minute)}}
	opt := reposOpts()
	if auto != nil {
		opt.AutoRequest = func() bool { return *auto }
	}
	opt.Watches = func() []app.Watch {
		return []app.Watch{{Scope: "acme/tasknote", Writer: "agent:mcp:claude-code", Lane: "tasknote",
			Since: reposNow.Add(-12 * time.Second), Until: reposNow.Add(time.Minute)}}
	}
	c := reposModel(t, opt, w, h, regOf("tasknote", "api-gw"), map[string]readmodel.CrossRepo{
		"tasknote": tasknote, "api-gw": okRepo("api-gw", limiter)})
	giveView(c, othersRead{others: readmodel.Others{ReadAt: reposNow.Add(-2 * time.Minute), Viewer: "me"}})
	c.Update(c.readWatches()())
	rpress(c, "d")
	rpress(c, "2")
	return c
}

func TestDashAutoRequest(t *testing.T) {
	t.Parallel()
	on := true
	c := autoModel(t, 120, 34, &on)
	s := crossScreen(c)
	t.Logf("\n%s", s)
	for _, want := range []string{"agent  ◉ 見張り中 claude-code", "自動で頼む: 入", "案     ◆ 返信案 2 ・ 対応案 1"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q", want)
		}
	}
	if strings.Contains(s, "auto_request") {
		t.Error("the hint of the setting is shown though it is on")
	}
	if !strings.Contains(tDashLegend.In(i18n.Ja), watchMark) {
		t.Error("the legend does not name the mark")
	}
	rows := c.dashRows()
	k := c.dashColumns(rows, 100)
	for _, r := range rows {
		got := ansi.Strip(k.line(c, r, reposNow))
		if want := r.Number == 31; strings.Contains(got, "◆3 ◉") != want || strings.Contains(got, watchMark) != want {
			t.Errorf("#%d: %q", r.Number, got)
		}
		if tall := strings.Join(k.tallLines(c, r, reposNow, 100), "\n"); strings.Contains(tall, watchMark) != (r.Number == 31) {
			t.Errorf("#%d on 2 lines: %q", r.Number, tall)
		}
	}
	// Turned off while the dashboard is open: the next reading says so, and how to ask.
	on = false
	c.Update(c.readWatches()())
	s = crossScreen(c)
	t.Logf("\n%s", s)
	flat := strings.Join(strings.Fields(strings.NewReplacer("│", " ").Replace(s)), "")
	if !strings.Contains(s, "自動で頼む: 切") || !strings.Contains(flat, "auto_request") {
		t.Errorf("off is not said")
	}
	// The request made by itself says so in section 4.
	rpress(c, "4")
	s = crossScreen(c)
	t.Logf("\n%s", s)
	if !strings.Contains(s, "◆ 返信案 (自動)") {
		t.Error("section 4 does not say the request was automatic")
	}
}

// Nothing is said of the setting when it is not read, and none of it on another person's.
func TestDashAutoRequestNotRead(t *testing.T) {
	t.Parallel()
	c := autoModel(t, 120, 34, nil)
	if s := crossScreen(c); strings.Contains(s, "自動で頼む") || !strings.Contains(s, "見張り中 claude-code") {
		t.Errorf("screen:\n%s", s)
	}
	r := c.dashRows()[0]
	for name, edit := range map[string]func(r *readmodel.DashRow){
		"to review":   func(r *readmodel.DashRow) { r.Section = readmodel.DashReview },
		"closed":      func(r *readmodel.DashRow) { r.Closed = true },
		"no PR":       func(r *readmodel.DashRow) { r.Number = 0 },
		"not started": func(r *readmodel.DashRow) { r.ChangeID, r.Change = "", nil },
	} {
		x := r
		edit(&x)
		if minePreview(x) {
			t.Errorf("%s: the agent's lines are shown", name)
		}
	}
}

// The columns stay lined up with the mark, in both languages.
func TestDashWatchedColumnsAlign(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, w := range []int{120, 80, 60} {
			c := autoModel(t, w, 24, nil)
			c.lang = l
			rows := c.dashRows()
			k := c.dashColumns(rows, panelInner(w))
			want := cellWidth(k.header(l))
			for _, r := range rows {
				if got := cellWidth(k.line(c, r, reposNow)); got != want {
					t.Errorf("w=%d %v: row %d wide, heading %d", w, l, got, want)
				}
			}
		}
	}
}

// A request yugao made is the setting's words, not the user's nor an agent's answer.
func TestAutoWriterWords(t *testing.T) {
	t.Parallel()
	msg := readmodel.Message{ID: "msg_1", Author: "user:auto", AuthorKind: kindAuto, Kind: "request", Body: "@reply", CreatedAt: reposNow}
	m := diffModel(nil)
	th := readmodel.Thread{ID: "th_1"}
	for name, got := range map[string]string{
		"conversation": strings.Join(m.messageLines(msg, 80), "\n"),
		"comments":     sayWriter(i18n.Ja, msg),
		"thread":       m.sayItem(th, msg, false).block.head,
	} {
		if !strings.Contains(got, "自動 (設定)") || strings.Contains(got, gl().Agent) || strings.Contains(got, "user:auto") {
			t.Errorf("%s: %q", name, got)
		}
	}
	if got := m.lastMove(&th, &msg); got != tAgentAsked.In(i18n.Ja) {
		t.Errorf("last move = %q", got)
	}
	if kindAuto != string(actor.UserAuto.Kind()) {
		t.Error("kindAuto is not actor.KindAuto")
	}
}
