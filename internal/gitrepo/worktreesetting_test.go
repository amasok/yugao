package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// WorkTreeSetting (#54): core.worktree as the git directory's own config file sets it,
// made absolute against the git directory; "" when not set there (an included file is not
// read). A setting git cannot go to ("", say) is an error: the caller
// (wire's check of a submodule) takes it as not confirmed.
func TestWorkTreeSetting(t *testing.T) {
	t.Parallel()
	needGit(t)
	ctx := context.Background()
	elsewhere := t.TempDir()
	for _, c := range []struct {
		name    string
		set     func(t *testing.T, r *gitfixture.Repo)
		want    func(g string) string
		wantErr bool
	}{
		{name: "not set", set: func(*testing.T, *gitfixture.Repo) {}, want: func(string) string { return "" }},
		{name: "relative", set: func(t *testing.T, r *gitfixture.Repo) {
			if err := os.Mkdir(filepath.Join(r.Dir, "sub"), 0o755); err != nil {
				t.Fatal(err)
			}
			r.Git("config", "core.worktree", "../sub")
		}, want: func(g string) string { return filepath.Join(g, "..", "sub") }},
		{name: "absolute", set: func(_ *testing.T, r *gitfixture.Repo) { r.Git("config", "core.worktree", elsewhere) },
			want: func(string) string { return elsewhere }},
		{name: "only in an included file", set: func(t *testing.T, r *gitfixture.Repo) {
			inc := filepath.Join(t.TempDir(), "inc")
			if err := os.WriteFile(inc, []byte("[core]\n\tworktree = "+elsewhere+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			r.Git("config", "include.path", inc)
		}, want: func(string) string { return "" }},
		{name: "empty", set: func(_ *testing.T, r *gitfixture.Repo) { r.Git("config", "core.worktree", "") }, wantErr: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := gitfixture.New(t)
			g := filepath.Join(r.Dir, ".git")
			c.set(t, r)
			got, err := WorkTreeSetting(ctx, osEnv, g)
			if c.wantErr {
				if err == nil {
					t.Errorf("WorkTreeSetting = %q, no error", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if want := c.want(g); got != want {
				t.Errorf("WorkTreeSetting = %q, want %q", got, want)
			}
		})
	}
}

// A git directory that is not there is an error, not "".
func TestWorkTreeSettingMissing(t *testing.T) {
	t.Parallel()
	needGit(t)
	if got, err := WorkTreeSetting(context.Background(), osEnv, filepath.Join(t.TempDir(), "none")); err == nil {
		t.Errorf("WorkTreeSetting = %q, no error", got)
	}
}
