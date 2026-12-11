package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// withLang runs the rest of the test with the root deciding l (from YUGAO_LANG), and puts
// i18n's default language back to Japanese after it. Not with t.Parallel (t.Setenv forbids
// it): the default is the process's.
func withLang(t *testing.T, l i18n.Lang) {
	t.Helper()
	t.Setenv("YUGAO_LANG", l.String())
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
}

// langEnv clears what decides the language (testguard set YUGAO_LANG=ja), points the
// settings at a temporary folder with config (when not ""), and puts the default language
// back to Japanese after the test.
func langEnv(t *testing.T, config string) {
	t.Helper()
	for _, k := range []string{"YUGAO_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		t.Setenv(k, "")
	}
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if config != "" {
		if err := os.MkdirAll(filepath.Join(dir, "yugao"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "yugao", "config.toml"), []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
}

// rootLang is the language the root decided: its own, a command's under it, and i18n's
// default must agree.
func rootLang(t *testing.T, e env.Env) i18n.Lang {
	t.Helper()
	var out, errOut bytes.Buffer
	var root = newRoot(&out, &errOut)
	if e != nil {
		root = newRootEnv(&out, &errOut, e)
	}
	l := cli.Lang(root)
	for _, name := range []string{"status", "mcp", "web", "tui", "review"} {
		sub, _, err := root.Find([]string{name})
		if err != nil || sub == root {
			t.Fatalf("no %s command: %v", name, err)
		}
		if got := cli.Lang(sub); got != l {
			t.Errorf("%s: language %v, the root's %v", name, got, l)
		}
	}
	if d := i18n.Default(); d != l {
		t.Errorf("i18n.Default() = %v, the root's %v", d, l)
	}
	return l
}

// The root decides the language before the commands are made (design-mechanism.md 2 章):
// YUGAO_LANG, then [ui] language, then (stages 1–16) Japanese for auto.
func TestRootDecidesLang(t *testing.T) {
	for _, c := range []struct {
		name, config string
		env          map[string]string
		want         i18n.Lang
	}{
		{"YUGAO_LANG en", "", map[string]string{"YUGAO_LANG": "en"}, i18n.En},
		{"YUGAO_LANG en beats the setting ja", "[ui]\nlanguage = \"ja\"\n", map[string]string{"YUGAO_LANG": "en"}, i18n.En},
		{"YUGAO_LANG ja_JP.UTF-8 beats the setting en", "[ui]\nlanguage = \"en\"\n", map[string]string{"YUGAO_LANG": "ja_JP.UTF-8"}, i18n.Ja},
		{"the setting en beats LANG ja", "[ui]\nlanguage = \"en\"\n", map[string]string{"LANG": "ja_JP.UTF-8"}, i18n.En},
		{"the setting ja", "[ui]\nlanguage = \"ja\"\n", map[string]string{"LANG": "en_US.UTF-8"}, i18n.Ja},
		{"auto is Japanese until the last stage", "[ui]\nlanguage = \"auto\"\n", map[string]string{"LANG": "en_US.UTF-8"}, i18n.Ja},
		{"nothing", "", nil, i18n.Ja},
		{"unreadable settings: the environment", "[ui]\nlanguage = \"fr\"\n", map[string]string{"YUGAO_LANG": "en"}, i18n.En},
		{"broken settings: the environment", "[ui\n", map[string]string{"YUGAO_LANG": "en"}, i18n.En},
	} {
		t.Run(c.name, func(t *testing.T) {
			langEnv(t, c.config)
			// through the process's environment
			for k, v := range c.env {
				t.Setenv(k, v)
			}
			if got := rootLang(t, nil); got != c.want {
				t.Errorf("newRoot: %v, want %v", got, c.want)
			}
			// through a getenv given to the root (the process's YUGAO_LANG is ja here)
			t.Setenv("YUGAO_LANG", "ja")
			if c.env["YUGAO_LANG"] == "" {
				t.Setenv("YUGAO_LANG", "")
			}
			// (the settings are found from the given environment too)
			m := map[string]string{"XDG_CONFIG_HOME": os.Getenv("XDG_CONFIG_HOME")}
			for k, v := range c.env {
				m[k] = v
			}
			if got := rootLang(t, env.Map(m)); got != c.want {
				t.Errorf("newRootEnv: %v, want %v", got, c.want)
			}
		})
	}
}

// withLang makes the root English, and the default goes back to Japanese after the test.
func TestWithLang(t *testing.T) {
	t.Run("en", func(t *testing.T) {
		withLang(t, i18n.En)
		if got := rootLang(t, nil); got != i18n.En {
			t.Errorf("root = %v, want en", got)
		}
		if _, _, err := run(t, "version"); err != nil {
			t.Fatal(err)
		}
	})
	if d := i18n.Default(); d != i18n.Ja {
		t.Errorf("after withLang: default %v, want ja", d)
	}
}

// A [ui] language the settings do not know (design-mechanism.md 2 章): the entry points
// that stop on wrong settings stop as they do now (yugao web: exit code 2, the key named),
// and the agents' entry points (status) go on, the language decided without the settings.
func TestUnknownLanguageSetting(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("base")
	t.Chdir(r.Dir)
	langEnv(t, "[ui]\nlanguage = \"fr\"\n[web_approval]\nenabled = true\n")
	t.Setenv("LANG", "ja_JP.UTF-8")

	stdout, stderr, err := run(t, "web", "--print-url")
	if cli.ExitCode(err) != 2 || !strings.Contains(stdout+stderr+errText(err), `ui.language: unknown value "fr" (want auto, ja or en)`) {
		t.Errorf("web: exit %d, %v\n%s%s", cli.ExitCode(err), err, stdout, stderr)
	}

	stdout, stderr, err = run(t, "status")
	if err != nil {
		t.Fatalf("status stopped: %v\n%s", err, stderr)
	}
	if stdout == "" {
		t.Errorf("status printed nothing")
	}
	if d := i18n.Default(); d != i18n.Ja {
		t.Errorf("status: language %v, want ja (the locale)", d)
	}

	t.Setenv("YUGAO_LANG", "en")
	if _, stderr, err := run(t, "status"); err != nil {
		t.Fatalf("status with YUGAO_LANG=en stopped: %v\n%s", err, stderr)
	}
	if d := i18n.Default(); d != i18n.En {
		t.Errorf("status with YUGAO_LANG=en: language %v, want en", d)
	}

	// --help does not stop on the settings either.
	if _, stderr, err := run(t, "--help"); err != nil {
		t.Fatalf("--help: %v\n%s", err, stderr)
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
