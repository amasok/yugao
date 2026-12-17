package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// `yugao tui <where>` and --approvals (external-tools design-tui.md 1.2, 1.3).

// startedModel is the view started pointed at s on api and web (acme/api, acme/web), api
// with an open change chg_start000000000000000001 (branch feat/chg_start000000000000000001),
// what the view brings back run; going into a repository is recorded and fails.
func startedModel(t *testing.T, s StartAt) (*CrossModel, *enterLog) {
	t.Helper()
	log := &enterLog{}
	opt := reposOpts()
	opt.Enter, opt.Start = log.enter, s
	// The readings' own commands are not run (the view has no CrossRepos here): the start's
	// is, once the last store was read.
	c := NewCross(context.Background(), opt)
	if s.pointed() && (c.start == nil || *c.start != s) {
		t.Fatalf("start not kept: %+v", c.start)
	}
	pending := c.start
	c.start = nil
	c.width, c.height = 120, 30
	c.Update(regMsg{reg: app.Registration{Repos: regOf("api", "web")}})
	c.Update(peekMsg{name: "api", repo: okRepo("api", xrow("api", "chg_start000000000000000001", "user"))})
	c.Update(peekMsg{name: "web", repo: okRepo("web")})
	c.start = pending
	_, cmd := c.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	runAll(c, cmd)
	return c, log
}

func TestStartOpensChangeByBranch(t *testing.T) {
	t.Parallel()
	for _, s := range []StartAt{
		{Scope: "acme/api", Change: "feat/chg_start000000000000000001", Typed: "acme/api:feat/chg_start000000000000000001"},
		{Scope: "ACME/Api", Change: "chg_start000000000000000001", Typed: "ACME/Api:chg_start000000000000000001"},
	} {
		c, log := startedModel(t, s)
		if got := log.got(); len(got) != 1 || got[0] != "api" {
			t.Fatalf("%s: went into %v, want api", s.Typed, got)
		}
		if c.dash.sec != readmodel.DashLocal || !strings.Contains(dashCurID(c), "chg_start000000000000000001") {
			t.Errorf("%s: the dashboard's place: section %v row %q", s.Typed, c.dash.sec, dashCurID(c))
		}
		// Once only: the readings after it open nothing again.
		_, cmd := c.Update(peekMsg{name: "api", repo: okRepo("api", xrow("api", "chg_start000000000000000001", "user"))})
		runAll(c, cmd)
		if got := log.got(); len(got) != 1 {
			t.Errorf("%s: opened again on reading: %v", s.Typed, got)
		}
	}
}

func TestStartNotFound(t *testing.T) {
	t.Parallel()
	cases := []struct {
		s    StartAt
		want string
	}{
		{StartAt{Scope: "acme/zzz", Change: "x", Typed: "acme/zzz:x"}, "acme/zzz は登録していません"},
		{StartAt{Scope: "acme/api", Change: "add-limiter", Typed: "acme/api:add-limiter"}, "add-limiter という変更がありません (api)"},
	}
	for _, tc := range cases {
		c, log := startedModel(t, tc.s)
		if len(log.got()) != 0 || c.inner != nil {
			t.Errorf("%s: went into %v", tc.s.Typed, log.got())
		}
		if !strings.Contains(crossScreen(c), tc.want) || !c.isErr {
			t.Errorf("%s: no %q:\n%s", tc.s.Typed, tc.want, crossScreen(c))
		}
	}
}

// A store read in part (more open changes than the dashboard reads, or the closed ones cut):
// a change not among those read is not said to be missing.
func TestStartNotAmongRead(t *testing.T) {
	t.Parallel()
	for _, cut := range []func(*readmodel.CrossRepo){
		func(r *readmodel.CrossRepo) { r.More = 3 },
		func(r *readmodel.CrossRepo) {
			for range 20 {
				cl := xrow("api", "chg_closed00000000000000001", "user")
				r.Closed = append(r.Closed, cl)
			}
		},
	} {
		opt := reposOpts()
		log := &enterLog{}
		opt.Enter = log.enter
		c := NewCross(context.Background(), opt)
		c.width, c.height = 120, 30
		api := okRepo("api", xrow("api", "chg_start000000000000000001", "user"))
		cut(&api)
		c.Update(regMsg{reg: app.Registration{Repos: regOf("api")}})
		c.Update(peekMsg{name: "api", repo: api})
		c.start = &StartAt{Scope: "acme/api", Change: "old-one", Typed: "acme/api:old-one"}
		_, cmd := c.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
		runAll(c, cmd)
		if !strings.Contains(c.status, "old-one はダッシュボードの読んだ変更にありません") || len(log.got()) != 0 {
			t.Errorf("status %q, went into %v", c.status, log.got())
		}
	}
}

// A pull request not in a store waits for GitHub's list, and is not found in it.
func TestStartPRWaitsForGitHub(t *testing.T) {
	t.Parallel()
	c, log := startedModel(t, StartAt{Scope: "acme/api", Number: 9999, Typed: "acme/api#9999\x1b[31m"})
	if c.start == nil || c.status != "" {
		t.Fatalf("decided before GitHub was read: %q", c.status)
	}
	_, cmd := c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, Viewer: "me"}})
	runAll(c, cmd)
	if c.start != nil || len(log.got()) != 0 {
		t.Fatalf("start %v, went into %v", c.start, log.got())
	}
	if !strings.Contains(c.status, "acme/api#9999[31m が見つかりません") || strings.Contains(c.status, "\x1b") {
		t.Errorf("status %q", c.status)
	}
}

func TestStartPRGitHubNotRead(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&app.WaitError{RetryAfter: time.Minute}, "GitHub の読みの上限です"},
		{context.DeadlineExceeded, "GitHub を読めませんでした"},
	} {
		c, _ := startedModel(t, StartAt{Scope: "acme/api", Number: 42, Typed: "acme/api#42"})
		_, cmd := c.Update(othersMsg{gen: c.gen, err: tc.err})
		runAll(c, cmd)
		if !strings.Contains(c.status, tc.want) {
			t.Errorf("%v: status %q, want %q", tc.err, c.status, tc.want)
		}
	}
}

// Another person's pull request in GitHub's list: its row's enter, the confirmation; nothing
// is fetched nor gone into by the argument alone.
func TestStartTheirsAsks(t *testing.T) {
	t.Parallel()
	c, log := startedModel(t, StartAt{Scope: "acme/web", Number: 318, Typed: "acme/web#318"})
	_, cmd := c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: []readmodel.OtherPR{
		otherPR("web", 318, "Fix header layout", "direct")}}})
	runAll(c, cmd)
	if len(log.got()) != 0 || c.inner != nil {
		t.Fatalf("went into %v", log.got())
	}
	if s := crossScreen(c); !strings.Contains(s, "チェックアウトしません") {
		t.Errorf("no confirmation:\n%s", s)
	}
	if c.dash.sec != readmodel.DashReview || !strings.Contains(dashCurID(c), "318") {
		t.Errorf("section %v row %q", c.dash.sec, dashCurID(c))
	}
}

func TestStartApprovals(t *testing.T) {
	t.Parallel()
	c, _ := startedModel(t, StartAt{Approvals: true})
	if c.dash.sec != readmodel.DashApprovals {
		t.Errorf("section %v, want 4", c.dash.sec)
	}
}

// H on the overview gone into from the dashboard's row goes back to the dashboard, on the row.
func TestCrossHFromOverviewToDashboard(t *testing.T) {
	t.Parallel()
	c, row := screen2In(t)
	if h := c.inner.navHintOf(true); !strings.Contains(h, "H ← ダッシュボード") {
		t.Errorf("hint %q", h)
	}
	crossPress(c, "H")
	if c.inner != nil {
		t.Fatalf("H did not go back: on %T", c.inner.top())
	}
	if c.page != pageDash || dashCurID(c) != row {
		t.Errorf("page %v row %q, want %q", c.page, dashCurID(c), row)
	}
}
