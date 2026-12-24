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
	tNoRequests        = i18n.New("頼みごとはありません", "no requests")
	tRequestTimeout    = i18n.New("時間内に頼みごとが来ませんでした", "no request came in time")
	tRequestStale      = i18n.New("(止まっているかもしれません)", "(maybe stuck)")
	tRequestThreads    = i18n.NewN("対象のスレッド %d", "%d thread", "%d threads")
	tRequestTook       = i18n.New("受け取りました: %s", "took %s")
	tRequestFinished   = i18n.New("終えました: %s (%s)", "finished %s (%s)")
	tThreadsOmitted    = i18n.New("(スレッドは多すぎて省きました: yugao thread list --state all で読みます)", "(threads left out: read them with yugao thread list --state all)")
	tOldDrafts         = i18n.NewN("前の版に書いた自分の案 %d 件 (場所と取り下げ方は --json の old_drafts)", "%d draft of yours of an earlier head (where, and how to withdraw it: old_drafts of --json)", "%d drafts of yours of an earlier head (where, and how to withdraw them: old_drafts of --json)")
	tAgentSaid         = i18n.New("agent の申告:", "the agent says:")
	tRequestReleasedBy = i18n.New("戻した: %s", "released by %s")
	tMoreRequests      = i18n.New("ほかにもあります (省きました)", "there are more (left out)")
	tRequestAuto       = i18n.New("(自動)", "(automatic)")
	tWaitRequestNext   = i18n.New("yugao agent wait で頼みごとを読み、yugao agent take で受け取ります",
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
		if r.Origin == readmodel.OriginAuto {
			stale = " " + tRequestAuto.In(l) // asked by the setting, not by the user's hand (#257)
		}
		if r.Stale {
			stale += " " + tRequestStale.In(l)
		}
		// A change before its PR (a request in one line, #243) is named by its id.
		where := r.ChangeID
		if r.PR > 0 {
			where = fmt.Sprintf("pr:%d", r.PR)
		}
		fmt.Fprintf(w, "%s %s %s %s %s %s%s\n", r.ID, r.CreatedAt.Local().Format(time.DateTime), r.Kind, where, r.State,
			tRequestThreads.N(l, len(r.Threads), len(r.Threads)), stale)
		if r.Note != "" {
			writeBody(w, r.Note.String())
		}
		if r.Worktree != "" {
			fmt.Fprintf(w, "    worktree: %s\n", r.Worktree)
		}
		if r.Branch != "" {
			fmt.Fprintf(w, "    branch: %s\n", r.Branch) // (alone: the change's own, no worktree)
		}
		if r.ReleasedBy != "" {
			fmt.Fprintf(w, "    %s\n", tRequestReleasedBy.F(l, r.ReleasedBy.String()))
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
	cmd := hAgentWait.set(&cobra.Command{
		Use: "wait [<change>] [--lane <lane>] [--timeout <seconds>] [--json]",
		Example: `  yugao agent wait --json
  yugao agent wait feat/retry --timeout 600
  yugao agent wait --lane prj-a`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.run(cmd, func(s *Services) error {
				// The change and the lane narrow (openspec/changes/archive/2026-12-22-agent-watch design-wait.md
				// 3.1): none named, any (YUGAO_LANE is not read).
				f := app.RequestFilter{Lane: LaneOf(cmd)}
				if len(args) == 1 {
					f.Change = args[0]
				}
				res, err := s.Query.WaitRequests(cmd.Context(), by, f, time.Duration(timeout)*time.Second)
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
	})
	cmd.Flags().IntVar(&timeout, "timeout", int(app.DefaultWait/time.Second), hl(hfAgentWaitTimeout))
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	return MarkLane(cmd, LaneFlag) // --lane narrows the wait (#242)
}

func (c *commands) agentRequests() *cobra.Command {
	var asJSON bool
	cmd := hAgentRequests.set(&cobra.Command{
		Use: "requests [<change>] [--json]",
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
	})
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	return cmd
}

func (c *commands) agentTake() *cobra.Command {
	var asJSON bool
	cmd := hAgentTake.set(&cobra.Command{
		Use:     "take <request> [--json]",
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
				if n := len(res.OldDrafts); n > 0 {
					fmt.Fprintln(w, tOldDrafts.N(l, n, n))
				}
				return nil
			})
		},
	})
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	return cmd
}

func (c *commands) agentFinish() *cobra.Command {
	var result, note, commit string
	var asJSON bool
	cmd := hAgentFinish.set(&cobra.Command{
		Use: "finish <request> --result done|failed|withdraw|release [--note <text>] [--json]",
		Example: `  yugao agent finish req_01J00000000000000000000000 --result done --note "Answered both threads"
  yugao agent finish req_01J00000000000000000000000 --result release --note "prj-b's change: not mine"`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.run(cmd, func(s *Services) error {
				r, err := s.Review.Finish(cmd.Context(), by, app.FinishInput{Request: args[0], Result: result, Note: note, Commit: commit})
				if err != nil {
					return err
				}
				res := readmodel.RequestUpdate{Request: readmodel.RequestOf(r, 0, "", review.Refs{}, time.Now())}
				if asJSON {
					return writeJSON(cmd, res)
				}
				fmt.Fprintln(out(cmd), tRequestFinished.F(Lang(cmd), r.ID, string(r.State)))
				return nil
			})
		},
	})
	cmd.Flags().StringVar(&result, "result", "", hl(hfFinishResult))
	cmd.Flags().StringVar(&note, "note", "", hl(hfFinishNote))
	cmd.Flags().StringVar(&commit, "commit", "", hl(hfFinishCommit))
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	return cmd
}
