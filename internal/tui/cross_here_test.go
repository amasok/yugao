package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// The TUI opened in a repository (openspec/changes/archive/2026-12-15-cross-repo-first design-inrepo.md): its
// screen 2, its own screen run behind it.

const hereKeyAPI = "/r/api"

// hereCross is the view's use cases for these tests: the registration of api alone, what
// was registered, and how often GitHub's lists were read and the own synced.
type hereCross struct {
	CrossRepos
	mu         sync.Mutex
	registered *atomic.Bool
	adds       []app.RegisteredRepo
	others     int
	syncs      int
	rows       []readmodel.CrossRow
}

func (h *hereCross) Registration(context.Context) (app.Registration, error) {
	return app.Registration{Repos: []app.RegisteredRepo{{Key: hereKeyAPI, Name: "api", GitHub: "acme/api", Path: hereKeyAPI}}}, nil
}

func (h *hereCross) Register(_ context.Context, _ actor.Actor, repos []app.RegisteredRepo) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.adds = append(h.adds, repos...)
	h.registered.Store(true)
	return nil
}

func (h *hereCross) Peek(context.Context, string) readmodel.CrossRepo {
	h.mu.Lock()
	defer h.mu.Unlock()
	return readmodel.CrossRepo{Key: hereKeyAPI, Name: "api", Status: readmodel.CrossOK, ReadAt: reposNow, Rows: h.rows}
}

func (h *hereCross) Others(context.Context) (readmodel.Others, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.others++
	return readmodel.Others{ReadAt: reposNow}, nil
}

func (h *hereCross) OthersTryOrg(ctx context.Context) (readmodel.Others, error) { return h.Others(ctx) }

func (h *hereCross) SyncOwn(context.Context, actor.Actor, bool) (readmodel.CrossSync, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.syncs++
	return readmodel.CrossSync{}, nil
}

func (h *hereCross) SyncNotes() []readmodel.CrossSyncNote { return nil }
func (h *hereCross) SyncProgress() (int, int)             { return 0, 0 }

func (h *hereCross) counts() (others, syncs int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.others, h.syncs
}

// hereSender is the screen's outbox: one pull request made on its first sending.
type hereSender struct {
	Publisher
	sends atomic.Int32
	preps atomic.Int32 // the confirmations of the replies prepared (S)
}

func (p *hereSender) PrepareRespond(context.Context, actor.Actor, string, bool) (readmodel.RespondPreview, error) {
	p.preps.Add(1)
	return readmodel.RespondPreview{}, errors.New("not prepared here")
}

func (p *hereSender) Send(context.Context) (readmodel.SendResult, error) {
	if p.sends.Add(1) == 1 {
		return readmodel.SendResult{PRNumber: 7, PRURL: "https://github.com/acme/api/pull/7"}, nil
	}
	return readmodel.SendResult{}, nil
}

type hereView struct {
	c     *CrossModel
	cross *hereCross
	send  *hereSender
	reg   *atomic.Bool
	q     *fakeQuery
}

// newHere is the view opened in api, registered or not, run up to what its opening reads.
func newHere(t *testing.T, registered bool) *hereView {
	t.Helper()
	reg := &atomic.Bool{}
	reg.Store(registered)
	h := &hereView{cross: &hereCross{registered: reg}, send: &hereSender{}, reg: reg, q: &fakeQuery{}}
	opt := reposOpts()
	opt.Cross = h.cross
	opt.Folder = "/r/api/.worktrees/feat-x"
	opt.Enter = func(context.Context, string, bool, int) (Options, func() error, error) {
		t.Error("went in by the registration's path")
		return Options{}, nil, context.Canceled
	}
	opt.Here = &HereRepo{Key: hereKeyAPI, Registered: reg.Load,
		Options: Options{Query: h.q, Review: noWrites{}, Publish: h.send, Poll: -1, SyncPoll: -1}}
	h.c = NewCross(context.Background(), opt)
	h.c.width, h.c.height = 100, 30
	runAll(h.c, h.c.Init())
	return h
}

func TestHereOpensOnItsDashboardAndSendsBehind(t *testing.T) {
	t.Parallel()
	h := newHere(t, false)
	c := h.c
	if c.page != pageDash || c.dash.oneRepo() != hereKeyAPI || c.inner != nil {
		t.Fatalf("page %v dash of %q, inner %v", c.page, c.dash.oneRepo(), c.inner != nil)
	}
	// The outbox of its screen was sent without going in, and said on top of the dashboard.
	if n := h.send.sends.Load(); n != 1 {
		t.Errorf("sent %d times", n)
	}
	s := c.render()
	if !strings.Contains(s, "PR #7 を作りました") || !strings.Contains(s, tHereUnregistered.In(c.lang)) || !strings.Contains(s, "api だけ") {
		t.Errorf("dashboard:\n%s", s)
	}
	if lines := strings.Split(s, "\n"); len(lines) != c.height {
		t.Errorf("%d lines for %d", len(lines), c.height)
	}
	// Screen 2 (opened by hand: it is not opened any more) says the same.
	c.toPage(pageRepo, hereKeyAPI)
	s = c.render()
	if !strings.Contains(s, "PR #7 を作りました") || !strings.Contains(s, tHereUnregistered.In(c.lang)) {
		t.Errorf("screen 2:\n%s", s)
	}
}

// The dashboard of the repository started in, not registered: esc stays, a registers.
func TestHereDashKeysNotRegistered(t *testing.T) {
	t.Parallel()
	h := newHere(t, false)
	c := h.c
	press2(c, "esc")
	if c.page != pageDash || c.dash.oneRepo() != hereKeyAPI {
		t.Fatalf("esc went to %v (dash of %q)", c.page, c.dash.oneRepo())
	}
	press2(c, "a")
	h.cross.mu.Lock()
	adds := append([]app.RegisteredRepo(nil), h.cross.adds...)
	h.cross.mu.Unlock()
	if len(adds) != 1 || adds[0].Path != hereKeyAPI || adds[0].GitHub != "acme/api" {
		t.Fatalf("registered %+v", adds)
	}
	if !c.hereReg || strings.Contains(c.render(), tHereUnregistered.In(c.lang)) {
		t.Errorf("still not registered:\n%s", c.render())
	}
	press2(c, "esc")
	if c.page != pageDash {
		t.Errorf("esc went to %v", c.page)
	}
}

// On the dashboard of the repository started in, a row of it is gone into by its own
// screen, and esc on that screen comes back to the dashboard.
func TestHereDashEnterUsesItsScreen(t *testing.T) {
	t.Parallel()
	h := newHere(t, true)
	c := h.c
	h.q.changes = append(h.q.changes, &fakeChange{ov: readmodel.Overview{ID: "c1", Title: "題"}})
	c.Update(peekMsg{gen: c.gen, name: hereKeyAPI, repo: readmodel.CrossRepo{Key: hereKeyAPI, Name: "api", Status: readmodel.CrossOK, ReadAt: reposNow,
		Rows: []readmodel.CrossRow{{Key: hereKeyAPI, Repo: "api", ChangeID: "c1", Title: "題", State: "draft", Updated: reposNow}}}})
	press2(c, "3")
	if len(c.dashRows()) != 1 {
		t.Fatalf("rows %v:\n%s", dashOrder(c), crossScreen(c))
	}
	press2(c, "enter")
	if c.inner != c.here {
		t.Fatalf("went into %p, not its screen %p (status %q)", c.inner, c.here, c.status)
	}
	if !onTop[*overviewView](c.here) || !c.here.opt.BackFromOverview {
		t.Errorf("top %T, back %v", c.here.top(), c.here.opt.BackFromOverview)
	}
	press2(c, "esc")
	if c.inner != nil || c.page != pageDash || c.dash.oneRepo() != hereKeyAPI || len(c.here.stack) != 1 || c.here.ctx.Err() != nil {
		t.Fatalf("back: inner %v, page %v, stack %d, ctx %v", c.inner != nil, c.page, len(c.here.stack), c.here.ctx.Err())
	}
}

func TestHereKeysNotRegistered(t *testing.T) {
	t.Parallel()
	h := newHere(t, false)
	c := h.c
	// Screen 2 of it (opened by hand) keeps its keys while it is not registered.
	c.toPage(pageRepo, hereKeyAPI)
	press2(c, "esc")
	if c.page != pageRepo {
		t.Fatalf("esc went to %v", c.page)
	}
	press2(c, "x")
	if c.status != tHereNotRegistered.In(c.lang) || !c.isErr {
		t.Errorf("x: %q", c.status)
	}
	press2(c, "a")
	h.cross.mu.Lock()
	adds := append([]app.RegisteredRepo(nil), h.cross.adds...)
	h.cross.mu.Unlock()
	if len(adds) != 1 || adds[0].Path != hereKeyAPI || adds[0].GitHub != "acme/api" {
		t.Fatalf("registered %+v", adds)
	}
	if !c.hereReg || strings.Contains(c.render(), tHereUnregistered.In(c.lang)) {
		t.Errorf("still not registered:\n%s", c.render())
	}
	// Registered: esc goes up to screen 1.
	press2(c, "esc")
	if c.page != pageRepos {
		t.Errorf("esc went to %v", c.page)
	}
}

func TestHereEnterUsesItsScreen(t *testing.T) {
	t.Parallel()
	h := newHere(t, true)
	c := h.c
	h.q.changes = append(h.q.changes, &fakeChange{ov: readmodel.Overview{ID: "c1", Title: "題"}})
	c.Update(peekMsg{gen: c.gen, name: hereKeyAPI, repo: readmodel.CrossRepo{Key: hereKeyAPI, Name: "api", Status: readmodel.CrossOK, ReadAt: reposNow,
		Rows: []readmodel.CrossRow{{Key: hereKeyAPI, Repo: "api", ChangeID: "c1", Title: "題", State: "draft"}}}})
	c.toPage(pageRepo, hereKeyAPI)
	toRow(t, c, "c\x00")
	press2(c, "enter")
	if c.inner != c.here {
		t.Fatalf("went into %p, not its screen %p", c.inner, c.here)
	}
	if !onTop[*overviewView](c.here) || !c.here.opt.BackFromOverview || !strings.HasPrefix(c.here.opt.Crumb, "feat-x") {
		t.Errorf("top %T, back %v, crumb %q", c.here.top(), c.here.opt.BackFromOverview, c.here.opt.Crumb)
	}
	press2(c, "esc")
	if c.inner != nil || c.page != pageRepo || len(c.here.stack) != 1 || c.here.ctx.Err() != nil {
		t.Fatalf("back: inner %v, page %v, stack %d, ctx %v", c.inner != nil, c.page, len(c.here.stack), c.here.ctx.Err())
	}
	// Into the list of all the changes, and back; the screen is the same one.
	items, _ := c.layout(max(c.width, 20))
	for i, it := range items {
		if it.kind == itemAll {
			c.cursor = i
		}
	}
	press2(c, "enter")
	if c.inner != c.here || !onTop[*listView](c.here) {
		t.Fatalf("all: inner %v", c.inner == c.here)
	}
	press2(c, "esc")
	if c.inner != nil {
		t.Errorf("esc on its list stayed in")
	}
}

func TestHereReadsGitHubOnOpeningAndGOnly(t *testing.T) {
	t.Parallel()
	h := newHere(t, true)
	c := h.c
	before, syncs := h.cross.counts()
	_, cmd := c.Update(crossAutoMsg{})
	runAll(c, cmd)
	if others, s := h.cross.counts(); others != before || s != syncs+1 {
		t.Errorf("the 5 minutes read others %d → %d, synced %d → %d", before, others, syncs, s)
	}
	press2(c, "g")
	if others, _ := h.cross.counts(); others != before+1 {
		t.Errorf("g read others %d → %d", before, others)
	}
	// Refused within the gap on opening: when it may be read is said all the same.
	c.Update(othersMsg{gen: c.gen, err: &app.WaitError{RetryAfter: 30 * time.Second}})
	if !strings.Contains(c.status, "30 秒後に g で読めます") {
		t.Errorf("status %q", c.status)
	}
}

// Screen 1 (R) of the view opened in a registered repository says the others' pull
// requests are of it alone.
func TestHereScreen1Note(t *testing.T) {
	t.Parallel()
	h := newHereAttack(t, true, -1, nil)
	c := h.c
	press2(c, "R")
	if c.page != pageRepos {
		t.Fatalf("R: page %v", c.page)
	}
	if s := c.render(); !strings.Contains(s, "開いたリポジトリの分だけ") {
		t.Errorf("screen 1 without the note:\n%s", s)
	}
	press2(c, "esc")
	if c.page != pageDash || c.dash.oneRepo() != hereKeyAPI {
		t.Fatalf("esc: page %v dash of %q", c.page, c.dash.oneRepo())
	}
	if s := c.render(); strings.Contains(s, "開いたリポジトリの分だけ") {
		t.Errorf("the dashboard of it with screen 1's note:\n%s", s)
	}
}

// x on its row on R leaves the repository read by the temporary entry alone, on the
// dashboard of it (screen 2 is not opened any more; not R with the other registered
// repositories gone either).
func TestHereScreen1UnregisterLeavesItsDashboard(t *testing.T) {
	t.Parallel()
	h := newHereAttack(t, true, -1, nil)
	c := h.c
	press2(c, "R", "x", "y")
	if h.cross.unregisters.Load() != 1 {
		t.Fatalf("unregistered %d times (status %q)", h.cross.unregisters.Load(), c.status)
	}
	if c.hereReg {
		t.Errorf("still registered")
	}
	if c.page == pageRepo || c.page == pageAll {
		t.Errorf("x on its row on R opened page %v, which is not opened any more", c.page)
	}
	press2(c, "esc")
	if c.page != pageDash || c.dash.oneRepo() != hereKeyAPI {
		t.Errorf("esc: page %v dash of %q", c.page, c.dash.oneRepo())
	}
	if !strings.Contains(c.render(), tHereUnregistered.In(c.lang)) {
		t.Errorf("not said that it is not registered:\n%s", c.render())
	}
}
