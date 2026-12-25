package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
)

// `yugao repos migrate --all` from where there is no terminal (#377): the ways a setting
// that must not count could be slipped in, and stores that fail in the middle.

// linkConfig makes config.toml a link to target, holding the setting.
func linkConfig(t *testing.T, target string) {
	t.Helper()
	cfg := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "yugao", "config.toml")
	if err := os.WriteFile(target, []byte(storeAutoConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, cfg); err != nil {
		t.Fatal(err)
	}
}

// The setting in a place a sandbox can write, or beside a registration that cannot be
// read whole, allows nothing; nor do other arguments, the standard input or variables of
// the environment. Every store stays byte for byte, with no copy.
func TestAttackReposMigrateSettingNotTrusted(t *testing.T) {
	appendRepos := func(t *testing.T, s string) {
		t.Helper()
		p := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "yugao", "repos.toml")
		f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString(s); err != nil {
			t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct {
		config  string
		prepare func(t *testing.T, ms []migStore)
		args    []string
		code    int // 0: any failure
	}{
		"a link into a registered repository": {storeAutoConfig, func(t *testing.T, ms []migStore) {
			linkConfig(t, filepath.Join(ms[1].dir, "config.toml"))
		}, nil, 2},
		"a link into a worktree of a registered repository": {storeAutoConfig, func(t *testing.T, ms []migStore) {
			wt := filepath.Join(t.TempDir(), "wt")
			gitfixture.At(t, ms[0].dir).Git("worktree", "add", "-q", "-b", "side", wt)
			linkConfig(t, filepath.Join(wt, "config.toml"))
		}, nil, 2},
		"a link into a worktree of the repository it runs in": {storeAutoConfig, func(t *testing.T, _ []migStore) {
			r := gitfixture.New(t)
			r.Write("a.go", "1\n")
			r.Commit("base")
			wt := filepath.Join(t.TempDir(), "wt")
			r.Git("worktree", "add", "-q", "-b", "side", wt)
			linkConfig(t, filepath.Join(wt, "config.toml"))
			t.Chdir(r.Dir)
		}, nil, 2},
		"an entry that cannot be read": {storeAutoConfig, func(t *testing.T, _ []migStore) {
			appendRepos(t, "[[repo]]\ngithub = \"acme/bad\"\npath = \"relative\"\n")
		}, nil, 2},
		"a registration that is not TOML": {storeAutoConfig, func(t *testing.T, _ []migStore) {
			appendRepos(t, "[[repo\n")
		}, nil, 2},
		"a config that is not TOML": {"[store\nmigrate = \"auto\"\n", nil, nil, 0},
		"variables of the environment": {"", func(t *testing.T, _ []migStore) {
			for _, k := range []string{"YUGAO_STORE_MIGRATE", "STORE_MIGRATE"} {
				t.Setenv(k, "auto")
			}
			for _, k := range []string{"YUGAO_YES", "YUGAO_ASSUME_YES", "CI"} {
				t.Setenv(k, "1")
			}
		}, nil, 2},
		"--all=false":        {storeAutoConfig, nil, []string{"repos", "migrate", "--all=false"}, 2},
		"y as an argument":   {"", nil, []string{"repos", "migrate", "--all", "--", "y"}, 0},
		"--all given as y":   {"", nil, []string{"repos", "migrate", "--all=y"}, 0},
		"--json alone":       {storeAutoConfig, nil, []string{"repos", "migrate", "--json"}, 2},
		"a repository's key": {storeAutoConfig, nil, []string{"repos", "migrate", "acme/r0"}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			ms := migStores(t, 2, tc.config)
			setVersion(t, "1.2.3", "", "")
			if tc.prepare != nil {
				tc.prepare(t, ms)
			}
			before := [][]byte{ms[0].bytes(t), ms[1].bytes(t)}
			args := tc.args
			if args == nil {
				args = []string{"repos", "migrate", "--all", "--json"}
			}
			var out, errOut bytes.Buffer
			root := newRoot(&out, &errOut)
			root.SetIn(strings.NewReader("y\ny\n"))
			root.SetArgs(args)
			err := root.Execute()
			if code := cli.ExitCode(err); code == 0 || tc.code != 0 && code != tc.code {
				t.Errorf("exit %d (%v)\n%s", code, err, errOut.String())
			}
			if strings.Contains(out.String(), "migrated") {
				t.Errorf("printed %q", out.String())
			}
			for i, m := range ms {
				if !bytes.Equal(m.bytes(t), before[i]) || len(m.backups(t)) != 0 {
					t.Errorf("r%d changed, or has copies %v", i, m.backups(t))
				}
			}
		})
	}
}

// Stores that fail in different ways do not stop the ones after them: backups/ that is
// no folder, a file that is no store, and a store that is a link are left as they are,
// the last one is migrated, the standard output is the JSON alone and the exit code is 1.
func TestAttackReposMigrateGoesOnAfterFailures(t *testing.T) {
	ms := migStores(t, 4, storeAutoConfig)
	setVersion(t, "1.2.3", "", "")
	bk := filepath.Join(filepath.Dir(ms[0].db), "backups")
	if err := os.WriteFile(bk, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ms[1].db, bytes.Repeat([]byte("no store "), 100), 0o600); err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(t.TempDir(), "other.db")
	if err := os.Rename(ms[2].db, elsewhere); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, ms[2].db); err != nil {
		t.Fatal(err)
	}
	before := [][]byte{ms[0].bytes(t), ms[1].bytes(t), ms[2].bytes(t)}

	out, errOut, err := run(t, "repos", "migrate", "--all", "--json")
	if cli.ExitCode(err) != 1 {
		t.Fatalf("exit %d (%v)\n%s", cli.ExitCode(err), err, errOut)
	}
	var got migJSON
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(got.Repos) != 4 {
		t.Fatalf("%+v", got)
	}
	for i := range before {
		r := got.Repos[i]
		if r.Result != "not_migrated" || r.Reason == "" || r.Detail == "" || r.Backup != "" {
			t.Errorf("r%d: %+v", i, r)
		}
		if !bytes.Equal(ms[i].bytes(t), before[i]) {
			t.Errorf("r%d changed", i)
		}
	}
	if got.Repos[3].Result != "migrated" || ms[3].version(t) != wire.StoreVersion() {
		t.Errorf("r3: %+v", got.Repos[3])
	}
	for _, m := range ms {
		if strings.Contains(out+errOut, filepath.Dir(m.dir)) {
			t.Errorf("a path is printed:\n%s\n%s", out, errOut)
		}
	}
}
