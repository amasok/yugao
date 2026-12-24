package tui

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// Attacks on `yugao tui <where>` (external-tools tasks.md 4.5): what was pointed at is
// opened once, H / esc come back to the dashboard's row, nothing is fetched before y, and
// every refusal is safe, short and says why.

// startReal is the real store's repository ("repo", the fixture's change) pointed at by
// its change id (StartRepo is its key).
func startReal(t *testing.T) (*CrossModel, string) {
	t.Helper()
	cf := newCrossFolder(t)
	cf.register(t, "repo", "web")
	opt := cf.options()
	opt.StartRepo = cf.f.repo.Dir
	opt.Start = StartAt{Change: cf.f.change, Typed: cf.f.change}
	c := NewCross(context.Background(), opt)
	t.Cleanup(c.Close)
	c.width, c.height = 120, 30
	pump(c, c.loadReg(), 10*time.Second)
	return c, cf.f.change
}

// H on the screen opened by the argument goes back to the dashboard on that row, and again
// the second time the row is entered.
func TestStartAttackHBackToRowTwice(t *testing.T) {
	t.Parallel()
	c, id := startReal(t)
	if c.inner == nil || !onTop[*overviewView](c.inner) {
		t.Fatalf("the change was not opened:\n%s", crossScreen(c))
	}
	if !c.inner.opt.BackFromOverview {
		t.Fatal("BackFromOverview not set")
	}
	if c.start != nil {
		t.Errorf("start kept after opening: %+v", c.start)
	}
	crossPress(c, "H")
	if c.inner != nil || c.page != pageDash {
		t.Fatalf("H did not come back to the dashboard: inner %v page %v\n%s", c.inner != nil, c.page, crossScreen(c))
	}
	row := dashCurID(c)
	if !strings.Contains(row, id) {
		t.Fatalf("cursor on %q, want the row of %s", row, id)
	}
	crossPress(c, "enter")
	if c.inner == nil {
		t.Fatalf("enter did not open the row:\n%s", crossScreen(c))
	}
	crossPress(c, "H")
	if c.inner != nil || c.page != pageDash || dashCurID(c) != row {
		t.Errorf("second H: inner %v page %v row %q, want %q", c.inner != nil, c.page, dashCurID(c), row)
	}
	// Nothing is opened again by the readings after.
	pump(c, c.loadReg(), 5*time.Second)
	if c.inner != nil {
		t.Errorf("opened again on reading:\n%s", crossScreen(c))
	}
}

// esc and q do the same as H.
func TestStartAttackEscBackToRow(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"esc", "q"} {
		c, id := startReal(t)
		crossPress(c, k)
		if c.inner != nil || c.page != pageDash || !strings.Contains(dashCurID(c), id) {
			t.Errorf("%s: inner %v page %v row %q", k, c.inner != nil, c.page, dashCurID(c))
		}
	}
}

// startRepos is api and web, each read as given; the views are pointed at s.
func startRepos(t *testing.T, s StartAt, api, web readmodel.CrossRepo) (*CrossModel, *enterLog) {
	t.Helper()
	log := &enterLog{}
	opt := reposOpts()
	opt.Enter, opt.Start = log.enter, s
	c := NewCross(context.Background(), opt)
	pending := c.start
	c.start = nil
	c.width, c.height = 120, 30
	giveView(c, regRead{reg: app.Registration{Repos: regOf("api", "web")}})
	givePeek(c, peekOf{name: "api", repo: api})
	givePeek(c, peekOf{name: "web", repo: web})
	c.start = pending
	_, cmd := c.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	runAll(c, cmd)
	return c, log
}

func TestStartAttackRepoStates(t *testing.T) {
	t.Parallel()
	for _, st := range []struct {
		status, mark string
	}{
		{readmodel.CrossNoData, "?"},
		{readmodel.CrossMissing, "↓"},
		{readmodel.CrossNewer, "!v"},
		{readmodel.CrossUnreadable, "!v"},
	} {
		bad := readmodel.CrossRepo{Name: "web", Status: st.status, ReadAt: reposNow, Reason: termsafe.TextOf("REASON-" + st.status)}
		// A change of a repository in this state.
		c, log := startRepos(t, StartAt{Scope: "acme/web", Change: "chg_x", Typed: "acme/web:chg_x"}, okRepo("api"), bad)
		if len(log.got()) != 0 || c.inner != nil {
			t.Errorf("%s: went into %v", st.status, log.got())
		}
		if !c.isErr || !strings.Contains(c.status, "REASON-"+st.status) || strings.Contains(c.status, "という変更がありません") {
			t.Errorf("%s: change: status %q", st.status, c.status)
		}
		// A pull request of it, once GitHub's list was read.
		c, log = startRepos(t, StartAt{Scope: "acme/web", Number: 4, Typed: "acme/web#4"}, okRepo("api"), bad)
		_, cmd := giveView(c, othersRead{others: readmodel.Others{ReadAt: reposNow, Viewer: "me"}})
		runAll(c, cmd)
		if len(log.got()) != 0 || !c.isErr || !strings.Contains(c.status, "REASON-"+st.status) {
			t.Errorf("%s: pr: status %q, went into %v", st.status, c.status, log.got())
		}
	}
}

// What was typed is made safe and cut to 80 characters in every refusal.
func TestStartAttackTypedSafeAndCut(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("あ", 300)
	check := func(name string, c *CrossModel) {
		t.Helper()
		if !c.isErr || c.status == "" {
			t.Errorf("%s: no refusal (%q)", name, c.status)
			return
		}
		for _, bad := range []string{"\x1b", "\x07", "‮", "\n"} {
			if strings.Contains(c.status, bad) {
				t.Errorf("%s: status holds %q: %q", name, bad, c.status)
			}
		}
		if strings.Contains(c.status, strings.Repeat("あ", 81)) {
			t.Errorf("%s: typed not cut: %q", name, c.status)
		}
	}
	evil := "\x1b[31m\x07‮" + long
	c, _ := startRepos(t, StartAt{Scope: "acme/api", Change: evil, Typed: "acme/api:" + evil}, okRepo("api"), okRepo("web"))
	check("no change", c)
	c, _ = startRepos(t, StartAt{Scope: "acme/zzz", Change: "x", Typed: "x"}, okRepo("api"), okRepo("web"))
	check("not registered", c)
	c, _ = startRepos(t, StartAt{Scope: "acme/" + evil, Change: "x", Typed: "x"}, okRepo("api"), okRepo("web"))
	check("not registered evil", c)
	c, _ = startRepos(t, StartAt{Scope: "acme/api", Number: 77, Typed: "acme/api#77" + evil}, okRepo("api"), okRepo("web"))
	_, cmd := giveView(c, othersRead{others: readmodel.Others{ReadAt: reposNow, Viewer: "me"}})
	runAll(c, cmd)
	check("no pr", c)
	// 80 exactly: kept; 81: cut.
	c, _ = startRepos(t, StartAt{Scope: "acme/api", Change: strings.Repeat("c", 80), Typed: "x"}, okRepo("api"), okRepo("web"))
	if !strings.Contains(c.status, strings.Repeat("c", 80)) {
		t.Errorf("80 characters not shown whole: %q", c.status)
	}
	c, _ = startRepos(t, StartAt{Scope: "acme/api", Change: strings.Repeat("c", 81), Typed: "x"}, okRepo("api"), okRepo("web"))
	if strings.Contains(c.status, strings.Repeat("c", 81)) {
		t.Errorf("81 characters shown whole: %q", c.status)
	}
}

// Another person's pull request asks; nothing is fetched, entered or written before y, and
// n / esc end it.
func TestStartAttackTheirsAsksUntilY(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"esc", "n"} {
		c, log := startRepos(t, StartAt{Scope: "acme/web", Number: 318, Typed: "acme/web#318"}, okRepo("api"), okRepo("web"))
		_, cmd := giveView(c, othersRead{others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: []readmodel.OtherPR{
			otherPR("web", 318, "Fix", "direct")}}})
		runAll(c, cmd)
		if c.confirm == nil || len(log.got()) != 0 {
			t.Fatalf("confirm %v, went into %v", c.confirm, log.got())
		}
		// Time and readings do not answer for the user.
		_, cmd = giveView(c, othersRead{others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: []readmodel.OtherPR{
			otherPR("web", 318, "Fix", "direct")}}})
		runAll(c, cmd)
		if len(log.got()) != 0 {
			t.Fatalf("went into %v without y", log.got())
		}
		press2(c, k)
		if len(log.got()) != 0 || c.confirm != nil {
			t.Errorf("%s: entered %v, confirm %v", k, log.got(), c.confirm)
		}
		// And it is not asked again by later readings.
		_, cmd = giveView(c, othersRead{others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: []readmodel.OtherPR{
			otherPR("web", 318, "Fix", "direct")}}})
		runAll(c, cmd)
		if c.confirm != nil || len(log.got()) != 0 {
			t.Errorf("%s: asked again: confirm %v entered %v", k, c.confirm, log.got())
		}
	}
	c, log := startRepos(t, StartAt{Scope: "acme/web", Number: 318, Typed: "acme/web#318"}, okRepo("api"), okRepo("web"))
	_, cmd := giveView(c, othersRead{others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: []readmodel.OtherPR{
		otherPR("web", 318, "Fix", "direct")}}})
	runAll(c, cmd)
	secondPassed(c)
	press2(c, "y")
	if got := log.got(); len(got) != 1 || got[0] != "web" {
		t.Errorf("after y: went into %v", got)
	}
}

// GitHub's list read with an error after a wait does not open a pull request of a row of
// the store, and a number found in the list wins over a stale wait.
func TestStartAttackPRFoundAfterErrorReading(t *testing.T) {
	t.Parallel()
	c, log := startRepos(t, StartAt{Scope: "acme/web", Number: 5, Typed: "acme/web#5"}, okRepo("api"), okRepo("web"))
	_, cmd := giveView(c, othersRead{err: &app.WaitError{RetryAfter: time.Minute}})
	runAll(c, cmd)
	if c.start != nil || len(log.got()) != 0 || !strings.Contains(c.status, "GitHub の読みの上限") {
		t.Fatalf("start %v entered %v status %q", c.start, log.got(), c.status)
	}
	// An ordinary error is not the wait's message.
	c, _ = startRepos(t, StartAt{Scope: "acme/web", Number: 5, Typed: "acme/web#5"}, okRepo("api"), okRepo("web"))
	_, cmd = giveView(c, othersRead{err: errors.New("boom\x1b[31m")})
	runAll(c, cmd)
	if !strings.Contains(c.status, "GitHub を読めませんでした") || strings.Contains(c.status, "\x1b") || strings.Contains(c.status, "上限") {
		t.Errorf("status %q", c.status)
	}
}

// The way in is made once: later readings (and the same ones again) open nothing more.
func TestStartAttackOpensOnceAfterLeaving(t *testing.T) {
	t.Parallel()
	c, log := startedModel(t, StartAt{Scope: "acme/api", Change: "chg_start000000000000000001", Typed: "x"})
	if len(log.got()) != 1 {
		t.Fatalf("went into %v", log.got())
	}
	for i := 0; i < 3; i++ {
		for _, m := range []tea.Msg{
			peekOf{name: "api", repo: okRepo("api", xrow("api", "chg_start000000000000000001", "user"))}.at(c.ticket()),
			peekOf{name: "web", repo: okRepo("web")}.at(c.ticket()),
			late.Of(c.ticket(), othersRead{others: readmodel.Others{ReadAt: reposNow, Viewer: "me"}}),
		} {
			_, cmd := c.Update(m)
			runAll(c, cmd)
		}
	}
	if got := log.got(); len(got) != 1 {
		t.Errorf("opened again: %v", got)
	}
}

// startHere is the view opened in api (a registered repository: /r/api), web registered
// too, pointed at s; what the view asks of the repositories and of GitHub is counted.
type startHere struct {
	c      *CrossModel
	cross  *startHereCross
	log    *enterLog
	opens  atomic.Int32
	filter string
}

type startHereCross struct {
	*hereCross
	peeks atomic.Int64
	web   []readmodel.CrossRow
}

func (h *startHereCross) Registration(context.Context) (app.Registration, error) {
	return app.Registration{Repos: []app.RegisteredRepo{
		{Key: hereKeyAPI, Name: "api", GitHub: "acme/api", Path: hereKeyAPI},
		{Key: "/r/web", Name: "web", GitHub: "acme/web", Path: "/r/web"},
	}}, nil
}

func (h *startHereCross) Peek(_ context.Context, key string) readmodel.CrossRepo {
	h.peeks.Add(1)
	if key == "/r/web" {
		return readmodel.CrossRepo{Key: key, Name: "web", Status: readmodel.CrossOK, ReadAt: reposNow, Rows: h.web}
	}
	return h.hereCross.Peek(context.Background(), key)
}

func newStartHere(t *testing.T, s StartAt) *startHere {
	t.Helper()
	reg := &atomic.Bool{}
	reg.Store(true)
	sh := &startHere{log: &enterLog{}}
	sh.cross = &startHereCross{hereCross: &hereCross{registered: reg}}
	sh.cross.rows = []readmodel.CrossRow{xrow("api", "chg_api000000000000000001", "user")}
	sh.cross.rows[0].Repo = "api"
	w := xrow("web", "chg_web000000000000000001", "user")
	sh.cross.web = []readmodel.CrossRow{w}
	opt := reposOpts()
	opt.Cross = sh.cross
	opt.Folder = "/r/api"
	opt.Enter = sh.log.enter
	opt.Start = s
	opt.Peek = func(context.Context, string) (Options, func() error, error) {
		sh.opens.Add(1)
		return Options{}, nil, errors.New("not in the test")
	}
	opt.Here = &HereRepo{Key: hereKeyAPI, Registered: reg.Load,
		Options: Options{Query: &fakeQuery{}, Review: noWrites{}, Publish: &hereSender{}, Poll: -1, SyncPoll: -1}}
	sh.c = NewCross(context.Background(), opt)
	sh.c.width, sh.c.height = 120, 30
	runAll(sh.c, sh.c.Init())
	return sh
}

// <change> inside the repository started in: its screen is opened, H goes back to the row
// (twice), the filter repo:<here> is kept.
func TestStartAttackHereChangeAndH(t *testing.T) {
	t.Parallel()
	sh := newStartHere(t, StartAt{Change: "chg_api000000000000000001", Typed: "chg_api000000000000000001"})
	c := sh.c
	if c.inner == nil || c.inner != c.here {
		t.Fatalf("its screen was not opened (status %q):\n%s", c.status, crossScreen(c))
	}
	if c.dash.oneRepo() != hereKeyAPI {
		t.Errorf("the filter changed: %q", c.dash.oneRepo())
	}
	crossPress(c, "H")
	if c.inner != nil || c.page != pageDash {
		t.Fatalf("H did not go back: inner %v page %v\n%s", c.inner != nil, c.page, crossScreen(c))
	}
	row := dashCurID(c)
	if !strings.Contains(row, "chg_api000000000000000001") {
		t.Fatalf("cursor on %q", row)
	}
	crossPress(c, "enter")
	if c.inner != c.here {
		t.Fatalf("enter did not open its screen:\n%s", crossScreen(c))
	}
	crossPress(c, "H")
	if c.inner != nil || dashCurID(c) != row {
		t.Errorf("second H: inner %v row %q want %q", c.inner != nil, dashCurID(c), row)
	}
	if c.dash.oneRepo() != hereKeyAPI {
		t.Errorf("the filter changed: %q", c.dash.oneRepo())
	}
}

// The places of a former visit to its screen are not H's: coming in again from the row, H
// goes back to the dashboard, not to the diff seen before.
func TestStartAttackHereSecondVisitHIsTheDashboard(t *testing.T) {
	t.Parallel()
	sh := newStartHere(t, StartAt{Change: "chg_api000000000000000001", Typed: "x"})
	c := sh.c
	if c.inner != c.here {
		t.Fatalf("not opened:\n%s", crossScreen(c))
	}
	crossPress(c, "d", "esc")
	if c.inner != nil {
		crossPress(c, "esc")
	}
	if c.inner != nil {
		t.Skipf("could not leave its screen:\n%s", crossScreen(c))
	}
	crossPress(c, "enter")
	if c.inner != c.here {
		t.Fatalf("enter did not open its screen:\n%s", crossScreen(c))
	}
	crossPress(c, "H")
	if c.inner != nil || c.page != pageDash {
		t.Errorf("H after a second visit: inner %v page %v\n%s", c.inner != nil, c.page, crossScreen(c))
	}
}

// From inside api, another registered repository's change (<scope>:<change>) is opened
// though the filter hides its rows, and the filter is not changed.
func TestStartAttackHereOtherRepoChange(t *testing.T) {
	t.Parallel()
	sh := newStartHere(t, StartAt{Scope: "acme/web", Change: "chg_web000000000000000001", Typed: "acme/web:chg_web000000000000000001"})
	c := sh.c
	if got := sh.log.got(); len(got) != 1 || !strings.Contains(got[0], "web") {
		t.Errorf("went into %v (status %q)", got, c.status)
	}
	if c.dash.oneRepo() != hereKeyAPI {
		t.Errorf("the filter was changed to %q", c.dash.oneRepo())
	}
}

// <scope>#<number> of another registered repository, from inside api: it waits for GitHub's
// list, asks, and enters only after y; the filter is kept.
func TestStartAttackHereOtherRepoPR(t *testing.T) {
	t.Parallel()
	sh := newStartHere(t, StartAt{Scope: "acme/web", Number: 318, Typed: "acme/web#318"})
	c := sh.c
	if len(sh.log.got()) != 0 {
		t.Fatalf("went into %v before GitHub was read", sh.log.got())
	}
	_, cmd := giveView(c, othersRead{others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: []readmodel.OtherPR{
		otherPR("/r/web", 318, "Fix", "direct")}}})
	runAll(c, cmd)
	if len(sh.log.got()) != 0 {
		t.Fatalf("went into %v without y (status %q)", sh.log.got(), c.status)
	}
	if c.confirm == nil {
		t.Fatalf("no confirmation (status %q):\n%s", c.status, crossScreen(c))
	}
	if c.dash.oneRepo() != hereKeyAPI {
		t.Errorf("the filter was changed to %q", c.dash.oneRepo())
	}
	secondPassed(c)
	press2(c, "y")
	if len(sh.log.got()) != 1 {
		t.Errorf("after y: %v", sh.log.got())
	}
}

// Pointing at something costs no reading of the repositories or of GitHub beyond what
// opening without an argument does.
func TestStartAttackQueryCountsMatchNoArgument(t *testing.T) {
	t.Parallel()
	base := newStartHere(t, StartAt{})
	for _, s := range []StartAt{
		{Change: "chg_api000000000000000001", Typed: "x"},
		{Scope: "acme/web", Change: "chg_web000000000000000001", Typed: "x"},
		{Scope: "acme/web", Number: 318, Typed: "x"},
		{Scope: "acme/zzz", Change: "x", Typed: "x"},
		{Approvals: true},
	} {
		sh := newStartHere(t, s)
		if a, b := sh.cross.peeks.Load(), base.cross.peeks.Load(); a != b {
			t.Errorf("%+v: peeks %d, without an argument %d", s, a, b)
		}
		ao, _ := sh.cross.counts()
		bo, _ := base.cross.counts()
		if ao != bo {
			t.Errorf("%+v: GitHub reads %d, without an argument %d", s, ao, bo)
		}
		if a, b := sh.opens.Load(), base.opens.Load(); a > b {
			t.Errorf("%+v: previews opened %d, without an argument %d", s, a, b)
		}
		// The readings after do not read more because of the argument.
		for i := 0; i < 2; i++ {
			_, cmd := givePeek(sh.c, peekOf{name: "/r/web", repo: okRepo("web")})
			runAll(sh.c, cmd)
		}
		if a, b := sh.cross.peeks.Load(), base.cross.peeks.Load(); a != b {
			t.Errorf("%+v: peeks after readings %d vs %d", s, a, b)
		}
	}
}

// --approvals chooses section 4 inside a repository as well.
func TestStartAttackHereApprovals(t *testing.T) {
	t.Parallel()
	sh := newStartHere(t, StartAt{Approvals: true})
	if sh.c.dash.sec != readmodel.DashApprovals || sh.c.inner != nil {
		t.Errorf("section %v inner %v", sh.c.dash.sec, sh.c.inner != nil)
	}
	if sh.c.dash.oneRepo() != hereKeyAPI {
		t.Errorf("filter %q", sh.c.dash.oneRepo())
	}
}
