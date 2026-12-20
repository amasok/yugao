package cli

import (
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// yugao agent wait|requests|take|finish (openspec/changes/archive/2026-12-17-tui-redesign design-agent.md 3.1):
// what the user asked the agents, as the MCP tools wait_for_request, take_request and
// finish_request show it. The writer is agent:cli. Asking and canceling are the user's.

var (
	tNoRequests      = i18n.New("頼みごとはありません", "no requests")
	tRequestTimeout  = i18n.New("時間内に頼みごとが来ませんでした", "no request came in time")
	tRequestStale    = i18n.New("(止まっているかもしれません)", "(maybe stuck)")
	tRequestThreads  = i18n.NewN("対象のスレッド %d", "%d thread", "%d threads")
	tRequestTook     = i18n.New("受け取りました: %s", "took %s")
	tRequestFinished = i18n.New("終えました: %s (%s)", "finished %s (%s)")
	tThreadsOmitted  = i18n.New("(スレッドは多すぎて省きました: yugao thread show で読みます)", "(threads left out: read them with yugao thread show)")
	tAgentSaid       = i18n.New("agent の申告:", "the agent says:")
	tMoreRequests    = i18n.New("ほかにもあります (省きました)", "there are more (left out)")
	tWaitRequestNext = i18n.New("yugao agent wait で頼みごとを読み、yugao agent take で受け取ります",
		"read the request with yugao agent wait and take it with yugao agent take")
	tWaitRequest = i18n.New("ユーザーが agent に頼みました (yugao agent wait で読み、yugao agent take で受け取ります)",
		"the user asked the agents something (read it with yugao agent wait, take it with yugao agent take)")
)

var errRequestWaitTimeout = i18n.Errorf(tRequestTimeout)

// writeRequests writes requests one per header, the user's note and the agent's own word
// indented under it.
func writeRequests(w io.Writer, l i18n.Lang, rs []readmodel.Request, more bool) {
	if len(rs) == 0 {
		fmt.Fprintln(w, tNoRequests.In(l))
		return
	}
	for _, r := range rs {
		stale := ""
		if r.Stale {
			stale = " " + tRequestStale.In(l)
		}
		fmt.Fprintf(w, "%s %s %s pr:%d %s %s%s\n", r.ID, r.CreatedAt.Local().Format(time.DateTime), r.Kind, r.PR, r.State,
			tRequestThreads.N(l, len(r.Threads), len(r.Threads)), stale)
		if r.Note != "" {
			writeBody(w, r.Note.String())
		}
		if r.ResultNote != "" {
			fmt.Fprintf(w, "    %s\n", tAgentSaid.In(l))
			writeBody(w, r.ResultNote.String())
		}
	}
	if more {
		fmt.Fprintln(w, tMoreRequests.In(l))
	}
}

func (c *commands) agentWait() *cobra.Command {
	var timeout int
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "wait [--timeout <seconds>] [--json]",
		Short: "Wait until the user asks the agents something (exit code 3 when the time is up)",
		Long: `Wait until the user asks the agents something in the TUI (answers to threads, or a review
of another person's pull request), or --timeout seconds pass (1 to 600). It returns at once
when a request is already waiting.

The exit code is 0 when a request came, and 3 when the time was up. --json prints the same
shape as the MCP tool wait_for_request: {"status": "queued" | "timeout", "requests": [...]}.
Take one with yugao agent take <id>.`,
		Example: `  yugao agent wait --json
  yugao agent wait --timeout 600`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.run(cmd, func(s *Services) error {
				res, err := s.Query.WaitRequests(cmd.Context(), by, time.Duration(timeout)*time.Second)
				var ie *app.InputError
				if errors.As(err, &ie) && ie.Field == "timeout" {
					return fmt.Errorf("--timeout: %w", ie.Err)
				}
				if err != nil {
					return err
				}
				if asJSON {
					if err := writeJSON(cmd, res); err != nil {
						return err
					}
				} else if res.Status == readmodel.RequestWaitQueued {
					writeRequests(out(cmd), Lang(cmd), res.Requests, res.More)
				}
				if res.Status == readmodel.RequestWaitTimeout {
					return &ExitError{Code: ExitTimeout, Err: errRequestWaitTimeout}
				}
				return nil
			})
		},
	}
	cmd.Flags().IntVar(&timeout, "timeout", int(app.DefaultWait/time.Second), "how many seconds to wait (1 to 600)")
	cmd.Flags().BoolVar(&asJSON, "json", false, jsonHelp)
	return cmd
}

func (c *commands) agentRequests() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "requests [<change>] [--json]",
		Short: "List what the user asked the agents",
		Long: `List what the user asked the agents, in the order asked: of the change given (its id, its
branch or pr:<number>), or of the whole repository without one. state is queued (waiting
to be taken), taken, done, failed, withdrawn or canceled; a taken one that has not moved
for 30 minutes is marked stale.

--json prints {"schema_version": 1, "requests": [...]}, each as wait_for_request has it.`,
		Example: `  yugao agent requests
  yugao agent requests pr:42 --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.run(cmd, func(s *Services) error {
				change := ""
				if len(args) == 1 {
					change = args[0]
				}
				res, err := s.Query.Requests(cmd.Context(), by, change)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, res)
				}
				writeRequests(out(cmd), Lang(cmd), res.Requests, res.More)
				return nil
			})
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, jsonHelp)
	return cmd
}

func (c *commands) agentTake() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "take <request> [--json]",
		Short: "Take a request the user queued (one agent only)",
		Long: `Take a request the user queued. When another agent took it first, it is refused. It
prints the request and the threads it names, with only the comments handed over.
Answer with yugao thread draft-reply --request <id>, and end it with yugao agent finish.

--json prints the same shape as the MCP tool take_request.`,
		Example: `  yugao agent take req_01J00000000000000000000000 --json`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.run(cmd, func(s *Services) error {
				if _, err := s.Review.Take(cmd.Context(), by, args[0]); err != nil {
					return err
				}
				res, err := s.Query.RequestTaken(cmd.Context(), by, args[0])
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, res)
				}
				w, l := out(cmd), Lang(cmd)
				fmt.Fprintln(w, tRequestTook.F(l, res.Request.ID))
				writeRequests(w, l, []readmodel.Request{res.Request}, false)
				for _, th := range res.Threads {
					writeThread(w, l, th)
				}
				if res.ThreadsOmitted {
					fmt.Fprintln(w, tThreadsOmitted.In(l))
				}
				return nil
			})
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, jsonHelp)
	return cmd
}

func (c *commands) agentFinish() *cobra.Command {
	var result, note, commit string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "finish <request> --result done|failed|withdraw [--note <text>] [--json]",
		Short: "End a request the agent took",
		Long: `End a request this agent took: --result done, failed or withdraw. --note (up to 4 KiB) is
shown to the user as the agent's own word, not checked. Only the agent that took it ends
it, and only while it is taken: a request the user canceled is refused.

--json prints the same shape as the MCP tool finish_request.`,
		Example: `  yugao agent finish req_01J00000000000000000000000 --result done --note "Answered both threads"`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.run(cmd, func(s *Services) error {
				r, err := s.Review.Finish(cmd.Context(), by, app.FinishInput{Request: args[0], Result: result, Note: note, Commit: commit})
				if err != nil {
					return err
				}
				res := readmodel.RequestUpdate{Request: readmodel.RequestOf(r, 0, review.Refs{}, time.Now())}
				if asJSON {
					return writeJSON(cmd, res)
				}
				fmt.Fprintln(out(cmd), tRequestFinished.F(Lang(cmd), r.ID, string(r.State)))
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&result, "result", "", "done, failed or withdraw")
	cmd.Flags().StringVar(&note, "note", "", "a word to the user (up to 4 KiB)")
	cmd.Flags().StringVar(&commit, "commit", "", "the fix's commit on the request's branch (fix requests only)")
	cmd.Flags().BoolVar(&asJSON, "json", false, jsonHelp)
	return cmd
}
