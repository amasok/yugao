package tui

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Section 3 of the dashboard (openspec/changes/local-canvas design-dash.md).

const (
	localDue     = "chg_01J00000000000000000000001"
	localEmpty   = "chg_01J00000000000000000000002"
	localLimiter = "chg_01J00000000000000000000003"
)

// localModel is the dashboard on section 3 with the three changes of the design's picture,
// an agent watching the first one's lane.
func localModel(t *testing.T, w, h int) *CrossModel {
	t.Helper()
	row := func(repo, id, head, title string, ago time.Duration) readmodel.CrossRow {
		r := xrow(repo, id, "user")
		r.Head, r.Title, r.Updated = termsafe.TextOf(head), termsafe.TextOf(title), reposNow.Add(-ago)
		return r
	}
	due := row("tasknote", localDue, "feat/due-date", "期限のないタスクを最後に並べる", 3*time.Minute)
	since := reposNow.Add(-3 * time.Minute)
	due.Lane, due.Proposals, due.Plans, due.Unread, due.Drafts, due.LocalAwaiting = "tasknote", 2, 2, 1, 1, &since
	due.Unresolved, due.ThreadStates = 3, readmodel.ThreadStateCounts{New: 1, Waiting: 2}
	due.UnreadAt = readmodel.DashPlace{Kind: review.PlaceLine, Path: "sort.go", Line: 41}
	due.AwaitingAt = readmodel.DashPlace{Kind: review.PlaceLine, Path: "main.go", Line: 12}
	empty := row("tasknote", localEmpty, "fix/empty-title", "空の題を断る", time.Hour)
	empty.ThreadStates.Resolved = 2
	limiter := row("api-gw", localLimiter, "feat/limiter", "ログインの失敗を数える", 2*time.Hour)
	c := reposModel(t, reposOpts(), w, h, regOf("tasknote", "api-gw"), map[string]readmodel.CrossRepo{
		"tasknote": okRepo("tasknote", empty, due), "api-gw": okRepo("api-gw", limiter)})
	giveView(c, othersRead{others: readmodel.Others{ReadAt: reposNow.Add(-2 * time.Minute), Viewer: "me"}})
	c.watches = []app.Watch{{Scope: "acme/tasknote", Writer: "agent:mcp:claude-code", Lane: "tasknote",
		Since: reposNow.Add(-12 * time.Second), Until: reposNow.Add(time.Minute)}}
	rpress(c, "d")
	rpress(c, "3")
	return c
}

func localLineOf(s, sub string) string {
	for l := range strings.SplitSeq(s, "\n") {
		if strings.Contains(l, sub) {
			return l
		}
	}
	return ""
}

func TestLocalSectionAsDesigned(t *testing.T) {
	t.Parallel()
	c := localModel(t, 120, 30)
	s := crossScreen(c)
	t.Logf("\n%s", s)
	for _, want := range []string{
		"GitHub: 2 分前に読んだ ・ 見張り: tasknote ◉ ・ agent: つながっている (MCP、12 秒前)",
		"並び: 更新の新しい順", "tasknote ・ feat/due-date → main", "PR の前 (あなたの変更) ・ あなたの番",
		"agent  見張り中 claude-code (lane: ", "案     ◆ 受け入れ待ち 2 (対応案)", "未読   ● 1 ・ sort.go:41 の agent の発言",
		"待ち   … 3 分 ・ main.go:12", "下書き ✎ 1", "@a 一言で", "◉見張り中",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q", want)
		}
	}
	for row, want := range map[string]string{"feat/due-date  ": "◉ ◆2 ●1 …3分", "fix/empty-title": "✓ 済み", "feat/limiter": "─"} {
		if l := localLineOf(s, row); !strings.Contains(l, want) {
			t.Errorf("row %s: no %q: %q", row, want, l)
		}
	}
	// Your turn first by s, and one line a row on a high screen too.
	if got := len(dashOrder(c)); got != 3 {
		t.Fatalf("rows = %d", got)
	}
	rpress(c, "s")
	if s := crossScreen(c); !strings.Contains(s, "あなたの番が上") {
		t.Errorf("s does not say its order:\n%s", s)
	}
	// Narrower: no preview, the words of the agent dropped from the heading, GitHub's kept.
	c80 := localModel(t, 80, 24)
	s = crossScreen(c80)
	t.Logf("\n%s", s)
	head := strings.SplitN(s, "\n", 2)[0]
	if !strings.Contains(head, "見張り: tasknote ◉") || strings.Contains(head, "agent:") {
		t.Errorf("heading at 80: %q", head)
	}
	c60 := localModel(t, 60, 24)
	head = strings.SplitN(crossScreen(c60), "\n", 2)[0]
	if !strings.Contains(head, "GitHub: 2 分前に読んだ") || strings.Contains(head, "見張り:") {
		t.Errorf("heading at 60: %q", head)
	}
}

// The columns line up in both languages and both sets of glyphs, no line wider than the
// screen, and the repository goes before the branch.
func TestLocalColumnsAlign(t *testing.T) {
	defer useASCIIGlyphs(false)
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			for _, w := range []int{120, 80, 60, 40} {
				c := localModel(t, w, 24)
				c.lang = l
				rows := c.dashRows()
				rows = append(rows, readmodel.DashRow{Section: readmodel.DashLocal, Kind: readmodel.DashPlanned, Key: "api-gw",
					Repo: "api-gw", Title: "feat/planned", Head: "feat/planned"})
				k := c.localColumns(rows, panelInner(w))
				want := cellWidth(k.header(l))
				if want > panelInner(w) {
					t.Errorf("w=%d %v: the table is %d wide", w, l, want)
				}
				for _, r := range rows {
					if got := cellWidth(k.line(c, r, reposNow)); got != want {
						t.Errorf("w=%d %v ascii=%v: row %d wide, heading %d", w, l, ascii, got, want)
					}
				}
				if k.repo > 0 && k.branch == 0 {
					t.Errorf("w=%d: the branch went before the repository: %+v", w, k)
				}
				if w == 40 {
					if k.repo != 0 || k.branch != 0 {
						t.Errorf("w=40: %+v", k)
					}
					if s := k.line(c, rows[len(rows)-1], reposNow); !strings.Contains(s, "feat/planned") {
						t.Errorf("a planned branch without its name: %q", s)
					}
				}
				for i, line := range strings.Split(crossScreen(c), "\n") {
					if cellWidth(line) > w {
						t.Errorf("w=%d %v ascii=%v: line %d is %d wide", w, l, ascii, i, cellWidth(line))
					}
				}
			}
		}
	}
}

func TestLocalAgentColumn(t *testing.T) {
	t.Parallel()
	c := localModel(t, 120, 30)
	base := func(f func(*readmodel.DashRow)) readmodel.DashRow {
		ch := xrow("tasknote", localEmpty, "user")
		r := readmodel.DashRow{Section: readmodel.DashLocal, Kind: readmodel.DashChange, Key: "tasknote", ChangeID: localEmpty, Change: &ch}
		f(&r)
		return r
	}
	ago := func(d time.Duration) *time.Time { x := reposNow.Add(-d); return &x }
	watched := func(r *readmodel.DashRow) { r.Change.Lane = "tasknote" }
	for _, tc := range []struct {
		name string
		row  readmodel.DashRow
		want string
	}{
		{"no thread", base(func(r *readmodel.DashRow) {}), "─"},
		{"open", base(func(r *readmodel.DashRow) { r.Change.Unresolved, r.States.Resolved = 120, 1 }), "未解決 99+"},
		{"done", base(func(r *readmodel.DashRow) { r.States.Resolved = 1 }), "✓ 済み"},
		{"done, watched", base(func(r *readmodel.DashRow) { r.States.Resolved = 1; watched(r) }), "◉ ✓ 済み"},
		{"proposals", base(func(r *readmodel.DashRow) { r.Proposals, r.Change.Unresolved = 2, 3 }), "◆2"},
		{"words and threads not seen", base(func(r *readmodel.DashRow) { r.Unread, r.AgentThreads = 2, 3 }), "●5"},
		{"99 are counted", base(func(r *readmodel.DashRow) { r.Unread = 99 }), "●99"},
		{"100 are not", base(func(r *readmodel.DashRow) { r.Unread, r.AgentThreads = 99, 1 }), "●99+"},
		{"waiting", base(func(r *readmodel.DashRow) { r.LocalAwaiting = ago(2 * time.Hour) }), "…2時間"},
		// The conversation's own mark (⏳) is not section 3's.
		{"the other sections' wait", base(func(r *readmodel.DashRow) { r.AwaitingSince = ago(time.Hour) }), "─"},
		{"all, watched", base(func(r *readmodel.DashRow) {
			r.Proposals, r.Unread, r.LocalAwaiting = 2, 1, ago(3*time.Minute)
			watched(r)
		}), "◉ ◆2 ●1 …3分"},
		{"too long: the watch goes first", base(func(r *readmodel.DashRow) {
			r.Proposals, r.Unread, r.LocalAwaiting = 100, 100, ago(3*time.Minute)
			watched(r)
		}), "◆99+ ●99+ …3分"},
		{"then the time", base(func(r *readmodel.DashRow) {
			r.Proposals, r.Unread, r.LocalAwaiting = 100, 100, ago(23*time.Hour)
			watched(r)
		}), "◆99+ ●99+ …"},
		{"many", base(func(r *readmodel.DashRow) { r.Many, r.Proposals = true, 1 }), "多数"},
		{"closed", base(func(r *readmodel.DashRow) { r.Closed, r.Proposals = true, 1 }), ""},
		{"planned", readmodel.DashRow{Section: readmodel.DashLocal, Kind: readmodel.DashPlanned, Key: "tasknote"}, "PR 予定"},
	} {
		if got := ansi.Strip(c.agentCol(tc.row, reposNow, 14)); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	cr := c.repos["tasknote"]
	cr.Status = readmodel.CrossNewer
	c.repos["tasknote"] = cr
	if got := c.agentCol(base(func(r *readmodel.DashRow) { r.Proposals = 1; watched(r) }), reposNow, 14); got != "!v" {
		t.Errorf("a store not read: %q", got)
	}
}

// The watch of a row: on now before one that ended, of the change's repository, change and
// lane only.
func TestLocalRowWatch(t *testing.T) {
	t.Parallel()
	c := localModel(t, 120, 30)
	r := c.dashRows()[0]
	w := func(f func(*app.Watch)) app.Watch {
		x := app.Watch{Scope: "acme/tasknote", Writer: "agent:cli", Since: reposNow.Add(-time.Minute), Until: reposNow.Add(time.Minute)}
		f(&x)
		return x
	}
	ended := w(func(x *app.Watch) {
		x.Writer, x.Since, x.Ended = "agent:mcp:late", reposNow.Add(-10*time.Second), reposNow
	})
	c.watches = []app.Watch{ended, w(func(x *app.Watch) {})}
	if got, ok := c.rowWatch(r); !ok || got.Writer != "agent:cli" {
		t.Errorf("on now is not first: %+v %v", got, ok)
	}
	if s := c.agentText(); s != "agent: つながっている (CLI、1 分前)" {
		t.Errorf("agentText = %q", s)
	}
	c.watches = []app.Watch{ended}
	if s := c.agentText(); s != "agent: つながっている (MCP、返事を書いています)" {
		t.Errorf("agentText = %q", s)
	}
	// Ended with nothing given to it: it writes no answer (#260).
	idle := ended
	idle.Idle, idle.Ended = true, reposNow.Add(-5*time.Second)
	c.watches = []app.Watch{idle}
	if s := c.agentText(); s != "agent: 待ちを終えた (MCP、5 秒前)" {
		t.Errorf("agentText = %q", s)
	}
	if s := c.previewWatch(r, reposNow); s != "late (待ちを終えました・5 秒前)" {
		t.Errorf("previewWatch = %q", s)
	}
	// One writing its answer is told before one given nothing, though it began to wait before.
	c.watches = []app.Watch{idle, w(func(x *app.Watch) { x.Ended = reposNow.Add(-20 * time.Second) })}
	if s := c.agentText(); s != "agent: つながっている (CLI、返事を書いています)" {
		t.Errorf("agentText = %q", s)
	}
	if got, ok := c.rowWatch(r); !ok || got.Writer != "agent:cli" {
		t.Errorf("one given nothing is first: %+v %v", got, ok)
	}
	// A store without GitHub's owner/name: the waits have its own scope (#260).
	cr := c.repos[r.Key]
	cr.LocalWatch = app.LocalWatchScope("0123456789ab")
	c.repos[r.Key] = cr
	c.watches = []app.Watch{w(func(x *app.Watch) { x.Scope = ".local/0123456789ab" })}
	if _, ok := c.rowWatch(r); !ok || c.agentText() == "" {
		t.Errorf("a wait on the store's own scope is not the row's (%q)", c.agentText())
	}
	c.watches = []app.Watch{w(func(x *app.Watch) { x.Scope = ".local/ba9876543210" })}
	if _, ok := c.rowWatch(r); ok || c.agentText() != "" {
		t.Errorf("another store's wait is the row's (%q)", c.agentText())
	}
	for name, f := range map[string]func(*app.Watch){
		"another repository": func(x *app.Watch) { x.Scope = "acme/api-gw" },
		"another lane":       func(x *app.Watch) { x.Lane = "other" },
		"another change":     func(x *app.Watch) { x.Change = localEmpty },
		"over":               func(x *app.Watch) { x.Until = reposNow.Add(-time.Second) },
	} {
		c.watches = []app.Watch{w(f)}
		if _, ok := c.rowWatch(r); ok {
			t.Errorf("%s watches the row", name)
		}
	}
	// A writer and a lane of an agent's choosing are cut and made safe.
	c.watches = []app.Watch{w(func(x *app.Watch) { x.Writer = "agent:mcp:\x1b[2J\n" + strings.Repeat("長", 60) })}
	if s := c.render(); strings.Contains(s, "\x1b[2J") {
		t.Error("a control sequence of the writer reached the screen")
	}
}

func TestLocalJumpStopsOnUnread(t *testing.T) {
	t.Parallel()
	c := localModel(t, 120, 30)
	tn := c.repos["tasknote"]
	// The second row has a new word as the other sections count it, no ● here.
	tn.Rows[0].ThreadStates.New = 1
	c.repos["tasknote"] = tn
	api := c.repos["api-gw"]
	api.Rows[0].AgentThreads = 1
	c.repos["api-gw"] = api
	rpress(c, "]")
	rpress(c, "u")
	if r := c.dashRows()[c.dash.cursor(c.dashRows())]; r.ChangeID != localLimiter {
		t.Fatalf("]u stopped on %s", r.Title)
	}
	rpress(c, "]")
	rpress(c, "u")
	if c.status != tLocalNoNew.In(i18n.Ja) {
		t.Errorf("status %q", c.status)
	}
}

func TestLocalPreviewPlaces(t *testing.T) {
	t.Parallel()
	c := localModel(t, 120, 30)
	r := c.dashRows()[0]
	lines := func(w int) string { return ansi.Strip(strings.Join(c.previewAgentLines(r, w, reposNow), "\n")) }
	r.UnreadAt = readmodel.DashPlace{Kind: review.PlaceLine, Path: termsafe.Text("internal/" + strings.Repeat("deep/", 30) + "sort.go"), Line: 41}
	s := lines(43)
	if !strings.Contains(s, "sort.go:41 の agent の発言") {
		t.Errorf("the line of a long path is cut:\n%s", s)
	}
	for l := range strings.SplitSeq(s, "\n") {
		if cellWidth(l) > 43 {
			t.Errorf("%d wide: %q", cellWidth(l), l)
		}
	}
	r.UnreadAt, r.AwaitingAt = readmodel.DashPlace{Kind: review.PlaceWhole}, readmodel.DashPlace{Kind: review.PlaceRequest}
	if s := lines(60); !strings.Contains(s, "● 1 ・ 変更全体") || !strings.Contains(s, "3 分 ・ 頼みごと") {
		t.Errorf("whole and request:\n%s", s)
	}
	// Gone, or another change's: no place.
	r.UnreadAt, r.AwaitingAt = readmodel.DashPlace{}, readmodel.DashPlace{}
	if s := lines(60); strings.Contains(s, "● 1 ・") || strings.Contains(s, "3 分 ・") {
		t.Errorf("a place of nothing:\n%s", s)
	}
	r.Proposals, r.Plans = 3, 1
	if s := lines(60); !strings.Contains(s, "受け入れ待ち 3 (返信案 2 ・ 対応案 1)") {
		t.Errorf("both kinds:\n%s", s)
	}
	// Nothing: the agent's line only.
	r.Proposals, r.Unread, r.LocalAwaiting = 0, 0, nil
	c.watches = nil
	if s := lines(60); s != " agent  見張っている agent はいません" {
		t.Errorf("nothing: %q", s)
	}
}

// The numbers of git come from the change of the row the cursor rested on, read without its
// conversation nor its openspec changes till a tab needs them; a cursor on its way reads
// nothing.
func TestLocalPreviewReadsStat(t *testing.T) {
	t.Parallel()
	c := localModel(t, 120, 30)
	q, ch := fakeFixture()
	ch.ov.ID = localDue
	var opens atomic.Int32
	c.opt.Peek = func(context.Context, string) (Options, func() error, error) {
		opens.Add(1)
		return Options{Review: noWrites{}, Query: q}, func() error { return nil }, nil
	}
	before := strings.Count(crossScreen(c), "\n")
	if s := crossScreen(c); strings.Contains(s, "コミット 1") {
		t.Fatalf("numbers before anything was read:\n%s", s)
	}
	// The cursor passes over the rows: the waits of all but the last are of no use.
	var cmds []tea.Cmd
	for _, k := range []string{"j", "j", "k", "k"} {
		_, cmd := c.Update(keyMsg(k))
		cmds = append(cmds, cmd)
	}
	for _, cmd := range cmds[:3] {
		peekPump(c, cmd, 0)
	}
	if n := opens.Load(); n != 0 || c.peek.m != nil {
		t.Fatalf("a cursor on its way opened %d", n)
	}
	peekPump(c, cmds[3], 0)
	s := crossScreen(c)
	if !strings.Contains(s, "+2 −2 ・ コミット 1 ・ 3 分前") || !strings.Contains(s, "差分 1") {
		t.Fatalf("no numbers:\n%s", s)
	}
	if strings.Count(s, "\n") != before {
		t.Error("the screen's lines moved")
	}
	pm := c.peek.m
	if pm.conv.key != "" || pm.spec.key != "" {
		t.Errorf("read for the overview: conversation %q, openspec %q", pm.conv.key, pm.spec.key)
	}
	peekPress(c, "g", "t")
	if pm.conv.key == "" || pm.spec.key == "" || opens.Load() != 1 {
		t.Errorf("another tab: conversation %q, openspec %q, opened %d", pm.conv.key, pm.spec.key, opens.Load())
	}
}

// The other sections' overview still reads the store only.
func TestOtherOverviewsReadNothing(t *testing.T) {
	t.Parallel()
	c, _, opens := peekDash(t, 120, 40)
	peekPress(c, "k", "j", "2", "1")
	if n := opens.Load(); n != 0 {
		t.Errorf("opened %d", n)
	}
}

// The diff marks a thread an agent started seen once the cursor is on it open, once only;
// folded it does not, nor one of the user's.
func TestDiffSeesAgentThread(t *testing.T) {
	t.Parallel()
	const id = "th_agent"
	setup := func(edit func(*readmodel.Thread)) (*Model, *fakeSeen) {
		q, ch := fakeFixture()
		th := fakeLineThread(id, "a.go", "RIGHT", 3, 3, fakeComment("cm_1", actor.Actor("agent:mcp:claude"), "ここは直した方がよい"))
		ch.ov.Threads = []readmodel.Thread{th}
		m := fakeModel(q, ch)
		// (on what was read: the fake fills in the role and the talk itself)
		of := &m.ov.Threads[0]
		of.Role, of.Unseen, of.Talk = "agent", true, &readmodel.ThreadTalk{State: "open"}
		edit(of)
		seen := &fakeSeen{q: q}
		m.opt.Seen = seen
		return m, seen
	}
	on := func(m *Model) {
		m.dview.build(m)
		for i, r := range m.dview.rows {
			if r.inThread() {
				m.dview.cursor = i
				return
			}
		}
		t.Fatal("no thread in the diff")
	}
	m, seen := setup(func(*readmodel.Thread) {})
	m.dview.cursor = 0
	if m.seeCard() != nil {
		t.Error("seen with the cursor elsewhere")
	}
	on(m)
	m.dview.setOpen(m, id, false)
	if m.seeCard() != nil {
		t.Error("seen folded")
	}
	m.dview.setOpen(m, id, true)
	cmd := m.seeCard()
	if cmd == nil {
		t.Fatal("not seen open")
	}
	cmd()
	if len(seen.seen) != 1 || seen.seen[0] != id {
		t.Errorf("seen = %v", seen.seen)
	}
	m.dview.cursor++
	if m.seeCard() != nil {
		t.Error("written twice")
	}
	for name, edit := range map[string]func(*readmodel.Thread){
		"seen already": func(th *readmodel.Thread) { th.Unseen = false },
		"the user's":   func(th *readmodel.Thread) { th.Role = "you" },
		"no talk":      func(th *readmodel.Thread) { th.Talk = nil },
	} {
		m, _ := setup(edit)
		on(m)
		if m.seeCard() != nil {
			t.Errorf("%s: written", name)
		}
	}
	m, _ = setup(func(*readmodel.Thread) {})
	m.opt.Seen = nil // the dashboard's preview
	on(m)
	if m.seeCard() != nil {
		t.Error("written from the preview")
	}
}
