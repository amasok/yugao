//go:build unix

package wire

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// [open] command through the real config.toml and registration (#395,
// openspec/changes/archive/2026-12-25-open-command design.md 5.1, 8 章): used only from a file of the user's
// that is in no repository, whatever the build.

const openOK = "[open]\ncommand = [\"my-explain\", \"open\", \"{target}\"]\n"

func openOf(t *testing.T, dir string) ([]string, string) {
	t.Helper()
	cfg, _ := config.Load(tenv(t))
	return OpenCommand(ctx, dir, cfg, WithEnv(tenv(t)))
}

func TestOpenCommandSetting(t *testing.T) {
	t.Parallel()
	base := realTemp(t)
	dir := filepath.Join(base, "api")
	mkRepo(t, dir)
	out := filepath.Join(base, "out")
	if err := os.Mkdir(out, 0o755); err != nil {
		t.Fatal(err)
	}
	if argv, why := openOf(t, dir); argv != nil || why != "" {
		t.Errorf("no file: %q %q", argv, why)
	}
	writeConfig(t, "[review]\nsend = \"pending\"\n[open]\ncommand = []\n")
	if argv, why := openOf(t, dir); argv != nil || why != "" {
		t.Errorf("not set: %q %q", argv, why)
	}
	writeConfig(t, openOK)
	want := []string{"my-explain", "open", "{target}"}
	for _, from := range []string{dir, out} {
		if argv, why := openOf(t, from); !slices.Equal(argv, want) || why != "" {
			t.Errorf("from %s: %q %q", filepath.Base(from), argv, why)
		}
	}
	// A dotfiles folder in no repository is fine.
	registerMCP(t, workspace.Entry{GitHub: "acme/api", Path: dir})
	linkConfig(t, filepath.Join(base, "dots", "config.toml"))
	if argv, why := openOf(t, out); !slices.Equal(argv, want) || why != "" {
		t.Errorf("linked: %q %q", argv, why)
	}
}

func TestOpenCommandSettingRefused(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		prepare func(t *testing.T, base, api string) (dir string)
		why     string
	}{
		"writable by others": {func(t *testing.T, base, _ string) string {
			if err := os.Chmod(xdg.ConfigFile(tenv(t)), 0o666); err != nil {
				t.Fatal(err)
			}
			return base
		}, "[open] command を使いません: config.toml をほかの人が書けます"},
		"in the repository it runs in, not registered": {func(t *testing.T, _, api string) string {
			linkConfig(t, filepath.Join(api, "dots", "config.toml"))
			return api
		}, "[open] command を使いません: config.toml がリポジトリの中にあります"},
		"in a registered repository, run outside": {func(t *testing.T, base, _ string) string {
			web := filepath.Join(base, "web")
			mkRepo(t, web)
			registerMCP(t, workspace.Entry{GitHub: "acme/web", Path: web})
			linkConfig(t, filepath.Join(web, "config.toml"))
			return base
		}, "[open] command を使いません: config.toml がリポジトリの中にあります"},
		"in a linked work tree of a registered repository": {func(t *testing.T, base, _ string) string {
			web, wt := filepath.Join(base, "web"), filepath.Join(base, "wt")
			mkRepo(t, web)
			gitRun(t, web, "worktree", "add", "-q", "-b", "side", wt)
			registerMCP(t, workspace.Entry{GitHub: "acme/web", Path: web})
			linkConfig(t, filepath.Join(wt, "config.toml"))
			return base
		}, "[open] command を使いません: config.toml がリポジトリの中にあります"},
		"a mark that is not known": {func(t *testing.T, base, _ string) string {
			writeConfig(t, "[open]\ncommand = [\"tool\", \"{number}\"]\n")
			return base
		}, "[open] command を使いません: 知らない印 {number} があります (使えるのは {target} だけ)"},
		"a relative program": {func(t *testing.T, base, _ string) string {
			writeConfig(t, "[open]\ncommand = [\"./tool\", \"{target}\"]\n")
			return base
		}, "[open] command を使いません: 1 つ目は PATH で探す名前か絶対パスにしてください"},
		"a bad file": {func(t *testing.T, base, _ string) string {
			writeConfig(t, openOK+"[ui]\ntheme = \"pink\"\n")
			return base
		}, "[open] command を使いません: config.toml に誤りがあります"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			base := realTemp(t)
			api := filepath.Join(base, "api")
			mkRepo(t, api)
			writeConfig(t, openOK)
			dir := tc.prepare(t, base, api)
			argv, why := openOf(t, dir)
			if argv != nil || why != tc.why {
				t.Fatalf("argv %q, why %q", argv, why)
			}
			if strings.Contains(why, base) {
				t.Errorf("the reason has a path: %q", why)
			}
		})
	}
}
