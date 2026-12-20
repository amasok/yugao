package main

import (
	"io"
	"strings"
	"testing"
	"unicode"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// The commands of cmd/yugao (the root, tui, mcp, version) have English help with examples
// whose yugao command lines parse, like internal/cli's (Issue #21, which checks its
// commands' examples fully). Here the words are split on spaces only, so only the
// command and its flags are checked, not the arguments.
func TestHelpOfRootCommands(t *testing.T) {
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
	japanese := func(s string) bool {
		for _, r := range s {
			if unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Han) {
				return true
			}
		}
		return false
	}
	for _, c := range cmds {
		name := c.CommandPath()
		if c.Short == "" || c.Long == "" || c.Example == "" {
			t.Errorf("%s: Short, Long and Example are needed", name)
		}
		for _, s := range []string{c.Short, c.Long, c.Example} {
			if japanese(s) {
				t.Errorf("%s: the help is not in English: %q", name, s)
			}
		}
		c.Flags().VisitAll(func(f *pflag.Flag) {
			// --lane is internal/cli's (AddLaneFlag), whose help is in the language
			// decided (Issue #46): internal/cli's TestHelpInBothLanguages checks it.
			if f.Name == "lane" {
				return
			}
			if japanese(f.Usage) {
				t.Errorf("%s --%s: the usage is not in English: %q", name, f.Name, f.Usage)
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
