//go:build unix

package env

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeExe(t *testing.T, dir, name string, mode os.FileMode) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), mode); err != nil {
		t.Fatal(err)
	}
	return p
}

// A relative element (".", "..", "./bin", "bin") or an empty one that finds the program is
// ErrDot, with no command made, and the search does not go on to the absolute element that
// has the same program.
func TestAttackLookPathRelativeElements(t *testing.T) {
	cwd := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cwd, "sub", "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeExe(t, cwd, "prog", 0o700)
	writeExe(t, filepath.Join(cwd, "sub"), "prog", 0o700)
	writeExe(t, filepath.Join(cwd, "sub", "bin"), "prog", 0o700)
	abs := t.TempDir()
	want := writeExe(t, abs, "prog", 0o700)
	t.Chdir(filepath.Join(cwd, "sub"))
	sep := string(os.PathListSeparator)

	for _, path := range []string{
		".", sep + abs, "." + sep + abs, "bin" + sep + abs, "./bin" + sep + abs, ".." + sep + abs,
		"../sub/bin" + sep + abs, abs + sep + sep, // the empty element after the absolute one is not reached
	} {
		p, err := LookPath(Map(map[string]string{"PATH": path}), "prog")
		wantDot := path != abs+sep+sep
		if wantDot && !errors.Is(err, exec.ErrDot) {
			t.Errorf("PATH %q: err = %v, path %q; want ErrDot", path, err, p)
		}
		if !wantDot && (err != nil || p != want) {
			t.Errorf("PATH %q: = %q, %v; want %q", path, p, err, want)
		}
		if wantDot {
			if c, err := Command(context.Background(), Map(map[string]string{"PATH": path}), "prog"); err == nil || c != nil {
				t.Errorf("PATH %q: Command made %v, %v", path, c, err)
			}
		}
	}
}

// A folder named like the program, or a file without an execute bit, is skipped: the
// program in a later element is found (as exec.LookPath does).
func TestAttackLookPathSkipsNonExecutables(t *testing.T) {
	first := t.TempDir()
	if err := os.Mkdir(filepath.Join(first, "prog"), 0o755); err != nil {
		t.Fatal(err)
	}
	second := t.TempDir()
	writeExe(t, second, "prog", 0o600) // no execute bit
	third := t.TempDir()
	want := writeExe(t, third, "prog", 0o755)
	sep := string(os.PathListSeparator)
	p, err := LookPath(Map(map[string]string{"PATH": first + sep + second + sep + third}), "prog")
	if err != nil || p != want {
		t.Fatalf("= %q, %v; want %q", p, err, want)
	}
	// Only the folder and the non-executable: not found.
	if p, err := LookPath(Map(map[string]string{"PATH": first + sep + second}), "prog"); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("= %q, %v; want ErrNotFound", p, err)
	}
}

// A link to an executable is found; a link to a folder or to nothing is not.
func TestAttackLookPathSymlinks(t *testing.T) {
	dir := t.TempDir()
	target := writeExe(t, t.TempDir(), "real", 0o755)
	if err := os.Symlink(target, filepath.Join(dir, "good")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "dirlink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "missing"), filepath.Join(dir, "dangling")); err != nil {
		t.Fatal(err)
	}
	e := Map(map[string]string{"PATH": dir})
	if p, err := LookPath(e, "good"); err != nil || p != filepath.Join(dir, "good") {
		t.Errorf("good = %q, %v", p, err)
	}
	for _, name := range []string{"dirlink", "dangling"} {
		if p, err := LookPath(e, name); !errors.Is(err, exec.ErrNotFound) {
			t.Errorf("%s = %q, %v; want ErrNotFound", name, p, err)
		}
	}
}

// No PATH, an empty PATH and an empty or odd name: nothing is found, and nothing is looked
// for in the process's PATH or the current folder.
func TestAttackLookPathNothing(t *testing.T) {
	cwd := t.TempDir()
	writeExe(t, cwd, "prog", 0o755)
	t.Chdir(cwd)
	t.Setenv("PATH", cwd)
	for name, e := range map[string]Env{
		"nil map":    Map(nil),
		"no PATH":    Map(map[string]string{"HOME": "/x"}),
		"empty PATH": Map(map[string]string{"PATH": ""}), // an empty PATH has one empty element: "."
	} {
		p, err := LookPath(e, "prog")
		if name == "empty PATH" {
			// "." is the current folder: ErrDot (not run), never a clean result.
			if !errors.Is(err, exec.ErrDot) && !errors.Is(err, exec.ErrNotFound) {
				t.Errorf("%s: = %q, %v", name, p, err)
			}
			continue
		}
		if !errors.Is(err, exec.ErrNotFound) {
			t.Errorf("%s: = %q, %v; want ErrNotFound", name, p, err)
		}
	}
	e := Map(map[string]string{"PATH": cwd})
	for _, name := range []string{"", ".", "..", "prog/", "nope"} {
		if p, err := LookPath(e, name); err == nil && !filepath.IsAbs(p) {
			t.Errorf("LookPath(%q) = %q with no error (relative result)", name, p)
		} else if err == nil && name != "prog/" {
			t.Errorf("LookPath(%q) = %q, want an error", name, p)
		}
	}
}

// A name with a separator is checked and returned as it is, relative or not, whatever PATH
// is (the relative one is read from the command's Dir later): and Command keeps it.
func TestAttackCommandSeparatorNameStaysRelative(t *testing.T) {
	cwd := t.TempDir()
	if err := os.Mkdir(filepath.Join(cwd, "bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeExe(t, filepath.Join(cwd, "bin"), "agent", 0o700)
	t.Chdir(cwd)
	e := Map(map[string]string{"PATH": t.TempDir()})
	p, err := LookPath(e, "bin/agent")
	if err != nil || p != "bin/agent" {
		t.Fatalf("= %q, %v", p, err)
	}
	c, err := Command(context.Background(), e, "bin/agent")
	if err != nil {
		t.Fatal(err)
	}
	if c.Path != "bin/agent" || c.Err != nil {
		t.Errorf("Path %q, Err %v", c.Path, c.Err)
	}
	if _, err := LookPath(e, "bin/none"); !errors.Is(err, exec.ErrNotFound) && err == nil {
		t.Errorf("bin/none found")
	}
}

// What Command runs is found in the Env's PATH and sees the Env's variables only, even when
// the process's PATH and variables are different; Map values with "=", empty values and
// duplicates of names survive as given.
func TestAttackCommandRunsWithTheEnvOnly(t *testing.T) {
	bin := t.TempDir()
	out := filepath.Join(t.TempDir(), "out")
	script := "#!/bin/sh\nprintf '%s|%s|%s|%s' \"$A\" \"$B\" \"${PROC-unset}\" \"$PATH\" > " + out + "\n"
	if err := os.WriteFile(filepath.Join(bin, "prog"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "prog"), []byte("#!/bin/sh\necho other > "+out+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", other+string(os.PathListSeparator)+"/usr/bin:/bin")
	t.Setenv("PROC", "process")
	t.Setenv("A", "process")
	e := Map(map[string]string{"PATH": bin + string(os.PathListSeparator) + "/bin", "A": "x=y=z", "B": ""})
	c, err := Command(context.Background(), e, "prog")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	if want := "x=y=z||unset|" + bin + string(os.PathListSeparator) + "/bin"; string(b) != want {
		t.Fatalf("child saw %q, want %q", b, want)
	}
}

// Environ is the same each time and holds no entry of the process.
func TestAttackMapEnviron(t *testing.T) {
	t.Setenv("YUGAO_ENV_PROCESS_ONLY", "p")
	m := map[string]string{"B": "2", "A": "1", "C": "a=b"}
	e := Map(m)
	want := []string{"A=1", "B=2", "C=a=b"}
	for range 5 {
		if got := e.Environ(); !slices.Equal(got, want) {
			t.Fatalf("Environ = %q", got)
		}
	}
	if got := Map(nil).Environ(); len(got) != 0 {
		t.Errorf("Map(nil).Environ = %q", got)
	}
	// What Environ returns is a copy: writing to it does not change the Env.
	got := e.Environ()
	got[0] = "A=changed"
	if v := Get(e, "A"); v != "1" {
		t.Errorf("A = %q after writing to Environ's result", v)
	}
	for _, kv := range OS().Environ() {
		if strings.HasPrefix(kv, "YUGAO_ENV_PROCESS_ONLY=") {
			return
		}
	}
	t.Error("OS() does not read the current value")
}

// Home: an empty HOME is no home (the process's HOME is not used), and a Map without HOME
// has none.
func TestAttackHomeIsTheEnvsOnly(t *testing.T) {
	t.Setenv("HOME", "/process/home")
	for _, m := range []map[string]string{nil, {"HOME": ""}, {"PATH": "/bin"}} {
		if h, err := Home(Map(m)); err == nil {
			t.Errorf("Home(%v) = %q, want an error", m, h)
		}
	}
	if h, err := Home(Map(map[string]string{"HOME": "/mine"})); err != nil || h != "/mine" {
		t.Errorf("Home = %q, %v", h, err)
	}
}
