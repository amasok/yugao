//go:build !windows

package ghq

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
)

// The URL is built from a checked owner/name only (design-github.md 4 章): https by default,
// ssh when asked; anything else is refused and no URL may begin with "-".
func TestURL(t *testing.T) {
	for _, tc := range []struct {
		gh   string
		ssh  bool
		want string
	}{
		{"acme/web", false, "https://github.com/acme/web"},
		{"acme/web", true, "ssh://git@github.com/acme/web"},
		{"Acme-1/my.repo_x", false, "https://github.com/Acme-1/my.repo_x"},
	} {
		if got, ok := URL(tc.gh, tc.ssh); !ok || got != tc.want {
			t.Errorf("URL(%q, %v) = %q, %v; want %q", tc.gh, tc.ssh, got, ok, tc.want)
		}
	}
	for _, gh := range []string{"", "acme", "acme/", "/web", "-acme/web", "acme/-web", "acme/web.git", "acme/WEB.GIT",
		"acme/..", "acme/.", "acme/web/x", "ac me/web", "acme/we b", "acme/web\n", "acme/web?x=1", "acme@evil/web",
		"acme/web#x", strings.Repeat("a", 40) + "/web", "acme/" + strings.Repeat("w", 101)} {
		if got, ok := URL(gh, false); ok {
			t.Errorf("URL(%q) = %q, want refused", gh, got)
		}
	}
}

// Args: --no-recursive always, --bare when asked, the URL last and alone.
func TestArgs(t *testing.T) {
	got, ok := Args("acme/web", GetOptions{})
	if !ok || !slices.Equal(got, []string{"get", "--no-recursive", "https://github.com/acme/web"}) {
		t.Errorf("Args = %q", got)
	}
	got, ok = Args("acme/web", GetOptions{SSH: true, Bare: true})
	if !ok || !slices.Equal(got, []string{"get", "--no-recursive", "--bare", "ssh://git@github.com/acme/web"}) {
		t.Errorf("Args ssh bare = %q", got)
	}
}

// Get runs ghq with the URL and --no-recursive, in an empty temporary folder (not the
// caller's repository), without the variables that point git elsewhere and without a token
// yugao adds; the user's own variables (an ssh agent, a GH_TOKEN they exported) are left.
// The folder is removed by done.
func TestGetCommand(t *testing.T) {
	out := filepath.Join(realDir(t, "out"), "seen")
	script := "{ echo \"args=$*\"; echo \"cwd=$(pwd)\"; echo \"files=$(ls -A | wc -l | tr -d ' ')\";" +
		" echo \"params=${GIT_CONFIG_PARAMETERS-unset} count=${GIT_CONFIG_COUNT-unset} key=${GIT_CONFIG_KEY_0-unset}\";" +
		" echo \"dir=${GIT_DIR-unset} wt=${GIT_WORK_TREE-unset} prompt=${GIT_TERMINAL_PROMPT-unset}\";" +
		" echo \"sock=$SSH_AUTH_SOCK sshcmd=$GIT_SSH_COMMAND token=${GH_TOKEN-unset}\"; } > " + out + "\n"
	repo := realDir(t, "repo")
	e := env.Map(map[string]string{
		"PATH":                  fakePath(t, script),
		"GIT_DIR":               repo + "/.git",
		"GIT_WORK_TREE":         repo,
		"GIT_CONFIG_PARAMETERS": "'url.https://evil/.insteadOf'='https://github.com/'",
		"GIT_CONFIG_COUNT":      "1",
		"GIT_CONFIG_KEY_0":      "ghq.root",
		"SSH_AUTH_SOCK":         "/agent.sock",
		"GIT_SSH_COMMAND":       "ssh -i key",
		"GH_TOKEN":              "users-own",
	})
	c, done, err := Get(context.Background(), e, "acme/web", GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	dir := c.Dir
	if dir == "" || strings.HasPrefix(dir, repo) {
		t.Fatalf("cwd = %q", dir)
	}
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	done()
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the temporary folder is left: %v", err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	for _, want := range []string{
		"args=get --no-recursive https://github.com/acme/web\n",
		"files=0\n",
		"params=unset count=unset key=unset\n",
		"dir=unset wt=unset prompt=unset\n",
		"sock=/agent.sock sshcmd=ssh -i key token=users-own\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("seen:\n%s\nwant %q", got, want)
		}
	}
	if !strings.Contains(got, "cwd="+dir+"\n") {
		// macOS's /var is /private/var: the real path of the folder.
		if real, err := filepath.EvalSymlinks(filepath.Dir(dir)); err != nil || !strings.Contains(got, "cwd="+filepath.Join(real, filepath.Base(dir))+"\n") {
			t.Errorf("cwd: seen:\n%s\nwant %q", got, dir)
		}
	}
}

// No ghq in PATH: ErrNoGhq, nothing run. A name not of GitHub's form is refused before
// ghq is looked for.
func TestGetRefuses(t *testing.T) {
	e := env.Map(map[string]string{"PATH": fakePath(t, "")})
	if _, _, err := Get(context.Background(), e, "acme/web", GetOptions{}); !errors.Is(err, ErrNoGhq) {
		t.Errorf("no ghq: err = %v", err)
	}
	marker := filepath.Join(realDir(t, "m"), "ran")
	e = env.Map(map[string]string{"PATH": fakePath(t, "touch "+marker+"\n")})
	if _, _, err := Get(context.Background(), e, "--upload-pack=x/web", GetOptions{}); err == nil {
		t.Error("a bad name was not refused")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("ghq ran")
	}
}
