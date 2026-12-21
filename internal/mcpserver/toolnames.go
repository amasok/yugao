package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// The names a client sees with `yugao mcp --tool-prefix P` (openspec/changes/
// archive/2026-12-15-mcp-tool-prefix design.md 1・2 章): each tool's and prompt's name with P in front. The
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

// allNames are names and the retired tools' (openspec/changes/archive/2026-12-21-mcp-tool-groups design.md
// 3.2): what a prefix may not collide with, and what Text puts the prefix on.
func allNames() []string {
	return append(names(), retiredNames()...)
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
	all := allNames()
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

// textNames are the names Text looks for, the longest first: one match per place, so a
// name that is the end of a longer one (reply of draft_reply) is not taken from it.
var textNames = longestFirst(allNames())

// longestFirst is names sorted by length, the longest first.
func longestFirst(names []string) []string {
	all := slices.Clone(names)
	slices.SortStableFunc(all, func(a, b string) int { return len(b) - len(a) })
	return all
}

// Text is s with each tool's and prompt's name in it written as the client sees it
// (design.md 3.1). A name with _ is a word of its own: no [A-Za-z0-9_] just before or
// after it. A name without _ (reply) is an ordinary word as well, so only the one in
// backquotes (`reply`) is the tool. A name is left as it is after "yugao " (a command),
// after / \ ~ . - " = or before / \ - " = (a path, a quoted value, a field), and inside
// 「」. s is read once from the start: what was put in is not read again, so P is never
// put twice. With no prefix it is s.
func (p ToolPrefix) Text(s string) string {
	if !p.on() {
		return s
	}
	var b strings.Builder
	last, quoted, changed := 0, 0, false
	for i := 0; i < len(s); {
		switch {
		case strings.HasPrefix(s[i:], "「"):
			quoted++
			i += len("「")
			continue
		case strings.HasPrefix(s[i:], "」"):
			quoted = max(quoted-1, 0)
			i += len("」")
			continue
		}
		if quoted == 0 {
			if start, end, ok := nameAt(s, i); ok {
				if !keptName(s, start, end) {
					b.WriteString(s[last:start])
					b.WriteString(p.p)
					last, changed = start, true
				}
				i = end
				continue
			}
		}
		i++
	}
	if !changed {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// nameAt is the name of the names that starts at i of s, as Text reads it: [start, end)
// is the name itself (inside the backquotes of `reply`).
func nameAt(s string, i int) (start, end int, ok bool) {
	if i > 0 && wordByte(s[i-1]) {
		return 0, 0, false
	}
	for _, n := range textNames {
		if !strings.Contains(n, "_") {
			if s[i] == '`' && strings.HasPrefix(s[i+1:], n+"`") {
				return i + 1, i + 1 + len(n), true
			}
			continue
		}
		if strings.HasPrefix(s[i:], n) && (i+len(n) == len(s) || !wordByte(s[i+len(n)])) {
			return i, i + len(n), true
		}
	}
	return 0, 0, false
}

// keptName reports whether the name at [start, end) of s is the user's or the CLI's
// word, not the tool: after "yugao ", or with a path's, a quote's or a field's character
// next to it.
func keptName(s string, start, end int) bool {
	if strings.HasSuffix(s[:start], "yugao ") {
		return true
	}
	if start > 0 && strings.IndexByte(`/\~.-"=`, s[start-1]) >= 0 {
		return true
	}
	return end < len(s) && strings.IndexByte(`/\-"=`, s[end]) >= 0
}

// wordByte reports whether c is [A-Za-z0-9_].
func wordByte(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

// schemaText is the JSON schema v with every "description" string through Text, as
// JSON; v itself when none changes.
func (p ToolPrefix) schemaText(v any) any {
	if !p.on() || v == nil {
		return v
	}
	b, err := json.Marshal(v)
	if err != nil {
		panic("mcpserver: schema: " + err.Error())
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var doc any
	if err := d.Decode(&doc); err != nil {
		panic("mcpserver: schema: " + err.Error())
	}
	changed := false
	var walk func(x any)
	walk = func(x any) {
		switch x := x.(type) {
		case map[string]any:
			for k, y := range x {
				if str, ok := y.(string); ok && k == "description" {
					if t := p.Text(str); t != str {
						x[k] = t
						changed = true
					}
					continue
				}
				walk(y)
			}
		case []any:
			for _, y := range x {
				walk(y)
			}
		}
	}
	walk(doc)
	if !changed {
		return v
	}
	var out bytes.Buffer
	e := json.NewEncoder(&out)
	e.SetEscapeHTML(false)
	if err := e.Encode(doc); err != nil {
		panic("mcpserver: schema: " + err.Error())
	}
	return json.RawMessage(bytes.TrimSuffix(out.Bytes(), []byte("\n")))
}

// publicTool keeps what a client sees of the tool t just registered: a copy with the
// public name, and its description and its input schema's descriptions through Text (there
// is no output schema, mcp-tool-groups design-text.md 3.1). t itself, which the SDK hands
// out, is not changed. It also finds where the guide fields of the tool's result are.
func (s *Server) publicTool(t *mcp.Tool) {
	p := s.ToolPrefix
	c := *t
	c.Name = p.Public(t.Name)
	c.Description = p.Text(t.Description)
	c.InputSchema = p.schemaText(t.InputSchema)
	s.publicTools[t.Name] = &c
	if p.on() {
		s.guides[t.Name] = guidePlan(s.outTypes[t.Name])
	}
}

// publicPrompt is publicTool's for a prompt: its description and its arguments'.
func (s *Server) publicPrompt(pr *mcp.Prompt) {
	p := s.ToolPrefix
	c := *pr
	c.Name = p.Public(pr.Name)
	c.Description = p.Text(pr.Description)
	c.Arguments = nil
	for _, a := range pr.Arguments {
		ca := *a
		ca.Description = p.Text(a.Description)
		c.Arguments = append(c.Arguments, &ca)
	}
	s.publicPrompts[pr.Name] = &c
}

// publicNames is the middleware of a server with a prefix: the lists show the public
// names, and a call's or get's name is taken back to the inner name before anything
// else sees it. A name without P, or whose inner name was not registered, is refused as
// the SDK refuses an unknown one, quoting the name as it came (a retired tool's goes on,
// to be refused by refuseNotListed). It reads the maps New made
// for this server (a later New makes others).
func (s *Server) publicNames(next mcp.MethodHandler) mcp.MethodHandler {
	prefix, tools, prompts, guides := s.ToolPrefix, s.publicTools, s.publicPrompts, s.guides
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		tool, named := "", false
		switch r := req.(type) {
		case *mcp.CallToolRequest:
			if r.Params == nil {
				return nil, unknownName("unknown tool %q", "")
			}
			name, ok := prefix.Internal(r.Params.Name)
			_, known := tools[name]
			// A retired tool's name goes on to refuseNotListed's guide (mcp-tool-groups
			// design.md 3.2).
			_, retired := retiredTools[name]
			if !ok || !known && !retired {
				return nil, unknownName("unknown tool %q", r.Params.Name)
			}
			p := *r.Params
			p.Name = name
			r.Params = &p
			tool, named = name, true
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
			named = true
		}
		res, err := next(ctx, method, req)
		if err != nil {
			if named {
				return res, prefix.textError(err)
			}
			return res, err
		}
		switch r := res.(type) {
		case *mcp.CallToolResult:
			if r == nil {
				break
			}
			if r.IsError {
				for _, c := range r.Content {
					if tc, ok := c.(*mcp.TextContent); ok {
						tc.Text = prefix.Text(tc.Text)
					}
				}
				break
			}
			// A result that cannot be read again is given as it is: the call was done, and
			// an error would make the agent call it again.
			_ = prefix.guideResult(r, guides[tool])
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

// textError is err of a call or a get with its message through Text: a JSON-RPC error
// keeps its code, another is wrapped as wrappedSafe wraps it.
func (p ToolPrefix) textError(err error) error {
	if we, ok := err.(*jsonrpc.Error); ok {
		c := *we
		c.Message = p.Text(c.Message)
		return &c
	}
	return prefixedError{err: err, p: p}
}

// prefixedError is an error whose message is through Text; errors.Is still sees the
// error it wraps.
type prefixedError struct {
	err error
	p   ToolPrefix
}

func (e prefixedError) Error() string { return e.p.Text(e.err.Error()) }
func (e prefixedError) Unwrap() error { return e.err }

// unknownName is the SDK's error for an unknown tool or prompt, made terminal-safe.
func unknownName(format, name string) error {
	return safeError(&jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf(format, name)})
}
