package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"unicode"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// helpRoot is a root with the CLI's commands, as cmd/yugao adds them. Nothing is opened.
func helpRoot() *cobra.Command {
	root := &cobra.Command{Use: "yugao"}
	root.AddCommand(Commands(func(context.Context) (*Services, error) { return nil, errors.New("not opened") })...)
	root.AddCommand(StatusCommand(nil))
	root.AddCommand(ReposCommand(nil, nil))
	return root
}

// walk calls fn on cmd and every command under it.
func walk(cmd *cobra.Command, fn func(*cobra.Command)) {
	fn(cmd)
	for _, c := range cmd.Commands() {
		walk(c, fn)
	}
}

// japanese reports whether s has kana or kanji: the help is in English (Issue #21).
func japanese(s string) bool {
	for _, r := range s {
		if unicode.In(r, unicode.Hiragana, unicode.Katakana, unicode.Han) {
			return true
		}
	}
	return false
}

// shellWords splits a line as a shell does, enough for the examples: quotes and spaces.
func shellWords(line string) []string {
	var words []string
	var cur strings.Builder
	in, quote := false, rune(0)
	for _, r := range line {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, in = r, true
		case r == ' ' || r == '\t':
			if in {
				words = append(words, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	if in {
		words = append(words, cur.String())
	}
	return words
}

// yugaoRuns are the yugao command lines of an example line: the words after "yugao" in
// each part between |, &&, || and ;.
func yugaoRuns(line string) [][]string {
	var runs [][]string
	var part []string
	flush := func() {
		for i, w := range part {
			if w == "yugao" {
				runs = append(runs, part[i+1:])
				break
			}
		}
		part = nil
	}
	for _, w := range shellWords(line) {
		switch w {
		case "|", "&&", "||", ";":
			flush()
		default:
			part = append(part, w)
		}
	}
	flush()
	return runs
}

// checkExample runs the parsing of each yugao command line of cmd's Example on a fresh
// tree: the command must be cmd or under it, its flags must exist and parse, and its
// arguments must be accepted.
func checkExample(t *testing.T, newRoot func() *cobra.Command, cmd *cobra.Command) {
	t.Helper()
	path := strings.Fields(cmd.CommandPath())[1:]
	n := 0
	for _, line := range strings.Split(cmd.Example, "\n") {
		for _, args := range yugaoRuns(line) {
			n++
			c, rest, err := newRoot().Find(args)
			if err != nil {
				t.Errorf("%s: example %q: %v", cmd.CommandPath(), line, err)
				continue
			}
			got := strings.Fields(c.CommandPath())[1:]
			if len(got) < len(path) || strings.Join(got[:len(path)], " ") != strings.Join(path, " ") {
				t.Errorf("%s: example %q runs %q", cmd.CommandPath(), line, c.CommandPath())
				continue
			}
			if err := c.ParseFlags(rest); err != nil {
				t.Errorf("%s: example %q: %v", cmd.CommandPath(), line, err)
				continue
			}
			if c.Args != nil {
				if err := c.Args(c, c.Flags().Args()); err != nil {
					t.Errorf("%s: example %q: %v", cmd.CommandPath(), line, err)
				}
			}
		}
	}
	if n == 0 {
		t.Errorf("%s: no yugao command line in Example", cmd.CommandPath())
	}
}

var longFlagRE = regexp.MustCompile(`(?:^|[^\w-])(--[a-z][a-z0-9-]*)`)

// hasFlag reports whether cmd has the flag named by --name or -x.
func hasFlag(cmd *cobra.Command, f string) bool {
	if name, ok := strings.CutPrefix(f, "--"); ok {
		return cmd.Flags().Lookup(name) != nil || cmd.InheritedFlags().Lookup(name) != nil
	}
	return len(f) == 2 && cmd.Flags().ShorthandLookup(f[1:]) != nil
}

// checkHelp checks the help of every command under root: Short, Long and Example are there
// and in English, the flags in Use are the command's, the flags in Long are some
// command's, and the examples parse.
func checkHelp(t *testing.T, newRoot func() *cobra.Command, skip func(*cobra.Command) bool) {
	t.Helper()
	root := newRoot()
	all := map[string]bool{"--help": true}
	walk(root, func(c *cobra.Command) {
		c.Flags().VisitAll(func(f *pflag.Flag) { all["--"+f.Name] = true })
	})
	walk(root, func(c *cobra.Command) {
		if skip(c) {
			return
		}
		name := c.CommandPath()
		if c.Short == "" || c.Long == "" || c.Example == "" {
			t.Errorf("%s: Short, Long and Example are needed (Short %t, Long %t, Example %t)", name, c.Short != "", c.Long != "", c.Example != "")
		}
		for what, s := range map[string]string{"Use": c.Use, "Short": c.Short, "Long": c.Long, "Example": c.Example} {
			if japanese(s) {
				t.Errorf("%s: %s is not in English: %q", name, what, s)
			}
		}
		c.Flags().VisitAll(func(f *pflag.Flag) {
			if japanese(f.Usage) || len(f.Usage) < 10 {
				t.Errorf("%s --%s: the usage is short or not in English: %q", name, f.Name, f.Usage)
			}
		})
		for _, m := range longFlagRE.FindAllStringSubmatch(c.Use, -1) {
			if !hasFlag(c, m[1]) {
				t.Errorf("%s: Use names %s, which it does not have", name, m[1])
			}
		}
		for _, m := range longFlagRE.FindAllStringSubmatch(c.Long, -1) {
			if !all[m[1]] {
				t.Errorf("%s: Long names %s, which no command has", name, m[1])
			}
		}
		if c.Example != "" {
			checkExample(t, newRoot, c)
		}
	})
}

// Every command of the CLI has help an agent can use: what it does, its flags, its
// output and examples, in English, and the examples are real command lines (Issue #21).
func TestHelp(t *testing.T) {
	checkHelp(t, helpRoot, func(c *cobra.Command) bool { return !c.HasParent() })
}

// --body and --body-file say the limit the use case checks, not how much is read.
func TestBodyFlagsShowTheLimits(t *testing.T) {
	root := helpRoot()
	for path, limit := range map[string]int{
		"review start":       review.MaxDescriptionBytes,
		"review describe":    review.MaxDescriptionBytes,
		"thread comment":     review.MaxCommentBytes,
		"thread reply":       review.MaxCommentBytes,
		"thread addressed":   review.MaxCommentBytes,
		"thread draft-reply": review.MaxReplyBytes,
	} {
		c, _, err := root.Find(strings.Fields(path))
		if err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf("up to %d bytes", limit)
		for _, name := range []string{"body", "body-file"} {
			if u := c.Flags().Lookup(name).Usage; !strings.Contains(u, want) {
				t.Errorf("%s --%s: %q does not say %q", path, name, u, want)
			}
		}
	}
}

// docs/cli.md names only commands and flags that exist, and names every command.
func TestDocsCLIMatchesCommands(t *testing.T) {
	data, err := os.ReadFile("../../docs/cli.md")
	if err != nil {
		t.Fatal(err)
	}
	root := helpRoot()
	named := map[string]bool{}
	spanRE := regexp.MustCompile("`(yugao [^`]+)`")
	strip := strings.NewReplacer(`\|`, " ", "[", " ", "]", " ", "(", " ", ")", " ", "|", " ", "...", " ")
	for _, m := range spanRE.FindAllStringSubmatch(string(data), -1) {
		words := strings.Fields(strip.Replace(m[1]))[1:]
		c, rest, err := root.Find(words)
		if err != nil || c == root {
			continue // yugao alone, yugao tui, yugao mcp: cmd/yugao's
		}
		named[c.CommandPath()] = true
		for _, w := range rest {
			if len(w) > 1 && strings.HasPrefix(w, "-") && !hasFlag(c, w) {
				t.Errorf("docs/cli.md: %q names %s, which %s does not have", m[1], w, c.CommandPath())
			}
		}
	}
	walk(root, func(c *cobra.Command) {
		if c.HasParent() && c.Runnable() && !named[c.CommandPath()] {
			t.Errorf("docs/cli.md does not name %s", c.CommandPath())
		}
	})
}
