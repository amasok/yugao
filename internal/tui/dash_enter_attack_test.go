package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// The dashboard's enter on a row of a repository in a state (tui-redesign stage 7b.3):
// the confirmations of the state's way in, and the marks of the lo column.

// stateDash is the dashboard of five repositories, each with another person's pull request
// in section 1: ok, nodata, missing, older, newer, broken (not readable).
func stateDash(t *testing.T, opt CrossOptions) *CrossModel {
	t.Helper()
	st := func(name string, s string) readmodel.CrossRepo {
		return readmodel.CrossRepo{Name: name, Status: s, ReadAt: reposNow}
	}
	read := map[string]readmodel.CrossRepo{
		"ok":      okRepo("ok"),
		"nodata":  st("nodata", readmodel.CrossNoData),
		"missing": st("missing", readmodel.CrossMissing),
		"older":   st("older", readmodel.CrossOlder),
		"newer":   st("newer", readmodel.CrossNewer),
		"broken":  st("broken", readmodel.CrossUnreadable),
	}
	c := startModel(t, opt, 140, 30, regOf("ok", "nodata", "missing", "older", "newer", "broken"), read)
	var prs []readmodel.OtherPR
	for i, n := range []string{"ok", "nodata", "missing", "older", "newer", "broken"} {
		prs = append(prs, otherPR(n, 10+i, "pr of "+n, "direct"))
	}
	c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: prs}})
	if c.page != pageDash {
		t.Fatalf("page %v", c.page)
	}
	return c
}

// toDashRepo puts the dashboard's cursor on the row of repository name.
func toDashRepo(t *testing.T, c *CrossModel, name string) {
	t.Helper()
	for i, r := range c.dashRows() {
		if r.Key == name {
			c.dash.sel[c.dash.sec] = r.ID()
			c.dash.live = false
			_ = i
			return
		}
	}
	t.Fatalf("no row of %s:\n%s", name, crossScreen(c))
}

func TestDashEnterAttackMarks(t *testing.T) {
	t.Parallel()
	c := stateDash(t, reposOpts())
	for name, mark := range map[string]string{"nodata": "?", "missing": "↓", "older": "!v", "newer": "!v", "broken": "!v", "ok": ""} {
		var row readmodel.DashRow
		for _, r := range c.dashRows() {
			if r.Key == name {
				row = r
			}
		}
		if row.Key == "" {
			t.Fatalf("no row of %s", name)
		}
		if got := c.dashMark(row); got != mark {
			t.Errorf("%s: mark %q, want %q", name, got, mark)
		}
	}
	s := crossScreen(c)
	for _, want := range []string{"pr of nodata", "?", "↓", "!v"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
}

// enter on a row of a repository of another version or not readable asks as screen 2's
// state row did: it does not open the repository.
func TestDashEnterAttackStateConfirmations(t *testing.T) {
	t.Parallel()
	opt := reposOpts()
	opt.Enter = func(context.Context, string, bool, int) (Options, func() error, error) {
		t.Error("went into a repository in a state")
		return Options{}, nil, context.Canceled
	}
	for _, tc := range []struct{ name, want string }{
		{"newer", "新しい yugao のデータ"},
		{"broken", "broken"},
	} {
		c := stateDash(t, opt)
		toDashRepo(t, c, tc.name)
		press2(c, "enter")
		if c.page != pageDash || c.inner != nil || c.opening != "" {
			t.Errorf("%s: page %v inner %v opening %q", tc.name, c.page, c.inner != nil, c.opening)
		}
		if !strings.Contains(c.status, tc.want) || !c.isErr {
			t.Errorf("%s: status %q (err %v), want %q", tc.name, c.status, c.isErr, tc.want)
		}
	}
	// A store to migrate: its read is started (as screen 2's state row's), nothing opened.
	c := stateDash(t, opt)
	toDashRepo(t, c, "older")
	_, cmd := c.Update(keyMsg("enter"))
	if cmd == nil {
		t.Errorf("older: nothing was started (status %q)", c.status)
	}
	if c.page != pageDash || c.inner != nil || c.opening != "" {
		t.Errorf("older: page %v inner %v opening %q", c.page, c.inner != nil, c.opening)
	}
}

// enter on a row with no data or not here: the row's own way (a confirmation to make or to
// fetch it), not the state row's.
func TestDashEnterAttackNoDataAndMissingAsk(t *testing.T) {
	t.Parallel()
	opt := reposOpts()
	opt.Create = func(context.Context, string) (Options, func() error, error) {
		t.Error("created without being asked")
		return Options{}, nil, context.Canceled
	}
	opt.Enter = func(context.Context, string, bool, int) (Options, func() error, error) {
		t.Error("went in without being asked")
		return Options{}, nil, context.Canceled
	}
	for _, name := range []string{"nodata", "missing"} {
		c := stateDash(t, opt)
		toDashRepo(t, c, name)
		press2(c, "enter")
		if c.confirm == nil && c.status == "" {
			t.Errorf("%s: nothing was asked or said", name)
		}
		if c.inner != nil || c.opening != "" {
			t.Errorf("%s: went in (opening %q)", name, c.opening)
		}
		// esc answers no: still on the dashboard.
		press2(c, "esc")
		if c.page != pageDash || c.confirm != nil {
			t.Errorf("%s: page %v confirm %v", name, c.page, c.confirm != nil)
		}
	}
}

// Moving about the dashboard, R and esc ask nothing of the repositories or GitHub (the
// same queries as the cross-repo view had: none).
func TestDashEnterAttackNoExtraQueries(t *testing.T) {
	t.Parallel()
	cc := &countCross{}
	opt := reposOpts()
	opt.Cross = cc
	c := startModel(t, opt, 100, 30, regOf("api", "web"), map[string]readmodel.CrossRepo{
		"api": okRepo("api", xrow("api", "c1", "user"), xrow("api", "c2", "user")),
	})
	c.Update(othersMsg{others: readmodel.Others{ReadAt: reposNow, PRs: []readmodel.OtherPR{otherPR("api", 41, "Fix parser", "direct")}}})
	press2(c, "j", "k", "G", "home", "1", "2", "3", "h", "l", "s", "p", "a", "z", "?", "esc", "]", "u", "R", "j", "k", "esc", "d", "R", "d")
	if c.page != pageDash {
		t.Fatalf("page %v", c.page)
	}
	if n := cc.n.Load(); n != 0 {
		t.Errorf("%d queries from moving about the dashboard and R", n)
	}
}

// The view started in a repository (Here): the dashboard of it alone, its row's enter into
// its screen, and a for the repository that is not registered.
func TestDashHereAttackOnlyItsRows(t *testing.T) {
	t.Parallel()
	h := newHere(t, true)
	c := h.c
	c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: []readmodel.OtherPR{
		otherPR(hereKeyAPI, 5, "mine here", "direct"),
		otherPR("elsewhere", 6, "not here", "direct"),
	}}})
	if c.page != pageDash || c.dash.oneRepo() != hereKeyAPI {
		t.Fatalf("page %v dash of %q", c.page, c.dash.oneRepo())
	}
	for _, r := range c.dashRows() {
		if r.Key != hereKeyAPI {
			t.Errorf("a row of %q on the dashboard of %q", r.Key, hereKeyAPI)
		}
	}
	s := crossScreen(c)
	if strings.Contains(s, "not here") || !strings.Contains(s, "api だけ") {
		t.Errorf("dashboard:\n%s", s)
	}
	// The registered one: a does not register again, it says where to.
	press2(c, "a")
	h.cross.mu.Lock()
	n := len(h.cross.adds)
	h.cross.mu.Unlock()
	if n != 0 {
		t.Errorf("a registered a registered repository %d times", n)
	}
}

// Not registered: a on the dashboard registers it, once.
func TestDashHereAttackRegisterOnce(t *testing.T) {
	t.Parallel()
	h := newHere(t, false)
	c := h.c
	press2(c, "a", "a")
	h.cross.mu.Lock()
	adds := append([]app.RegisteredRepo(nil), h.cross.adds...)
	h.cross.mu.Unlock()
	if len(adds) != 1 {
		t.Errorf("registered %d times: %+v", len(adds), adds)
	}
	if !c.hereReg {
		t.Errorf("not registered")
	}
}

// In a view not started in a repository a is not a registration: it points to R.
func TestDashAttackAPointsToR(t *testing.T) {
	t.Parallel()
	c := startModel(t, reposOpts(), 100, 30, regOf("api"), nil)
	press2(c, "a")
	if !strings.Contains(c.status, "R") || c.ghReg != nil || c.pick != nil {
		t.Errorf("status %q, registration screen opened: %v", c.status, c.ghReg != nil || c.pick != nil)
	}
}

// R, x, y takes a repository off the registration; the dashboard it comes back to has not
// the repository's rows any more.
type unregCross struct {
	countCross
	gone []string
}

func (u *unregCross) Registration(context.Context) (app.Registration, error) {
	return app.Registration{Repos: regOf("api")}, nil
}

func (u *unregCross) Unregister(_ context.Context, _ actor.Actor, key string) error {
	u.gone = append(u.gone, key)
	return nil
}

func TestDashAttackRUnregisterAndBack(t *testing.T) {
	t.Parallel()
	u := &unregCross{}
	opt := reposOpts()
	opt.Cross = u
	c := startModel(t, opt, 120, 30, regOf("api", "web"), nil)
	c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: []readmodel.OtherPR{
		otherPR("api", 1, "pr of api", "direct"), otherPR("web", 2, "pr of web", "direct"),
	}}})
	press2(c, "R")
	if c.page != pageRepos {
		t.Fatalf("R: page %v", c.page)
	}
	toRow(t, c, "R\x00web")
	press2(c, "x")
	if c.confirm == nil {
		t.Fatalf("x did not ask (status %q)", c.status)
	}
	press2(c, "y")
	if len(u.gone) != 1 || u.gone[0] != "web" {
		t.Fatalf("unregistered %v", u.gone)
	}
	// What was read after it: the registration without it.
	c.Update(regMsg{gen: c.gen, reg: app.Registration{Repos: regOf("api")}})
	if c.page != pageRepos {
		t.Errorf("page %v after x on R", c.page)
	}
	press2(c, "esc")
	if c.page != pageDash {
		t.Fatalf("esc: page %v", c.page)
	}
	// GitHub's list read before still has its pull request (it is read again on g): enter
	// on that row must not panic nor go into the repository that is not registered.
	toDashRepo(t, c, "web")
	press2(c, "enter")
	if c.inner != nil || c.page != pageDash {
		t.Errorf("enter on the unregistered repository's row: inner %v page %v", c.inner != nil, c.page)
	}
}
