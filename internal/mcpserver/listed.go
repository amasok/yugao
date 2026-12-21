package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/i18n"
)

// The tools a server does not list (openspec/changes/archive/2026-12-21-mcp-tool-groups design.md 3 章):
// registered, then taken out of tools/list, and refused by name when called. A retired
// tool is refused with the way to its replacement.

// retiredTool is what is said of a tool yugao no longer has: call, when it is called (a
// tool error; it takes the name as the client called it, %[1]s), and start, when --tools
// or [mcp] tools names it (yugao mcp does not start).
type retiredTool struct {
	call, start i18n.Text
}

// retiredTools are the tools yugao no longer has, by inner name (design.md 3.2). Only read
// after the package is set up.
var retiredTools = map[string]retiredTool{
	// open_approval_page was merged into open_in_tui's web: true (design-text.md 1 章).
	"open_approval_page": {call: tOpenPageRetiredCall, start: tOpenPageRetiredStart},
}

var (
	tOpenPageRetiredCall = i18n.New("%[1]s は open_in_tui にまとめました。web: true と target (<owner/name>:<change>) で呼んでください。",
		"%[1]s was merged into open_in_tui: call it with web: true and target (<owner/name>:<change>).")
	tOpenPageRetiredStart = i18n.New("open_approval_page は open_in_tui にまとめました (web: true)",
		"open_approval_page was merged into open_in_tui (web: true)")
)

// retiredNames are the names of retiredTools.
func retiredNames() []string {
	var out []string
	for n := range retiredTools {
		out = append(out, n)
	}
	return out
}

// refuseNotListed is the middleware that answers a call of a tool registered but not
// listed, or retired, with a tool error (design.md 3.1・3.2): the handler is not called,
// so nothing is read or written, and no write, wait or seen time is counted. The tool's
// name is written as the client sees it; publicNames puts the other names of the text
// through Text. Another name goes on as before (the SDK's unknown tool). It reads the map
// New made for this server.
func (s *Server) refuseNotListed(next mcp.MethodHandler) mcp.MethodHandler {
	notListed, prefix, l := s.notListed, s.ToolPrefix, s.Lang
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		r, ok := req.(*mcp.CallToolRequest)
		if !ok || r.Params == nil {
			return next(ctx, method, req)
		}
		name := r.Params.Name
		if rt, ok := retiredTools[name]; ok {
			// The other names in it are put through Text by publicNames.
			return refusal(rt.call.F(l, prefix.Public(name))), nil
		}
		if group, ok := notListed[name]; ok {
			return refusal(tToolNotListed.F(l, prefix.Public(name), group)), nil
		}
		return next(ctx, method, req)
	}
}

// refusal is a tool error of text.
func refusal(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}
