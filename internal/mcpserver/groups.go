package mcpserver

import (
	"slices"
	"strings"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// The groups of the tools (openspec/changes/mcp-tool-groups design.md 1・2 章): which
// tools the server lists. A group is no guard (design.md 2.6): it only makes the list
// short. Every tool is registered; the ones not listed are taken out of tools/list and
// refused when called (listed.go).

// toolGroup is a group's name and its tools' inner names.
type toolGroup struct {
	name  string
	tools []string
}

// toolGroups are the groups, in their order (design.md 1.1): every tool registered is in
// exactly one (groups_test.go). Their names are [a-z]+, in no language.
var toolGroups = []toolGroup{
	{"core", []string{"start_review", "get_review", "get_diff", "list_threads", "add_comment", "reply",
		"mark_addressed", "request_review", "wait_for_review", "update_description", "sync_reviews",
		"set_change_refs", "list_repos"}},
	{"review", []string{"propose_review", "propose_reviewers", "list_drafts", "draft_reply"}},
	{"approval", []string{"list_approvals", "get_approval", "group_approvals", "open_in_tui", "open_approval_page"}},
	{"request", []string{"wait_for_request", "take_request", "finish_request"}},
	{"conversation", []string{"post_message", "list_messages"}},
	{"watch", []string{"list_events", "get_status"}},
	{"openspec", []string{"get_openspec"}},
}

// groupOrder are the groups' names, in order.
var groupOrder = func() []string {
	var out []string
	for _, g := range toolGroups {
		out = append(out, g.name)
	}
	return out
}()

// DefaultGroups are the groups listed when neither --tools nor [mcp] tools says
// (design.md 0 章): watch and openspec are not.
var DefaultGroups = []string{"core", "review", "approval", "request", "conversation"}

// maxToolNames is the most names --tools and [mcp] tools may hold (design.md 2.4).
const maxToolNames = 32

// maxQuotedName is the most characters of a name not known that its error quotes.
const maxQuotedName = 64

// The words of --tools that are no group or tool.
const (
	toolsAll     = "all"
	toolsDefault = "default"
)

// ToolSet are the tools the server lists. nil is every tool (the tests' &Server{} as
// before); cmd/yugao always gives the one ParseToolSet made.
type ToolSet struct {
	tools map[string]bool
}

// groupTools is the tools of the group name (nil when there is none).
func groupTools(name string) []string {
	for _, g := range toolGroups {
		if g.name == name {
			return g.tools
		}
	}
	return nil
}

// GroupOf is the group the tool (an inner name) is in.
func GroupOf(tool string) (string, bool) {
	for _, g := range toolGroups {
		if slices.Contains(g.tools, tool) {
			return g.name, true
		}
	}
	return "", false
}

// AllTools is every tool, list_repos too.
func AllTools() *ToolSet {
	t := &ToolSet{tools: map[string]bool{}}
	for _, g := range toolGroups {
		t.addGroup(g.name)
	}
	return t
}

// defaultTools is the tools of DefaultGroups.
func defaultTools() *ToolSet {
	t := &ToolSet{tools: map[string]bool{}}
	for _, g := range DefaultGroups {
		t.addGroup(g)
	}
	return t
}

func (t *ToolSet) addGroup(name string) {
	for _, n := range groupTools(name) {
		t.tools[n] = true
	}
}

// Has reports whether the tool (an inner name) is listed: nil has every tool.
func (t *ToolSet) Has(tool string) bool {
	return t == nil || t.tools[tool]
}

// Names are what the set holds, as the line of the start says them (design.md 2.7): the
// groups it holds whole, in their order, then the other tools, in the order they are
// added. list_repos, listed by any group when [mcp] repos is set, does not count in
// whether core is whole.
func (t *ToolSet) Names() []string {
	if t == nil {
		return slices.Clone(groupOrder)
	}
	var out []string
	whole := map[string]bool{}
	for _, g := range toolGroups {
		all := true
		for _, n := range g.tools {
			if n != "list_repos" && !t.tools[n] {
				all = false
				break
			}
		}
		if all {
			out = append(out, g.name)
			whole[g.name] = true
		}
	}
	for _, n := range ToolNamesFor(true) {
		if g, _ := GroupOf(n); t.tools[n] && !whole[g] {
			out = append(out, n)
		}
	}
	return out
}

// Listed are the inner names of the tools a server lists with this set, in the order they
// are added: list_repos when reposOn, whatever the set (design.md 1.2).
func (t *ToolSet) Listed(reposOn bool) []string {
	var out []string
	for _, n := range ToolNamesFor(reposOn) {
		if t.Has(n) || n == "list_repos" {
			out = append(out, n)
		}
	}
	return out
}

// IsDefault reports whether the set lists what the default does (list_repos aside).
func (t *ToolSet) IsDefault() bool {
	d := defaultTools()
	for _, n := range ToolNamesFor(true) {
		if n != "list_repos" && t.Has(n) != d.Has(n) {
			return false
		}
	}
	return true
}

// Notice is the line for standard error when the set is not the default (design.md
// 2.7), in l: "" when it is.
func (t *ToolSet) Notice(l i18n.Lang, reposOn bool) string {
	if t.IsDefault() {
		return ""
	}
	return tToolsNotice.F(l, strings.Join(t.Names(), ", "), len(t.Listed(reposOn)))
}

// ParseToolSet is the set values say (--tools, or [mcp] tools; design.md 2.1-2.4): each
// value is names split at ",", with the spaces around them dropped. A name is a group's,
// a tool's inner name, all or default; the set is the union. It refuses a name it does
// not know, a tool's name with the prefix on it, a retired tool's name, no name at all
// (ErrToolsEmpty) and more than maxToolNames names. The names quoted go through termsafe.
func ParseToolSet(values []string, prefix ToolPrefix) (*ToolSet, error) {
	var names []string
	for _, v := range values {
		for _, n := range strings.Split(v, ",") {
			if n = strings.TrimSpace(n); n != "" {
				names = append(names, n)
			}
			if len(names) > maxToolNames {
				return nil, errTooManyToolNames
			}
		}
	}
	if len(names) == 0 {
		return nil, ErrToolsEmpty
	}
	known := ToolNamesFor(true)
	t := &ToolSet{tools: map[string]bool{}}
	for _, n := range names {
		switch {
		case n == toolsAll:
			for _, g := range groupOrder {
				t.addGroup(g)
			}
		case n == toolsDefault:
			for _, g := range DefaultGroups {
				t.addGroup(g)
			}
		case groupTools(n) != nil:
			t.addGroup(n)
		case slices.Contains(known, n):
			t.tools[n] = true
		default:
			if r, ok := retiredTools[n]; ok {
				return nil, i18n.Errorf(r.start)
			}
			if inner, ok := prefix.Internal(n); prefix.on() && ok && slices.Contains(known, inner) {
				return nil, i18n.Errorf(tToolsPrefixed, inner)
			}
			return nil, i18n.Errorf(tToolsUnknown, termsafe.Clip(n, maxQuotedName), strings.Join(groupOrder, ", "))
		}
	}
	return t, nil
}

// The errors of ParseToolSet (design.md 2.4).
var (
	// ErrToolsEmpty is --tools with no name; cmd/yugao says ErrConfigToolsEmpty for
	// [mcp] tools instead.
	ErrToolsEmpty = i18n.Errorf(tToolsEmpty)
	// ErrConfigToolsEmpty is [mcp] tools with no name.
	ErrConfigToolsEmpty = i18n.Errorf(tConfigToolsEmpty)
	errTooManyToolNames = i18n.Errorf(tTooManyToolNames, maxToolNames)
)
