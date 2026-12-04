package cli

import (
	"errors"
	"fmt"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/spf13/cobra"
)

// ExitTimeout is the exit code of review wait when the time is up.
const ExitTimeout = 3

// ExitError is an error with the exit code the command ends with.
type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string { return e.Err.Error() }
func (e *ExitError) Unwrap() error { return e.Err }

// ExitCode is the code the process ends with after err: 0 for none, an ExitError's code,
// else 1.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *ExitError
	if errors.As(err, &ee) {
		return ee.Code
	}
	return 1
}

var errWaitTimeout = errors.New("時間内にエージェントの番になりませんでした")

func (c *commands) reviewWait() *cobra.Command {
	var timeout int
	var asJSON, afterPublish bool
	cmd := &cobra.Command{
		Use:   "wait [<change>] [--timeout <秒>] [--after-publish]",
		Short: "エージェントの番になるまで待つ (時間切れは終了コード 3)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.run(cmd, func(s *Services) error {
				// timeout_sec is the MCP argument's name; the flag is --timeout.
				res, err := s.Query.Wait(cmd.Context(), by, argOr(args), time.Duration(timeout)*time.Second,
					app.WaitOptions{AfterPublish: afterPublish})
				var ie *app.InputError
				if errors.As(err, &ie) && ie.Field == "timeout_sec" {
					return fmt.Errorf("--timeout: %w", errors.New("1〜1800 秒です"))
				}
				if err != nil {
					return err
				}
				res.NextAction = waitNextActionOf(res)
				if asJSON {
					if err := writeJSON(cmd, res); err != nil {
						return err
					}
				} else {
					writeWait(cmd, res)
				}
				if res.Status == readmodel.WaitTimeout {
					return &ExitError{Code: ExitTimeout, Err: errWaitTimeout}
				}
				return nil
			})
		},
	}
	cmd.Flags().IntVar(&timeout, "timeout", int(app.DefaultWait/time.Second), "待つ秒数 (1〜1800)")
	cmd.Flags().BoolVar(&afterPublish, "after-publish", false, "PR を出した変更でも、ユーザーが指摘を渡すまで待つ")
	cmd.Flags().BoolVar(&asJSON, "json", false, "JSON で出す")
	return cmd
}

func writeWait(cmd *cobra.Command, res readmodel.WaitResult) {
	w := out(cmd)
	switch res.Status {
	case readmodel.WaitYourTurn:
		round := 0
		if res.Round != nil {
			round = *res.Round
		}
		fmt.Fprintf(w, "エージェントの番になりました (ラウンド %d)\n", round)
		for _, th := range res.Threads {
			writeThread(w, th)
		}
	case readmodel.WaitTimeout:
		fmt.Fprintln(w, "時間切れです")
	case readmodel.WaitPublished:
		fmt.Fprintln(w, "PR を出しました")
	case readmodel.WaitClosed:
		fmt.Fprintln(w, "閉じられました")
	}
	fmt.Fprintf(w, "次に: %s\n", res.NextAction)
}
