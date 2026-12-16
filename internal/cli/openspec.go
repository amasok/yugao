package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The texts of yugao openspec (openspec/changes/archive/2026-12-17-tui-redesign design.md 6 章).
var (
	tSpecNone      = i18n.New("openspec の変更は見つかりません (PR の説明とコメントに openspec/changes/<名前>/ がありません)", "no openspec change found (the PR's description and comments have no openspec/changes/<name>/)")
	tSpecNotInTree = i18n.New("見つかりません (どちらの木にもありません)", "not found (in neither tree)")
	tSpecMore      = i18n.New("ほかに %d 件 (8 件まで出します)", "%d more (up to 8 are shown)")
	tSpecNoDefault = i18n.New("既定のブランチが手元にないので、差分にあるファイルだけを読みます", "the default branch is not here: only the files in the diff are read")
	tSpecHeadGone  = i18n.New("head のコミットが手元にありません", "the head's commit is not here")
	tSpecHidden    = i18n.New("渡していないコメントでも %d か所", "%d more places in comments not handed over")
	tSpecLine      = i18n.New("PR の説明の %d 行目", "line %d of the PR's description")
	tSpecComment   = i18n.New("%s のコメントの %d 行目 (%s)", "%s's comment, line %d (%s)")
	tSpecTruncated = i18n.New("64 ファイルまでを出しています", "showing up to 64 files")
	tSpecTicked    = i18n.New("この PR で付けたもの:", "ticked in this PR:")
)

func (c *commands) openspec() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "openspec",
		Short: "Read the openspec changes the review's description and comments name",
		Long: `Read the openspec changes named in the pull request's description and its GitHub
comments (openspec/changes/<name>/, openspec/changes/archive/<name>/, or a name in
backquotes that the repository has). Files are read from git's objects only: a file the
pull request's diff has from its head (a deleted one from the merge-base), the others
from the default branch's remote-tracking ref. Symbolic links and submodules are listed,
not read. Up to 8 changes, 64 files a change, 256 KiB a file.`,
		Example: `  yugao openspec list
  yugao openspec show add-login-rate-limit --file tasks.md`,
	}
	cmd.AddCommand(c.openspecList(), c.openspecShow())
	return cmd
}

func (c *commands) openspecList() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list [<change>] [--json]",
		Short: "List the openspec changes found, with their files",
		Long: `List the openspec changes found, with their files.

` + changeArgHelp + `

--json prints the same shape as the MCP tool get_openspec without name.`,
		Example: `  yugao openspec list
  yugao openspec list feat/login --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.run(cmd, func(s *Services) error {
				res, err := app.ReadOpenspec(cmd.Context(), s.Query, by, app.OpenspecInput{Change: argOr(args)})
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, res)
				}
				writeSpecs(out(cmd), Lang(cmd), res.Openspec)
				return nil
			})
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, jsonHelp)
	return cmd
}

func (c *commands) openspecShow() *cobra.Command {
	var asJSON bool
	var file string
	cmd := &cobra.Command{
		Use:   "show <name> [<change>] [--file tasks.md] [--json]",
		Short: "Show one openspec change, or one of its files",
		Long: `Show one openspec change found (its files and where it was named), or with --file
one of its files (a path under the change's folder, as list prints it).

` + changeArgHelp + `

--json prints the same shape as the MCP tool get_openspec with name (and file).`,
		Example: `  yugao openspec show add-login-rate-limit
  yugao openspec show add-login-rate-limit --file tasks.md`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			in := app.OpenspecInput{Name: args[0], File: file}
			if len(args) == 2 {
				in.Change = args[1]
			}
			return c.run(cmd, func(s *Services) error {
				res, err := app.ReadOpenspec(cmd.Context(), s.Query, by, in)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, res)
				}
				w := out(cmd)
				if res.File == nil {
					writeSpecs(w, Lang(cmd), res.Openspec)
					return nil
				}
				writeSpecFile(w, Lang(cmd), res.Changes[0].Dir, *res.File)
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&file, "file", "", "the file to print, under the change's folder (e.g. tasks.md, specs/auth/spec.md)")
	cmd.Flags().BoolVar(&asJSON, "json", false, jsonHelp)
	return cmd
}

// writeSpecs prints the changes found, one block each.
func writeSpecs(w io.Writer, l i18n.Lang, o readmodel.Openspec) {
	if len(o.Changes) == 0 {
		fmt.Fprintln(w, tSpecNone.In(l))
		return
	}
	if o.HeadMissing {
		fmt.Fprintln(w, "# "+tSpecHeadGone.In(l))
	}
	if o.NoDefault {
		fmt.Fprintln(w, "# "+tSpecNoDefault.In(l))
	}
	for _, e := range o.Changes {
		fmt.Fprintln(w, e.Dir+"/")
		if !e.Found {
			fmt.Fprintln(w, "  "+tSpecNotInTree.In(l))
		}
		for _, f := range e.Files {
			fmt.Fprintln(w, "  "+specFileLine(f))
		}
		if e.Truncated {
			fmt.Fprintln(w, "  "+tSpecTruncated.In(l))
		}
		for _, p := range e.Places {
			fmt.Fprintln(w, "  @ "+specPlace(l, p))
		}
		if e.Hidden > 0 {
			fmt.Fprintln(w, "  @ "+tSpecHidden.F(l, e.Hidden))
		}
	}
	if o.More > 0 {
		fmt.Fprintln(w, tSpecMore.F(l, o.More))
	}
}

// specFileLine is a file's line: its path, where it is read from, how the diff changes it,
// its kind when it is not a file, and tasks.md's boxes.
func specFileLine(f readmodel.OpenspecFile) string {
	parts := []string{f.Path, f.From + ":" + shortOID(f.OID)}
	if f.Diff != "" {
		parts = append(parts, f.Diff)
	}
	if f.Kind != readmodel.SpecFile {
		parts = append(parts, f.Kind)
	}
	if t := f.Tasks; t != nil {
		parts = append(parts, fmt.Sprintf("%d/%d", t.Done, t.Total))
	}
	return strings.Join(parts, "  ")
}

// specPlace is where a change was named.
func specPlace(l i18n.Lang, p readmodel.OpenspecPlace) string {
	if p.Kind == readmodel.SpecPlaceDescription {
		return tSpecLine.F(l, p.Line)
	}
	return tSpecComment.F(l, p.Author.String(), p.Line, p.At)
}

// writeSpecFile prints a file read: a heading, tasks.md's boxes ticked in the pull request,
// and its text as it is.
func writeSpecFile(w io.Writer, l i18n.Lang, dir string, f readmodel.OpenspecContent) {
	fmt.Fprintf(w, "# %s/%s\n", dir, specFileLine(f.OpenspecFile))
	if t := f.Tasks; t != nil && len(t.Ticked) > 0 {
		fmt.Fprintln(w, "# "+tSpecTicked.In(l))
		for _, s := range t.Ticked {
			fmt.Fprintln(w, "#   + "+s.String())
		}
	}
	text := f.Text.String()
	io.WriteString(w, text)
	if text != "" && !strings.HasSuffix(text, "\n") {
		io.WriteString(w, "\n")
	}
}
