package env_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testguard"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

func TestMain(m *testing.M) { testguard.Main(m) }

// program writes an executable script named name in dir.
func program(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	testenv.WriteScript(t, p, "#!/bin/sh\nexit 0\n")
	return p
}

func unixOnly(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the execute bit is unix's")
	}
}

func TestLookPathFindsInPATH(t *testing.T) {
	t.Parallel()
	unixOnly(t)
	a, b := t.TempDir(), t.TempDir()
	want := program(t, b, "tool")
	got, err := env.LookPath(env.Map(map[string]string{"PATH": a + string(os.PathListSeparator) + b}), "tool")
	if err != nil || got != want {
		t.Fatalf("LookPath = %q, %v; want %q", got, err, want)
	}
}

func TestLookPathNotFound(t *testing.T) {
	t.Parallel()
	_, err := env.LookPath(env.Map(map[string]string{"PATH": t.TempDir()}), "no-such-tool")
	if !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("err = %v, want exec.ErrNotFound", err)
	}
	_, err = env.LookPath(env.Map(nil), "sh")
	if !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("no PATH: err = %v, want exec.ErrNotFound", err)
	}
}

// The process's PATH is not read: a program only in it is not found through a Map.
func TestLookPathIgnoresProcessPATH(t *testing.T) {
	unixOnly(t)
	dir := t.TempDir()
	program(t, dir, "only-in-process")
	t.Setenv("PATH", dir)
	if _, err := env.LookPath(env.Map(map[string]string{"PATH": t.TempDir()}), "only-in-process"); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("err = %v, want exec.ErrNotFound", err)
	}
	if _, err := env.LookPath(env.OS(), "only-in-process"); err != nil {
		t.Fatalf("OS: %v", err)
	}
}

func TestLookPathNotExecutable(t *testing.T) {
	t.Parallel()
	unixOnly(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tool"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	e := env.Map(map[string]string{"PATH": dir})
	for _, n := range []string{"tool", "sub"} {
		if _, err := env.LookPath(e, n); !errors.Is(err, exec.ErrNotFound) {
			t.Errorf("%s: err = %v, want exec.ErrNotFound", n, err)
		}
	}
	// One that is not executable is skipped for the next element.
	b := t.TempDir()
	want := program(t, b, "tool")
	got, err := env.LookPath(env.Map(map[string]string{"PATH": dir + string(os.PathListSeparator) + b}), "tool")
	if err != nil || got != want {
		t.Fatalf("LookPath = %q, %v; want %q", got, err, want)
	}
}

// A program found through a relative or empty element of PATH is exec.ErrDot, even when a
// later element has one too.
func TestLookPathRelativeElementIsErrDot(t *testing.T) {
	unixOnly(t)
	dir := t.TempDir()
	program(t, dir, "tool")
	if err := os.Mkdir(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	program(t, filepath.Join(dir, "bin"), "tool")
	abs := t.TempDir()
	program(t, abs, "tool")
	t.Chdir(dir)
	sep := string(os.PathListSeparator)
	for _, path := range []string{"" + sep + abs, "." + sep + abs, "bin" + sep + abs} {
		_, err := env.LookPath(env.Map(map[string]string{"PATH": path}), "tool")
		if !errors.Is(err, exec.ErrDot) {
			t.Errorf("PATH %q: err = %v, want exec.ErrDot", path, err)
		}
	}
	// Command does not make a command for it.
	if c, err := env.Command(context.Background(), env.Map(map[string]string{"PATH": "." + sep + abs}), "tool"); !errors.Is(err, exec.ErrDot) || c != nil {
		t.Errorf("Command = %v, %v; want nil, exec.ErrDot", c, err)
	}
}

// A name with a separator is only checked, and stays relative.
func TestLookPathNameWithSeparator(t *testing.T) {
	unixOnly(t)
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	program(t, filepath.Join(dir, "bin"), "agent")
	t.Chdir(dir)
	e := env.Map(map[string]string{"PATH": t.TempDir()})
	got, err := env.LookPath(e, "bin/agent")
	if err != nil || got != "bin/agent" {
		t.Fatalf("LookPath = %q, %v; want bin/agent", got, err)
	}
	abs := filepath.Join(dir, "bin", "agent")
	if got, err := env.LookPath(e, abs); err != nil || got != abs {
		t.Fatalf("LookPath(abs) = %q, %v", got, err)
	}
	if _, err := env.LookPath(e, "bin/missing"); err == nil {
		t.Fatal("bin/missing: no error")
	}
	c, err := env.Command(context.Background(), e, "bin/agent")
	if err != nil {
		t.Fatal(err)
	}
	if c.Path != "bin/agent" {
		t.Fatalf("Command.Path = %q, want bin/agent (relative, read from cmd.Dir)", c.Path)
	}
}

func TestCommandSetsEnv(t *testing.T) {
	t.Parallel()
	unixOnly(t)
	dir := t.TempDir()
	want := program(t, dir, "tool")
	e := env.Map(map[string]string{"PATH": dir, "A": "1"})
	c, err := env.Command(context.Background(), e, "tool", "x")
	if err != nil {
		t.Fatal(err)
	}
	if c.Path != want || !slices.Equal(c.Args, []string{want, "x"}) {
		t.Fatalf("Path %q Args %q", c.Path, c.Args)
	}
	if !slices.Equal(c.Env, []string{"A=1", "PATH=" + dir}) {
		t.Fatalf("Env = %q", c.Env)
	}
	if err := c.Run(); err != nil {
		t.Fatal(err)
	}
	if _, err := env.Command(context.Background(), e, "missing"); !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestMapIsACopy(t *testing.T) {
	t.Parallel()
	m := map[string]string{"A": "1"}
	e := env.Map(m)
	m["A"] = "2"
	m["B"] = "3"
	if v, ok := e.Lookup("A"); !ok || v != "1" {
		t.Fatalf("A = %q %v", v, ok)
	}
	if _, ok := e.Lookup("B"); ok {
		t.Fatal("B is set")
	}
	if got := e.Environ(); !slices.Equal(got, []string{"A=1"}) {
		t.Fatalf("Environ = %q", got)
	}
	if env.Get(e, "B") != "" || env.Getter(e)("A") != "1" {
		t.Fatal("Get/Getter")
	}
	if v, ok := env.Map(map[string]string{"E": ""}).Lookup("E"); !ok || v != "" {
		t.Fatal("an empty value is set")
	}
}

func TestOSReadsTheProcess(t *testing.T) {
	e := env.OS()
	t.Setenv("YUGAO_ENV_TEST", "after")
	if env.Get(e, "YUGAO_ENV_TEST") != "after" {
		t.Fatal("OS does not read the current value")
	}
	if !slices.Contains(e.Environ(), "YUGAO_ENV_TEST=after") {
		t.Fatal("Environ")
	}
}

func TestHome(t *testing.T) {
	t.Parallel()
	name := "HOME"
	if runtime.GOOS == "windows" {
		name = "USERPROFILE"
	}
	if h, err := env.Home(env.Map(map[string]string{name: "/h"})); err != nil || h != "/h" {
		t.Fatalf("Home = %q, %v", h, err)
	}
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		return
	}
	for _, m := range []map[string]string{nil, {name: ""}} {
		if h, err := env.Home(env.Map(m)); err == nil {
			t.Fatalf("%v: Home = %q, want an error", m, h)
		}
	}
}
