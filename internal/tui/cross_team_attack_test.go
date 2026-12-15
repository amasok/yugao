package tui

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/wire"
)

// Attacks on organization team reading in TUI (openspec/changes/archive/2026-12-10-cross-organize/design-read.md 4・7 章).

type tuiMoveClock struct{ now time.Time }

func (c *tuiMoveClock) Now() time.Time { return c.now }

type tuiRecordOthers struct {
	withOrg    []bool
	orgRefused bool
	teamsKnown bool
}

func (o *tuiRecordOthers) Read(_ context.Context, _ []string, withOrg bool) (review.OthersRead, review.GitHubRate, error) {
	o.withOrg = append(o.withOrg, withOrg)
	return review.OthersRead{
		OrgRefused: withOrg && o.orgRefused,
		TeamsKnown: o.teamsKnown,
		PRs: []review.OtherPR{{
			Repo:       "acme/api",
			Number:     1,
			Title:      "PR",
			Author:     "alice",
			Ask:        review.AskDirect,
			TeamsKnown: o.teamsKnown,
		}},
	}, review.GitHubRate{}, nil
}

type tuiFixedFolders struct{ repos []app.RegisteredRepo }

func (f tuiFixedFolders) Load(context.Context) (app.Registration, error) {
	return app.Registration{Repos: f.repos}, nil
}
func (tuiFixedFolders) Scan(context.Context) (app.Candidates, error)    { return app.Candidates{}, nil }
func (tuiFixedFolders) Add(context.Context, []app.RegisteredRepo) error { return nil }
func (tuiFixedFolders) Remove(context.Context, string) error            { return nil }
func (tuiFixedFolders) SetWorktrees(context.Context, string) error      { return nil }
func (tuiFixedFolders) Worktrees(context.Context, string, []string) (app.Worktrees, error) {
	return app.Worktrees{}, nil
}

type tuiEmptyPeeker struct{}

func (tuiEmptyPeeker) Peek(_ context.Context, name string) (readmodel.CrossRepo, error) {
	return readmodel.CrossRepo{Name: name, Status: readmodel.CrossNoData}, nil
}

// TUI omits org on automatic (5-minute) readings after a refusal, and tries org again on g.
func TestAttackCrossTUIOrgAutoSkipsAndGTries(t *testing.T) {
	t.Parallel()
	clock := &tuiMoveClock{now: time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)}
	others := &tuiRecordOthers{orgRefused: true}
	cross := app.NewCross(tuiFixedFolders{repos: []app.RegisteredRepo{{Name: "api", GitHub: "acme/api"}}},
		tuiEmptyPeeker{}, others, nil, clock)

	m := newCrossAll(context.Background(), CrossOptions{Cross: cross, Folder: t.TempDir(), Auto: -1, Poll: -1, PlannedPoll: -1})
	t.Cleanup(m.Close)

	// 1st automatic read: asks org, gets refused.
	pump(m, m.readOthers(false), 2*time.Second)

	// 5 minutes later (auto tick): must NOT ask org.
	clock.now = clock.now.Add(5 * time.Minute)
	_, cmd := m.Update(crossAutoMsg{})
	pump(m, cmd, 2*time.Second)

	// User presses g: must try org again.
	clock.now = clock.now.Add(5 * time.Minute)
	_, cmd = m.Update(keyMsg("g"))
	pump(m, cmd, 2*time.Second)

	// Permission granted; pressing g resets the in-memory refusal so the next auto read asks org.
	others.orgRefused = false
	others.teamsKnown = true
	clock.now = clock.now.Add(5 * time.Minute)
	_, cmd = m.Update(keyMsg("g"))
	pump(m, cmd, 2*time.Second)

	clock.now = clock.now.Add(5 * time.Minute)
	_, cmd = m.Update(crossAutoMsg{})
	pump(m, cmd, 2*time.Second)

	want := []bool{true, false, true, true, true}
	if len(others.withOrg) != len(want) {
		t.Fatalf("withOrg = %v, want %v", others.withOrg, want)
	}
	for i := range want {
		if others.withOrg[i] != want[i] {
			t.Errorf("withOrg[%d] = %v, want %v (all: %v)", i, others.withOrg[i], want[i], others.withOrg)
		}
	}
}

// TUI reads others even when others-read.json is a symlink, and does not touch that file.
func TestAttackCrossTUISymlinkOthersReadJSONStillReads(t *testing.T) {
	t.Parallel()
	e := testenv.New(t)
	state := env.Get(e, "XDG_STATE_HOME")

	target := filepath.Join(t.TempDir(), "elsewhere.txt")
	if err := os.WriteFile(target, []byte("untouched"), 0o600); err != nil {
		t.Fatal(err)
	}
	gateDir := filepath.Join(state, "yugao")
	if err := os.MkdirAll(gateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(gateDir, approvalkey.OthersReadFile)
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	r := gitfixture.New(t)
	folder := filepath.Dir(r.Dir)
	fake := fakegithub.New(t)
	o := fake.ServeOthers("me")
	o.InTeams("octo/frontend")
	o.Repo("octo", "hello", fakegithub.OtherPR{
		Number:    7,
		Title:     "team PR",
		Author:    "alice",
		Teams:     []string{"octo/frontend"},
		UpdatedAt: time.Now(),
	})

	cs, err := wire.OpenCross(context.Background(), folder, wire.WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
	}), wire.WithEnv(e))
	if err != nil {
		t.Fatal(err)
	}
	if err := cs.Cross.Register(context.Background(), actor.UserTUI, []app.RegisteredRepo{{Name: filepath.Base(r.Dir), GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}

	m := newCrossAll(context.Background(), CrossOptions{Cross: cs.Cross, Folder: cs.Folder, Auto: -1, Poll: -1, PlannedPoll: -1})
	t.Cleanup(m.Close)
	pump(m, m.readOthers(false), 5*time.Second)

	if m.others == nil || len(m.others.PRs) != 1 || m.others.PRs[0].Number != 7 || !m.others.TeamsKnown {
		t.Fatalf("others = %+v, othErr = %q", m.others, m.othErr)
	}
	if b, err := os.ReadFile(target); err != nil || string(b) != "untouched" {
		t.Errorf("symlink target changed: %q %v", b, err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("symlink replaced: %v %v", fi, err)
	}
}
