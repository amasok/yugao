package mcpserver

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
)

type kindIn struct {
	RepoArg
}

// kindBook is a RepoBook that tells how it was asked to open a repository.
type kindBook struct {
	RepoBook
	did *[]string
	err error
}

func (kindBook) Enabled() bool { return true }

func (b kindBook) Lookup(_ context.Context, repo string, _ Target, write bool) (Face, func(), error) {
	how := "open " + repo + " to read"
	if write {
		how = "open " + repo + " to write"
	}
	*b.did = append(*b.did, how)
	if b.err != nil {
		return Face{}, nil, b.err
	}
	return Face{Agent: app.Agent{Review: &app.Review{}, Query: &app.Query{}, Sync: &app.Sync{}}},
		func() { *b.did = append(*b.did, "release") }, nil
}

// What a tool's kind says is all there is: its annotations, whether a call is counted, how
// the repository is opened, and what the tool is given of it. The place the call took is
// taken before the repository is opened and given back after it, opened or not.
func TestRepoToolFollowsItsKind(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		kind            toolKind
		readOnly, world bool
		counted, write  bool
		openErr         error
	}{
		"reads":            {kind: reads, readOnly: true},
		"reads GitHub":     {kind: readsGitHub, readOnly: true, world: true},
		"syncs":            {kind: syncs, readOnly: true, world: true, write: true},
		"shows":            {kind: shows},
		"writes":           {kind: writes, counted: true, write: true},
		"does not open":    {kind: reads, readOnly: true, openErr: errors.New("no")},
		"write, not found": {kind: writes, counted: true, write: true, openErr: errors.New("no")},
	} {
		var did []string
		s := &Server{Version: "test", Repos: kindBook{did: &did, err: tc.openErr}}
		srv := s.New()
		tool := &mcp.Tool{Name: "probe", Description: "probes"}
		addRepoTool(s, srv, tool, tc.kind, func(context.Context, actor.Actor, kindIn) (repoCall[langTestOut], error) {
			did = append(did, "take")
			return repoCall[langTestOut]{leave: func() { did = append(did, "leave") }, run: func(f Face) (langTestOut, error) {
				did = append(did, "run")
				if f.Agent.Query == nil || (f.Agent.Review != nil) != tc.write || (f.Agent.Sync != nil) != tc.write {
					t.Errorf("%s: given %+v", name, f.Agent)
				}
				return langTestOut{OK: true}, nil
			}}, nil
		})
		a := tool.Annotations
		if a.ReadOnlyHint != tc.readOnly || *a.OpenWorldHint != tc.world || a.IdempotentHint != (tc.kind == shows) ||
			!tc.readOnly && (a.DestructiveHint == nil || *a.DestructiveHint) {
			t.Errorf("%s: annotations %+v", name, a)
		}
		ctx := context.Background()
		st, ct := mcp.NewInMemoryTransports()
		ss, err := srv.Connect(ctx, st, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ss.Close() })
		cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, nil).Connect(ctx, ct, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { cs.Close() })
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "probe", Arguments: map[string]any{"repo": "acme/api"}})
		if err != nil {
			t.Fatal(err)
		}
		open := "open acme/api to read"
		if tc.write {
			open = "open acme/api to write"
		}
		want := []string{"take", open, "run", "release", "leave"}
		if tc.openErr != nil {
			want = []string{"take", open, "leave"}
		}
		if res.IsError != (tc.openErr != nil) || !slices.Equal(did, want) {
			t.Errorf("%s: did %q (error %v), want %q", name, did, res.IsError, want)
		}
		if n := len(s.writes.calls); (n == 1) != tc.counted || n > 1 {
			t.Errorf("%s: %d writes counted", name, n)
		}
	}
}

// A tool whose kind is left out, that says its annotations itself, or that writes without
// opening a repository stops the server as it is made (and so every test of it).
func TestToolsAddedWrongPanic(t *testing.T) {
	t.Parallel()
	none := func(context.Context, actor.Actor, kindIn) (langTestOut, error) { return langTestOut{}, nil }
	inRepoNone := func(context.Context, actor.Actor, kindIn) (repoCall[langTestOut], error) {
		return repoCall[langTestOut]{}, nil
	}
	for name, add := range map[string]func(*Server, *mcp.Server){
		"no kind": func(s *Server, srv *mcp.Server) { addTool(s, srv, &mcp.Tool{Name: "x"}, 0, none) },
		"no kind, in a repository": func(s *Server, srv *mcp.Server) {
			addRepoTool(s, srv, &mcp.Tool{Name: "x"}, 0, inRepoNone)
		},
		"annotations of its own": func(s *Server, srv *mcp.Server) {
			addRepoTool(s, srv, &mcp.Tool{Name: "x", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, writes, inRepoNone)
		},
		"writes, opening nothing": func(s *Server, srv *mcp.Server) { addTool(s, srv, &mcp.Tool{Name: "x"}, writes, none) },
		"syncs, opening nothing":  func(s *Server, srv *mcp.Server) { addTool(s, srv, &mcp.Tool{Name: "x"}, syncs, none) },
	} {
		s := &Server{Version: "test"}
		srv := s.New()
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: added", name)
				}
			}()
			add(s, srv)
		}()
	}
}
