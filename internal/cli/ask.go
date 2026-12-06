package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/app"
	"github.com/spf13/cobra"
)

// maxQuestionInput is the most read of a question from the standard input (the use case
// has the exact limit, in characters, after the spaces around it are dropped: room is
// left for them and for the control characters it drops).
const maxQuestionInput = app.MaxAskQuestion*utf8.UTFMax + 64<<10

var (
	errAskNoQuestion = errors.New("--question か、標準入力の質問が要ります")
	errAskBoth       = errors.New("--thread と --path は一緒に使えません")
	errAskNoPath     = errors.New("--line・--start-line・--side は --path と一緒に使います")
)

// reviewAsk prints the text that asks an agent about a change, a range of its diff or a
// thread (Issue #35, openspec/changes/archive/2026-12-06-ask-agent design-entry.md 7 章). It does not run
// the settings' [agent] command: the CLI is the agents' entry point, and an agent running
// an agent would be a loop no one sees (design.md 9 章 3). It reads only, as agent:cli: the
// text has only what has been handed to the agents.
func (c *commands) reviewAsk() *cobra.Command {
	var thread, question string
	var rng app.AskRange
	cmd := &cobra.Command{
		Use:   "ask [<change>] [--thread <id> | --path P --line N [--start-line M] [--side LEFT|RIGHT]] [--question Q]",
		Short: "エージェントに聞く文章 (質問と材料) を出す (設定のコマンドは動かさない。エージェントに見えるものだけ)",
		Example: `  yugao review ask --thread 3f9a -q "返し方の案は？" | (cd "$(mktemp -d)" && claude -p --tools "" --strict-mcp-config)
  yugao review ask --path a.go --line 10 -q "この行は何をしている？"
  echo "この変更の危ないところは？" | yugao review ask`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			placed := cmd.Flags().Changed("path")
			if thread != "" && placed {
				return errAskBoth
			}
			if !placed && (cmd.Flags().Changed("line") || cmd.Flags().Changed("start-line") || cmd.Flags().Changed("side")) {
				return errAskNoPath
			}
			if !cmd.Flags().Changed("question") {
				q, err := readQuestion(cmd)
				if err != nil {
					return err
				}
				question = q
			}
			in := app.AskInput{Target: app.AskTarget{Change: argOr(args), Thread: thread}, Question: question}
			if placed {
				r := rng
				in.Target.Range = &r // HeadOID "": the head now
			}
			return c.run(cmd, func(s *Services) error {
				text, err := s.Query.AskText(cmd.Context(), by, in)
				if err != nil {
					return err
				}
				_, err = io.WriteString(out(cmd), text)
				return err
			})
		},
	}
	cmd.Flags().StringVarP(&question, "question", "q", "", fmt.Sprintf("質問 (%d 文字まで。省くと標準入力から読む)", app.MaxAskQuestion))
	cmd.Flags().StringVar(&thread, "thread", "", "スレッドについて聞く: スレッドの id")
	cmd.Flags().StringVar(&rng.Path, "path", "", "差分の範囲について聞く: ファイルのパス")
	cmd.Flags().IntVar(&rng.Line, "line", 0, "行 (範囲の最後の行)。差分の hunk の中の行だけ")
	cmd.Flags().IntVar(&rng.StartLine, "start-line", 0, "範囲の最初の行 (省くと --line の 1 行)")
	cmd.Flags().StringVar(&rng.Side, "side", "", "RIGHT (head の行、既定) か LEFT (base の行)")
	return cmd
}

// readQuestion is the question on the standard input, when it is not a terminal.
func readQuestion(cmd *cobra.Command) (string, error) {
	r := cmd.InOrStdin()
	if f, ok := r.(*os.File); ok {
		fi, err := f.Stat()
		if err != nil || fi.Mode()&os.ModeCharDevice != 0 {
			return "", errAskNoQuestion
		}
	}
	data, err := io.ReadAll(io.LimitReader(r, maxQuestionInput+1))
	if err != nil {
		return "", fmt.Errorf("標準入力: %w", err)
	}
	if len(data) > maxQuestionInput {
		return "", fmt.Errorf("質問は %d 文字までです", app.MaxAskQuestion)
	}
	return string(data), nil
}
