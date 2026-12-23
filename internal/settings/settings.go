// Package settings holds yugao's settings as types: what config.toml sets (internal/config
// reads it) and the defaults. It has no file or TOML code, so the entry points can take the
// settings without importing the config adapter (a shared types package).
//
// This is the base: the settings come with the features that need them, after their
// design is approved.
package settings

import (
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Config is all the settings.
type Config struct {
	UI     UIConfig     `toml:"ui"`
	Review ReviewConfig `toml:"review"`
	// ApproveProposalRefused says why [review] approve_proposal is not taken ("" when it
	// is, or is not set): internal/config sets it, and clears Review.ApproveProposal, when
	// the settings have a mistake, config.toml can be written by someone else, or the way to
	// it cannot be checked. Where the file is (not inside a repository) is internal/wire's to
	// check, with ReadChain.
	ApproveProposalRefused string `toml:"-"`
	// Merge is [merge]: what the screen to merge chooses at first (#258).
	Merge MergeConfig `toml:"merge"`
	// Agent is [agent]: the agent asked about a change, a diff range or a thread (Issue #35).
	Agent AgentConfig `toml:"agent"`
	// AgentRefused says why [agent] command is not used ("" when it is): config.toml can be
	// written by someone else (internal/config sets it, and empties Agent.Command).
	AgentRefused string `toml:"-"`
	// AutoRequestRefused says why [agent] auto_request is not taken ("" when it is):
	// internal/config sets it, and turns it off, when config.toml can be written by someone
	// else.
	AutoRequestRefused string `toml:"-"`
	// WebApproval is [web_approval]: approving in the browser with `yugao web`
	// (openspec/changes/archive/2026-12-07-web-approval design-web.md 6 章).
	WebApproval WebApprovalConfig `toml:"web_approval"`
	// WebApprovalRefused says why [web_approval] enabled is not taken ("" when it is):
	// internal/config sets it, and clears Enabled, when config.toml can be written by
	// someone else.
	WebApprovalRefused string `toml:"-"`
	// EditorRefused says why [ui] editor is not used ("" when it is): internal/config sets
	// it, and empties UI.Editor ($VISUAL and $EDITOR are then used), when config.toml can be
	// written by someone else.
	EditorRefused string `toml:"-"`
	// Ghq is [ghq]: how `ghq get` is run when yugao fetches a registered repository
	// (openspec/changes/archive/2026-12-14-ghq-anywhere design-github.md 4 章).
	Ghq GhqConfig `toml:"ghq"`
	// MCP is [mcp]: the other repositories one `yugao mcp` may handle
	// (openspec/changes/archive/2026-12-15-mcp-repos design.md 1 章).
	MCP MCPConfig `toml:"mcp"`
	// MCPReposRefused says why [mcp] repos is not used ("" when it is): internal/config
	// sets it, and empties MCP.Repos, when there are more than MaxMCPRepos of them, when
	// config.toml can be written by someone else, or when the way to it cannot be checked.
	MCPReposRefused string `toml:"-"`
	// Keys is [keys]: the keys of the TUI's inputs, by action (a key or a list of keys;
	// openspec/changes/archive/2026-12-18-input-keys design.md 1 章). Only the TUI reads it, through
	// KeyBindings, and refuses to start on a mistake: internal/config does not check it.
	Keys map[string]any `toml:"keys"`
	// ReadChain is the way config.toml was reached (design.md 6 章): every link passed (the
	// link's own place, a file's or a folder's) and the real file at the end, in order.
	// Set only when [mcp] repos or [review] approve_proposal is used: that it is set says
	// nothing of which.
	ReadChain []string `toml:"-"`
}

// MCPConfig is [mcp]. Empty by default: the MCP server handles only the repository it
// runs in.
type MCPConfig struct {
	// Repos are the GitHub owner/name of the registered repositories the MCP server may
	// handle besides its own, at most MaxMCPRepos.
	Repos []string `toml:"repos"`
	// Tools are the groups and tools the MCP server lists (openspec/changes/archive/2026-12-21-mcp-tool-groups
	// design.md 2 章): nil when the key is not there (the default groups), [] when it is
	// empty (refused). Only `yugao mcp` checks them (mcpserver.ParseToolSet), when no
	// --tools is given: internal/config keeps them as they are.
	Tools []string `toml:"tools"`
}

// MaxMCPRepos is the most [mcp] repos may list: more is refused whole.
const MaxMCPRepos = 100

// GhqConfig is [ghq]. Neither is set by default.
type GhqConfig struct {
	// Protocol is "https" (or "") for https://github.com/<owner>/<name>, "ssh" for
	// ssh://git@github.com/<owner>/<name>.
	Protocol string `toml:"protocol"`
	// Bare is whether ghq get is given --bare.
	Bare bool `toml:"bare"`
}

// The values GhqConfig.Protocol may take ("" is https).
const (
	GhqHTTPS = "https"
	GhqSSH   = "ssh"
)

// GhqProtocols are the values GhqConfig.Protocol may take.
var GhqProtocols = []string{"", GhqHTTPS, GhqSSH}

// SSH reports whether ghq get is given the ssh URL.
func (g GhqConfig) SSH() bool { return g.Protocol == GhqSSH }

// WebApprovalConfig is [web_approval]. Only whether it is on: the port, the address and
// how long the server waits are not settings (no way to widen them).
type WebApprovalConfig struct {
	// Enabled is whether `yugao web` and the TUI's W (registering a key) work. Off by
	// default.
	Enabled bool `toml:"enabled"`
}

// AgentConfig is [agent] (Issue #35, openspec/changes/archive/2026-12-06-ask-agent design.md 2 章): how a
// question is handed to an agent, by running Command (argv, no shell) or through the
// shared folder ExchangeDir (one of the two), and how long the answer is waited for.
type AgentConfig struct {
	Command     []string `toml:"command"`
	ExchangeDir string   `toml:"exchange_dir"`
	// Timeout is a duration ("5m"); "" is DefaultAgentTimeout.
	Timeout string `toml:"timeout"`
	// AutoRequest is what yugao asks the watching agent by itself when a sync brings a new
	// comment of an insider to the user's pull request (#257, openspec/changes/archive/2026-12-23-pr-followup
	// design-respond.md 2 章): "off" (or "") nothing, "reply" for reply drafts.
	AutoRequest string `toml:"auto_request"`
}

// The values AgentConfig.AutoRequest may take ("" is AutoRequestOff).
const (
	AutoRequestOff   = "off"
	AutoRequestReply = "reply"
)

// AutoRequestModes are the values AgentConfig.AutoRequest may take.
var AutoRequestModes = []string{"", AutoRequestOff, AutoRequestReply}

// AutoRequestMode is [agent] auto_request: AutoRequestReply only when it is just that, else
// AutoRequestOff.
func (c AgentConfig) AutoRequestMode() string {
	if c.AutoRequest == AutoRequestReply {
		return AutoRequestReply
	}
	return AutoRequestOff
}

// The bounds of [agent] timeout, and its default.
const (
	DefaultAgentTimeout = 5 * time.Minute
	MinAgentTimeout     = 10 * time.Second
	MaxAgentTimeout     = 30 * time.Minute
)

// TimeoutDuration is [agent] timeout as a duration: DefaultAgentTimeout when it is not set
// or not a duration within the bounds (internal/config refuses those).
func (c AgentConfig) TimeoutDuration() time.Duration {
	d, err := time.ParseDuration(c.Timeout)
	if err != nil || d < MinAgentTimeout || d > MaxAgentTimeout {
		return DefaultAgentTimeout
	}
	return d
}

// ExpandedCommand is [agent] command with a leading "~/" of its first word replaced by the
// home folder (nil when there is no command, or no home folder to expand it with: home is
// "").
func (c AgentConfig) ExpandedCommand(home string) []string {
	if len(c.Command) == 0 {
		return nil
	}
	out := slices.Clone(c.Command)
	if strings.HasPrefix(out[0], "~/") {
		if home == "" {
			return nil
		}
		out[0] = filepath.Join(home, out[0][2:])
	}
	return out
}

// ExpandedExchangeDir is [agent] exchange_dir with a leading "~/" replaced by the home
// folder ("" when it is not set, or there is no home folder to expand it with: home is "").
func (c AgentConfig) ExpandedExchangeDir(home string) string {
	d := c.ExchangeDir
	if d == "" {
		return ""
	}
	if d == "~" || strings.HasPrefix(d, "~/") {
		if home == "" {
			return ""
		}
		d = filepath.Join(home, strings.TrimPrefix(d, "~"))
	}
	return filepath.Clean(d)
}

// ReviewConfig is [review]: the reviews asked on GitHub.
type ReviewConfig struct {
	// Reviewers are the names offered (not picked) on the confirmation screens to ask to
	// review: logins and "<org>/<slug>" teams, at most 50 (openspec/changes/archive/2026-12-05-request-reviewers
	// design.md 2 章). A team is offered only for a repository of its organization.
	Reviewers []string `toml:"reviewers"`
	// Send is how an approved reply goes to GitHub at first on the confirmation screen
	// (openspec/changes/archive/2026-12-06-review-others design-pending.md 1 章): "submit" at once, or "pending"
	// stacked on the viewer's pending review ("" is "submit"). The screen's p changes it
	// for that approval only.
	Send string `toml:"send"`
	// ApproveProposal is whether an agent's proposal of APPROVE is the first choice of the
	// screen to send a review, as the other kinds are (#303, openspec/changes/archive/2026-12-23-approve-proposal
	// design.md 1 章). Off by default. The user approves what the screen shows either way.
	ApproveProposal bool `toml:"approve_proposal"`
}

// The values ReviewConfig.Send may take ("" is SendSubmit).
const (
	SendSubmit  = "submit"
	SendPending = "pending"
)

// SendModes are the values ReviewConfig.Send may take.
var SendModes = []string{"", SendSubmit, SendPending}

// Pending reports whether replies go to the pending review at first.
func (r ReviewConfig) Pending() bool { return r.Send == SendPending }

// MergeConfig is [merge].
type MergeConfig struct {
	// Cleanup are the steps of the cleanup after a merge chosen when the screen to merge
	// opens (review.CleanupSteps: gh_branch, base, fix, worktree, branch;
	// openspec/changes/archive/2026-12-23-pr-followup design-merge.md 2 章). nil when the key is not there: all
	// of them. [] chooses none. The screen's space changes it for that merge only.
	Cleanup []string `toml:"cleanup"`
}

// UIConfig is [ui]: how the TUI looks and what it starts.
type UIConfig struct {
	// Editor is the command ctrl+e runs in an input box, split on spaces. Blank means
	// $VISUAL, then $EDITOR, then vi (cmd/yugao editorCommand).
	Editor string `toml:"editor"`
	// Theme is "auto" (follow the terminal background), "dark" or "light".
	Theme string `toml:"theme"`
	// Language is the display language: "auto" (YUGAO_LANG, then the locale), "ja" or
	// "en" (openspec/changes/archive/2026-12-20-i18n/design-mechanism.md 2 章). YUGAO_LANG wins over it.
	Language string `toml:"language"`
	// RemoteOpen is whether a running TUI takes the places `yugao tui open` (and MCP's
	// open_in_tui) give it (openspec/changes/archive/2026-12-18-tui-open design.md 7 章). nil (not set) is
	// true; false answers off.
	RemoteOpen *bool `toml:"remote_open"`
}

// RemoteOpens reports whether [ui] remote_open lets the TUI take places from outside.
func (u UIConfig) RemoteOpens() bool { return u.RemoteOpen == nil || *u.RemoteOpen }

// Themes are the values UIConfig.Theme may take ("" is "auto").
var Themes = []string{"", "auto", "dark", "light"}

// Languages are the values UIConfig.Language may take ("" is "auto").
var Languages = []string{"", "auto", "ja", "en"}

// Default is the settings when config.toml sets nothing.
func Default() Config {
	return Config{UI: UIConfig{Theme: "auto", Language: "auto"}, Review: ReviewConfig{Send: SendSubmit},
		Agent: AgentConfig{AutoRequest: AutoRequestOff}}
}
