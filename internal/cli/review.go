package cli

import (
	"fmt"
	"strings"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/spf13/cobra"
)

// changeOut is the result of start_review and get_review.
type changeOut[T any] struct {
	Change     T      `json:"change"`
	NextAction string `json:"next_action"`
}

// requestOut is the result of request_review.
type requestOut struct {
	Change     readmodel.ChangeSummary `json:"change"`
	Warnings   []string                `json:"warnings"`
	NextAction string                  `json:"next_action"`
}

func nextAction(s readmodel.ChangeSummary) string {
	return readmodel.NextAction(review.State(s.State), review.Turn(s.Turn))
}

func (c *commands) review() *cobra.Command {
	cmd := &cobra.Command{Use: "review", Short: "ローカルのレビュー (変更) を始める・見る"}
	cmd.AddCommand(c.reviewStart(), c.reviewList(), c.reviewShow(), c.reviewDescribe(), c.reviewRequest())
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
					return writeJSON(cmd, changeOut[readmodel.ChangeSummary]{sum, nextAction(sum)})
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
	cmd.MarkFlagRequired("title")
	return cmd
}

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
					return writeJSON(cmd, struct {
						Changes []readmodel.ChangeSummary `json:"changes"`
					}{cs})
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
					return writeJSON(cmd, changeOut[readmodel.ChangeDetail]{d, nextAction(d.ChangeSummary)})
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
					return writeJSON(cmd, struct {
						Change readmodel.ChangeSummary `json:"change"`
					}{sum})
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
				ch, err := s.Review.RequestReview(cmd.Context(), by, argOr(args), message)
				if err != nil {
					return err
				}
				sum, err := s.Query.Summary(cmd.Context(), by, ch.ID)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, requestOut{Change: sum, Warnings: []string{}, NextAction: nextAction(sum)})
				}
				w := out(cmd)
				fmt.Fprintf(w, "レビューを頼みました: %s (ラウンド %d)\n", sum.ID, sum.Round)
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
