package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/storefile"
	"github.com/amasok/yugao/internal/wire"
)

// `yugao repos migrate --all` at the entry point (#377, openspec/changes/archive/2026-12-25-store-auto-migrate
// design.md 5.2・6 章). The tests' standard input is no terminal: the stores are migrated
// only when the settings' [store] migrate = "auto" is used, by a release's build.

// migStore is a registered repository with a store of the version before this build's.
type migStore struct{ dir, db string }

func (m migStore) bytes(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(m.db)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (m migStore) version(t *testing.T) int {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+m.db+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func (m migStore) backups(t *testing.T) []string {
	t.Helper()
	es, err := os.ReadDir(filepath.Join(filepath.Dir(m.db), "backups"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

// migStores makes n repositories acme/r0, acme/r1, … with a store of the version before,
// registers them in a fresh XDG_CONFIG_HOME whose config.toml is config, and leaves the
// test in a folder that is in no repository.
func migStores(t *testing.T, n int, config string) []migStore {
	t.Helper()
	langEnv(t, config)
	t.Setenv("LANG", "ja_JP.UTF-8")
	out := make([]migStore, n)
	body := "version = 1\n"
	for i := range out {
		r := gitfixture.New(t)
		r.Write("a.go", "1\n")
		r.Commit("base")
		s, err := wire.Open(context.Background(), r.Dir)
		if err != nil {
			t.Fatal(err)
		}
		s.Close()
		m := migStore{dir: r.Dir, db: store.Path(filepath.Join(r.Dir, ".git"))}
		db, err := sql.Open("sqlite", "file:"+m.db+"?_pragma=busy_timeout(5000)")
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.Exec(storefile.Previous(t, wire.StoreVersion()))
		db.Close()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(filepath.Dir(m.db), "backups")); err != nil {
			t.Fatal(err)
		}
		out[i] = m
		body += fmt.Sprintf("[[repo]]\ngithub = \"acme/r%d\"\npath = %q\n", i, r.Dir)
	}
	cfg := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "yugao")
	if err := os.MkdirAll(cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "repos.toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	outside, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(outside)
	return out
}

const storeAutoConfig = "[store]\nmigrate = \"auto\"\n"

type migJSON struct {
	SchemaVersion int `json:"schema_version"`
	Version       int `json:"version"`
	Repos         []struct {
		Scope, Name, Result, Backup, Reason, Detail string
		From                                        int
	}
}

// With the setting used by a release's build, the stores are migrated from where there
// is no terminal, each with a copy; again, nothing is left to do.
func TestReposMigrateWithTheSetting(t *testing.T) {
	ms := migStores(t, 2, storeAutoConfig)
	setVersion(t, "1.2.3", "", "")
	old := wire.StoreVersion() - 1
	out, errOut, err := run(t, "repos", "migrate", "--all", "--json")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	var got migJSON
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got.SchemaVersion != 1 || got.Version != wire.StoreVersion() || len(got.Repos) != 2 {
		t.Fatalf("%+v", got)
	}
	for i, r := range got.Repos {
		names := ms[i].backups(t)
		if r.Scope != fmt.Sprintf("acme/r%d", i) || r.Result != "migrated" || r.From != old || len(names) != 1 || names[0] != r.Backup {
			t.Errorf("%+v, backups %v", r, names)
		}
		if v := ms[i].version(t); v != wire.StoreVersion() {
			t.Errorf("r%d: version %d", i, v)
		}
	}
	if strings.Contains(out+errOut, filepath.Dir(ms[0].dir)) || strings.Contains(errOut, "(y/n)") {
		t.Errorf("a path, or a question:\n%s\n%s", out, errOut)
	}
	out, errOut, err = run(t, "repos", "migrate", "--all")
	if err != nil || strings.Count(out, "もう新しい版です") != 2 || !strings.Contains(out, "移す store はありません") {
		t.Errorf("again: %v\n%s\n%s", err, out, errOut)
	}
	if n := len(ms[0].backups(t)); n != 1 {
		t.Errorf("again: %d copies", n)
	}
}

// Without a terminal, nothing is migrated unless the setting is used: with no setting,
// with "ask", with a build that is no release, with a config.toml others can write, and
// with one that is a link into the repository yugao runs in (not registered). Every file
// stays as it was, no copy is made, and the exit code is 2.
func TestAttackReposMigrateRefusedWithoutTerminal(t *testing.T) {
	for name, tc := range map[string]struct {
		config  string
		release bool
		prepare func(t *testing.T)
		says    string
	}{
		"no setting":    {"", true, nil, ""},
		"ask":           {"[store]\nmigrate = \"ask\"\n", true, nil, ""},
		"not a release": {storeAutoConfig, false, nil, "リリース版でないビルド"},
		"a wrong value": {"[store]\nmigrate = \"always\"\n", true, nil, "store.migrate"},
		"writable by others": {storeAutoConfig, true, func(t *testing.T) {
			if err := os.Chmod(filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "yugao", "config.toml"), 0o666); err != nil {
				t.Fatal(err)
			}
		}, "[store] migrate を使いません"},
		"a link into the repository it runs in": {storeAutoConfig, true, func(t *testing.T) {
			r := gitfixture.New(t)
			r.Write("config.toml", storeAutoConfig)
			r.Commit("dotfiles")
			cfg := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "yugao", "config.toml")
			if err := os.Remove(cfg); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(r.Dir, "config.toml"), cfg); err != nil {
				t.Fatal(err)
			}
			t.Chdir(r.Dir)
		}, "[store] migrate を使いません"},
	} {
		t.Run(name, func(t *testing.T) {
			ms := migStores(t, 2, tc.config)
			if tc.release {
				setVersion(t, "1.2.3", "", "")
			}
			if tc.prepare != nil {
				tc.prepare(t)
			}
			before := [][]byte{ms[0].bytes(t), ms[1].bytes(t)}
			for _, args := range [][]string{{"repos", "migrate", "--all"}, {"repos", "migrate", "--all", "--json"}} {
				var out, errOut bytes.Buffer
				root := newRoot(&out, &errOut)
				root.SetIn(strings.NewReader("y\ny\n"))
				root.SetArgs(args)
				err := root.Execute()
				if cli.ExitCode(err) != 2 || out.Len() != 0 {
					t.Errorf("%v: exit %d (%v), printed %q", args, cli.ExitCode(err), err, out.String())
				}
				if tc.says != "" && !strings.Contains(errOut.String(), tc.says) {
					t.Errorf("%v: the standard error lacks %q:\n%s", args, tc.says, errOut.String())
				}
			}
			for i, m := range ms {
				if !bytes.Equal(m.bytes(t), before[i]) || len(m.backups(t)) != 0 {
					t.Errorf("r%d changed, or has copies %v", i, m.backups(t))
				}
			}
		})
	}
}

// --yes is no flag, with the setting used or not: nothing is migrated by it.
func TestAttackReposMigrateHasNoYes(t *testing.T) {
	for _, config := range []string{"", storeAutoConfig} {
		ms := migStores(t, 1, config)
		setVersion(t, "1.2.3", "", "")
		before := ms[0].bytes(t)
		for _, flag := range []string{"--yes", "-y", "--force"} {
			if _, _, err := run(t, "repos", "migrate", "--all", flag); err == nil {
				t.Errorf("%s was taken (config %q)", flag, config)
			}
		}
		if !bytes.Equal(ms[0].bytes(t), before) || len(ms[0].backups(t)) != 0 {
			t.Errorf("config %q: the store changed", config)
		}
	}
}

// One store another yugao holds: it is left with reason busy, the other is migrated, and
// the exit code is 1; once it is let go, the same command migrates it and ends with 0.
// The wait is the store's own (5 s): nothing tells when it gives up.
func TestReposMigrateOneBusy(t *testing.T) {
	ms := migStores(t, 2, storeAutoConfig)
	setVersion(t, "1.2.3", "", "")
	old := wire.StoreVersion() - 1
	db, err := sql.Open("sqlite", "file:"+ms[0].db+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("CREATE TABLE IF NOT EXISTS zz(x)"); err != nil { // takes the write lock
		t.Fatal(err)
	}
	out, errOut, err := run(t, "repos", "migrate", "--all", "--json")
	if cli.ExitCode(err) != 1 {
		t.Fatalf("exit %d (%v)\n%s", cli.ExitCode(err), err, errOut)
	}
	var got migJSON
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(got.Repos) != 2 || got.Repos[0].Result != "not_migrated" || got.Repos[0].Reason != "busy" || got.Repos[0].From != old ||
		got.Repos[0].Detail == "" || got.Repos[1].Result != "migrated" {
		t.Fatalf("%+v", got)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if v := ms[0].version(t); v != old || len(ms[0].backups(t)) != 0 {
		t.Errorf("the busy one: version %d, backups %v", v, ms[0].backups(t))
	}
	out, errOut, err = run(t, "repos", "migrate", "--all")
	if err != nil || !strings.Contains(out, "1 個のうち 1 個を移しました") || ms[0].version(t) != wire.StoreVersion() {
		t.Errorf("after: %v\n%s\n%s", err, out, errOut)
	}
}
