package main

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// The commands of cmd/yugao (the root, tui, mcp, version) have help with examples whose
// yugao command lines parse, like internal/cli's (Issue #21, which checks its commands'
// examples fully), in both languages (Issue #46): English with no Japanese, Japanese in
// Japanese. Here the words are split on spaces only, so only the command and its flags
// are checked, not the arguments.
func TestHelpOfRootCommands(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.En, i18n.Ja} {
		t.Run(l.String(), func(t *testing.T) {
			cliInLang(t, l)
			checkRootCommandsHelp(t, l)
		})
	}
}

func checkRootCommandsHelp(t *testing.T, l i18n.Lang) {
	t.Helper()
	newTree := func() *cobra.Command { return newRoot(io.Discard, io.Discard) }
	root := newTree()
	cmds := []*cobra.Command{root}
	for _, name := range []string{"tui", "mcp", "version"} {
		c, _, err := root.Find([]string{name})
		if err != nil || c.Name() != name {
			t.Fatalf("%s: %v", name, err)
		}
		cmds = append(cmds, c)
	}
	// inLang is whether s is written in l: Japanese has kana or kanji, English none.
	inLang := func(s string) bool { return i18n.HasJapanese(s) == (l == i18n.Ja) }
	for _, c := range cmds {
		name := c.CommandPath()
		if c.Short == "" || c.Long == "" || c.Example == "" {
			t.Errorf("%s: Short, Long and Example are needed", name)
		}
		for _, s := range []string{c.Short, c.Long} {
			if !inLang(s) {
				t.Errorf("%s: the help is not in %s: %q", name, l, s)
			}
		}
		if i18n.HasJapanese(c.Example) {
			t.Errorf("%s: the Example's command lines are not shared: %q", name, c.Example)
		}
		c.Flags().VisitAll(func(f *pflag.Flag) {
			if !inLang(f.Usage) {
				t.Errorf("%s --%s: the usage is not in %s: %q", name, f.Name, l, f.Usage)
			}
		})
		n := 0
		for _, line := range strings.Split(c.Example, "\n") {
			for _, part := range strings.FieldsFunc(line, func(r rune) bool { return r == '|' || r == '&' || r == ';' }) {
				words := strings.Fields(part)
				i := len(words) - 1 // the last: "claude mcp add yugao -- yugao mcp"
				for i >= 0 && words[i] != "yugao" {
					i--
				}
				if i < 0 {
					continue
				}
				n++
				found, rest, err := newTree().Find(words[i+1:])
				if err != nil {
					t.Errorf("%s: example %q: %v", name, line, err)
					continue
				}
				// yugao alone is yugao tui.
				if c != root && found.Name() != c.Name() && !(c.Name() == "tui" && found == found.Root()) {
					t.Errorf("%s: example %q runs %s", name, line, found.CommandPath())
				}
				if err := found.ParseFlags(rest); err != nil {
					t.Errorf("%s: example %q: %v", name, line, err)
				}
			}
		}
		if n == 0 {
			t.Errorf("%s: no yugao command line in Example", name)
		}
	}
}

// Every command cmd/yugao makes (the root, version, tui, tui open, tui quit, mcp, web, web open)
// and cobra's help and completion print their --help in the language (Issue #46,
// openspec/changes/archive/2026-12-20-i18n/design.md 4.7): in English with no Japanese; in Japanese with the
// Japanese Short, Long and flags' usage, cobra's headings and -h in Japanese.
func TestHelpOfEveryRootCommandInBothLanguages(t *testing.T) {
	paths := [][]string{{}, {"version"}, {"tui"}, {"tui", "open"}, {"tui", "quit"}, {"mcp"}, {"web"}, {"web", "open"},
		{"help"}, {"completion"}, {"completion", "bash"}, {"completion", "zsh"}}
	// help renders path's --help with a new root, in the language of the test.
	help := func(t *testing.T, path []string) (*cobra.Command, string) {
		t.Helper()
		var out bytes.Buffer
		root := newRoot(&out, io.Discard)
		root.SetArgs(append(append([]string{}, path...), "--help"))
		c, err := root.ExecuteC()
		if err != nil {
			t.Fatalf("%v --help: %v", path, err)
		}
		if got := strings.Join(path, " "); strings.TrimSpace(strings.TrimPrefix(c.CommandPath(), "yugao")) != got {
			t.Fatalf("%v --help ran %s", path, c.CommandPath())
		}
		return c, out.String()
	}
	t.Run("en", func(t *testing.T) {
		cliInLang(t, i18n.En)
		for _, p := range paths {
			c, out := help(t, p)
			if !strings.Contains(out, "Usage:") || !strings.Contains(out, "help for "+c.DisplayName()) {
				t.Errorf("%s --help is not cobra's English:\n%s", c.CommandPath(), out)
			}
			if i18n.HasJapanese(out) {
				t.Errorf("%s --help in English has Japanese:\n%s", c.CommandPath(), out)
			}
		}
	})
	t.Run("ja", func(t *testing.T) {
		cliInLang(t, i18n.Ja)
		for _, p := range paths {
			c, out := help(t, p)
			name := c.CommandPath()
			if !i18n.HasJapanese(c.Short) {
				t.Errorf("%s: the Japanese Short is empty or not in Japanese: %q", name, c.Short)
			}
			// cobra's script instructions of each shell stay as cobra writes them.
			if c.Parent() == nil || c.Parent().Name() != "completion" {
				if !i18n.HasJapanese(c.Long) {
					t.Errorf("%s: the Japanese Long is empty or not in Japanese: %q", name, c.Long)
				}
				if !strings.Contains(out, strings.TrimSpace(c.Long)) {
					t.Errorf("%s --help does not print the Japanese Long:\n%s", name, out)
				}
			}
			for _, h := range []string{"使い方:", "フラグ:"} {
				if !strings.Contains(out, h) {
					t.Errorf("%s --help has no heading %q:\n%s", name, h, out)
				}
			}
			for _, e := range []string{"Usage:", "Flags:", "Available Commands:", "for more information", "help for"} {
				if strings.Contains(out, e) {
					t.Errorf("%s --help has cobra's English %q:\n%s", name, e, out)
				}
			}
			c.LocalFlags().VisitAll(func(f *pflag.Flag) {
				if f.Hidden {
					return
				}
				if !i18n.HasJapanese(f.Usage) {
					t.Errorf("%s --%s: the Japanese usage is empty or not in Japanese: %q", name, f.Name, f.Usage)
				} else if !strings.Contains(out, f.Usage) {
					t.Errorf("%s --help does not print the usage of --%s", name, f.Name)
				}
			})
		}
	})
}

// -h of every command (internal/cli's too), help and completion's Short and the root's
// --version are Japanese in Japanese and cobra's English in English.
func TestCobraWordsFollowTheLanguage(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.En, i18n.Ja} {
		t.Run(l.String(), func(t *testing.T) {
			cliInLang(t, l)
			root := newRoot(io.Discard, io.Discard)
			root.InitDefaultHelpCmd()
			root.InitDefaultCompletionCmd()
			n := 0
			var walk func(*cobra.Command)
			walk = func(c *cobra.Command) {
				c.InitDefaultHelpFlag()
				n++
				want := map[i18n.Lang]string{i18n.En: "help for " + c.DisplayName(), i18n.Ja: c.DisplayName() + " のヘルプ"}[l]
				if f := c.Flags().Lookup("help"); f == nil || f.Usage != want || f.Shorthand != "h" {
					t.Errorf("%s -h: %+v, want %q", c.CommandPath(), f, want)
				}
				for _, s := range c.Commands() {
					walk(s)
				}
			}
			walk(root)
			if n < 50 {
				t.Errorf("%d commands, want every command", n)
			}
			for _, name := range []string{"help", "completion"} {
				c, _, err := root.Find([]string{name})
				if err != nil || c.Name() != name {
					t.Fatalf("%s: %v", name, err)
				}
				if i18n.HasJapanese(c.Short) != (l == i18n.Ja) {
					t.Errorf("%s: the Short is not in %s: %q", name, l, c.Short)
				}
			}
			root.InitDefaultVersionFlag()
			if f := root.Flags().Lookup("version"); f == nil || f.Shorthand != "v" || i18n.HasJapanese(f.Usage) != (l == i18n.Ja) {
				t.Errorf("--version: %+v", f)
			}
		})
	}
}

// yugao mcp's error with no repository is a pair (Issue #46; web.log's: TestWebLogOpen).
func TestNoRepoErrorIsAPair(t *testing.T) {
	en, ja := i18n.Message(i18n.En, errNoRepo), i18n.Message(i18n.Ja, errNoRepo)
	if en == "" || i18n.HasJapanese(en) || !i18n.HasJapanese(ja) {
		t.Errorf("not a pair: en %q, ja %q", en, ja)
	}
}
