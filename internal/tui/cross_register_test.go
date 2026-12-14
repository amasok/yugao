package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// fakeRepoReg is the registration screen's RepoRegistrar: what it was asked is kept.
type fakeRepoReg struct {
	mu        sync.Mutex
	searches  []string
	searchErr error
	repos     []readmodel.OwnerRepo
	looks     map[string]app.RepoLook
	plans     map[string]app.RepoGet
	planErr   map[string]error
	written   [][]app.RepoAdd
	found     []string
	fetchErr  error
	fetchPath string
}

func (f *fakeRepoReg) Search(_ context.Context, q string, _ bool) (readmodel.OwnerRepos, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.searches = append(f.searches, q)
	if f.searchErr != nil {
		return readmodel.OwnerRepos{}, f.searchErr
	}
	return readmodel.OwnerRepos{Owner: termsafe.VisibleText(q), Total: len(f.repos), Read: len(f.repos), Repos: f.repos, ReadAt: time.Now()}, nil
}

func (f *fakeRepoReg) Look(_ context.Context, ghs []string) ([]app.RepoLook, error) {
	var out []app.RepoLook
	for _, gh := range ghs {
		l, ok := f.looks[strings.ToLower(gh)]
		if !ok {
			l = app.RepoLook{GitHub: gh, Local: readmodel.LocalMissing}
		}
		out = append(out, l)
	}
	return out, nil
}

func (f *fakeRepoReg) OwnerOf(context.Context, string) string { return "" }
func (f *fakeRepoReg) Unmovable() error                       { return nil }

func (f *fakeRepoReg) RegisterRepos(_ context.Context, adds []app.RepoAdd, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.written = append(f.written, adds)
	return nil
}

func (f *fakeRepoReg) SetFound(_ context.Context, gh, path string, _ bool) error {
	f.found = append(f.found, gh+"="+path)
	return nil
}

func (f *fakeRepoReg) PlanGet(_ context.Context, gh string) (app.RepoGet, error) {
	if err := f.planErr[gh]; err != nil {
		return app.RepoGet{}, err
	}
	if g, ok := f.plans[gh]; ok {
		return g, nil
	}
	return app.RepoGet{GitHub: gh, Dest: "/r/github.com/" + gh, Shown: "~/ghq/github.com/" + gh, Command: "ghq get --no-recursive https://github.com/" + gh, SizeKnown: true, DiskKiB: 12 << 10}, nil
}

func (f *fakeRepoReg) Fetched(_ context.Context, _ app.RepoGet, runErr error) (string, error) {
	if runErr != nil {
		return "", &app.GetFailedError{Code: 128, Err: runErr}
	}
	return f.fetchPath, f.fetchErr
}

// regModel is a cross-repo view with the GitHub tab on f; ran counts ghq get's runs.
func regModel(f *fakeRepoReg, ran *[]string, runErr error) *CrossModel {
	c := NewCross(context.Background(), CrossOptions{Poll: -1, Auto: -1, PlannedPoll: -1, Repos: f,
		RunGet: func(_ context.Context, g app.RepoGet, done func(bool, error) tea.Msg) tea.Cmd {
			*ran = append(*ran, g.GitHub)
			return func() tea.Msg { return done(true, runErr) }
		}})
	c.regOK = true
	return c
}

// drive runs cmd and gives its message (and those of a batch) to c, as long as they are
// the registration's (the view's readings are not run: no app.Cross here).
func drive(c *CrossModel, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	var msg tea.Msg
	func() {
		defer func() { _ = recover() }() // the view's readings (no app.Cross here)
		msg = cmd()
	}()
	switch m := msg.(type) {
	case tea.BatchMsg:
		for _, x := range m {
			drive(c, x)
		}
	case ghOwnerMsg, ghSearchMsg, regLookMsg, regPlanMsg, regWrittenMsg, rowLookMsg, getRanMsg, fetchedMsg:
		_, next := c.Update(m)
		drive(c, next)
	}
}

func typeKeys(c *CrossModel, keys ...string) {
	for _, k := range keys {
		_, cmd := c.Update(keyMsg(k))
		drive(c, cmd)
	}
}

func typeText(c *CrossModel, s string) {
	for _, r := range s {
		_, cmd := c.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		drive(c, cmd)
	}
}

func TestRegisterInputTakesListKeys(t *testing.T) {
	t.Parallel()
	f := &fakeRepoReg{repos: []readmodel.OwnerRepo{{GitHub: termsafe.VisibleText("my-org.g_x/web")}}}
	var ran []string
	c := regModel(f, &ran, nil)
	typeKeys(c, "a")
	if c.ghReg == nil || c.ghReg.list {
		t.Fatal("a did not open the GitHub tab's input")
	}
	typeText(c, "my-org.g_x")
	if got := c.ghReg.input; got != "my-org.g_x" {
		t.Fatalf("input = %q (. - _ g must be characters)", got)
	}
	if len(f.searches) != 0 {
		t.Fatal("GitHub was read before enter")
	}
	// Not an owner: said, not read.
	typeKeys(c, "enter")
	if len(f.searches) != 0 || c.ghReg.list || c.ghReg.err == "" {
		t.Fatalf("a bad owner: searches %v, list %v, err %q", f.searches, c.ghReg.list, c.ghReg.err)
	}
	typeKeys(c, "backspace", "backspace", "backspace", "backspace")
	typeKeys(c, "enter")
	if len(f.searches) != 1 || !c.ghReg.list {
		t.Fatalf("enter: searches %v, list %v", f.searches, c.ghReg.list)
	}
	typeKeys(c, " ", "i")
	if c.ghReg.list || c.ghReg.input != "my-org" {
		t.Fatalf("i: list %v, input %q", c.ghReg.list, c.ghReg.input)
	}
	// Another owner read: what was chosen stays.
	typeKeys(c, "backspace")
	typeText(c, "y")
	typeKeys(c, "enter")
	if len(c.ghReg.chosen) != 1 {
		t.Fatalf("chosen = %v after another owner", c.ghReg.chosen)
	}
	if !strings.Contains(c.render(), "選んだもの 1") {
		t.Fatal("the count of the chosen is not shown")
	}
}

func TestRegisterWithoutGitHubLooksUpTheOneTyped(t *testing.T) {
	t.Parallel()
	f := &fakeRepoReg{searchErr: outbox.ErrNoGH}
	var ran []string
	c := regModel(f, &ran, nil)
	typeKeys(c, "a")
	typeText(c, "acme")
	typeKeys(c, "enter")
	if !c.ghReg.noGitHub || c.ghReg.got != nil {
		t.Fatalf("owner without gh: noGitHub %v got %v", c.ghReg.noGitHub, c.ghReg.got)
	}
	if !strings.Contains(c.render(), "gh auth login") {
		t.Fatal("why GitHub cannot be read is not said")
	}
	typeText(c, "/web")
	typeKeys(c, "enter")
	if c.ghReg.got == nil || len(c.ghReg.got.Repos) != 1 || !strings.Contains(c.render(), "不明") {
		t.Fatalf("owner/name without gh: %+v\n%s", c.ghReg.got, c.render())
	}
}

// chooseMissing reads acme with api (here) and web (not here), and chooses both.
func chooseMissing(t *testing.T, ran *[]string, runErr error, plans map[string]app.RepoGet) (*CrossModel, *fakeRepoReg) {
	t.Helper()
	f := &fakeRepoReg{
		repos: []readmodel.OwnerRepo{{GitHub: termsafe.VisibleText("acme/api")}, {GitHub: termsafe.VisibleText("acme/web")}},
		looks: map[string]app.RepoLook{"acme/api": {GitHub: "acme/api", Local: readmodel.LocalOK,
			Places: []app.RepoPlace{{Path: "/r/github.com/acme/api", Shown: "~/ghq/github.com/acme/api"}}}},
		plans: plans, fetchPath: "/r/github.com/acme/web",
	}
	c := regModel(f, ran, runErr)
	typeKeys(c, "a")
	typeText(c, "acme")
	typeKeys(c, "enter", " ", "j", " ", "enter")
	if c.getAsk == nil {
		t.Fatalf("no confirmation before ghq get:\n%s", c.render())
	}
	return c, f
}

func TestRegisterMissingNoWritesNothing(t *testing.T) {
	t.Parallel()
	var ran []string
	c, f := chooseMissing(t, &ran, nil, nil)
	out := c.render()
	for _, want := range []string{"取ってくる先", "ghq get --no-recursive https://github.com/acme/web", "12.0 MB", "Ctrl-C"} {
		if !strings.Contains(out, want) {
			t.Errorf("the confirmation lacks %q:\n%s", want, out)
		}
	}
	typeKeys(c, "n")
	if len(f.written) != 0 || len(ran) != 0 || c.getAsk != nil {
		t.Fatalf("n: written %v ran %v", f.written, ran)
	}
}

func TestRegisterMissingROnlyRegisters(t *testing.T) {
	t.Parallel()
	var ran []string
	c, f := chooseMissing(t, &ran, nil, nil)
	typeKeys(c, "r")
	if len(f.written) != 1 || len(ran) != 0 {
		t.Fatalf("r: written %v ran %v", f.written, ran)
	}
	adds := f.written[0]
	if len(adds) != 2 || adds[0].Path == "" || adds[1].GitHub != "acme/web" || adds[1].Path != "" {
		t.Fatalf("r wrote %+v", adds)
	}
	if c.ghReg != nil {
		t.Fatal("the screen stayed after registering")
	}
}

func TestRegisterMissingYFetches(t *testing.T) {
	t.Parallel()
	var ran []string
	c, f := chooseMissing(t, &ran, nil, nil)
	typeKeys(c, "y")
	if len(f.written) != 1 || len(ran) != 1 || ran[0] != "acme/web" {
		t.Fatalf("y: written %v ran %v", f.written, ran)
	}
	if !strings.Contains(c.status, "acme/web を取ってきました") || c.opening != "" {
		t.Fatalf("status %q opening %q", c.status, c.opening)
	}
}

func TestRegisterBigAsksAgain(t *testing.T) {
	t.Parallel()
	var ran []string
	big := map[string]app.RepoGet{"acme/web": {GitHub: "acme/web", SizeKnown: true, DiskKiB: 3 << 20, BigConfirmation: true, Command: "ghq get"}}
	c, f := chooseMissing(t, &ran, nil, big)
	typeKeys(c, "y")
	if c.confirm == nil || !strings.Contains(c.confirm.text, "3.0 GB") {
		t.Fatalf("no second confirmation: %+v", c.confirm)
	}
	typeKeys(c, "n")
	if len(f.written) != 0 || len(ran) != 0 {
		t.Fatalf("n on the second: written %v ran %v", f.written, ran)
	}
}

func TestRegisterGetFailsKeepsRegistration(t *testing.T) {
	t.Parallel()
	var ran []string
	c, f := chooseMissing(t, &ran, errors.New("exit status 128"), nil)
	typeKeys(c, "y")
	if len(f.written) != 1 || !c.isErr || !strings.Contains(c.status, "終了コード 128") {
		t.Fatalf("written %v status %q", f.written, c.status)
	}
}

func TestRegisterAlreadyThereIsNotFetched(t *testing.T) {
	t.Parallel()
	var ran []string
	f := &fakeRepoReg{repos: []readmodel.OwnerRepo{{GitHub: termsafe.VisibleText("acme/web")}},
		planErr: map[string]error{"acme/web": errors.New("既に ~/ghq/github.com/acme/web があります")}}
	c := regModel(f, &ran, nil)
	typeKeys(c, "a")
	typeText(c, "acme")
	typeKeys(c, "enter", " ", "enter")
	if !strings.Contains(c.render(), "既に") {
		t.Fatalf("why it cannot be fetched is not shown:\n%s", c.render())
	}
	typeKeys(c, "y")
	if len(f.written) != 0 || len(ran) != 0 || !c.isErr {
		t.Fatalf("y with one not fetchable: written %v ran %v", f.written, ran)
	}
}

func TestCrossNoDataRowAsksBeforeMaking(t *testing.T) {
	t.Parallel()
	for _, yes := range []bool{true, false} {
		made := 0
		c := NewCross(context.Background(), CrossOptions{Poll: -1, Auto: -1, PlannedPoll: -1,
			Create: func(context.Context, string) (Options, func() error, error) {
				made++
				return Options{}, nil, errors.New("stop")
			}})
		c.Update(regMsg{gen: c.gen, reg: app.Registration{Repos: []app.RegisteredRepo{{Key: "/r/api", Name: "api", Path: "/r/api"}}}})
		c.Update(peekMsg{gen: c.gen, name: "/r/api", repo: readmodel.CrossRepo{Key: "/r/api", Name: "api", Status: readmodel.CrossNoData}})
		c.clamp()
		items, _ := c.layout(80)
		var cmd tea.Cmd
		for i, it := range items {
			if it.kind == itemStatus {
				c.cursor = i
				_, cmd = c.Update(keyMsg("enter"))
			}
		}
		if c.confirm == nil || !strings.Contains(c.confirm.text, ".git/yugao") {
			t.Fatalf("no confirmation: %+v", c.confirm)
		}
		k := "n"
		if yes {
			k = "y"
		}
		_, cmd = c.Update(keyMsg(k))
		if cmd != nil {
			if m, ok := cmd().(enteredMsg); ok {
				c.Update(m)
			}
		}
		if (made == 1) != yes {
			t.Fatalf("%s: made %d", k, made)
		}
		c.Close()
	}
}

func TestRegisterScreensFit80x24(t *testing.T) {
	t.Parallel()
	var ran []string
	c, _ := chooseMissing(t, &ran, nil, nil)
	c.width, c.height = 80, 24
	check := func(name string) {
		lines := strings.Split(c.render(), "\n")
		if len(lines) > 24 {
			t.Errorf("%s: %d lines", name, len(lines))
		}
		for _, l := range lines {
			if w := ansi.StringWidth(l); w > 80 {
				t.Errorf("%s: a line of %d columns: %q", name, w, ansi.Strip(l))
			}
		}
	}
	check("confirmation")
	typeKeys(c, "n")
	check("list")
	typeKeys(c, "i")
	check("input")
}
