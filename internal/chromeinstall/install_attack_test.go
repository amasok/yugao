//go:build unix

package chromeinstall

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// Attacks on install and uninstall (chrome-ask stage 2). Everything is in the test's own
// temporary folder.

// The script runs the yugao and gives it the values as they are, whatever the names hold.
func TestAttackScriptQuoting(t *testing.T) {
	b := newBox(t)
	bad := filepath.Join(b.dir, `a $(touch PWNED) `+"`touch PWNED`"+` "q" ; 'b' \ & %s *`)
	b.bin = bad
	b.vars["PATH"] = bad
	b.vars["XDG_DATA_HOME"] = filepath.Join(b.dir, `d'; touch PWNED; '`)
	b.vars["XDG_CONFIG_HOME"] = `/x/$HOME/'$(touch PWNED)'`
	b.vars["XDG_STATE_HOME"] = "relative/state"
	if err := os.MkdirAll(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	testenv.WriteScript(t, filepath.Join(bad, "yugao"), "#!/bin/sh\nprintf '%s\\n' \"$PATH\" \"$XDG_CONFIG_HOME\" \"${XDG_STATE_HOME-unset}\" \"$@\"\n")
	testenv.WriteScript(t, filepath.Join(bad, "git"), "#!/bin/sh\n")
	p := b.plan()
	if err := p.Install(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(p.Host, `chrome-extension://x/`, `$(touch PWNED)`, "a  b")
	cmd.Dir = b.dir
	cmd.Env = []string{"XDG_STATE_HOME=/from/chrome", "PATH=/from/chrome"}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{bad, b.vars["XDG_CONFIG_HOME"], "unset", "chrome", "host", "chrome-extension://x/", "$(touch PWNED)", "a  b"}, "\n") + "\n"
	if string(out) != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
	if _, err := os.Lstat(filepath.Join(b.dir, "PWNED")); err == nil {
		t.Error("a name was run")
	}
}

// A write that fails part way says so, and what was done is replaced or removed later.
func TestAttackInstallFailsPartWay(t *testing.T) {
	b := newBox(t)
	p := b.plan()
	native := filepath.Dir(p.JSON)
	if err := os.MkdirAll(native, 0o700); err != nil {
		t.Fatal(err)
	}
	b.chmod(native, 0o500)
	t.Cleanup(func() { _ = os.Chmod(native, 0o700) })
	if err := p.Install(); err == nil {
		t.Fatal("written into a folder that takes nothing")
	}
	if _, err := os.Lstat(p.JSON); err == nil {
		t.Error("the JSON is there")
	}
	items, err := Find(b.options())
	if err != nil || len(items) != 3 || items[0].There || !items[1].There || !items[2].There {
		t.Errorf("%+v %v", items, err)
	}
	b.chmod(native, 0o700)
	for range 2 {
		if err := b.plan().Install(); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{native, filepath.Dir(p.Host)} {
		es, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range es {
			if strings.HasPrefix(e.Name(), ".yugao-") {
				t.Errorf("left over in %s: %s", dir, e.Name())
			}
		}
	}
	if err := Remove(b.options()); err != nil {
		t.Fatal(err)
	}
	if err := Remove(b.options()); err != nil {
		t.Errorf("removed twice: %v", err)
	}
}

// Links where yugao writes, put there before or after the plan, are neither followed nor
// replaced, by install or uninstall.
func TestAttackLinksAtThePlaces(t *testing.T) {
	for name, at := range map[string]func(p *Plan) string{
		"the JSON":      func(p *Plan) string { return p.JSON },
		"the script":    func(p *Plan) string { return p.Host },
		"the extension": func(p *Plan) string { return p.Extension },
		"the manifest":  func(p *Plan) string { return filepath.Join(p.Extension, "manifest.json") },
	} {
		t.Run(name, func(t *testing.T) {
			b := newBox(t)
			p := b.plan()
			if err := p.Install(); err != nil {
				t.Fatal(err)
			}
			path := at(p)
			moved := filepath.Join(b.dir, "moved")
			if err := os.Rename(path, moved); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(moved, path); err != nil {
				t.Fatal(err)
			}
			// The plan was made before the link came.
			if err := p.Install(); err == nil {
				t.Error("installed over a link")
			}
			b.refused("a link at " + name)
			if err := Remove(b.options()); err == nil {
				t.Error("removed through a link")
			}
			if fi, err := os.Lstat(path); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
				t.Errorf("the link: %v %v", fi, err)
			}
			if _, err := os.Lstat(moved); err != nil {
				t.Errorf("what it points at: %v", err)
			}
		})
	}
}

// A folder yugao writes in that became a link after the plan takes nothing, nor does one
// that is a link before.
func TestAttackLinkedFolders(t *testing.T) {
	for name, at := range map[string]func(p *Plan) string{
		"the JSON's":   func(p *Plan) string { return filepath.Dir(p.JSON) },
		"the script's": func(p *Plan) string { return filepath.Dir(p.Host) },
	} {
		t.Run(name, func(t *testing.T) {
			b := newBox(t)
			p := b.plan()
			dir, elsewhere := at(p), filepath.Join(b.dir, "elsewhere")
			for _, d := range []string{elsewhere, filepath.Dir(dir)} {
				if err := os.MkdirAll(d, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(elsewhere, dir); err != nil {
				t.Fatal(err)
			}
			if err := p.Install(); err == nil {
				t.Error("installed into a linked folder")
			}
			b.refused("a linked folder: " + name)
			if es, err := os.ReadDir(elsewhere); err != nil || len(es) != 0 {
				t.Errorf("written through the link: %v %v", es, err)
			}
		})
	}
}

// Another one's JSON under yugao's name is not taken for yugao's.
func TestAttackForeignJSON(t *testing.T) {
	b := newBox(t)
	p := b.plan()
	if err := os.MkdirAll(filepath.Dir(p.JSON), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{
		"", "null", "{}",
		`{"name":"` + HostName + `","type":"stdio","path":"/x/host","allowed_origins":["https://example.com/"]}`,
		`{"name":"` + HostName + `","type":"stdio","path":"/x/host","allowed_origins":["chrome-extension://a/","chrome-extension://b/"]}`,
		`{"name":"` + HostName + `","type":"stdio","path":"/x/other","allowed_origins":["chrome-extension://a/"]}`,
		`{"name":"` + HostName + `","type":"stdio","path":"/x/host","allowed_origins":["chrome-extension://a/"],"extra":1}`,
	} {
		if err := os.WriteFile(p.JSON, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		b.refused(body)
		if err := Remove(b.options()); err == nil {
			t.Errorf("removed: %s", body)
		}
		if got, err := os.ReadFile(p.JSON); err != nil || string(got) != body {
			t.Errorf("%q became %q %v", body, got, err)
		}
	}
}
