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
		Short: "Print the text that asks an agent about a change (runs nothing)",
		Long: `Print the text the TUI's A key gives an agent: a preamble, the material in marked
blocks, and the question. It does not run the [agent] command of the settings (it works
without [agent]) and writes nothing: the CLI is the agents' entry point, and an agent
running an agent would be a loop no one sees.

The material is one of:
  --thread <id>                 a thread
  --path P --line N             a range of the diff at the current head
  (neither)                     the whole change
--thread and --path together are refused.

The question is --question (-q), or else the standard input when it is not a terminal;
up to ` + fmt.Sprint(app.MaxAskQuestion) + ` characters.

It reads as agent:cli: only what the agents may see (comments the user handed over) is
in the text, even when a person runs it. Use the TUI's A to ask with everything.

` + changeArgHelp + ` With --thread, the thread's change is
taken when <change> is left out.

Run the agent outside the repository and without tools, as the first example does: the
material holds text of other people's pull requests.`,
		Example: `  yugao review ask --thread K7W2QX -q "How should I answer this?" | (cd "$(mktemp -d)" && claude -p --tools "" --strict-mcp-config)
  yugao review ask --path internal/app/wait.go --line 10 -q "What does this line do?"
  echo "What is risky in this change?" | yugao review ask`,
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
			in := app.AskInput{Target: app.AskTarget{Change: argOr(args), Thread: thread}, Question: question, Lang: Lang(cmd)}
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
	cmd.Flags().StringVarP(&question, "question", "q", "", fmt.Sprintf("the question (up to %d characters; without it, read from stdin)", app.MaxAskQuestion))
	cmd.Flags().StringVar(&thread, "thread", "", "ask about this thread (th_… id or its last 6 characters)")
	cmd.Flags().StringVar(&rng.Path, "path", "", "ask about a range of the diff: the file's path")
	cmd.Flags().IntVar(&rng.Line, "line", 0, "the last line of the range (a line inside a hunk of the diff)")
	cmd.Flags().IntVar(&rng.StartLine, "start-line", 0, "the first line of the range (default: --line, one line)")
	cmd.Flags().StringVar(&rng.Side, "side", "", "RIGHT (a line of the head, the default) or LEFT (a line of the base)")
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
