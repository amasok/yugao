package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// review restack (openspec/changes/stacked-prs design-tui.md 7 章, tasks 6.3): the commands
// that stack a change's layers again, as the TUI's screen (b) shows them. It only reads;
// yugao runs none of them. Without --json every line for people begins with #, so the
// output is a script of the commands only.

var (
	tRestackNone       = i18n.New("# 積み直すものはありません", "# nothing is to be stacked again")
	tRestackHead       = i18n.New("# 積み直し: %s", "# stack again: %s")
	tRestackReadOnly   = i18n.New("# yugao は rebase も push もしません (読むだけ)。打つのはあなたです", "# yugao runs no rebase and no push (it only reads): these are for you to run")
	tRestackAdded      = i18n.New("下の段 (%s) にコミットが入りました", "commits were added to the layer below (%s)")
	tRestackRewritten  = i18n.New("下の段 (%s) が書き換えられました (rebase・amend)", "the layer below (%s) was rewritten (rebase, amend)")
	tRestackLanded     = i18n.New("下の段が土台 %s に入りました (差分に下の段の分が混ざっています)", "the layer below went into the trunk %s (its changes are mixed into the diff)")
	tRestackUnknown    = i18n.New("下の段 (%s) の先頭から始まっていません (前の下の head の記録がありません)", "it does not start at the head of the layer below (%s); no lower head was recorded")
	tRestackTrunk      = i18n.New("土台 %s が進んで、GitHub が stack の積み直しを求めています (GitHub の Rebase stack でもできます)", "the trunk %s moved and GitHub asks to rebase the stack (GitHub's Rebase stack does it too)")
	tRestackFetch      = i18n.New("# 載せる先を取ってくる", "# fetch what the layers go on")
	tRestackStep       = i18n.New("# %d. %s (%d 段目) を %s に載せ直す", "# %d. put %s (layer %d) on %s again")
	tRestackStepNoOID  = i18n.New("#    前の下の段の記録がないので、前の下の段のコミットも載せ直すことがあります", "#    no lower head was recorded: commits of the earlier lower layer may be put again too")
	tRestackPush       = i18n.New("# 確かめてから、GitHub に送る (GitHub のブランチが書いてある oid のときだけ通ります)", "# after checking, send them to GitHub (it goes through only while GitHub's branches are at the oids written)")
	tRestackNoCommands = i18n.New("# コマンドを作れません (ブランチか remote の名前が検査を通らないか、下の段のブランチが手元にも remote にもありません)",
		"# no commands can be made (a branch's or the remote's name did not pass its check, or the lower layer's branch is neither here nor on the remote)")
	tRestackApprovals = i18n.New("# 積み直すと head が変わるので、作ってあった承認待ちは作り直しです", "# stacking again changes the heads: the approvals waiting are made again")
)

// restackWhy is why r is to be stacked again, in words.
func restackWhy(l i18n.Lang, r readmodel.Restack) string {
	lower := ""
	if lo := r.Lower; lo != nil {
		lower = oneLine(lo.Head)
		if lo.Number > 0 {
			lower = fmt.Sprintf("#%d", lo.Number)
		}
	}
	trunk := ""
	if r.Stack != nil {
		trunk = oneLine(r.Stack.Trunk)
	}
	switch r.Reason {
	case review.StaleLowerRewritten:
		return tRestackRewritten.F(l, lower)
	case review.StaleLowerLanded:
		return tRestackLanded.F(l, trunk)
	case review.StaleUnknownLower:
		return tRestackUnknown.F(l, lower)
	case review.StaleTrunkMoved:
		return tRestackTrunk.F(l, trunk)
	}
	return tRestackAdded.F(l, lower)
}

// writeRestack writes r for people: the commands, each under a line that says what it
// does. The names in those lines are on one line each (oneLine): none begins a line of
// its own.
func writeRestack(w io.Writer, l i18n.Lang, r readmodel.Restack) {
	if r.Reason == "" {
		fmt.Fprintln(w, tRestackNone.In(l))
		return
	}
	fmt.Fprintln(w, tRestackHead.F(l, restackWhy(l, r)))
	fmt.Fprintln(w, tRestackReadOnly.In(l))
	if len(r.Commands) == 0 {
		fmt.Fprintln(w, tRestackNoCommands.In(l))
		return
	}
	if r.Fetch {
		fmt.Fprintln(w, tRestackFetch.In(l))
		fmt.Fprintln(w, r.Commands[0])
	}
	for i, s := range r.Steps {
		fmt.Fprintln(w, tRestackStep.F(l, i+1, oneLine(s.Head), s.Position, oneLine(s.Onto)))
		if s.UnderOID == "" {
			fmt.Fprintln(w, tRestackStepNoOID.In(l))
		}
		fmt.Fprintln(w, s.Command)
	}
	if r.Push != "" {
		fmt.Fprintln(w, tRestackPush.In(l))
		fmt.Fprintln(w, r.Push)
	}
	fmt.Fprintln(w, tRestackApprovals.In(l))
}

func (c *commands) reviewRestack() *cobra.Command {
	var asJSON bool
	cmd := hReviewRestack.set(&cobra.Command{
		Use: "restack [<change>]",
		Example: `  yugao review restack
  yugao review restack feat/due-sort --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.run(cmd, func(s *Services) error {
				r, err := s.Query.Restack(cmd.Context(), by, argOr(args))
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, readmodel.RestackResult{Restack: r})
				}
				writeRestack(out(cmd), Lang(cmd), r)
				return nil
			})
		},
	})
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	return cmd
}
