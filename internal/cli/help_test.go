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
	"github.com/amasok/yugao/internal/i18n"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// helpRoot is a root with the CLI's commands, as cmd/yugao adds them. Nothing is opened.
func helpRoot() *cobra.Command {
	root := &cobra.Command{Use: "yugao"}
	root.AddCommand(Commands(func(context.Context) (*Services, error) { return nil, errors.New("not opened") })...)
	root.AddCommand(StatusCommand(nil))
	root.AddCommand(ReposCommand(nil, nil, StoreMigrateGate{}))
	return root
}

// laneHelpRoot is helpRoot with the root's --lane, as cmd/yugao has it (agent wait names
// it, #242).
func laneHelpRoot() *cobra.Command {
	root := helpRoot()
	AddLaneFlag(root, nil)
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

// checkHelp checks the help of every command under root, made in English: Short, Long
// and Example are there and in English, the flags in Use are the command's, the flags in
// Long are some command's, and the examples parse.
func checkHelp(t *testing.T, newRoot func() *cobra.Command, skip func(*cobra.Command) bool) {
	t.Helper()
	checkHelpIn(t, i18n.En, newRoot, skip)
}

// checkHelpIn is checkHelp with the help made in l: in Japanese, Short, Long and the
// flags' usage are in Japanese (Use and Example are shared).
func checkHelpIn(t *testing.T, l i18n.Lang, newRoot func() *cobra.Command, skip func(*cobra.Command) bool) {
	t.Helper()
	i18n.SetDefaultForTests(t, l)
	root := newRoot()
	all := map[string]bool{"--help": true}
	walk(root, func(c *cobra.Command) {
		c.Flags().VisitAll(func(f *pflag.Flag) { all["--"+f.Name] = true })
		c.PersistentFlags().VisitAll(func(f *pflag.Flag) { all["--"+f.Name] = true })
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
			shared := what == "Use" || what == "Example"
			if (l == i18n.En || shared) && japanese(s) {
				t.Errorf("%s: %s is not in English: %q", name, what, s)
			}
			if l == i18n.Ja && !shared && !japanese(s) {
				t.Errorf("%s: %s is not in Japanese: %q", name, what, s)
			}
		}
		c.Flags().VisitAll(func(f *pflag.Flag) {
			if l == i18n.En && (japanese(f.Usage) || len(f.Usage) < 10) {
				t.Errorf("%s --%s: the usage is short or not in English: %q", name, f.Name, f.Usage)
			}
			if l == i18n.Ja && !japanese(f.Usage) {
				t.Errorf("%s --%s: the usage is not in Japanese: %q", name, f.Name, f.Usage)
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
// output and examples, in English and in Japanese (Issue #46), and the examples are real
// command lines (Issue #21).
func TestHelp(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.En, i18n.Ja} {
		t.Run(l.String(), func(t *testing.T) {
			// With the root's --lane, as cmd/yugao has it (agent wait names it, #242).
			checkHelpIn(t, l, laneHelpRoot, func(c *cobra.Command) bool { return !c.HasParent() })
		})
	}
}

// allHelpRoot is a root with every command of internal/cli, as cmd/yugao adds them
// (with --lane): helpRoot's, approval (show, list, group) and events. Nothing is opened.
func allHelpRoot() *cobra.Command {
	root := helpRoot()
	AddLaneFlag(root, nil)
	root.AddCommand(ApprovalCommand(nil))
	AddApprovalList(root, nil)
	AddApprovalGroup(root, nil)
	root.AddCommand(EventsCommandWithReviews(nil, nil))
	return root
}

// helpOf is cmd's help as --help prints it.
func helpOf(t *testing.T, cmd *cobra.Command) string {
	t.Helper()
	var b strings.Builder
	cmd.Root().SetOut(&b)
	if err := cmd.Help(); err != nil {
		t.Fatalf("%s: %v", cmd.CommandPath(), err)
	}
	return b.String()
}

// The help of every command of internal/cli is in both languages (Issue #46,
// openspec/changes/archive/2026-12-20-i18n/design.md 4.7): the English --help has no Japanese, and the
// Japanese Short, Long and flags' usage are there (where the English ones are), in
// Japanese, and printed by --help.
func TestHelpInBothLanguages(t *testing.T) {
	type texts struct {
		short, long string
		flags       map[string]string
		help        string
	}
	read := func(t *testing.T, l i18n.Lang) map[string]texts {
		i18n.SetDefaultForTests(t, l)
		got := map[string]texts{}
		root := allHelpRoot()
		walk(root, func(c *cobra.Command) {
			if !c.HasParent() {
				return
			}
			x := texts{short: c.Short, long: c.Long, flags: map[string]string{}}
			c.LocalFlags().VisitAll(func(f *pflag.Flag) { x.flags[f.Name] = f.Usage })
			c.InheritedFlags().VisitAll(func(f *pflag.Flag) { x.flags[f.Name] = f.Usage })
			x.help = helpOf(t, c)
			got[c.CommandPath()] = x
		})
		return got
	}
	en := read(t, i18n.En)
	ja := read(t, i18n.Ja)
	if len(en) < 43 {
		t.Fatalf("%d commands, want every command of internal/cli", len(en))
	}
	for path, e := range en {
		if japanese(e.help) {
			t.Errorf("%s --help in English has Japanese:\n%s", path, e.help)
		}
		j, ok := ja[path]
		if !ok {
			t.Errorf("%s: no command in Japanese", path)
			continue
		}
		for what, pair := range map[string][2]string{"Short": {e.short, j.short}, "Long": {e.long, j.long}} {
			if pair[0] != "" && !japanese(pair[1]) {
				t.Errorf("%s: the Japanese %s is empty or not in Japanese: %q", path, what, pair[1])
			}
		}
		if j.short != "" && !strings.Contains(j.help, j.long) {
			t.Errorf("%s --help in Japanese does not print the Japanese Long:\n%s", path, j.help)
		}
		for name, u := range e.flags {
			if name == "help" {
				continue // cobra's (stage 13b)
			}
			if ju := j.flags[name]; !japanese(ju) {
				t.Errorf("%s --%s: the Japanese usage is empty or not in Japanese: %q (English %q)", path, name, ju, u)
			} else if !strings.Contains(j.help, ju) {
				t.Errorf("%s --help in Japanese does not print the usage of --%s", path, name)
			}
		}
	}
}

// --body and --body-file say the limit the use case checks, not how much is read, in
// both languages.
func TestBodyFlagsShowTheLimits(t *testing.T) {
	for l, format := range map[i18n.Lang]string{i18n.En: "up to %d bytes", i18n.Ja: "%d バイトまで"} {
		t.Run(l.String(), func(t *testing.T) {
			i18n.SetDefaultForTests(t, l)
			checkBodyLimits(t, format)
		})
	}
}

func checkBodyLimits(t *testing.T, format string) {
	t.Helper()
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
		want := fmt.Sprintf(format, limit)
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
	root := laneHelpRoot()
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
