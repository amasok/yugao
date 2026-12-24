// Package env is the one place that reads the environment of the process
// (openspec/changes/archive/2026-12-14-test-env design.md 1 章). Every other package reads the Env it is given:
// the entry point makes OS() once and passes it down, and a test passes a Map of its own,
// so that tests do not share the process's environment and can run in parallel. OS() is
// called in production only by cmd/yugao's main, wire's newOptions and xdg
// (archtest/env_test.go).
//
// Child processes are made with Command, which finds the program in the Env's PATH and
// gives the child the Env's variables (not the process's).
//
// The standard library only, so any layer may use it (archtest).
package env

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
)

// Env is where the environment variables are read from.
type Env interface {
	// Lookup is the value of name, and whether it is set.
	Lookup(name string) (string, bool)
	// Environ is every variable as "K=V": what a child process is given (exec.Cmd.Env).
	Environ() []string
}

// OS is the process's environment. It reads the current values each time (it does not copy
// them), so a test that passes OS() still sees what t.Setenv set after.
func OS() Env { return osEnv{} }

type osEnv struct{}

func (osEnv) Lookup(name string) (string, bool) { return os.LookupEnv(name) }
func (osEnv) Environ() []string                 { return os.Environ() }

// Map is an environment of the variables in m. It keeps a copy: changing m afterwards does
// not change it.
func Map(m map[string]string) Env {
	c := make(map[string]string, len(m))
	for k, v := range m {
		c[k] = v
	}
	return mapEnv(c)
}

type mapEnv map[string]string

func (m mapEnv) Lookup(name string) (string, bool) {
	v, ok := m[name]
	return v, ok
}

// Environ is sorted by name, so that a child is given the same environment each time.
func (m mapEnv) Environ() []string {
	out := make([]string, 0, len(m))
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}

// Get is the value of name in e ("" when it is not set).
func Get(e Env, name string) string {
	v, _ := e.Lookup(name)
	return v
}

// Getter is Get for e as a function of the name (the form i18n.Detect takes).
func Getter(e Env) func(string) string {
	return func(name string) string { return Get(e, name) }
}

// Home is the user's home folder by the rules of os.UserHomeDir, read from e: $HOME on
// unix, %USERPROFILE% on windows, $home on plan9. It is an error when that is empty.
func Home(e Env) (string, error) {
	name := "HOME"
	switch runtime.GOOS {
	case "windows":
		name = "USERPROFILE"
	case "plan9":
		name = "home"
	}
	if v := Get(e, name); v != "" {
		return v, nil
	}
	switch runtime.GOOS {
	case "android":
		return "/sdcard", nil
	case "ios":
		return "/", nil
	}
	return "", errors.New("$" + name + " is not defined")
}

// Command is exec.CommandContext for a program found by LookPath in e's PATH, with e's
// variables as the child's environment (c.Env = e.Environ()). A caller that gives the child
// fewer variables replaces c.Env. A program that is not found is LookPath's error.
//
// It is the one place that makes a child process (archtest): so that no child is started
// with a nil Env (which hands it the process's environment) or found in the process's PATH.
func Command(ctx context.Context, e Env, name string, args ...string) (*exec.Cmd, error) {
	path, err := LookPath(e, name)
	if err != nil {
		return nil, err
	}
	// path is absolute, or relative with a separator in it (a name with a separator is
	// kept as it is): exec does not look it up in the process's PATH again.
	c := exec.CommandContext(ctx, path, args...)
	c.Env = e.Environ()
	return c, nil
}

// hasSeparator reports whether name is a path rather than a name to look up in PATH.
func hasSeparator(name string) bool {
	if strings.Contains(name, "/") {
		return true
	}
	return runtime.GOOS == "windows" && strings.ContainsAny(name, `\:`)
}
