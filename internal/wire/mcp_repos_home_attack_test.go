package wire

import (
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// The home folder is needed only for a place that begins with ~/: the registration's
// planned place counts as one, a place of a repository that [mcp] repos does not name
// counts too (the settings' way is checked against all registered), and an absolute or
// relative place does not need a home.
func TestMCPReposAttackHomelessPlannedAndOthers(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		set   func(t *testing.T, reg *workspace.Registry, f *mcpFix)
		allow bool
	}{
		{"planned ~/ with no home", func(t *testing.T, reg *workspace.Registry, f *mcpFix) {
			if err := reg.SetPlanned("~/wt", false); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"other repo ~/ with no home", func(t *testing.T, reg *workspace.Registry, f *mcpFix) {
			if err := reg.SetWorktrees((workspace.Entry{GitHub: "acme/api", Path: f.api}).Key(), workspace.Places{"~/wt"}, false); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"relative planned with no home", func(t *testing.T, reg *workspace.Registry, f *mcpFix) {
			if err := reg.SetPlanned("plan-wt", false); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"relative worktrees with no home", func(t *testing.T, reg *workspace.Registry, f *mcpFix) {
			if err := reg.SetWorktrees((workspace.Entry{GitHub: "acme/web", Path: f.web}).Key(), workspace.Places{".wt"}, false); err != nil {
				t.Fatal(err)
			}
		}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newMCPFix(t, `"acme/web"`)
			reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
			c.set(t, reg, f)
			f.log = &syncBuffer{}
			setVar(t, "HOME", "")
			setVar(t, "USERPROFILE", "")
			m := NewMCPRepos(ctx, f.home, WithEnv(tenv(t)), WithMCPLog(f.log))
			t.Cleanup(m.Close)
			if c.allow {
				if !m.Enabled() {
					t.Fatalf("refused: %q", f.log.String())
				}
				return
			}
			refusedAsNone(t, f, m)
			if got, want := f.log.String(), tMCPLogNoHome.In(i18n.Default())+"\n"; got != want {
				t.Errorf("log = %q, want %q", got, want)
			}
		})
	}
}
