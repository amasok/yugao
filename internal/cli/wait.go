package cli

import (
	"errors"
	"fmt"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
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

var errWaitTimeout = i18n.Errorf(tWaitTimeoutErr)

func (c *commands) reviewWait() *cobra.Command {
	var timeout int
	var asJSON, afterPublish bool
	cmd := &cobra.Command{
		Use:   "wait [<change>] [--timeout <seconds>] [--after-publish]",
		Short: "Wait until it is the agent's turn (exit code 3 when the time is up)",
		Long: `Wait until the user hands the change to the agent, it is published, it is closed, or
--timeout seconds pass. It returns at once when it is already the agent's turn.

On a published change whose turn is the user's, it answers "published" at once, unless
--after-publish is given: then it waits until the user hands over review comments.

` + changeArgHelp + `

The exit code is 0 when the wait ended, and 3 when the time was up (the output is still
printed). --json prints {"status": "...", "round": N, "threads": [...],
"next_action": "...", "requests": N}. status is "your_turn", "timeout", "published",
"closed" or "request" (the user asked the agents something while it waited: read it with
yugao agent wait); requests counts the change's requests waiting to be taken;
threads (on "your_turn") are the open and addressed threads, as thread list --json has
them: work on those with needs_agent: true.`,
		Example: `  yugao review wait --json
  yugao review wait --timeout 1800 --after-publish --json
  yugao review wait feature/retry --timeout 60`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.run(cmd, func(s *Services) error {
				// timeout_sec is the MCP argument's name; the flag is --timeout.
				res, err := s.Query.Wait(cmd.Context(), by, argOr(args), time.Duration(timeout)*time.Second,
					app.WaitOptions{AfterPublish: afterPublish})
				var ie *app.InputError
				if errors.As(err, &ie) && ie.Field == "timeout_sec" {
					return i18n.Errorf(tWaitRange)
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
	cmd.Flags().IntVar(&timeout, "timeout", int(app.DefaultWait/time.Second), "how many seconds to wait (1 to 1800)")
	cmd.Flags().BoolVar(&afterPublish, "after-publish", false, "on a published change, wait until the user hands over review comments")
	cmd.Flags().BoolVar(&asJSON, "json", false, jsonHelp)
	return cmd
}

func writeWait(cmd *cobra.Command, res readmodel.WaitResult) {
	w, l := out(cmd), Lang(cmd)
	switch res.Status {
	case readmodel.WaitYourTurn:
		round := 0
		if res.Round != nil {
			round = *res.Round
		}
		fmt.Fprintln(w, tWaitYourTurn.F(l, round))
		for _, th := range res.Threads {
			writeThread(w, l, th)
		}
	case readmodel.WaitTimeout:
		fmt.Fprintln(w, tWaitTimeout.In(l))
	case readmodel.WaitPublished:
		fmt.Fprintln(w, tWaitPublished.In(l))
	case readmodel.WaitClosed:
		fmt.Fprintln(w, tWaitClosed.In(l))
	case readmodel.WaitRequest:
		fmt.Fprintln(w, tWaitRequest.In(l))
	}
	fmt.Fprintln(w, tNext.F(l, res.NextAction))
}
