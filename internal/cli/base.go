package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The base of a change before its pull request (openspec/changes/archive/2026-12-25-stacked-prs
// design-local.md 2 章): review base --set, and the line of review start that names a
// nearer one.

var (
	tBaseSet    = i18n.New("base を %[2]s にしました: %[1]s (%[3]s → %[2]s)", "The base is now %[2]s: %[1]s (%[3]s → %[2]s)")
	tBaseNearer = i18n.NewN("もっと近い base の候補: %s (コミット %d)。変えるには: yugao review base %s --set <候補>",
		"A nearer base: %s (%d commit). To change to it: yugao review base %s --set <branch>",
		"A nearer base: %s (%d commits). To change to it: yugao review base %s --set <branch>")
	tBaseNoSet = i18n.New("--set <ブランチ> が要ります", "--set <branch> is needed")

	hReviewBase = help{hReviewBaseShort, hReviewBaseLong}
	hfBaseSet   = i18n.New("新しい base のブランチ", "the new base branch")

	hReviewBaseShort = i18n.New("PR を出す前の変更の base を変える (GitHub には送らない)", "Change the base of a change before its pull request (nothing is sent to GitHub)")
	hReviewBaseLong  = i18n.New(`自分の変更の base (取り込む先のブランチ) を変えます。PR を出す前の変更だけで、
GitHub にも git にも書きません。差分の始まりと、スレッドの位置を、新しい base で
読み直します (差分から外れた行のスレッドは outdated になります)。

--set のブランチは、手元 (か remote の写し) にあるものです。次のときは断ります:
PR を出したあと・ほかの人の PR・閉じた変更・承認した操作が終わっていない間・
この変更の上に積まれたブランチ。もうその base なら、何も変えません。

%s

候補は、review start --json の base_candidates にあります。
--json は {"change": {...}} を出します (MCP の道具 set_base と同じ)。`,
		`Change the base (the branch to merge into) of a change of your own, before its pull
request only. Nothing is written to GitHub nor to git. Where the diff begins and the
places of the threads are read again on the new base (a thread on a line no longer in the
diff becomes outdated).

--set takes a branch that is here (or the remote's as last fetched). It is refused after
the pull request is opened, on another person's pull request, on a closed change, while an
approved operation is not finished, and for a branch stacked on this change. The base it
has already changes nothing.

%s

The candidates are in base_candidates of review start --json.
--json prints {"change": {...}}, the same as the MCP tool set_base.`)
)

func (c *commands) reviewBase() *cobra.Command {
	var set string
	var asJSON bool
	cmd := hReviewBase.set(&cobra.Command{
		Use: "base [<change>] --set <branch>",
		Example: `  yugao review base --set feat/due-sort
  yugao review base feat/due-list --set main --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if set == "" {
				return &ExitError{Code: ExitUsage, Err: i18n.Errorf(tBaseNoSet)}
			}
			return c.run(cmd, func(s *Services) error {
				ch, err := s.Review.SetBase(cmd.Context(), by, argOr(args), set)
				if err != nil {
					return err
				}
				sum, err := s.Query.Summary(cmd.Context(), by, string(ch.ID))
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, readmodel.SetBaseResult{Change: sum})
				}
				fmt.Fprintln(out(cmd), tBaseSet.F(Lang(cmd), sum.ID, sum.Base, sum.Head))
				return nil
			})
		},
	})
	cmd.Flags().StringVar(&set, "set", "", hl(hfBaseSet))
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	return cmd
}
