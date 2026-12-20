//go:build !windows

package wire

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// A place that holds the way to config.toml (config.Load's ReadChain, through a link of
// XDG_CONFIG_HOME) would have the MCP server no longer use [mcp] repos: the check says so
// (openspec/changes/archive/2026-12-15-mcp-repos-bare design.md 2 章); a place beside it does not.
func TestAttackPlacesMCPOffThroughLink(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// config.toml is a link to dots/config.toml: the settings' folder is not in dots, the
	// way to the file is.
	writeMCPConfig(t, `"acme/web"`)
	cfgFile := xdg.ConfigFile(tenv(t))
	real := filepath.Join(base, "dots", "config.toml")
	if err := os.MkdirAll(filepath.Dir(real), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(base, "side"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(cfgFile, real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, cfgFile); err != nil {
		t.Fatal(err)
	}
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	pc := &placeChecker{o: newOptions([]Option{WithEnv(tenv(t))})}
	e := workspace.Entry{Path: b.Dir}

	c, err := pc.check(e, []string{filepath.Join(base, "dots")})
	if err != nil {
		t.Fatal(err)
	}
	if !c.MCPOff {
		t.Error("a place holding config.toml's way: MCPOff is false")
	}
	c, err = pc.check(e, []string{filepath.Join(base, "side")})
	if err != nil {
		t.Fatal(err)
	}
	if c.MCPOff {
		t.Error("a place beside config.toml's way: MCPOff is true")
	}
	// Without [mcp] repos nothing changes for the MCP server.
	if err := os.WriteFile(real, []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := pc.check(e, []string{filepath.Join(base, "dots")}); err != nil || c.MCPOff {
		t.Errorf("no [mcp] repos: %+v, %v", c, err)
	}
}

// The registration wire opens knows the state's folder: a place written by hand that
// holds it is not looked in when worktrees are read (design.md 3 章).
func TestAttackPlacesRegistryKnowsStateDir(t *testing.T) {
	t.Parallel()
	// The place is read through no link (/var is one on macOS): the state's folder is
	// under the real temporary folder.
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	setVar(t, "XDG_STATE_HOME", filepath.Join(base, "state"))
	o := newOptions([]Option{WithEnv(tenv(t))})
	state, err := stateDirOf(o)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	reg, err := o.registry()
	if err != nil {
		t.Fatal(err)
	}
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	w, err := reg.RepoWorktrees(b.Dir, workspace.Places{filepath.Dir(state)})
	if err != nil {
		t.Fatal(err)
	}
	if w.Unusable != 1 {
		t.Errorf("Unusable = %d, want 1: the state's folder was looked in", w.Unusable)
	}
	// A folder beside it is looked in.
	side := filepath.Join(filepath.Dir(filepath.Dir(state)), "side")
	if err := os.MkdirAll(side, 0o700); err != nil {
		t.Fatal(err)
	}
	w, err = reg.RepoWorktrees(b.Dir, workspace.Places{side})
	if err != nil || w.Unusable != 0 {
		t.Errorf("beside the state's folder: %+v, %v (state %s)", w, err, state)
	}
}

// PlanPlace with --add puts the places after those now without one twice; "" among others
// is refused; the form is found again (form 3 refuses a relative place) and nothing is
// written by planning.
func TestAttackPlacesPlanPlace(t *testing.T) {
	t.Parallel()
	f := newReposFixture(t)
	s := f.open(t)
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	side := filepath.Join(filepath.Dir(b.Dir), "side")
	e := workspace.Entry{Path: b.Dir}
	reg := registryOf(t)
	if err := reg.Add(e, false); err != nil {
		t.Fatal(err)
	}
	if err := reg.SetWorktrees(e.Key(), workspace.Places{".wt"}, false); err != nil {
		t.Fatal(err)
	}
	p := app.RepoPick{Key: e.Key()}
	plan, err := s.PlanPlace(ctx, p, []string{".wt", side, side}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(plan.Now, []string{".wt"}) || !slices.Equal(plan.Next, []string{".wt", side}) {
		t.Errorf("plan = %+v", plan)
	}
	for _, places := range [][]string{{".wt", ""}, {""}} {
		_, err := s.PlanPlace(ctx, p, places, len(places) == 1)
		var ue *app.UsageError
		if !errors.As(err, &ue) {
			t.Errorf("PlanPlace(%q): %v, want a usage error", places, err)
		}
	}
	if es, _ := reg.Load(); len(es.Repos) != 1 || !slices.Equal(es.Repos[0].Worktrees, workspace.Places{".wt"}) {
		t.Errorf("planning wrote: %+v", es.Repos)
	}

	b3 := gitfixture.NewBare(t, gitfixture.FormNameGit)
	e3 := workspace.Entry{Path: b3.Dir}
	if err := reg.Add(e3, false); err != nil {
		t.Fatal(err)
	}
	_, err = s.PlanPlace(ctx, app.RepoPick{Key: e3.Key()}, []string{"rel"}, false)
	if !errors.Is(err, app.ErrRepoPlaceForm) {
		t.Errorf("form 3 with a relative place: %v", err)
	}
}
