package mcpserver

import (
	"context"
	"strconv"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/domain/actor"
)

// toolKind is what a tool does, said once as it is added (addTool, addRepoTool): what the
// client is told of it (its annotations), whether a call takes one of the hour's writes,
// and whether its repository is opened to write come from it (#330). The zero value is no
// kind: adding a tool without one panics.
type toolKind int

const (
	// reads reads the store and git.
	reads toolKind = iota + 1
	// readsGitHub reads, and may ask GitHub too.
	readsGitHub
	// syncs reads GitHub into the store (sync_reviews): the repository is opened to write,
	// but the agent changes nothing itself, so it is told as a read and not counted (the
	// reads of GitHub have a limit of their own, app.Sync).
	syncs
	// shows gives the user's screen a place to open (open_in_tui): nothing is written, but
	// it is no read either.
	shows
	// writes writes to the store as the agent.
	writes
)

// kindRule is what follows from a tool's kind.
type kindRule struct {
	counted     bool // a call takes one of the hour's writes first
	opensWrite  bool // the repository is opened to write (its store made when there is none)
	annotations mcp.ToolAnnotations
}

// rule is what follows from k; a k that is no kind panics (as the tool is added).
func (k toolKind) rule() kindRule {
	switch k {
	case reads:
		return kindRule{annotations: mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(false)}}
	case readsGitHub:
		return kindRule{annotations: mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(true)}}
	case syncs:
		return kindRule{opensWrite: true, annotations: mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(true)}}
	case shows:
		return kindRule{annotations: mcp.ToolAnnotations{DestructiveHint: new(false), IdempotentHint: true, OpenWorldHint: new(false)}}
	case writes:
		return kindRule{counted: true, opensWrite: true,
			annotations: mcp.ToolAnnotations{DestructiveHint: new(false), OpenWorldHint: new(false)}}
	}
	panic("mcpserver: no such kind of tool: " + strconv.Itoa(int(k)))
}

// repoInput is the input of a tool that works in a repository: it embeds RepoArg.
type repoInput interface{ repoName() string }

func (a RepoArg) repoName() string { return a.Repo }

// repoCall is one call of a tool, its input checked: the branch it is for, and what it does in
// the repository once addRepoTool has opened it.
type repoCall[Out any] struct {
	at  Target
	run func(f Face) (Out, error)
	// leave, when set, gives back the place the call took before the repository was opened
	// (Server.busy); it is called after the call, and when the repository does not open.
	leave func()
}

// inRepo is the call that does run in the repository opened for t.
func inRepo[Out any](t Target, run func(f Face) (Out, error)) (repoCall[Out], error) {
	return repoCall[Out]{at: t, run: run}, nil
}

// repoHandler is the work of a tool in a repository: it checks its input (and takes its
// place among the waits) before anything is opened, and gives the rest as a call.
type repoHandler[In repoInput, Out any] func(ctx context.Context, by actor.Actor, in In) (repoCall[Out], error)

// addRepoTool adds a tool that works in the repository its input names (or the server's
// own), opened as its kind says (Server.face).
func addRepoTool[In repoInput, Out any](s *Server, srv *mcp.Server, t *mcp.Tool, kind toolKind, h repoHandler[In, Out]) {
	write := kind.rule().opensWrite
	registerTool(s, srv, t, kind, func(ctx context.Context, by actor.Actor, in In) (Out, error) {
		var none Out
		c, err := h(ctx, by, in)
		if err != nil {
			return none, err
		}
		if c.leave != nil {
			defer c.leave()
		}
		f, release, err := s.face(ctx, in.repoName(), c.at, write)
		if err != nil {
			return none, err
		}
		defer release()
		return c.run(f)
	})
}

// addTool adds a tool that opens no repository by itself: it reads through a reader of its
// own (Server.readFace, Server.events) or none. One of a kind that opens to write is
// addRepoTool's.
func addTool[In, Out any](s *Server, srv *mcp.Server, t *mcp.Tool, kind toolKind, h handler[In, Out]) {
	if kind.rule().opensWrite {
		panic("mcpserver: " + t.Name + " opens its repository to write: add it with addRepoTool")
	}
	registerTool(s, srv, t, kind, h)
}
