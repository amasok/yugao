package cli

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// yugao agent messages|say and yugao draft list (openspec/changes/archive/2026-12-17-tui-redesign design.md 6
// 章, design-agent.md 3.1): the conversation with the user and the drafts, as the MCP
// tools list_messages, post_message and list_drafts show them. The writer is agent:cli.

var (
	tNoMessages       = i18n.New("会話はまだありません", "no messages yet")
	tSaid             = i18n.New("発言しました (%s)", "said (%s)")
	tNoDrafts         = i18n.New("下書きはありません", "no drafts")
	tDraftHidden      = i18n.NewN("渡されていないスレッドの下書きが %d 件", "%d draft of threads not handed over", "%d drafts of threads not handed over")
	tProposalWaiting  = i18n.New("受け入れ待ち", "waiting")
	tProposalAccepted = i18n.New("受け入れ済み", "accepted")
	tDraftUsers       = i18n.New("ユーザー", "the user's")
	// A rewrite of the PR's title and body (#253), after the plan's writer.
	tDraftRewrite      = i18n.New(" 題・本文の書き換え案", " a rewrite of the title or body")
	tDraftRewriteStale = i18n.New(" 題・本文の書き換え案 (もとの題か本文が変わった)", " a rewrite of the title or body (they changed since)")
	tMessagesHidden    = i18n.NewN("渡されていないスレッドの発言が %d 件", "%d message on threads not handed over", "%d messages on threads not handed over")
	tMoreMessages      = i18n.New("続きがあります: --after %s で読みます", "there is more: read it with --after %s")
	tBodyOmitted       = i18n.New("(本文は省きました: yugao thread list --state all の %s で読みます)", "(body left out: read %s in yugao thread list --state all)")
	tMessagesTimeout   = i18n.New("時間内にユーザーの発言がありませんでした (次は --after %s で待ちます)",
		"the user said nothing in time (wait again with --after %s)")
	tMessagesSaid        = i18n.New("status: said (次は --after %s で待ちます)", "status: said (wait again with --after %s)")
	tMessagesWaitRange   = i18n.New("0〜600 秒です", "0 to 600 seconds")
	errMessagesWaitRange = i18n.Errorf(tMessagesWaitRange)
)

// writeBody writes a message's or draft's body indented under its header, so that no line
// of it passes for a header.
func writeBody(w io.Writer, body string) {
	for _, line := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
		fmt.Fprintf(w, "    %s\n", line)
	}
	fmt.Fprintln(w)
}

func (c *commands) agent() *cobra.Command {
	cmd := hAgent.set(&cobra.Command{
		Use: "agent",
		Example: `  yugao agent messages --json
  yugao agent say "The limiter fails open; see limiter.go:30" --path limiter.go --line 30`,
	})
	cmd.AddCommand(c.agentMessages(), c.agentSay(), c.agentWait(), c.agentRequests(), c.agentTake(), c.agentFinish())
	return cmd
}

func (c *commands) agentMessages() *cobra.Command {
	var after, thread string
	var wait int
	var asJSON bool
	cmd := hAgentMessages.set(&cobra.Command{
		Use: "messages [<change>] [--thread <id>] [--after <id>] [--wait <seconds>] [--json]",
		Example: `  yugao agent messages
  yugao agent messages pr:42 --after msg_01J00000000000000000000000 --json
  yugao agent messages pr:42 --wait 600 --json
  yugao agent messages --thread th_01J00000000000000000000000 --wait 600 --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if wait < 0 || wait > int(app.MaxMessageWait/time.Second) {
				return fmt.Errorf("--wait: %w", errMessagesWaitRange)
			}
			return c.run(cmd, func(s *Services) error {
				var res readmodel.Messages
				var err error
				if wait > 0 {
					res, err = s.Query.WaitThreadMessages(cmd.Context(), by, argOr(args), thread, after, time.Duration(wait)*time.Second)
				} else {
					res, err = s.Query.ThreadMessages(cmd.Context(), by, argOr(args), thread, after)
				}
				if err != nil {
					return err
				}
				if res.Status == readmodel.MessagesTimeout {
					if asJSON {
						if err := writeJSON(cmd, res); err != nil {
							return err
						}
					}
					return &ExitError{Code: ExitTimeout, Err: i18n.Errorf(tMessagesTimeout, res.Cursor)}
				}
				if asJSON {
					return writeJSON(cmd, res)
				}
				w, l := out(cmd), Lang(cmd)
				if res.Hidden > 0 {
					defer fmt.Fprintln(w, tMessagesHidden.N(l, res.Hidden, res.Hidden))
				}
				if len(res.Messages) == 0 {
					fmt.Fprintln(w, tNoMessages.In(l))
					return nil
				}
				for _, m := range res.Messages {
					where := ""
					if m.Thread != "" {
						where = " " + m.Thread
					}
					if m.Path != "" {
						where += fmt.Sprintf(" %s:%d", m.Path, m.Line)
						if m.OnLeft() {
							where += " (LEFT)"
						}
					}
					fmt.Fprintf(w, "%s %s %s [%s]%s\n", m.ID, m.CreatedAt.Local().Format(time.DateTime), m.Author, m.Kind, where)
					writeBody(w, m.Body.String())
				}
				if res.More {
					fmt.Fprintln(w, tMoreMessages.F(l, res.Messages[len(res.Messages)-1].ID))
				}
				if res.Status == readmodel.MessagesSaid {
					fmt.Fprintln(w, tMessagesSaid.F(l, res.Cursor))
				}
				return nil
			})
		},
	})
	cmd.Flags().StringVar(&thread, "thread", "", hl(hfMessagesThread))
	cmd.Flags().StringVar(&after, "after", "", hl(hfMessagesAfter))
	cmd.Flags().IntVar(&wait, "wait", 0, hl(hfMessagesWait))
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	return cmd
}

func (c *commands) agentSay() *cobra.Command {
	var change, path, thread string
	var line int
	var asJSON bool
	cmd := hAgentSay.set(&cobra.Command{
		Use: "say <text> [--change <change>] [--path P --line N | --thread <id>] [--json]",
		Example: `  yugao agent say "I looked at the four points; the limiter is the one that matters"
  yugao agent say "This fails open" --change pr:42 --path limiter.go --line 30 --json
  yugao agent say "It fails open when the clock goes back" --thread th_01J00000000000000000000000`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.run(cmd, func(s *Services) error {
				m, err := s.Review.Say(cmd.Context(), by, app.SayInput{Change: change, Body: args[0], Path: path, Line: line, Thread: thread})
				if err != nil {
					return err
				}
				res := readmodel.MessageResult{ChangeID: string(m.ChangeID), Message: readmodel.MessageOf(m)}
				if asJSON {
					return writeJSON(cmd, res)
				}
				fmt.Fprintln(out(cmd), tSaid.F(Lang(cmd), m.ID))
				return nil
			})
		},
	})
	cmd.Flags().StringVar(&change, "change", "", hl(hfSayChange))
	cmd.Flags().StringVar(&path, "path", "", hl(hfSayPath))
	cmd.Flags().IntVar(&line, "line", 0, hl(hfSayLine))
	cmd.Flags().StringVar(&thread, "thread", "", hl(hfSayThread))
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	return cmd
}

func (c *commands) draft() *cobra.Command {
	cmd := hDraft.set(&cobra.Command{
		Use:     "draft",
		Example: `  yugao draft list --json`,
	})
	cmd.AddCommand(c.draftList())
	return cmd
}

func (c *commands) draftList() *cobra.Command {
	var asJSON bool
	cmd := hDraftList.set(&cobra.Command{
		Use: "list [<change>] [--json]",
		Example: `  yugao draft list
  yugao draft list pr:42 --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.run(cmd, func(s *Services) error {
				res, err := s.Query.Drafts(cmd.Context(), by, argOr(args))
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, res)
				}
				w, l := out(cmd), Lang(cmd)
				if len(res.Drafts) == 0 {
					fmt.Fprintln(w, tNoDrafts.In(l))
				}
				for _, d := range res.Drafts {
					state := tDraftUsers.In(l)
					switch d.Proposal {
					case "waiting":
						state = tProposalWaiting.In(l)
					case "accepted":
						state = tProposalAccepted.In(l)
					}
					where := ""
					if d.Path != "" {
						where = fmt.Sprintf(" %s:%d", d.Path, d.Line)
					}
					if rw := d.Rewrite; rw != nil {
						if where = tDraftRewrite.In(l); rw.Stale {
							where = tDraftRewriteStale.In(l)
						}
					}
					fmt.Fprintf(w, "%s %s [%s] %s%s\n", d.Thread, d.Kind, state, d.WrittenBy, where)
					writePlanFixes(w, l, d.Fixes)
					body := d.Body.String()
					if d.BodyOmitted {
						body = tBodyOmitted.F(l, d.Thread)
					}
					writeBody(w, body)
				}
				if res.Hidden > 0 {
					fmt.Fprintln(w, tDraftHidden.N(l, res.Hidden, res.Hidden))
				}
				return nil
			})
		},
	})
	cmd.Flags().BoolVar(&asJSON, "json", false, hl(hJSON))
	return cmd
}
