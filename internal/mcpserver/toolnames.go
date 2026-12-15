package mcpserver

import (
	"context"
	"fmt"
	"regexp"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// The names a client sees with `yugao mcp --tool-prefix P` (openspec/changes/
// mcp-tool-prefix design.md 1・2 章): each tool's and prompt's name with P in front. The
// server works with the names it registered (the inner names) only; publicNames, the
// outermost middleware, is the one place that puts P on and takes it off.

// ToolPrefix is the P of --tool-prefix. The zero value is no prefix: the names are the
// inner names and nothing is put on or taken off.
type ToolPrefix struct{ p string }

// toolPrefixForm is what a prefix may be: a-z, 0-9 and _, 1 to 16 characters.
var toolPrefixForm = regexp.MustCompile(`^[a-z0-9_]{1,16}$`)

// PromptNames are the prompts' inner names.
var PromptNames = []string{askPromptName}

// names are the inner names of every tool and prompt yugao may register (list_repos too).
func names() []string {
	return append(ToolNamesFor(true), PromptNames...)
}

// ParseToolPrefix is the prefix s: "" is none. It refuses s not of the form and s that
// would make one name another's (P + a name is another name, such as draft_ + reply).
func ParseToolPrefix(s string) (ToolPrefix, error) {
	if s == "" {
		return ToolPrefix{}, nil
	}
	if !toolPrefixForm.MatchString(s) {
		return ToolPrefix{}, i18n.Errorf(tBadToolPrefix, termsafe.String(s))
	}
	all := names()
	for _, n := range all {
		if slices.Contains(all, s+n) {
			return ToolPrefix{}, i18n.Errorf(tToolPrefixCollides, s, s, n, s+n)
		}
	}
	return ToolPrefix{p: s}, nil
}

// String is P ("" when none).
func (p ToolPrefix) String() string { return p.p }

// Notice is the line for standard error when the server starts with the prefix, in l:
// "" when there is none.
func (p ToolPrefix) Notice(l i18n.Lang) string {
	if !p.on() {
		return ""
	}
	return tToolPrefixNotice.F(l, p.p)
}

// on reports whether there is a prefix.
func (p ToolPrefix) on() bool { return p.p != "" }

// Public is the name a client sees of the inner name.
func (p ToolPrefix) Public(name string) string { return p.p + name }

// Internal is the inner name of the name a client sent: false when it does not start
// with P, or is P only. With no prefix it is name.
func (p ToolPrefix) Internal(name string) (string, bool) {
	if !p.on() {
		return name, true
	}
	if len(name) <= len(p.p) || name[:len(p.p)] != p.p {
		return "", false
	}
	return name[len(p.p):], true
}

// publicTool keeps what a client sees of the tool t just registered: a copy with the
// public name. t itself, which the SDK hands out, is not changed.
func (s *Server) publicTool(t *mcp.Tool) {
	c := *t
	c.Name = s.ToolPrefix.Public(t.Name)
	s.publicTools[t.Name] = &c
}

// publicPrompt is publicTool's for a prompt.
func (s *Server) publicPrompt(p *mcp.Prompt) {
	c := *p
	c.Name = s.ToolPrefix.Public(p.Name)
	s.publicPrompts[p.Name] = &c
}

// publicNames is the middleware of a server with a prefix: the lists show the public
// names, and a call's or get's name is taken back to the inner name before anything
// else sees it. A name without P, or whose inner name was not registered, is refused as
// the SDK refuses an unknown one, quoting the name as it came. It reads the maps New made
// for this server (a later New makes others).
func (s *Server) publicNames(next mcp.MethodHandler) mcp.MethodHandler {
	prefix, tools, prompts := s.ToolPrefix, s.publicTools, s.publicPrompts
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		switch r := req.(type) {
		case *mcp.CallToolRequest:
			if r.Params == nil {
				return nil, unknownName("unknown tool %q", "")
			}
			name, ok := prefix.Internal(r.Params.Name)
			if _, known := tools[name]; !ok || !known {
				return nil, unknownName("unknown tool %q", r.Params.Name)
			}
			p := *r.Params
			p.Name = name
			r.Params = &p
		case *mcp.GetPromptRequest:
			if r.Params == nil {
				return nil, unknownName("unknown prompt %q", "")
			}
			name, ok := prefix.Internal(r.Params.Name)
			if _, known := prompts[name]; !ok || !known {
				return nil, unknownName("unknown prompt %q", r.Params.Name)
			}
			p := *r.Params
			p.Name = name
			r.Params = &p
		}
		res, err := next(ctx, method, req)
		if err != nil {
			return res, err
		}
		switch r := res.(type) {
		case *mcp.ListToolsResult:
			if r == nil {
				break
			}
			c := *r
			c.Tools = make([]*mcp.Tool, 0, len(r.Tools))
			for _, t := range r.Tools {
				if pub, ok := tools[t.Name]; ok {
					c.Tools = append(c.Tools, pub)
				}
			}
			return &c, nil
		case *mcp.ListPromptsResult:
			if r == nil {
				break
			}
			c := *r
			c.Prompts = make([]*mcp.Prompt, 0, len(r.Prompts))
			for _, p := range r.Prompts {
				if pub, ok := prompts[p.Name]; ok {
					c.Prompts = append(c.Prompts, pub)
				}
			}
			return &c, nil
		}
		return res, nil
	}
}

// unknownName is the SDK's error for an unknown tool or prompt, made terminal-safe.
func unknownName(format, name string) error {
	return safeError(&jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf(format, name)})
}
