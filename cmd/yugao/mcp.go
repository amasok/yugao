package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/webui"
	"github.com/amasok/yugao/internal/wire"
	"github.com/spf13/cobra"
)

// errWebNotRunning is open_approval_page's words when no cross-repo web runs: it does not
// start one (openspec/changes/archive/2026-12-15-web-anywhere design-open.md 5 章).
var errWebNotRunning = i18n.Errorf(tWebNotRunning)

// mcpOpenPage is open_approval_page's way to the running cross-repo web: its socket's open
// only (the web's process opens the browser, no URL comes back). nil when the settings'
// [web_approval] is not enabled.
func mcpOpenPage(e env.Env) func(ctx context.Context, webPath string) error {
	cfg, err := config.Load(e)
	if err != nil || !cfg.WebApproval.Enabled {
		return nil
	}
	return func(ctx context.Context, webPath string) error {
		err := webui.RequestOpen(ctx, e, webPath)
		if webui.ErrorCode(err) == webui.CodeNotRunning {
			return errWebNotRunning
		}
		return err
	}
}

// mcpCommand is `yugao mcp`: the MCP server on stdio, on the repository of the current
// directory (design.md 6 章).
func mcpCommand(e env.Env) *cobra.Command {
	var toolPrefix string
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Run the MCP server for agents (stdio)",
		Long: `Run the MCP server on stdin and stdout, on the repository of the current directory.
With [mcp] repos in config.toml (owner/name of registered repositories, one by one), its
tools also take repo, to work on those repositories, and list_repos shows them; it then
starts outside a repository too. Adding [mcp] repos needs the server to be restarted.
Its tools do what the CLI does (start_review, get_review, list_threads, get_diff,
add_comment, reply, mark_addressed, request_review, wait_for_review, ...) and return
the same JSON shapes; it writes as agent:mcp:<client name>. Like the CLI, it never
sends anything to GitHub without the user's approval in the TUI.

With --tool-prefix P, every tool's and prompt's name is shown and called as P + name
(e.g. yugao_start_review), and the tool names in descriptions, instructions, errors and
results' guides follow; a name without P is refused as an unknown tool. Use it when a
gateway lists the tools of several servers together (Docker Sandboxes: sbx mcp add
yugao --command <path to yugao> --args "mcp,--tool-prefix,yugao_" ...). Rewrite the
client's per-tool permission rules (deny first) and hooks' matchers for the new names.
The author, the limits and the records keep the names without P.

Register it with the agent's MCP client; it is not meant to be run by hand.`,
		Example: `  claude mcp add yugao -- yugao mcp
  claude mcp add yugao -- yugao mcp --tool-prefix yugao_`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// The prefix is checked before anything is opened (openspec/changes/
			// archive/2026-12-15-mcp-tool-prefix design.md 1 章).
			prefix, err := mcpserver.ParseToolPrefix(toolPrefix)
			if err != nil {
				return err
			}
			dir, err := os.Getwd()
			if err != nil {
				return err
			}
			srv, closeAll, err := prepareMCP(cmd, e, dir, prefix)
			if err != nil {
				return err
			}
			defer closeAll()
			return srv.Run(cmd.Context())
		},
	}
	cmd.Flags().StringVar(&toolPrefix, "tool-prefix", "", "put this before every tool's and prompt's name (a-z, 0-9 and _, at most 16 characters; e.g. yugao_)")
	// The server's lane (#221): --lane, else YUGAO_LANE; one not of its form stops it (2).
	return cli.MarkLane(cmd, cli.LaneEnv)
}

// prepareMCP is the server of `yugao mcp` in dir, with the prefix prefix, ready to run.
// With a prefix, it says the names on standard error first.
func prepareMCP(cmd *cobra.Command, e env.Env, dir string, prefix mcpserver.ToolPrefix) (*mcpserver.Server, func(), error) {
	srv := &mcpserver.Server{Version: versionString(), Lang: cli.Lang(cmd), ToolPrefix: prefix, // (decided once, at the start: design.md 4.2)
		Lane: cli.LaneOf(cmd)} // --lane, else YUGAO_LANE, checked before (#221)
	if n := prefix.Notice(srv.Lang); n != "" {
		fmt.Fprintln(cmd.ErrOrStderr(), n)
	}
	closeAll, err := openMCP(cmd.Context(), e, dir, cmd.ErrOrStderr(), srv)
	if err != nil {
		return nil, nil, err
	}
	srv.OpenPage = mcpOpenPage(e)
	srv.OpenInTUI = mcpOpenInTUI(e)
	srv.Seen = wire.AgentSeen(wire.WithEnv(e))
	return srv, closeAll, nil
}

// openMCP gives srv the repository dir is in and the other repositories the settings'
// [mcp] repos allows (openspec/changes/archive/2026-12-15-mcp-repos design.md 4 章). With none listed, it is
// the server of dir's repository only, as before, and where dir is is not looked at
// apart from that. With some, the server starts outside a repository too (where git says
// dir is in none), without one of its own. The lines for the user go to log.
func openMCP(ctx context.Context, e env.Env, dir string, log io.Writer, srv *mcpserver.Server) (func(), error) {
	opts := []wire.Option{wire.WithEnv(e), sendModeSetting(e)}
	if cfg, err := config.Load(e); err != nil || len(cfg.MCP.Repos) == 0 && cfg.MCPReposRefused == "" {
		s, err := wire.OpenMCP(ctx, dir, opts...)
		if err != nil {
			return nil, err
		}
		setHome(srv, s)
		return func() { s.Close() }, nil
	}
	var home *wire.Services
	if !wire.OutsideRepo(ctx, dir, opts...) {
		s, err := wire.OpenMCP(ctx, dir, opts...)
		if err != nil {
			return nil, err
		}
		home = s
		setHome(srv, s)
	}
	repos := wire.NewMCPRepos(ctx, home, append(opts, wire.WithMCPLog(log))...)
	if home == nil && !repos.Enabled() {
		// Outside a repository with nothing allowed: refused as before.
		repos.Close()
		_, err := wire.OpenMCP(ctx, dir, opts...)
		if err == nil {
			err = errNoRepo
		}
		return nil, err
	}
	srv.Repos = mcpRepoBook{repos}
	return func() {
		repos.Close()
		if home != nil {
			home.Close()
		}
	}, nil
}

// errNoRepo is a server that has neither a repository of its own nor another allowed.
var errNoRepo = errors.New("yugao mcp: not in a repository")

// setHome gives srv the faces of its own repository s.
func setHome(srv *mcpserver.Server, s *wire.Services) {
	srv.Agent, srv.Status, srv.Approval, srv.ApprovalList = s.Agent(), s.Status, s.Approval, s.ApprovalList
	srv.Events = s.Events
}

// mcpRepoBook makes wire.MCPRepos the server's mcpserver.RepoBook.
type mcpRepoBook struct{ m *wire.MCPRepos }

func (b mcpRepoBook) Enabled() bool { return b.m.Enabled() }

func (b mcpRepoBook) Lookup(ctx context.Context, repo string, t mcpserver.Target, write bool) (mcpserver.Face, func(), error) {
	s, release, err := b.m.Lookup(ctx, repo, wire.MCPTarget(t), write)
	if err != nil {
		return mcpserver.Face{}, nil, err
	}
	return mcpserver.Face{Agent: s.Agent(), Status: s.Status, Approval: s.Approval, ApprovalList: s.ApprovalList}, release, nil
}

func (b mcpRepoBook) ReadOnly(ctx context.Context, repo string) (mcpserver.Face, error) {
	st, list, err := b.m.ReadOnly(ctx, repo)
	if err != nil {
		return mcpserver.Face{}, err
	}
	return mcpserver.Face{Status: st, ApprovalList: list}, nil
}

func (b mcpRepoBook) List(ctx context.Context) (readmodel.MCPRepos, error) { return b.m.List(ctx) }

func (b mcpRepoBook) FolderStatus(ctx context.Context) (*app.Status, error) {
	return b.m.FolderStatus(ctx)
}

func (b mcpRepoBook) Events(ctx context.Context, repo string) (*app.Events, error) {
	return b.m.Events(ctx, repo)
}

var _ mcpserver.RepoBook = mcpRepoBook{}
