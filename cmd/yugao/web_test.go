package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/webui"
)

// `yugao web` does not start, and nothing listens, unless [web_approval] enabled is true
// and a passkey is registered (design-web.md 8 章「無効の設定」): exit code 2.
func TestWebRefusesToStart(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("base")
	t.Chdir(r.Dir)
	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	started := false
	webStarted = func(*webui.Server) { started = true }
	t.Cleanup(func() { webStarted = func(*webui.Server) {} })
	run := func() (string, error) {
		var out, errOut bytes.Buffer
		root := newRoot(&out, &errOut)
		root.SetArgs([]string{"web", "--print-url"})
		err := root.Execute()
		return out.String() + errOut.String(), err
	}
	out, err := run()
	if cli.ExitCode(err) != 2 || !strings.Contains(out, "enabled = true") {
		t.Errorf("disabled: %d %v %s", cli.ExitCode(err), err, out)
	}
	if err := os.MkdirAll(filepath.Join(cfg, "yugao"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "yugao", "config.toml"), []byte("[web_approval]\nenabled = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err = run()
	if cli.ExitCode(err) != 2 || out == "" {
		t.Errorf("no passkey: %d %v %s", cli.ExitCode(err), err, out)
	}
	if started {
		t.Error("the server started")
	}
}
