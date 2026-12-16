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
	tMoreMessages     = i18n.New("続きがあります: --after %s で読みます", "there is more: read it with --after %s")
	tBodyOmitted      = i18n.New("(本文は省きました: yugao thread show %s で読みます)", "(body left out: read it with yugao thread show %s)")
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
	cmd := &cobra.Command{
		Use:   "agent",
		Short: "Talk with the user in the change's conversation (never sent to GitHub)",
		Long: `The conversation with the user of a change: what the user and the agents say, in the
order said. It is never sent to GitHub. The user reads it in the TUI's agent tab.`,
		Example: `  yugao agent messages --json
  yugao agent say "The limiter fails open; see limiter.go:30" --path limiter.go --line 30`,
	}
	cmd.AddCommand(c.agentMessages(), c.agentSay(), c.agentWait(), c.agentRequests(), c.agentTake(), c.agentFinish())
	return cmd
}

func (c *commands) agentMessages() *cobra.Command {
	var after string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "messages [<change>] [--after <id>] [--json]",
		Short: "Read the conversation with the user",
		Long: `Read the conversation with the user, in the order said. --after <id> reads only what
came after that message (the last one read).

` + changeArgHelp + `

--json prints the same shape as the MCP tool list_messages.`,
		Example: `  yugao agent messages
  yugao agent messages pr:42 --after msg_01J00000000000000000000000 --json`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.run(cmd, func(s *Services) error {
				res, err := s.Query.Messages(cmd.Context(), by, argOr(args), after)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd, res)
				}
				w, l := out(cmd), Lang(cmd)
				if len(res.Messages) == 0 {
					fmt.Fprintln(w, tNoMessages.In(l))
					return nil
				}
				for _, m := range res.Messages {
					where := ""
					if m.Path != "" {
						where = fmt.Sprintf(" %s:%d", m.Path, m.Line)
					}
					fmt.Fprintf(w, "%s %s %s [%s]%s\n", m.ID, m.CreatedAt.Local().Format(time.DateTime), m.Author, m.Kind, where)
					writeBody(w, m.Body.String())
				}
				if res.More {
					fmt.Fprintln(w, tMoreMessages.F(l, res.Messages[len(res.Messages)-1].ID))
				}
				return nil
			})
		},
	}
	cmd.Flags().StringVar(&after, "after", "", "read only what came after this message's id")
	cmd.Flags().BoolVar(&asJSON, "json", false, jsonHelp)
	return cmd
}

func (c *commands) agentSay() *cobra.Command {
	var change, path string
	var line int
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "say <text> [--change <change>] [--path P --line N] [--json]",
		Short: "Say something to the user (never sent to GitHub)",
		Long: `Say something in the conversation with the user (up to 64 KiB). --path and --line point
at a line of the diff (the head's side, a line in a hunk only). The writer is agent:cli.
A change keeps 2,000 messages: past it, the agents' oldest go.

--change names the change (its id, its branch or pr:<number>); without it, the change
of the current branch.

--json prints the same shape as the MCP tool post_message.`,
		Example: `  yugao agent say "I looked at the four points; the limiter is the one that matters"
  yugao agent say "This fails open" --change pr:42 --path limiter.go --line 30 --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return c.run(cmd, func(s *Services) error {
				m, err := s.Review.Say(cmd.Context(), by, app.SayInput{Change: change, Body: args[0], Path: path, Line: line})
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
	}
	cmd.Flags().StringVar(&change, "change", "", "the change (id, branch or pr:<number>)")
	cmd.Flags().StringVar(&path, "path", "", "the file of the line pointed at")
	cmd.Flags().IntVar(&line, "line", 0, "the line pointed at (the head's side, in the diff)")
	cmd.Flags().BoolVar(&asJSON, "json", false, jsonHelp)
	return cmd
}

func (c *commands) draft() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "draft",
		Short: "Read the drafts to GitHub and the agents' proposals",
		Long: `Read the drafts to GitHub not sent and the agents' proposals, with whether the user
accepted them. Only the user accepts, edits or throws a proposal away (the TUI's agent
tab).`,
		Example: `  yugao draft list --json`,
	}
	cmd.AddCommand(c.draftList())
	return cmd
}

func (c *commands) draftList() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list [<change>] [--json]",
		Short: "List the drafts not sent and the agents' proposals, with their states",
		Long: `List the drafts to GitHub not sent: the user's and the agents' proposals (waiting for
the user to accept them, or accepted: an accepted one cannot be rewritten). Only the
drafts of the threads handed over, the conversation and the line drafts are shown; the
others are counted. Accepting and throwing away are the user's.

` + changeArgHelp + `

--json prints the same shape as the MCP tool list_drafts.`,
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
					fmt.Fprintf(w, "%s %s [%s] %s%s\n", d.Thread, d.Kind, state, d.WrittenBy, where)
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
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, jsonHelp)
	return cmd
}
