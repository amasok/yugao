package main

import (
	"context"
	"io"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

// The use cases and where each is reached: the CLI's command, the MCP server's tool and
// the TUI's key (Issue #124). The CLI and MCP columns are checked against the real command
// tree and tool list, both ways: a command or a tool that is not in the table fails the
// test, and so does a row naming one that does not exist. The TUI column is written by
// hand (docs/tui.md's key table). A row that lacks any of the three says why.
type parityRow struct {
	useCase string
	cli     string // the command's path below yugao ("review start"); "" none
	mcp     string // the tool's name; "" none
	tui     string // the key and the screen; "" none
	why     string // why one is missing
}

var parity = []parityRow{
	// start_review's pr is MCP only: it reads GitHub with the user's token, which the CLI
	// has not. On the user's own pull request it proposes a link the user approves with L
	// (openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 4 章).
	{useCase: "start a review (pr: another's PR, or a proposed link to one's own PR: MCP only, it needs the token)",
		cli: "review start", mcp: "start_review",
		tui: "N / O (list), enter (planned PR on the cross screen), L (overview: approve a proposed link)"},
	{useCase: "show a change", cli: "review show", mcp: "get_review", tui: "enter (list → overview, its rounds too)"},
	{useCase: "list the changes", cli: "review list", tui: "the list screen",
		why: "MCP: get_status gives the server's repository's changes (totals and changes), so there is no list tool"},
	{useCase: "list threads", cli: "thread list", mcp: "list_threads", tui: "t (overview)"},
	{useCase: "read the diff", cli: "diff", mcp: "get_diff", tui: "d (overview), R (the whole, since the last hand-off, since the last sending)"},
	{useCase: "comment", cli: "thread comment", mcp: "add_comment", tui: "c / C (diff)"},
	{useCase: "reply on a thread", cli: "thread reply", mcp: "reply", tui: "r (thread)"},
	{useCase: "mark a thread addressed", cli: "thread addressed", mcp: "mark_addressed",
		why: "TUI: marking addressed is the agent's; the user resolves with x (thread)"},
	{useCase: "hand the change back to the user", cli: "review request", mcp: "request_review",
		why: "TUI: the agent hands back; the user hands over with s (overview), its other side"},
	{useCase: "wait for the agent's turn", cli: "review wait", mcp: "wait_for_review",
		why: "TUI: the user does not wait; the TUI shows other processes' writes by watching data_version"},
	// What becomes of GitHub's stack is proposed with it (--stack / stack; stack-add-one
	// design-agent.md): the user has the row itself.
	{useCase: "change the title and description, or propose the stack (after the PR is made: propose a rewrite, --discard / discard to take it away)",
		cli: "review describe", mcp: "update_description",
		tui: "e (PR confirmation screen), E → e / x (overview: the rewrite's screen), space on the row of the stack (S)"},
	// A thread's plan (--plan-file / plan) is put the same way; only the user accepts, edits
	// or throws it away, with a / e / x on the agent tab (review-layout design-thread.md 4 章).
	// On a thread about the title or the body it is a rewrite of them (--new-title,
	// --new-body-file, --base / new_title, new_body, base; body-threads design.md 5 章), with
	// the same a / e / x on the title and body's screen and the agent tab.
	{useCase: "draft a reply to GitHub, or put a plan (on the title and body: a rewrite of them) for the thread", cli: "thread draft-reply",
		mcp: "draft_reply", tui: "e (response screen), W (diff, others' PRs)"},
	{useCase: "propose reviewers", cli: "review reviewers", mcp: "propose_reviewers", tui: "+ (confirmation screen)"},
	{useCase: "propose the kind and the way of sending of another person's PR's review (--discard / discard to take it away)",
		cli: "review propose", mcp: "propose_review",
		why: "TUI: only an agent proposes (OpProposeReview); the user picks with v / p on the review's confirmation screen (S), where the proposal is marked (#168)"},
	{useCase: "the state of the changes, and the agents watching (--watchers / watchers: true; agent-watch design-status.md 10 章)", cli: "status", mcp: "get_status",
		tui: "the cross screen and the list; the agent tab's line under its title and the dashboard's top line (見張り中, 見張り:)"},
	{useCase: "what an approval would send", cli: "approval show", mcp: "get_approval", tui: "P / S / M / E (overview: the confirmation screens)"},
	{useCase: "list the approvals waiting", cli: "approval list", mcp: "list_approvals", tui: "the cross screen's ● / ⏸ / ✗ / ✎ rows and the list"},
	{useCase: "group approvals with the reason an agent asks for them (#213)", cli: "approval group", mcp: "group_approvals",
		why: "TUI: making a group is the agents'; the user reads it, excludes items, discards it and approves it (the dashboard's 4)"},
	{useCase: "read the stores' events with a cursor", cli: "events", mcp: "list_events", tui: "none: the dashboard's approvals and the agent tab show the same (#197 design.md 5 章)"},
	{useCase: "have a running TUI open a change or a PR", cli: "tui open", mcp: "open_in_tui",
		why: "TUI: it is what is opened (ctrl+o goes to a place kept; openspec/changes/archive/2026-12-18-tui-open/ design-tui.md 6 章)"},
	{useCase: "close a running TUI with nothing being written in it (#308)", cli: "tui quit", tui: "q",
		why: "MCP: starting the TUI again is a launcher's, not an agent's (openspec/changes/archive/2026-12-24-tui-quit/ design.md 6 章)"},
	{useCase: "what is to be stacked again and the commands (read only, #368)", cli: "review restack",
		tui: "b (overview, diff, dashboard: the screen of stacking again)",
		why: "MCP: get_review's stack.restack has why, the layers, what each goes on and the lower head before (the show a change row); the commands' text is the CLI's (openspec/changes/archive/2026-12-25-stacked-prs design-tui.md 7 章)"},
	{useCase: "change the base of a change before its pull request (#368)", cli: "review base", mcp: "set_base",
		tui: "b (overview, dashboard: a change of your own before its PR)"},
	{useCase: "set or clear a change's references (key=value, #216)", cli: "review refs", mcp: "set_change_refs",
		tui: "R (overview: the references' band)"},
	{useCase: "open an approval's screen in the browser", cli: "web open",
		why: "MCP: open_in_tui with web: true (the tui open row; openspec/changes/archive/2026-12-21-mcp-tool-groups design-text.md 1 章); TUI: it shows the confirmation screens itself (P / S / M / E); the browser's screen is the cross-repo yugao web's (openspec/changes/archive/2026-12-15-web-anywhere design-open.md)"},
	{useCase: "list the openspec changes the review names", cli: "openspec list", tui: "4 (review screen: openspec tab)",
		why: "MCP: get_openspec without name is the list (the row below)"},
	{useCase: "read an openspec change or one of its files (MCP: without name, the list)", cli: "openspec show", mcp: "get_openspec",
		tui: "4 → enter (review screen: openspec tab)"},
	{useCase: "list the pull request's artifacts as last synced (#387; an agent: its user's own and those handed to it)", cli: "artifact list", mcp: "list_artifacts",
		tui: "a (overview)"},
	{useCase: "read one artifact of the pull request with its body, or one proposal (#387)", cli: "artifact show", mcp: "get_artifact",
		tui: "a → enter (overview: the artifacts' list)"},
	{useCase: "propose an artifact to put on one's own pull request, or withdraw the proposal (#387; nothing is sent before the user approves)",
		cli: "artifact propose", mcp: "propose_artifact", tui: "a → c / e / x (overview: the artifacts' list)"},
	// A thread's talk alone: CLI --thread, MCP thread (openspec/changes/archive/2026-12-22-review-layout
	// design-thread.md 5 章); the TUI shows it in the thread's flow.
	{useCase: "read the conversation with the agent, or one thread's (and wait for the user's message: CLI --wait, MCP wait_sec)", cli: "agent messages", mcp: "list_messages",
		tui: "5 (review screen: agent tab), A (diff: the conversation beside it); waiting for the user is the agents' (openspec/changes/archive/2026-12-22-agent-watch design-wait.md 2 章)"},
	// A question only thread (question: true, openspec/changes/chrome-ask design.md 3 章) is
	// listed, read and answered with the rows of any thread; only the user starts one, in the
	// browser (the TUI has no key for it yet).
	{useCase: "say something in the conversation, or on a thread (CLI --thread, MCP thread)", cli: "agent say", mcp: "post_message",
		tui: "i (agent tab, or the diff's conversation: pointing at the line), r / i (a thread)"},
	{useCase: "read the drafts and the agents' proposals", cli: "draft list", mcp: "list_drafts",
		tui: "5 (agent tab: the proposals, a / e / x accept, edit, discard), c (overview: the title and body, the rewrites of them)"},
	{useCase: "wait for what the user asked the agents (of a change, of a lane)", cli: "agent wait", mcp: "wait_for_request",
		why: "TUI: the user asks (@; a lane TUI puts its lane on a change with none); waiting for it, narrowed by the change (CLI <change>, MCP change) and the lane (CLI --lane, MCP lane), is the agents' (openspec/changes/archive/2026-12-17-tui-redesign design-agent.md 3.1, openspec/changes/archive/2026-12-22-agent-watch design-wait.md 3 章)"},
	{useCase: "list what the user asked the agents", cli: "agent requests",
		why: "MCP: wait_for_request lists those waiting, take_request and finish_request answer the one moved; TUI: the dashboard's 4 (stage 10)"},
	{useCase: "take a request the user queued", cli: "agent take", mcp: "take_request",
		why: "TUI: taking a request is the agents'; the user asks (@) and cancels (c)"},
	{useCase: "finish a request the agent took, or release it back to the queue", cli: "agent finish", mcp: "finish_request",
		why: "TUI: finishing and releasing a request (CLI --result release, MCP result release) is the agents'; the user accepts what it made (a) and sees a released one (design-wait.md 4.2)"},
	{useCase: "pull in GitHub's reviews", mcp: "sync_reviews", tui: "g (overview)",
		why: "CLI: agent:cli does not read GitHub to sync (openspec/changes/archive/2026-12-06-review-others)"},
	// MCP lists only the repositories the user allowed ([mcp] repos), by owner/name, and
	// only when there are some (openspec/changes/archive/2026-12-15-mcp-repos design-mcp.md 2.1): the rest of
	// the registration is not shown to agents (ADR 0111, 0115).
	{useCase: "list the global registration (MCP: the repositories allowed only)", cli: "repos list", mcp: "list_repos", tui: "the cross screen"},
	{useCase: "search an owner's repositories", cli: "repos search", tui: "a (cross screen, GitHub tab)",
		why: "MCP: searching with the user's token would widen what an agent in a sandbox reads (design-cli.md 1.1)"},
	{useCase: "register repositories", cli: "repos add", tui: "a (cross screen)",
		why: "MCP: only the user registers (design-cli.md 1.1)"},
	{useCase: "take a repository out of the registration", cli: "repos remove", tui: "x (cross screen)",
		why: "MCP: only the user changes the registration (design-cli.md 1.1)"},
	{useCase: "set where the planned worktrees are", cli: "repos set-worktrees", tui: "p / P (cross screen)",
		why: "MCP: only the user changes the registration (design-cli.md 1.1); the places of the worktrees (several for a bare repository) are written by the TUI and the CLI only, never by MCP, whose guard trusts them (openspec/changes/archive/2026-12-15-mcp-repos-bare design.md 2 章)"},
	{useCase: "fetch a repository with ghq get", cli: "repos get", tui: "enter on a row not on this computer (cross screen)",
		why: "MCP: only the user fetches (design-cli.md 1.1)"},
	{useCase: "migrate the stores of an older yugao", cli: "repos migrate", tui: "enter → y on a row of an older store, or on opening with [store] migrate = \"auto\" (cross screen)",
		why: "MCP: only the user migrates a store, on a terminal or by the settings an agent cannot write (openspec/changes/archive/2026-12-25-store-auto-migrate design.md 5.2)"},
	{useCase: "ask an agent about a change", cli: "review ask", tui: "A (overview, diff, thread)",
		why: "MCP: the MCP client is the agent itself; the CLI only prints the text to pass to one"},
	// Not a row: the unread words and the wait for the agent's answer (#246, ✉N ⏳ and the
	// agent tab marking it read) are a mark of what a person read, shown in the TUI only.
	// status --json and get_status leave it out (openspec/changes/archive/2026-12-22-agent-watch
	// design-status.md 11.5), and every row needs the CLI or MCP.
}

// entryOnly are the commands that are not a use case of the table: they start an entry
// point or tell about the binary.
var entryOnly = map[string]string{
	"tui":     "opens the TUI itself",
	"mcp":     "runs the MCP server itself",
	"web":     "approves in the browser: only the user approves, never the CLI or MCP (ADR 0100)",
	"version": "prints the binary's version",
	// openspec/changes/chrome-ask design-bridge.md 3・4 章: what Chrome runs outside every
	// sandbox is decided by the user on a terminal, never by an agent.
	"chrome install":   "makes Chrome run yugao: only the user, on a terminal (ADR 0120)",
	"chrome uninstall": "takes that away: only the user, on a terminal (ADR 0120)",
	"chrome host":      "is run by Chrome for the extension: the entry point itself (hidden)",
}

// cliCommands are the paths of the root's runnable commands, without cobra's own help
// and completion.
func cliCommands(root *cobra.Command) []string {
	var out []string
	var walk func(c *cobra.Command, path string)
	walk = func(c *cobra.Command, path string) {
		for _, sub := range c.Commands() {
			if sub.Name() == "help" || sub.Name() == "completion" {
				continue
			}
			p := strings.TrimSpace(path + " " + sub.Name())
			if sub.Runnable() {
				out = append(out, p)
			}
			walk(sub, p)
		}
	}
	walk(root, "")
	return out
}

// reposOn is a RepoBook of a server whose [mcp] repos is not empty: its tools are all
// listed (list_repos too).
type reposOn struct{ mcpserver.RepoBook }

func (reposOn) Enabled() bool { return true }

// mcpTools are the names of the tools the MCP server lists, [mcp] repos not empty, with
// --tools all: the table's MCP column is what all lists (openspec/changes/archive/2026-12-21-mcp-tool-groups
// design.md 6 章; the default lists fewer, and every tool can be listed by the settings).
func mcpTools(t *testing.T) []string {
	t.Helper()
	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	all, err := mcpserver.ParseToolSet([]string{"all"}, mcpserver.ToolPrefix{})
	if err != nil {
		t.Fatal(err)
	}
	ss, err := (&mcpserver.Server{Repos: reposOn{}, Tools: all}).New().Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "parity", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, tool := range res.Tools {
		out = append(out, tool.Name)
	}
	return out
}

// parityProblems compares the table with the real commands and tools.
func parityProblems(rows []parityRow, entry map[string]string, commands, tools []string) []string {
	var probs []string
	inTable := map[string]string{}
	inTableTool := map[string]string{}
	for _, r := range rows {
		if (r.cli == "" || r.mcp == "" || r.tui == "") != (r.why != "") {
			probs = append(probs, "row "+r.useCase+": why must be given exactly when the CLI, MCP or TUI is missing")
		}
		if r.cli == "" && r.mcp == "" {
			probs = append(probs, "row "+r.useCase+": neither the CLI nor MCP")
		}
		if r.cli != "" {
			if prev, ok := inTable[r.cli]; ok {
				probs = append(probs, "command "+r.cli+" in two rows: "+prev+", "+r.useCase)
			}
			inTable[r.cli] = r.useCase
		}
		if r.mcp != "" {
			if prev, ok := inTableTool[r.mcp]; ok {
				probs = append(probs, "tool "+r.mcp+" in two rows: "+prev+", "+r.useCase)
			}
			inTableTool[r.mcp] = r.useCase
		}
	}
	for c, why := range entry {
		if why == "" {
			probs = append(probs, "entry-only command "+c+" without a reason")
		}
		if _, ok := inTable[c]; ok {
			probs = append(probs, "command "+c+" both in a row and entry-only")
		}
	}
	for _, c := range commands {
		if _, ok := inTable[c]; !ok && entry[c] == "" {
			probs = append(probs, "command "+c+" is not in the parity table (add a row, with its MCP tool and TUI key or why not)")
		}
	}
	for c := range inTable {
		if !slices.Contains(commands, c) {
			probs = append(probs, "the table's command "+c+" does not exist")
		}
	}
	for c := range entry {
		if !slices.Contains(commands, c) {
			probs = append(probs, "the entry-only command "+c+" does not exist")
		}
	}
	for _, tool := range tools {
		if _, ok := inTableTool[tool]; !ok {
			probs = append(probs, "tool "+tool+" is not in the parity table (add a row, with its CLI command and TUI key or why not)")
		}
	}
	for tool := range inTableTool {
		if !slices.Contains(tools, tool) {
			probs = append(probs, "the table's tool "+tool+" does not exist")
		}
	}
	sort.Strings(probs)
	return probs
}

func TestParityTable(t *testing.T) {
	root := newRoot(io.Discard, io.Discard)
	commands, tools := cliCommands(root), mcpTools(t)
	if len(commands) < 10 || len(tools) < 10 {
		t.Fatalf("too few to compare: commands %v, tools %v", commands, tools)
	}
	for _, p := range parityProblems(parity, entryOnly, commands, tools) {
		t.Error(p)
	}
}

// The comparison fails on a command or a tool the table lacks, on a row naming one that
// does not exist, and on a row missing an entry point without saying why.
func TestParityProblemsCatches(t *testing.T) {
	rows := []parityRow{
		{useCase: "a", cli: "x", mcp: "x_tool", tui: "k"},
		{useCase: "b", cli: "y", mcp: "", tui: "k", why: "because"},
	}
	entry := map[string]string{"version": "v"}
	if got := parityProblems(rows, entry, []string{"x", "y", "version"}, []string{"x_tool"}); len(got) != 0 {
		t.Fatalf("a matching table: %v", got)
	}
	for name, tc := range map[string]struct {
		rows     []parityRow
		commands []string
		tools    []string
	}{
		"new command":      {rows, []string{"x", "y", "version", "z"}, []string{"x_tool"}},
		"new tool":         {rows, []string{"x", "y", "version"}, []string{"x_tool", "z_tool"}},
		"gone command":     {rows, []string{"x", "version"}, []string{"x_tool"}},
		"gone tool":        {rows, []string{"x", "y", "version"}, nil},
		"gone entry-only":  {rows, []string{"x", "y"}, []string{"x_tool"}},
		"missing, no why":  {append(slices.Clone(rows), parityRow{useCase: "c", cli: "w"}), []string{"x", "y", "version", "w"}, []string{"x_tool"}},
		"all three, a why": {append(slices.Clone(rows), parityRow{useCase: "c", cli: "w", mcp: "w_tool", tui: "k", why: "?"}), []string{"x", "y", "version", "w"}, []string{"x_tool", "w_tool"}},
		"two rows":         {append(slices.Clone(rows), parityRow{useCase: "c", cli: "x", tui: "k", why: "w"}), []string{"x", "y", "version"}, []string{"x_tool"}},
	} {
		if got := parityProblems(tc.rows, entry, tc.commands, tc.tools); len(got) == 0 {
			t.Errorf("%s: no problem found", name)
		}
	}
}
