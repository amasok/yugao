package cli

import (
	"io"
	"os"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/spf13/cobra"
)

// maxQuestionInput is the most read of a question from the standard input (the use case
// has the exact limit, in characters, after the spaces around it are dropped: room is
// left for them and for the control characters it drops).
const maxQuestionInput = app.MaxAskQuestion*utf8.UTFMax + 64<<10

var (
	errAskNoQuestion = i18n.Errorf(tAskNoQuestion)
	errAskBoth       = i18n.Errorf(tAskBoth)
	errAskNoPath     = i18n.Errorf(tAskNoPath)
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
		Use: "ask [<change>] [--thread <id> | --path P --line N [--start-line M] [--side LEFT|RIGHT]] [--question Q]",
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
	l := helpLang()
	cmd.Short = hAskShort.In(l)
	cmd.Long = hAskLong.F(l, app.MaxAskQuestion, hChangeArg.In(l))
	cmd.Flags().StringVarP(&question, "question", "q", "", hfAskQuestion.F(l, app.MaxAskQuestion))
	cmd.Flags().StringVar(&thread, "thread", "", hl(hfAskThread))
	cmd.Flags().StringVar(&rng.Path, "path", "", hl(hfAskPath))
	cmd.Flags().IntVar(&rng.Line, "line", 0, hl(hfRangeLine))
	cmd.Flags().IntVar(&rng.StartLine, "start-line", 0, hl(hfRangeStart))
	cmd.Flags().StringVar(&rng.Side, "side", "", hl(hfRangeSideRev))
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
		return "", i18n.Errorf(tAskStdin, err)
	}
	if len(data) > maxQuestionInput {
		return "", i18n.Errorf(tAskTooLong, app.MaxAskQuestion)
	}
	return string(data), nil
}
