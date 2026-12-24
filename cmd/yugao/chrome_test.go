//go:build unix

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/chromehost"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// chromeBox is a home of the test's own with a yugao and a git; runChrome runs `yugao chrome
// args` there with in typed.
type chromeBox struct {
	vars map[string]string
	exe  string
	home string
}

func newChromeBox(t *testing.T) *chromeBox {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Whatever the umask is: with 002 (CI's) the group may write the folder TempDir makes.
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b := &chromeBox{vars: testenv.Vars(t), exe: filepath.Join(dir, "bin", "yugao")}
	b.home = b.vars["HOME"]
	if err := os.Mkdir(filepath.Dir(b.exe), 0o755); err != nil {
		t.Fatal(err)
	}
	testenv.WriteScript(t, b.exe, "#!/bin/sh\n")
	testenv.WriteScript(t, filepath.Join(filepath.Dir(b.exe), "git"), "#!/bin/sh\n")
	b.vars["PATH"] = filepath.Dir(b.exe)
	return b
}

func (b *chromeBox) run(t *testing.T, terminal bool, in string, args ...string) (string, error) {
	t.Helper()
	cmd := chromeCommand(env.Map(b.vars), chromeSetup{terminal: func() bool { return terminal }, goos: "darwin",
		executable: func() (string, error) { return b.exe, nil }, temporary: func(string) bool { return false }})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(strings.NewReader(in))
	cmd.SilenceUsage = true
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func (b *chromeBox) native() string {
	return filepath.Join(b.home, "Library/Application Support/Google/Chrome/NativeMessagingHosts/io.github.amasok.yugao.json")
}

func (b *chromeBox) nothing(t *testing.T, when string) {
	t.Helper()
	for _, p := range []string{filepath.Join(b.home, "Library"), filepath.Join(b.vars["XDG_DATA_HOME"], "yugao")} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("%s: %s is there (%v)", when, p, err)
		}
	}
}

// Only y on a terminal writes: no flag leaves the question out.
func TestChromeInstallAsks(t *testing.T) {
	b := newChromeBox(t)
	for _, args := range [][]string{{"install"}, {"uninstall"}} {
		if _, err := b.run(t, false, "y\n", args...); cli.ExitCode(err) != 2 {
			t.Errorf("%v not on a terminal: %v", args, err)
		}
	}
	for _, flag := range []string{"--yes", "-y", "--force"} {
		if _, err := b.run(t, true, "", "install", flag); err == nil {
			t.Errorf("%s is taken", flag)
		}
	}
	b.nothing(t, "not on a terminal")
	for _, in := range []string{"", "\n", "n\n", "N\n", "yugao\n"} {
		out, err := b.run(t, true, in, "install")
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		for _, want := range []string{b.exe, filepath.Join(filepath.Dir(b.exe), "git"), "XDG_CONFIG_HOME=" + b.vars["XDG_CONFIG_HOME"], "(y/N)", "何も変えていません"} {
			if !strings.Contains(out, want) {
				t.Errorf("%q: the screen lacks %q: %s", in, want, out)
			}
		}
		b.nothing(t, "answered "+in)
	}
	out, err := b.run(t, true, "y\n", "install")
	if err != nil || !strings.Contains(out, "chrome://extensions") || !strings.Contains(out, b.native()) {
		t.Fatalf("%s %v", out, err)
	}
	if _, err := os.Lstat(b.native()); err != nil {
		t.Fatal(err)
	}
	if out, err := b.run(t, true, "n\n", "uninstall"); err != nil || !strings.Contains(out, "何も変えていません") {
		t.Errorf("%s %v", out, err)
	}
	if _, err := os.Lstat(b.native()); err != nil {
		t.Errorf("removed without a yes: %v", err)
	}
	if out, err := b.run(t, true, "y\n", "uninstall"); err != nil || !strings.Contains(out, "消しました") {
		t.Errorf("%s %v", out, err)
	}
	if _, err := os.Lstat(b.native()); !os.IsNotExist(err) {
		t.Errorf("left: %v", err)
	}
	if out, err := b.run(t, true, "", "uninstall"); err != nil || strings.Count(out, "ありません") != 3 || strings.Contains(out, "(y/N)") {
		t.Errorf("nothing there: %s %v", out, err)
	}
}

// What changes while the user is asked is not written.
func TestChromeInstallChangedMeanwhile(t *testing.T) {
	b := newChromeBox(t)
	cmd := chromeCommand(env.Map(b.vars), chromeSetup{terminal: func() bool { return true }, goos: "darwin",
		executable: func() (string, error) { return b.exe, nil }, temporary: func(string) bool { return false }})
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetIn(readerFunc(func(p []byte) (int, error) {
		if err := os.Chmod(filepath.Dir(b.exe), 0o775); err != nil {
			t.Error(err)
		}
		return copy(p, "y\n"), nil
	}))
	cmd.SetArgs([]string{"install"})
	if err := cmd.Execute(); err == nil {
		t.Error("written, not as shown")
	}
	b.nothing(t, "changed meanwhile")
}

type readerFunc func(p []byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func TestChromeHostCommand(t *testing.T) {
	b := newChromeBox(t)
	in := `{"id":1,"cmd":"hello","version":"x"}`
	in = string(binary.NativeEndian.AppendUint32(nil, uint32(len(in)))) + in
	for _, args := range [][]string{{"host"}, {"host", "chrome-extension://aaaa/"}, {"host", chromehost.Origin, "--x"}, {"host", "--help"}} {
		var out, errOut bytes.Buffer
		root := newRootEnv(&out, &errOut, env.Map(b.vars))
		left := strings.NewReader(in)
		root.SetIn(left)
		root.SetArgs(append([]string{"chrome"}, args...))
		if err := root.Execute(); err == nil || out.Len() != 0 || left.Len() != len(in) {
			t.Errorf("%v: %v, out %q, %d bytes unread of %d", args, err, out.String(), left.Len(), len(in))
		}
	}
	out, errOut, err := run(t, "chrome", "--help")
	if err != nil || strings.Contains(out, "host ") || !strings.Contains(out, "install") {
		t.Errorf("the help: %s %s %v", out, errOut, err)
	}
}

// The id the host takes is the key's of the extension that install puts.
func TestChromeIDIsTheKeys(t *testing.T) {
	b := newChromeBox(t)
	if _, err := b.run(t, true, "y\n", "install"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(b.vars["XDG_DATA_HOME"], "yugao/chrome/extension/manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Key     string `json:"key"`
		Version string `json:"version_name"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	der, err := base64.StdEncoding.DecodeString(m.Key)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(der)
	id := ""
	for _, c := range sum[:16] {
		id += string(rune('a'+c>>4)) + string(rune('a'+c&15))
	}
	if id != chromehost.ExtensionID || m.Version != versionString() {
		t.Errorf("id %s, version %s", id, m.Version)
	}
}
