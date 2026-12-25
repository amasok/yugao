package cli

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// review restack (openspec/changes/archive/2026-12-25-stacked-prs design-tui.md 7 章, tasks 6.3): the commands
// that stack a change's layers again, as the TUI's screen (b) shows them. It only reads;
// yugao runs none of them. Without --json every line for people begins with #, so the
// output is a script of the commands only, and the push is held back by a # too (as c
// copies it in the TUI): run as it is, the script rebases and stops there.
//
// A shell typed at may not take # as a comment (zsh by default) and reads the rest of
// such a line. So the lines for people hold no name of a branch (the layers are told by
// their position and pull request number; the names are in the commands, quoted), and
// their words hold none of the shell's characters (no quote, bracket, ; & $ or backquote).

var (
	tRestackNone       = i18n.New("# 積み直すものはありません", "# nothing is to be stacked again")
	tRestackHead       = i18n.New("# 積み直し: %s", "# stack again: %s")
	tRestackReadOnly   = i18n.New("# yugao は rebase も push もしません。読むだけです。打つのはあなたです", "# yugao runs no rebase and no push, it only reads: these are for you to run")
	tRestackLowerNum   = i18n.New("下の段 #%d", "the layer below #%d")
	tRestackLowerPos   = i18n.New("下の %d 段目", "layer %d below")
	tRestackLowerNone  = i18n.New("下の段", "the layer below")
	tRestackAdded      = i18n.New("%s にコミットが入りました", "commits were added to %s")
	tRestackRewritten  = i18n.New("%s が rebase か amend で書き換えられました", "%s was rewritten by a rebase or an amend")
	tRestackLanded     = i18n.New("下の段が土台に入りました。差分に下の段の分が混ざっています", "the layer below went into the trunk: its changes are mixed into the diff")
	tRestackUnknown    = i18n.New("%s の先頭から始まっていません。前の下の head の記録がありません", "it does not start at the head of %s, and no lower head was recorded")
	tRestackTrunk      = i18n.New("土台が進んで、GitHub が stack の積み直しを求めています。GitHub の Rebase stack でもできます", "the trunk moved and GitHub asks to rebase the stack. Rebase stack on GitHub does it too")
	tRestackFetch      = i18n.New("# 載せる先を取ってくる", "# fetch what the layers go on")
	tRestackStep       = i18n.New("# %d. %d 段目を載せ直す。そのブランチの worktree で", "# %d. put layer %d on again, in the worktree of its branch")
	tRestackStepNum    = i18n.New("# %d. %d 段目 #%d を載せ直す。そのブランチの worktree で", "# %d. put layer %d #%d on again, in the worktree of its branch")
	tRestackStepNoOID  = i18n.New("#    前の下の段の記録がないので、前の下の段のコミットも載せ直すことがあります", "#    no lower head was recorded: commits of the earlier lower layer may be put again too")
	tRestackPush       = i18n.New("# 確かめてから、次の行の先頭の # を外して GitHub に送る。GitHub のブランチが書いてある oid のときだけ通ります", "# after checking, take the # off the next line to send them to GitHub. It goes through only while the branches on GitHub are at the oids written")
	tRestackNoCommands = i18n.New("# コマンドを作れません。ブランチか remote の名前が検査を通らないか、下の段のブランチが手元にも remote にもありません",
		"# no commands can be made: the name of a branch or of the remote did not pass its check, or the branch of the lower layer is neither here nor on the remote")
	tRestackAhead = i18n.New("# コマンドを出しません: %s 段目の GitHub の head が、手元のブランチの履歴に入っていません。ほかの人が push したのなら、先に手元へ取り込みます。もう積み直したあとなら、残りは push だけです",
		"# no commands are given: the head on GitHub of layer %s is not in the history of the branch here. If someone else pushed, bring their commits in first. If you have stacked again already, only the push is left")
	tRestackApprovals = i18n.New("# 積み直すと head が変わるので、作ってあった承認待ちは作り直しです", "# stacking again changes the heads: the approvals waiting are made again")
)

// restackWhy is why r is to be stacked again, in words that hold no name (see above).
func restackWhy(l i18n.Lang, r readmodel.Restack) string {
	lower := tRestackLowerNone.In(l)
	if lo := r.Lower; lo != nil {
		switch {
		case lo.Number > 0:
			lower = tRestackLowerNum.F(l, lo.Number)
		case lo.Position > 0:
			lower = tRestackLowerPos.F(l, lo.Position)
		}
	}
	switch r.Reason {
	case review.StaleLowerRewritten:
		return tRestackRewritten.F(l, lower)
	case review.StaleLowerLanded:
		return tRestackLanded.In(l)
	case review.StaleUnknownLower:
		return tRestackUnknown.F(l, lower)
	case review.StaleTrunkMoved:
		return tRestackTrunk.In(l)
	}
	return tRestackAdded.F(l, lower)
}

// positions are the positions ps in words: "2, 3".
func positions(ps []int) string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = strconv.Itoa(p)
	}
	return strings.Join(out, ", ")
}

// writeRestack writes r for people: the commands, each under a line that says what it
// does, and the push behind a #.
func writeRestack(w io.Writer, l i18n.Lang, r readmodel.Restack) {
	if r.Reason == "" {
		fmt.Fprintln(w, tRestackNone.In(l))
		return
	}
	fmt.Fprintln(w, tRestackHead.F(l, restackWhy(l, r)))
	fmt.Fprintln(w, tRestackReadOnly.In(l))
	if len(r.GitHubAhead) > 0 {
		fmt.Fprintln(w, tRestackAhead.F(l, positions(r.GitHubAhead)))
		return
	}
	if len(r.Commands) == 0 {
		fmt.Fprintln(w, tRestackNoCommands.In(l))
		return
	}
	if r.Fetch {
		fmt.Fprintln(w, tRestackFetch.In(l))
		fmt.Fprintln(w, r.Commands[0])
	}
	for i, s := range r.Steps {
		if s.Number > 0 {
			fmt.Fprintln(w, tRestackStepNum.F(l, i+1, s.Position, s.Number))
		} else {
			fmt.Fprintln(w, tRestackStep.F(l, i+1, s.Position))
		}
		if s.UnderOID == "" {
			fmt.Fprintln(w, tRestackStepNoOID.In(l))
		}
		fmt.Fprintln(w, s.Command)
	}
	if r.Push != "" {
		fmt.Fprintln(w, tRestackPush.In(l))
		fmt.Fprintln(w, "# "+r.Push)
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
