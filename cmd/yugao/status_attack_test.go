package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
)

// `yugao status` in a folder that is not a repository (openspec/changes/archive/2026-12-05-status-json
// design.md 2 章): a registration that is missing or unusable is a note and exit 0, and
// nothing is written.

func statusIn(t *testing.T, dir, config string, setup func(conf string)) (readmodel.Status, error, string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", config)
	if setup != nil {
		setup(filepath.Join(config, "yugao", "folders.toml"))
	}
	t.Chdir(dir)
	var out, errOut bytes.Buffer
	root := newRoot(&out, &errOut)
	root.SetArgs([]string{"status", "--json"})
	done := make(chan error, 1)
	go func() { done <- root.Execute() }()
	var err error
	select {
	case err = <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("status blocked")
	}
	var st readmodel.Status
	if err == nil {
		if jerr := json.Unmarshal(out.Bytes(), &st); jerr != nil {
			t.Fatalf("json: %v\n%s", jerr, out.String())
		}
	}
	return st, err, errOut.String()
}

func TestAttackStatusFolderRegistrations(t *testing.T) {
	cases := map[string]func(conf string){
		"missing": nil,
		"garbage": func(conf string) {
			os.MkdirAll(filepath.Dir(conf), 0o700)
			os.WriteFile(conf, []byte("{{{ not toml \x00\x1b[2J"), 0o600)
		},
		"huge": func(conf string) {
			os.MkdirAll(filepath.Dir(conf), 0o700)
			os.WriteFile(conf, []byte(strings.Repeat("# x\n", 2<<20)), 0o600)
		},
		"a link": func(conf string) {
			os.MkdirAll(filepath.Dir(conf), 0o700)
			os.WriteFile(conf+".real", []byte(""), 0o600)
			os.Symlink(conf+".real", conf)
		},
		"a fifo": func(conf string) {
			os.MkdirAll(filepath.Dir(conf), 0o700)
			if err := exec.Command("mkfifo", conf).Run(); err != nil {
				t.Skip(err)
			}
		},
		"world writable": func(conf string) {
			os.MkdirAll(filepath.Dir(conf), 0o700)
			os.WriteFile(conf, []byte(""), 0o666)
			os.Chmod(conf, 0o666)
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			dir, _ := filepath.EvalSymlinks(t.TempDir())
			if err := os.MkdirAll(filepath.Join(dir, "api"), 0o755); err != nil {
				t.Fatal(err)
			}
			config, _ := filepath.EvalSymlinks(t.TempDir())
			conf := filepath.Join(config, "yugao", "folders.toml")
			var before []byte
			st, err, errOut := statusIn(t, dir, config, func(c string) {
				if setup != nil {
					setup(c)
				}
				if fi, e := os.Lstat(c); e == nil && fi.Mode().IsRegular() {
					before, _ = os.ReadFile(c)
				}
			})
			if err != nil {
				t.Fatalf("exit != 0: %v\n%s", err, errOut)
			}
			if st.Mode != readmodel.StatusFolder || len(st.Repos) != 0 || st.Repos == nil || st.Note == "" {
				t.Errorf("status = %+v", st)
			}
			if strings.ContainsAny(st.Note.String(), "\x1b\x00") {
				t.Errorf("note = %q", st.Note)
			}
			if fi, e := os.Lstat(conf); e == nil && fi.Mode().IsRegular() {
				after, _ := os.ReadFile(conf)
				if !bytes.Equal(after, before) {
					t.Error("folders.toml was written")
				}
			} else if name == "missing" && e == nil {
				t.Error("folders.toml was made")
			}
			if name == "missing" {
				if _, e := os.Lstat(conf); e == nil {
					t.Error("folders.toml was made")
				}
			}
		})
	}
}
