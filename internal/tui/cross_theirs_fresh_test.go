package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// Another person's pull request of a repository with no store, or not here
// (cross-repo-first stage 3c, design.md 7 の 5): the confirmation says the data is made,
// y makes it (CrossOptions.Create) and starts the pull request, n makes nothing.

type freshCalls struct {
	mu      sync.Mutex
	created []string
	entered []string
	err     error // what Create gives
}

func (f *freshCalls) create(_ context.Context, name string) (Options, func() error, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.created = append(f.created, name)
	if f.err != nil {
		return Options{}, nil, f.err
	}
	return Options{Poll: -1, SyncPoll: -1}, nil, nil
}

func (f *freshCalls) enter(_ context.Context, name string, _ bool, _ int) (Options, func() error, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.entered = append(f.entered, name)
	return Options{Poll: -1, SyncPoll: -1}, nil, nil
}

func freshModel(t *testing.T, status string, bare bool) (*CrossModel, *freshCalls) {
	t.Helper()
	f := &freshCalls{}
	c := newCrossAll(context.Background(), CrossOptions{Poll: -1, Auto: -1, PlannedPoll: -1,
		Create: f.create, Enter: f.enter})
	t.Cleanup(c.Close)
	c.reg.Repos = []app.RegisteredRepo{{Key: "web", Name: "web", GitHub: "octo/web"}}
	c.repos["web"] = readmodel.CrossRepo{Key: "web", Name: "web", Status: status, Bare: bare}
	return c, f
}

func TestCrossTheirsNoDataAsksAndMakes(t *testing.T) {
	t.Parallel()
	c, f := freshModel(t, readmodel.CrossNoData, false)
	if cmd := c.enterItem(otherRow("web", 34, "octocat", "Fix parser")); cmd != nil {
		t.Fatal("enter did something before y")
	}
	if c.confirm == nil || !strings.Contains(c.confirm.text, "データを作ります") || !strings.Contains(c.confirm.text, ".git/yugao") {
		t.Fatalf("confirmation = %+v", c.confirm)
	}
	_, cmd := c.Update(keyMsg("y"))
	msg := runTheirsCmd(cmd)
	em, ok := enteredOf(msg)
	if !ok {
		t.Fatal("y did not go in")
	}
	if !em.req.fresh || em.req.pr != 34 || em.req.expect != "octo/web" || em.req.name != "web" {
		t.Fatalf("req = %+v", em.req)
	}
	if len(f.created) != 1 || len(f.entered) != 0 {
		t.Fatalf("created %v entered %v", f.created, f.entered)
	}
	c.Update(msg)
	if c.inner == nil {
		t.Fatalf("not gone in (status %q)", c.status)
	}
}

func TestCrossTheirsNoDataNMakesNothing(t *testing.T) {
	t.Parallel()
	c, f := freshModel(t, readmodel.CrossNoData, false)
	c.enterItem(otherRow("web", 34, "octocat", "Fix parser"))
	_, cmd := c.Update(keyMsg("n"))
	if cmd != nil || c.confirm != nil || c.opening != "" {
		t.Fatalf("n: cmd %v confirm %v opening %q", cmd != nil, c.confirm, c.opening)
	}
	if len(f.created) != 0 || len(f.entered) != 0 {
		t.Fatalf("created %v entered %v", f.created, f.entered)
	}
}

// The store made by someone else between the confirmation and y: Create refuses (it makes
// nothing), and the view says why, not going in.
func TestCrossTheirsNoDataStoreMadeMeanwhile(t *testing.T) {
	t.Parallel()
	c, f := freshModel(t, readmodel.CrossNoData, false)
	f.err = errors.New("web には既に yugao のデータがあります")
	c.enterItem(otherRow("web", 34, "octocat", "Fix parser"))
	_, cmd := c.Update(keyMsg("y"))
	msg := runTheirsCmd(cmd)
	if _, ok := msg.(enteredMsg); !ok {
		t.Fatal("y did not try")
	}
	c.Update(msg)
	if c.inner != nil || !c.isErr || !strings.Contains(c.status, "既に") {
		t.Fatalf("inner %v status %q", c.inner != nil, c.status)
	}
	if len(f.entered) != 0 {
		t.Fatalf("entered %v", f.entered)
	}
}

// The store kept after the head failed to be fetched: the next enter asks without making
// data, and goes in by Enter to fetch it again.
func TestCrossTheirsAfterFailedHeadStartsAgain(t *testing.T) {
	t.Parallel()
	c, f := freshModel(t, readmodel.CrossOK, false)
	c.enterItem(otherRow("web", 34, "octocat", "Fix parser"))
	if c.confirm == nil || strings.Contains(c.confirm.text, "データを作ります") {
		t.Fatalf("confirmation = %+v", c.confirm)
	}
	_, cmd := c.Update(keyMsg("y"))
	em, ok := enteredOf(runTheirsCmd(cmd))
	if !ok || em.req.fresh || em.req.pr != 34 {
		t.Fatalf("msg = %#v", em)
	}
	if len(f.created) != 0 || len(f.entered) != 1 {
		t.Fatalf("created %v entered %v", f.created, f.entered)
	}
}

// Without Create, no data is offered to be made.
func TestCrossTheirsNoDataWithoutCreate(t *testing.T) {
	t.Parallel()
	c, _ := freshModel(t, readmodel.CrossNoData, false)
	c.opt.Create = nil
	c.enterItem(otherRow("web", 34, "octocat", "Fix parser"))
	if c.confirm == nil || strings.Contains(c.confirm.text, "データを作ります") {
		t.Fatalf("confirmation = %+v", c.confirm)
	}
}

// A bare repository's data is asked of the worktree chosen (wtChosen), not here.
func TestCrossTheirsNoDataBareNotFresh(t *testing.T) {
	t.Parallel()
	c, _ := freshModel(t, readmodel.CrossNoData, true)
	c.enterItem(otherRow("web", 34, "octocat", "Fix parser"))
	if c.confirm == nil || strings.Contains(c.confirm.text, "データを作ります") {
		t.Fatalf("confirmation = %+v", c.confirm)
	}
}

// Not here: fetched after y, then the data's confirmation, then made and started.
func TestCrossTheirsMissingFetchesThenAsks(t *testing.T) {
	t.Parallel()
	var ran []string
	f := &fakeRepoReg{fetchPath: "/r/github.com/acme/web"}
	c := missingModel(f, &ran, readmodel.CrossRepo{Key: "/r/github.com/acme/web", Name: "web", Status: readmodel.CrossNoData})
	calls := &freshCalls{}
	c.opt.Create, c.opt.Enter = calls.create, calls.enter
	c.reg.Repos[0].GitHub = "acme/web"
	drive(c, c.enterItem(otherRow("acme/web", 34, "octocat", "Fix parser")))
	if c.getAsk == nil || c.getAsk.follow == nil {
		t.Fatalf("no fetch confirmation (status %q, confirm %+v)", c.status, c.confirm)
	}
	fl := c.getAsk.follow
	if fl.pr != 34 || fl.expect != "acme/web" || fl.mine != nil || !strings.Contains(fl.label, "#34") {
		t.Fatalf("follow = %+v", fl)
	}
	c.gotFetchPeek(fetchPeekMsg{key: "/r/github.com/acme/web", repo: readmodel.CrossRepo{Name: "web", Status: readmodel.CrossNoData}, follow: fl})
	if c.confirm == nil || !strings.Contains(c.confirm.text, "データを作ります") {
		t.Fatalf("no data confirmation after fetching: %+v", c.confirm)
	}
	em, ok := enteredOf(runTheirsCmd(c.confirm.yes()))
	if !ok || !em.req.fresh || em.req.pr != 34 || em.req.expect != "acme/web" || em.req.name != "/r/github.com/acme/web" {
		t.Fatalf("msg = %#v", em)
	}
	if len(calls.created) != 1 || len(calls.entered) != 0 {
		t.Fatalf("created %v entered %v", calls.created, calls.entered)
	}
}

// A bare repository fetched: the start is asked first (n does nothing), then the pull
// request follows the worktree's choice.
func TestCrossTheirsMissingBareFollowsWorktree(t *testing.T) {
	t.Parallel()
	c, _ := freshModel(t, readmodel.CrossMissing, false)
	var asked string
	c.opt.Worktrees = func(_ context.Context, name string) (readmodel.RepoWorktrees, error) {
		asked = name
		return readmodel.RepoWorktrees{}, nil
	}
	peek := fetchPeekMsg{key: "/r/web", repo: readmodel.CrossRepo{Name: "web", Status: readmodel.CrossNoData, Bare: true},
		follow: &fetchFollow{pr: 34, label: "PR #34", expect: "octo/web"}}
	if cmd := c.gotFetchPeek(peek); cmd != nil {
		t.Fatal("went on before the start was asked")
	}
	if c.confirm == nil || !strings.Contains(c.confirm.text, "PR #34 のレビューを始めます") {
		t.Fatalf("confirmation = %+v", c.confirm)
	}
	if _, cmd := c.Update(keyMsg("n")); cmd != nil || asked != "" {
		t.Fatalf("n went on (asked %q)", asked)
	}
	c.gotFetchPeek(peek)
	_, cmd := c.Update(keyMsg("y"))
	msg, ok := runTheirsCmd(cmd).(wtListMsg)
	if !ok || asked != "/r/web" {
		t.Fatalf("msg %#v asked %q", msg, asked)
	}
	if r := msg.follow.req; r.pr != 34 || r.expect != "octo/web" || r.label != "PR #34" {
		t.Fatalf("follow = %+v", msg.follow)
	}
}
