package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/spf13/cobra"
)

func nextAction(s readmodel.ChangeSummary) string {
	return readmodel.NextActionOfCLI(s)
}

// waitNextAction is the CLI's next action after a wait of an open change, by how it ended
// (the result's next_action names the MCP tools).
func waitNextAction(status string) string {
	switch status {
	case readmodel.WaitPublished:
		return readmodel.NextActionCLI(review.StatePublished, review.TurnUser, "")
	case readmodel.WaitClosed:
		return readmodel.NextActionCLI(review.StateClosed, review.TurnUser, "")
	case readmodel.WaitYourTurn:
		return readmodel.NextActionCLI(review.StateOpen, review.TurnAgent, "")
	}
	return readmodel.NextActionCLI(review.StateOpen, review.TurnUser, "")
}

// waitNextActionOf is the CLI's next action after the wait res, by the change's state when
// it ended.
func waitNextActionOf(res readmodel.WaitResult) string {
	if res.External && res.ChangeState != string(review.StateClosed) {
		return readmodel.NextActionOfCLI(readmodel.ChangeSummary{Role: string(review.RoleTheirs), State: res.ChangeState, Turn: res.Turn})
	}
	if res.ChangeState == "" || res.ChangeState == string(review.StateOpen) {
		return waitNextAction(res.Status)
	}
	return readmodel.NextActionCLI(review.State(res.ChangeState), review.Turn(res.Turn), res.ClosedBy)
}

func (c *commands) review() *cobra.Command {
	cmd := &cobra.Command{Use: "review", Short: "ローカルのレビュー (変更) を始める・見る"}
	cmd.AddCommand(c.reviewStart(), c.reviewList(), c.reviewShow(), c.reviewDescribe(), c.reviewRequest(), c.reviewWait(),
		c.reviewReviewers(), c.reviewAsk())
	return cmd
}

// reviewReviewers puts the agent's proposals of who to ask to review on GitHub
// (openspec/changes/archive/2026-12-05-request-reviewers design.md 7 章): nothing is sent or asked of GitHub.
func (c *commands) reviewReviewers() *cobra.Command {
	var names []string
	var clear, asJSON bool
	cmd := &cobra.Command{
		Use:   "reviewers [<change>] [--reviewer <名前>]... [--clear]",
		Short: "GitHub でレビューを頼む人・チームの案を置く (送らない。ユーザーが確認の画面で選んで承認したときに頼む)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			switch {
			case clear && len(names) > 0:
				return fmt.Errorf("--reviewer と --clear は一緒に使えません")
			case !clear && len(names) == 0:
				return fmt.Errorf("--reviewer <名前> か --clear を指定してください")
			}
			if names == nil {
				names = []string{}
			}
			return c.run(cmd, func(s *Services) error {
				ch, err := s.Review.ProposeReviewers(cmd.Context(), by, argOr(args), names)
				if err != nil {
					return err
				}
				d, err := s.Query.Detail(cmd.Context(), by, ch.ID)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, readmodel.ProposeResult{Change: d})
				}
				w := out(cmd)
				if len(d.ProposedReviewers) == 0 {
					fmt.Fprintf(w, "レビュアーの案を消しました: %s\n", d.ID)
					return nil
				}
				fmt.Fprintf(w, "レビュアーの案を置きました: %s (%s)\n", d.ID, strings.Join(d.ProposedReviewers, ", "))
				fmt.Fprintln(w, "GitHub には送っていません。ユーザーが確認の画面で選んで承認したときに頼みます")
				return nil
			})
		},
	}
	cmd.Flags().StringArrayVar(&names, "reviewer", nil, "ログイン名か <組織>/<チーム> (くり返して 15 まで)")
	cmd.Flags().BoolVar(&clear, "clear", false, "案を消す")
	cmd.Flags().BoolVar(&asJSON, "json", false, "JSON で出す")
	return cmd
}

func (c *commands) reviewStart() *cobra.Command {
	var in app.StartInput
	var body bodyFlags
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "start --title <題> [--head <branch>] [--base <branch>] [--body-file F]",
		Short: "ブランチのレビューを始める (head の既定は今のブランチ)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("pr") {
				// The CLI runs in the sandbox, with no way to GitHub
				// (openspec/changes/archive/2026-12-06-review-others design-theirs.md 3.3).
				return errPRFromCLI
			}
			if in.Title == "" {
				return fmt.Errorf("--title が要ります")
			}
			b, _, err := body.read(cmd)
			if err != nil {
				return err
			}
			in.Body = b
			return c.run(cmd, func(s *Services) error {
				ch, err := s.Review.StartReview(cmd.Context(), by, in)
				if err != nil {
					return err
				}
				sum, err := s.Query.Summary(cmd.Context(), by, ch.ID)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, readmodel.ChangeResult{Change: sum, NextAction: nextAction(sum)})
				}
				w := out(cmd)
				fmt.Fprintf(w, "レビューを始めました: %s (%s → %s)\n", sum.ID, sum.Head, sum.Base)
				fmt.Fprintf(w, "%s\n次に: %s\n", turnText(sum.Turn), nextAction(sum))
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&in.Title, "title", "", "題 (1 行・256 字まで)")
	cmd.Flags().StringVar(&in.Head, "head", "", "レビューするブランチ (既定は今のブランチ)")
	cmd.Flags().StringVar(&in.Base, "base", "", "base のブランチ (既定はリポジトリの既定のブランチ)")
	body.add(cmd, "説明")
	cmd.Flags().BoolVar(&asJSON, "json", false, "JSON で出す")
	var pr int
	cmd.Flags().IntVar(&pr, "pr", 0, "使えません (ほかの人の PR を GitHub から取ってくるのは TUI か MCP で)")
	return cmd
}

var errPRFromCLI = errors.New("GitHub から取ってくるのは TUI か MCP で")

func (c *commands) reviewList() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "このリポジトリの変更の一覧",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return c.run(cmd, func(s *Services) error {
				cs, err := s.Query.Changes(cmd.Context(), by)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, readmodel.ChangesResult{Changes: cs})
				}
				w := out(cmd)
				if len(cs) == 0 {
					fmt.Fprintln(w, "変更はありません")
				}
				for _, ch := range cs {
					fmt.Fprintf(w, "%s  [%s・%s]  %s → %s  %s  (未解決 %d・対応済み %d・解決 %d)\n", ch.ID, stateText(ch.State),
						turnText(ch.Turn), ch.Head, ch.Base, ch.Title, ch.Threads.Open, ch.Threads.Addressed, ch.Threads.Resolved)
				}
				return nil
			})
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "JSON で出す")
	return cmd
}

func (c *commands) reviewShow() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "show [<change>]",
		Short: "変更の概要 (既定は今のブランチの変更)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.run(cmd, func(s *Services) error {
				d, err := s.Query.Detail(cmd.Context(), by, argOr(args))
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, readmodel.DetailResult{Change: d, NextAction: nextAction(d.ChangeSummary)})
				}
				w := out(cmd)
				fmt.Fprintf(w, "%s  %s\n", d.ID, d.Title)
				fmt.Fprintf(w, "%s → %s  (%s・%s・ラウンド %d)\n", d.Head, d.Base, stateText(d.State), turnText(d.Turn), d.Round)
				fmt.Fprintf(w, "head %s  merge-base %s\n", short(d.HeadOID), short(d.BaseOID))
				fmt.Fprintf(w, "スレッド: 未解決 %d・対応済み %d・解決 %d\n", d.Threads.Open, d.Threads.Addressed, d.Threads.Resolved)
				if d.Body != "" {
					fmt.Fprintf(w, "\n%s\n", strings.TrimRight(d.Body, "\n"))
				}
				if d.LastRoundMessage != "" {
					fmt.Fprintf(w, "\nエージェントのまとめ: %s\n", d.LastRoundMessage)
				}
				fmt.Fprintf(w, "\nコミット (%d):\n", len(d.Commits))
				for _, cm := range d.Commits {
					fmt.Fprintf(w, "  %s %s\n", short(cm.OID), cm.Subject)
				}
				fmt.Fprintf(w, "\nファイル (%d):\n", len(d.Files))
				for _, f := range d.Files {
					name := f.Path
					if f.OldPath != "" {
						name = f.OldPath + " → " + f.Path
					}
					fmt.Fprintf(w, "  %-8s +%d -%d  %s\n", f.Status, f.Additions, f.Deletions, name)
				}
				fmt.Fprintf(w, "\n次に: %s\n", nextAction(d.ChangeSummary))
				return nil
			})
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "JSON で出す")
	return cmd
}

func (c *commands) reviewDescribe() *cobra.Command {
	var title string
	var body bodyFlags
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "describe [<change>] [--title <題>] [--body-file F]",
		Short: "変更の題と説明を直す",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, bodySet, err := body.read(cmd)
			if err != nil {
				return err
			}
			var tp, bp *string
			if cmd.Flags().Changed("title") {
				tp = &title
			}
			if bodySet {
				bp = &b
			}
			return c.run(cmd, func(s *Services) error {
				ch, err := s.Review.UpdateDescription(cmd.Context(), by, argOr(args), tp, bp)
				if err != nil {
					return err
				}
				sum, err := s.Query.Summary(cmd.Context(), by, ch.ID)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, readmodel.DescribeResult{Change: sum})
				}
				fmt.Fprintf(out(cmd), "題と説明を直しました: %s  %s\n", sum.ID, sum.Title)
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&title, "title", "", "題 (1 行・256 字まで)")
	body.add(cmd, "説明")
	cmd.Flags().BoolVar(&asJSON, "json", false, "JSON で出す")
	return cmd
}

func (c *commands) reviewRequest() *cobra.Command {
	var message string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "request [<change>] [--message <まとめ>]",
		Short: "直し終えて、ユーザーにレビューを頼む (エージェントの番のときだけ)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.run(cmd, func(s *Services) error {
				ch, warnings, err := s.Review.RequestReview(cmd.Context(), by, argOr(args), message)
				if err != nil {
					return err
				}
				sum, err := s.Query.Summary(cmd.Context(), by, ch.ID)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, readmodel.RequestResult{Change: sum, Warnings: readmodel.FromWarnings(warnings), NextAction: nextAction(sum)})
				}
				w := out(cmd)
				fmt.Fprintf(w, "レビューを頼みました: %s (ラウンド %d)\n", sum.ID, sum.Round)
				for _, s := range readmodel.FromWarnings(warnings) {
					fmt.Fprintf(w, "警告: %s\n", s)
				}
				fmt.Fprintf(w, "次に: %s\n", nextAction(sum))
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&message, "message", "", "直したことのまとめ")
	cmd.Flags().BoolVar(&asJSON, "json", false, "JSON で出す")
	return cmd
}

// short is the first 7 characters of an oid.
func short(oid string) string {
	if len(oid) > 7 {
		return oid[:7]
	}
	return oid
}
