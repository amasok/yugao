package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/spf13/cobra"
)

func (c *commands) thread() *cobra.Command {
	cmd := &cobra.Command{Use: "thread", Short: "スレッド (指摘) を見る・書く"}
	cmd.AddCommand(c.threadList(), c.threadComment(), c.threadReply())
	return cmd
}

func (c *commands) threadList() *cobra.Command {
	var f app.ThreadFilter
	var needsAgent bool
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list [<change>] [--state open|addressed|resolved|all] [--needs-agent]",
		Short: "変更のスレッド (既定は未解決と対応済み)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("needs-agent") {
				f.NeedsAgent = &needsAgent
			}
			return c.run(cmd, func(s *Services) error {
				ths, err := s.Query.Threads(cmd.Context(), by, argOr(args), f)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, struct {
						Threads []readmodel.Thread `json:"threads"`
					}{ths})
				}
				w := out(cmd)
				if len(ths) == 0 {
					fmt.Fprintln(w, "スレッドはありません")
				}
				for _, th := range ths {
					writeThread(w, th)
				}
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&f.State, "state", "open", "open (未解決と対応済み)・addressed・resolved・all")
	cmd.Flags().BoolVar(&needsAgent, "needs-agent", false, "エージェントの対応を待つスレッドだけ")
	cmd.Flags().BoolVar(&asJSON, "json", false, "JSON で出す")
	return cmd
}

// writeThread writes a thread and its comments. The writer's mark comes from the store's
// column, never from the body.
func writeThread(w io.Writer, th readmodel.Thread) {
	where := "全体"
	if a := th.Anchor; a != nil {
		if a.StartLine == a.Line {
			where = fmt.Sprintf("%s:%d (%s)", a.Path, a.Line, a.Side)
		} else {
			where = fmt.Sprintf("%s:%d-%d (%s)", a.Path, a.StartLine, a.Line, a.Side)
		}
		if a.Outdated {
			where += " outdated"
		}
	}
	mark := ""
	if th.NeedsAgent {
		mark = "  ← エージェントの対応待ち"
	}
	fmt.Fprintf(w, "%s  [%s]  %s%s\n", th.ID, threadStateText(th.State), where, mark)
	for _, cm := range th.Comments {
		who := cm.Author
		if cm.AuthorKind == "user" {
			who = "ユーザー (" + cm.Author + ")"
		}
		if cm.Draft {
			who += " [下書き]"
		}
		fmt.Fprintf(w, "  ── %s  %s\n", who, cm.ID)
		for _, line := range strings.Split(strings.TrimRight(cm.Body, "\n"), "\n") {
			fmt.Fprintf(w, "     %s\n", line)
		}
	}
}

func (c *commands) threadComment() *cobra.Command {
	var in app.CommentInput
	var body bodyFlags
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "comment [<change>] [--path P --line N [--start-line M] [--side LEFT|RIGHT]] --body-file F",
		Short: "行 (--path を付けたとき) か変更の全体にスレッドを作る",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, set, err := body.read(cmd)
			if err != nil {
				return err
			}
			if !set {
				return fmt.Errorf("--body か --body-file が要ります")
			}
			in.Body, in.Change = b, argOr(args)
			return c.run(cmd, func(s *Services) error {
				th, err := s.Review.AddComment(cmd.Context(), by, in)
				if err != nil {
					return err
				}
				view, err := s.Query.Thread(cmd.Context(), by, th.ID)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, struct {
						Thread readmodel.Thread `json:"thread"`
					}{view})
				}
				fmt.Fprintf(out(cmd), "スレッドを作りました: %s\n", view.ID)
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&in.Path, "path", "", "ファイルのパス (head の側。消したファイルは base の側)")
	cmd.Flags().IntVar(&in.Line, "line", 0, "行 (範囲の最後の行)")
	cmd.Flags().IntVar(&in.StartLine, "start-line", 0, "範囲の最初の行 (既定は --line と同じ)")
	cmd.Flags().StringVar(&in.Side, "side", "", "RIGHT (head の行、既定) か LEFT (base の行)")
	body.add(cmd, "本文")
	cmd.Flags().BoolVar(&asJSON, "json", false, "JSON で出す")
	return cmd
}

func (c *commands) threadReply() *cobra.Command {
	var body bodyFlags
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "reply <thread> --body-file F",
		Short: "スレッドに返信する",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, set, err := body.read(cmd)
			if err != nil {
				return err
			}
			if !set {
				return fmt.Errorf("--body か --body-file が要ります")
			}
			return c.run(cmd, func(s *Services) error {
				cm, err := s.Review.Reply(cmd.Context(), by, args[0], b)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, struct {
						Comment readmodel.Comment `json:"comment"`
					}{readmodel.FromComment(cm)})
				}
				fmt.Fprintf(out(cmd), "返信しました: %s\n", cm.ID)
				return nil
			})
		},
	}
	body.add(cmd, "本文")
	cmd.Flags().BoolVar(&asJSON, "json", false, "JSON で出す")
	return cmd
}

func (c *commands) diff() *cobra.Command {
	var path string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "diff [<change>] [--path P]",
		Short: "変更の差分 (merge-base から head まで)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.run(cmd, func(s *Services) error {
				d, err := s.Query.Diff(cmd.Context(), argOr(args), path)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, d)
				}
				w := out(cmd)
				for _, f := range d.Files {
					old := f.Path
					if f.OldPath != "" {
						old = f.OldPath
					}
					fmt.Fprintf(w, "--- %s\n+++ %s  (%s)\n", old, f.Path, f.Status)
					if f.Binary {
						fmt.Fprintln(w, "(バイナリ)")
					}
					for _, h := range f.Hunks {
						fmt.Fprintf(w, "@@ -%d,%d +%d,%d @@\n", h.OldStart, h.OldLines, h.NewStart, h.NewLines)
						for _, l := range h.Lines {
							mark := " "
							switch l.Kind {
							case "add":
								mark = "+"
							case "del":
								mark = "-"
							}
							fmt.Fprintf(w, "%s%s\n", mark, l.Text)
						}
					}
				}
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&path, "path", "", "このファイルだけ")
	cmd.Flags().BoolVar(&asJSON, "json", false, "JSON で出す")
	return cmd
}
