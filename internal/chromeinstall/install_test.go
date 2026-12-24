//go:build unix

package chromeinstall

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testguard"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

func TestMain(m *testing.M) { testguard.Main(m) }

// extensionID is chromehost.ExtensionID (an adapter's test does not import an entry point:
// cmd/yugao's test checks that the two go together).
const extensionID = "kenmfoaljighnhompkombfdpdehhbcfl"

const origin = "chrome-extension://" + extensionID + "/"

// box is a home folder of the test's own, with a yugao and a git to run.
type box struct {
	t      *testing.T
	dir    string
	vars   map[string]string
	bin    string
	inside []string // the registered repositories
}

// newBox has names with a blank and a ' in them.
func newBox(t *testing.T) *box {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Whatever the umask is: with 002 (CI's) the group may write the folder TempDir makes.
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b := &box{t: t, dir: dir, bin: filepath.Join(dir, "my bin's"), vars: testenv.Vars(t)}
	b.vars["HOME"] = filepath.Join(dir, "home")
	b.vars["XDG_DATA_HOME"] = filepath.Join(dir, "da ta'")
	b.vars["PATH"] = b.bin
	for _, d := range []string{b.vars["HOME"], b.vars["XDG_DATA_HOME"], b.bin} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	testenv.WriteScript(t, filepath.Join(b.bin, "yugao"), "#!/bin/sh\nprintf '%s\\n' \"$PATH\" \"$XDG_DATA_HOME\" \"${XDG_STATE_HOME-unset}\" \"$@\"\n")
	testenv.WriteScript(t, filepath.Join(b.bin, "git"), "#!/bin/sh\n")
	return b
}

func (b *box) options() Options {
	return Options{Env: env.Map(b.vars), GOOS: "darwin", Executable: filepath.Join(b.bin, "yugao"), Version: "1.2.3 (commit abc)", Origin: origin,
		Temporary: func(string) bool { return false },
		Inside: func(p string) bool {
			return slices.ContainsFunc(b.inside, func(d string) bool { return p == d || strings.HasPrefix(p, d+"/") })
		}}
}

func (b *box) plan() *Plan {
	b.t.Helper()
	p, err := NewPlan(b.options())
	if err != nil {
		b.t.Fatal(err)
	}
	return p
}

func (b *box) refused(why string) {
	b.t.Helper()
	if _, err := NewPlan(b.options()); err == nil {
		b.t.Errorf("%s: not refused", why)
	}
}

func (b *box) chmod(path string, mode fs.FileMode) {
	b.t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		b.t.Fatal(err)
	}
}

func modeOf(t *testing.T, path string) fs.FileMode {
	t.Helper()
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

// all is every name under dir.
func all(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	if err := filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		out = append(out, p)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// The id is the key's: the first 16 bytes of its SHA-256, a to p for 0 to f.
func TestManifest(t *testing.T) {
	b, err := extFiles.ReadFile("ext/manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Key         string   `json:"key"`
		Permissions []string `json:"permissions"`
		Hosts       []string `json:"host_permissions"`
		Optional    []string `json:"optional_permissions"`
		Connectable any      `json:"externally_connectable"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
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
	if id != extensionID {
		t.Errorf("the key's id = %s", id)
	}
	if !slices.Equal(m.Permissions, []string{"nativeMessaging", "storage", "sidePanel"}) || m.Hosts != nil || m.Optional != nil || m.Connectable != nil {
		t.Errorf("the permissions = %+v", m)
	}
}

func TestManifestVersion(t *testing.T) {
	b, _ := extFiles.ReadFile("ext/manifest.json")
	for v, want := range map[string]string{"1.2.3": "1.2.3", "v0.23.0 (commit x)": "0.23.0", "dev": "0.0.1", "0.0.0": "0.0.1", "1.99999.0": "0.0.1",
		"0.24.1-0.20261224-abc": "0.24.1"} {
		out, err := manifestOf(b, v)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(out, &m); err != nil || m["version"] != want || m["version_name"] != v {
			t.Errorf("%s: %v %v %v", v, m["version"], m["version_name"], err)
		}
	}
}

func TestInstall(t *testing.T) {
	b := newBox(t)
	delete(b.vars, "XDG_STATE_HOME")
	b.vars["XDG_CACHE_HOME"] = "relative" // not decided
	b.vars["SECRET_TOKEN"] = "hunter2"
	before := all(t, b.dir)
	p := b.plan()
	if got := all(t, b.dir); !slices.Equal(got, before) {
		t.Fatalf("planning wrote: %v", got)
	}
	if p.Yugao != (Program{Path: filepath.Join(b.bin, "yugao")}) || p.Git != (Program{Path: filepath.Join(b.bin, "git")}) {
		t.Errorf("the programs: %+v %+v", p.Yugao, p.Git)
	}
	for range 2 { // again replaces
		if err := b.plan().Install(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p.Extension, "old.js"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.plan().Install(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(p.Extension, "old.js")); err == nil {
		t.Error("the old extension's file is left")
	}
	dir := filepath.Join(b.vars["XDG_DATA_HOME"], "yugao", "chrome")
	es, err := os.ReadDir(dir)
	if err != nil || len(es) != 2 {
		t.Errorf("the folder holds %v %v", es, err)
	}
	for path, want := range map[string]fs.FileMode{dir: 0o700, p.Host: 0o700, p.Extension: 0o700, p.JSON: 0o600, filepath.Dir(p.JSON): 0o700} {
		if got := modeOf(t, path); got != want {
			t.Errorf("%s: %o, want %o", path, got, want)
		}
	}
	raw, err := os.ReadFile(p.JSON)
	if err != nil {
		t.Fatal(err)
	}
	var j map[string]any
	if err := json.Unmarshal(raw, &j); err != nil {
		t.Fatal(err)
	}
	if o := j["allowed_origins"].([]any); len(o) != 1 || o[0] != origin || j["path"] != p.Host || j["name"] != "io.github.amasok.yugao" || j["type"] != "stdio" {
		t.Errorf("the JSON = %v", j)
	}

	// The script runs yugao with the environment decided, whatever Chrome's is.
	c, err := env.Command(context.Background(), env.Map(map[string]string{"PATH": "/nowhere", "XDG_STATE_HOME": "/other"}), p.Host, origin, "a b")
	if err != nil {
		t.Fatal(err)
	}
	out, err := c.Output()
	want := strings.Join([]string{b.bin, b.vars["XDG_DATA_HOME"], "unset", "chrome", "host", origin, "a b"}, "\n") + "\n"
	if err != nil || string(out) != want {
		t.Errorf("the script ran %q %v, want %q", out, err, want)
	}
	script, err := os.ReadFile(p.Host)
	if err != nil || strings.Contains(string(script), "hunter2") || strings.Contains(string(script), "relative") {
		t.Errorf("the script = %s %v", script, err)
	}
}

func TestLinuxPlace(t *testing.T) {
	b := newBox(t)
	o := b.options()
	o.GOOS = "linux"
	p, err := NewPlan(o)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(b.vars["HOME"], ".config/google-chrome/NativeMessagingHosts/io.github.amasok.yugao.json"); p.JSON != want {
		t.Errorf("JSON = %s", p.JSON)
	}
	o.GOOS = "windows"
	if _, err := NewPlan(o); err == nil {
		t.Error("windows is taken")
	}
}

// What the group may write is shown; what anyone may, or is in a repository, is refused.
func TestPrograms(t *testing.T) {
	b := newBox(t)
	b.chmod(b.bin, 0o775) // Homebrew's form
	if p := b.plan(); !p.Git.Group || !p.Yugao.Group {
		t.Errorf("no mark of the group: %+v %+v", p.Git, p.Yugao)
	}
	b.chmod(b.bin, 0o777)
	b.refused("a folder anyone may write")
	b.chmod(b.bin, 0o777|fs.ModeSticky)
	b.refused("a folder anyone may add to")
	b.chmod(b.bin, 0o755)
	b.chmod(b.dir, 0o775)
	if p := b.plan(); !p.Git.Group {
		t.Error("no mark of the group for a folder on the way")
	}
	b.chmod(b.dir, 0o777|fs.ModeSticky) // as /tmp
	if p := b.plan(); p.Git.Group || p.Yugao.Group {
		t.Errorf("a mark for /tmp: %+v %+v", p.Git, p.Yugao)
	}
	b.chmod(b.bin, 0o775|fs.ModeSticky)
	if p := b.plan(); !p.Git.Group {
		t.Error("no mark of the group for the program's own folder")
	}
	b.chmod(b.bin, 0o755)
	b.chmod(b.dir, 0o755)
	git := filepath.Join(b.bin, "git")
	b.chmod(git, 0o777)
	b.refused("a git anyone may write")
	b.chmod(git, 0o755)

	// A link: the folder it is in, those on its way and its end are all looked at.
	real := filepath.Join(b.dir, "cellar", "real")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(git, filepath.Join(real, "git")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../cellar/hop", git); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real/git", filepath.Join(b.dir, "cellar", "hop")); err != nil {
		t.Fatal(err)
	}
	if p := b.plan(); p.Git.Path != git || p.Git.Group {
		t.Errorf("a link: %+v", p.Git)
	}
	for _, d := range []string{real, filepath.Dir(real)} {
		b.chmod(d, 0o777)
		b.refused("anyone may write " + filepath.Base(d))
		b.chmod(d, 0o755)
		b.inside = []string{d}
		b.refused("a repository at " + filepath.Base(d))
		b.inside = nil
	}
	b.inside = []string{b.bin}
	b.refused("the link in a repository")
	b.inside = nil
	if err := os.Remove(filepath.Join(real, "git")); err != nil {
		t.Fatal(err)
	}
	b.refused("no git")

	if _, err := os.Stat("/usr/bin/true"); err == nil { // root's
		if _, _, err := b.options().checkProgram("/usr/bin/true"); err != nil {
			t.Errorf("root's program: %v", err)
		}
	}
}

func TestYugaoPath(t *testing.T) {
	b := newBox(t)
	other := filepath.Join(b.dir, "other")
	testenv.WriteScript(t, other, "#!/bin/sh\n")
	o := b.options()
	o.Executable = other
	p, err := NewPlan(o)
	if err != nil || p.Yugao.Path != other {
		t.Errorf("another yugao is in PATH: %+v %v", p, err)
	}
	link := filepath.Join(b.dir, "exe")
	if err := os.Symlink(filepath.Join(b.bin, "yugao"), link); err != nil {
		t.Fatal(err)
	}
	o.Executable = link
	if p, err := NewPlan(o); err != nil || p.Yugao.Path != filepath.Join(b.bin, "yugao") {
		t.Errorf("the same file in PATH: %+v %v", p, err)
	}
	o.Temporary = nil
	b.vars["TMPDIR"] = b.dir
	o.Env = env.Map(b.vars)
	if _, err := NewPlan(o); err == nil {
		t.Error("a yugao in a temporary folder is taken")
	}
	for p, want := range map[string]bool{"/tmp/x/yugao": true, "/opt/bin/yugao": false, "/home/u/.cache/go-build123/b001/exe/yugao": true} {
		if Temporary(env.Map(nil), p) != want {
			t.Errorf("Temporary(%s) = %v", p, !want)
		}
	}
}

func TestControlCharacters(t *testing.T) {
	b := newBox(t)
	for _, v := range []string{"/a\nb", "/a\x1bb", "/a\u0085b"} {
		b.vars["XDG_CONFIG_HOME"] = v
		b.refused("a control character in XDG_CONFIG_HOME")
	}
}

// A place that is a link, others' to write, in a repository, or holds what is not yugao's is
// refused and left as it is.
func TestPlaces(t *testing.T) {
	b := newBox(t)
	p := b.plan()
	if err := p.Install(); err != nil {
		t.Fatal(err)
	}
	dir, native := filepath.Dir(p.Host), filepath.Dir(p.JSON)
	for _, path := range []string{dir, native, p.Extension, p.Host, p.JSON} {
		was := modeOf(t, path)
		b.chmod(path, was|0o020)
		b.refused("the group may write " + path)
		b.chmod(path, was)

		aside := filepath.Join(b.dir, "aside")
		if err := os.Rename(path, aside); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(aside, path); err != nil {
			t.Fatal(err)
		}
		b.refused("a link at " + path)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(aside, path); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{b.vars["XDG_DATA_HOME"], native} {
		b.inside = []string{d}
		b.refused("in a repository: " + d)
		b.inside = nil
	}
	for path, body := range map[string]string{
		p.JSON: `{"name":"io.github.amasok.yugao","path":"/x/host","type":"stdio","allowed_origins":["chrome-extension://a/","chrome-extension://b/"]}`,
		p.Host: "#!/bin/sh\nexec something\n",
		filepath.Join(p.Extension, "manifest.json"): `{"key":"another"}`,
	} {
		was, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		mode := modeOf(t, path)
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
		b.refused("not yugao's: " + path)
		if err := p.Install(); err == nil { // a plan made before
			t.Errorf("%s: written over", path)
		}
		if got, _ := os.ReadFile(path); string(got) != body {
			t.Errorf("%s was changed", path)
		}
		if err := os.WriteFile(path, was, mode); err != nil {
			t.Fatal(err)
		}
	}
	b.plan()
}

// The first install, before the folders are there, is refused in a repository too.
func TestPlaceNotThereYet(t *testing.T) {
	b := newBox(t)
	b.inside = []string{b.vars["HOME"]}
	b.refused("the home folder is a repository")
}

// A folder's way through a link in a repository is refused, though it ends outside: who
// writes there could turn it elsewhere.
func TestPlaceThroughARepository(t *testing.T) {
	for _, of := range []string{"data", "native"} {
		b := newBox(t)
		repo, out := filepath.Join(b.dir, "repo"), filepath.Join(b.dir, "out")
		for _, d := range []string{repo, out} {
			if err := os.Mkdir(d, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		from := b.vars["XDG_DATA_HOME"]
		if of == "native" {
			from = filepath.Join(b.vars["HOME"], "Library")
		} else if err := os.Remove(from); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(out, filepath.Join(repo, "share")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(repo, "share"), from); err != nil {
			t.Fatal(err)
		}
		b.plan() // no repository: as it is
		b.inside = []string{repo}
		b.refused(of + " through a link in a repository")
	}
}

// What a stopped install left is taken away by the next.
func TestInstallAfterAStop(t *testing.T) {
	b := newBox(t)
	p := b.plan()
	if err := p.Install(); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(p.Host)
	if err := os.Rename(p.Extension, filepath.Join(dir, oldPrefix+"1")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, partPrefix+"2"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(p.JSON), "other.json"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := b.plan().Install(); err != nil {
		t.Fatal(err)
	}
	if es, _ := os.ReadDir(dir); len(es) != 2 {
		t.Errorf("left over: %v", es)
	}
	if _, err := os.Lstat(filepath.Join(filepath.Dir(p.JSON), "other.json")); err != nil {
		t.Errorf("another host's JSON: %v", err)
	}
}

func TestRemove(t *testing.T) {
	b := newBox(t)
	p := b.plan()
	if err := p.Install(); err != nil {
		t.Fatal(err)
	}
	host, err := os.ReadFile(p.Host)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Host, []byte("#!/bin/sh\nmine\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Remove(b.options()); err == nil {
		t.Error("removed though the script is not yugao's")
	}
	for _, path := range []string{p.JSON, p.Host, p.Extension} {
		if _, err := os.Lstat(path); err != nil {
			t.Errorf("removed: %v", err)
		}
	}
	if err := os.WriteFile(p.Host, host, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p.JSON); err != nil {
		t.Fatal(err)
	}
	items, err := Find(b.options())
	want := []Item{{Path: p.JSON}, {Path: p.Host, There: true}, {Path: p.Extension, There: true}}
	if err != nil || !slices.Equal(items, want) {
		t.Fatalf("%+v %v", items, err)
	}
	if err := os.Mkdir(filepath.Join(filepath.Dir(p.Host), oldPrefix+"1"), 0o700); err != nil { // of a stopped install
		t.Fatal(err)
	}
	if err := Remove(b.options()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Dir(p.Host)); err == nil {
		t.Error("something is left")
	}
}

func TestSame(t *testing.T) {
	b := newBox(t)
	p := b.plan()
	if !p.Same(b.plan()) {
		t.Error("the same plan is not the same")
	}
	b.vars["XDG_STATE_HOME"] = "/elsewhere"
	if p.Same(b.plan()) {
		t.Error("another environment is the same")
	}
}
