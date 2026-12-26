// Package settings holds yugao's settings as types: what config.toml sets (internal/config
// reads it) and the defaults. It has no file or TOML code, so the entry points can take the
// settings without importing the config adapter (a shared types package).
//
// This is the base: the settings come with the features that need them, after their
// design is approved.
package settings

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
	// Agent is [agent]: what yugao asks the watching agent by itself (#257).
	Agent AgentConfig `toml:"agent"`
	// AgentKeysUnused says that [agent] still has a key that is no longer used (command,
	// exchange_dir or timeout, #353; "" when it has none): internal/config sets it, the
	// values are not kept.
	AgentKeysUnused string `toml:"-"`
	// AutoRequestRefused says why [agent] auto_request is not taken ("" when it is):
	// internal/config sets it, and turns it off, when config.toml can be written by someone
	// else.
	AutoRequestRefused string `toml:"-"`
	// NotifyRefused says why [agent] notify is not taken ("" when it is, or is "wait"):
	// internal/config sets it, and makes Agent.Notify "wait", when config.toml can be
	// written by someone else or the way to it cannot be checked (#433). Where the file is
	// (not inside a repository) is internal/wire's to check, with ReadChain.
	NotifyRefused string `toml:"-"`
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
	// Store is [store]: how the stores of an older yugao are migrated (#377,
	// openspec/changes/archive/2026-12-25-store-auto-migrate design.md 2 章).
	Store StoreConfig `toml:"store"`
	// StoreMigrateRefused says why [store] migrate = "auto" is not taken ("" when it is, or
	// is not set): internal/config sets it, and makes Store.Migrate "ask", when config.toml
	// can be written by someone else or the way to it cannot be checked. Where the file is
	// (not inside a repository) and the build are internal/wire's to check, with ReadChain.
	StoreMigrateRefused string `toml:"-"`
	// Open is [open]: the user's own command the overview's O runs (#395).
	Open OpenConfig `toml:"open"`
	// OpenCommandRefused says why [open] command is not used ("" when it is, or is not
	// set): internal/config sets it, and empties Open.Command, when the command is not of
	// the form, config.toml can be written by someone else or the way to it cannot be
	// checked. Where the file is (not inside a repository) is internal/wire's to check, with
	// ReadChain.
	OpenCommandRefused string `toml:"-"`
	// GitHub is [github]: what is read from GitHub besides the pull request itself (#387).
	GitHub GitHubConfig `toml:"github"`
	// Keys is [keys]: the keys of the TUI's inputs, by action (a key or a list of keys;
	// openspec/changes/archive/2026-12-18-input-keys design.md 1 章). Only the TUI reads it, through
	// KeyBindings, and refuses to start on a mistake: internal/config does not check it.
	Keys map[string]any `toml:"keys"`
	// ReadChain is the way config.toml was reached (design.md 6 章): every link passed (the
	// link's own place, a file's or a folder's) and the real file at the end, in order.
	// Set only when [mcp] repos, [review] approve_proposal, [store] migrate, [open] command
	// or [agent] notify is used: that it is set says nothing of which.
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

// AgentConfig is [agent].
type AgentConfig struct {
	// AutoRequest is what yugao asks the watching agent by itself when a sync brings a new
	// comment of an insider to the user's pull request (#257, openspec/changes/archive/2026-12-23-pr-followup
	// design-respond.md 2 章): "off" (or "") nothing, "reply" for reply drafts.
	AutoRequest string `toml:"auto_request"`
	// Notify is how the agent is told of what the user handed over or asked (#433,
	// openspec/changes/archive/2026-12-26-agent-nudge design.md 1 章): "wait" (or "") waits for it to come,
	// "paste" puts one line in its terminal's input box when none is waiting, "submit" puts
	// it and presses Enter, only when the user says so each time. Only the TUI reads it.
	Notify string `toml:"notify"`
	// Terminal is the terminal the agent is looked for in: "herdr" or "rex", or "" for the
	// one yugao runs in. Not used with "wait".
	Terminal string `toml:"terminal"`
}

// The values AgentConfig.Notify may take ("" is NotifyWait).
const (
	NotifyWait   = "wait"
	NotifyPaste  = "paste"
	NotifySubmit = "submit"
)

// NotifyModes are the values AgentConfig.Notify may take.
var NotifyModes = []string{"", NotifyWait, NotifyPaste, NotifySubmit}

// The values AgentConfig.Terminal may take ("" is the one yugao runs in).
const (
	TerminalHerdr = "herdr"
	TerminalRex   = "rex"
)

// Terminals are the values AgentConfig.Terminal may take.
var Terminals = []string{"", TerminalHerdr, TerminalRex}

// NotifyMode is [agent] notify: NotifyPaste or NotifySubmit only when it is just that, else
// NotifyWait.
func (c AgentConfig) NotifyMode() string {
	if c.Notify == NotifyPaste || c.Notify == NotifySubmit {
		return c.Notify
	}
	return NotifyWait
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

// StoreConfig is [store].
type StoreConfig struct {
	// Migrate is how the registered repositories' stores of an older yugao are migrated
	// when `yugao tui` opens: "ask" (each by its row's enter and y, as before; "" is "ask")
	// or "auto" (one after another, with the same checks and copies, no git run). Only
	// `yugao tui` and `yugao repos migrate` read it.
	Migrate string `toml:"migrate"`
}

// The values StoreConfig.Migrate may take ("" is StoreMigrateAsk).
const (
	StoreMigrateAsk  = "ask"
	StoreMigrateAuto = "auto"
)

// StoreMigrateModes are the values StoreConfig.Migrate may take.
var StoreMigrateModes = []string{"", StoreMigrateAsk, StoreMigrateAuto}

// Auto reports whether [store] migrate asks for the stores to be migrated without asking.
func (s StoreConfig) Auto() bool { return s.Migrate == StoreMigrateAuto }

// MergeConfig is [merge].
type MergeConfig struct {
	// Cleanup are the steps of the cleanup after a merge chosen when the screen to merge
	// opens (review.CleanupSteps: gh_branch, base, fix, worktree, branch;
	// openspec/changes/archive/2026-12-23-pr-followup design-merge.md 2 章). nil when the key is not there: all
	// of them. [] chooses none. The screen's space changes it for that merge only.
	Cleanup []string `toml:"cleanup"`
}

// GitHubConfig is [github].
type GitHubConfig struct {
	// Artifacts is whether a sync reads the pull request's artifacts (GitHub's REST API, in
	// public preview; openspec/changes/archive/2026-12-25-pr-artifacts design.md 2 章). nil (not set) is true;
	// false asks nothing and shows no artifacts anywhere.
	Artifacts *bool `toml:"artifacts"`
	// FollowBranch is whether the TUI fast-forwards the local branch by itself when only
	// the base was merged into it on GitHub (openspec/changes/archive/2026-12-26-send-all design-follow.md 3・7
	// 章). nil (not set) is true; false only says that GitHub is ahead (F takes it in).
	FollowBranch *bool `toml:"follow_branch"`
}

// FollowsBranch reports whether [github] follow_branch lets the TUI do that.
func (g GitHubConfig) FollowsBranch() bool { return g.FollowBranch == nil || *g.FollowBranch }

// ReadsArtifacts reports whether [github] artifacts lets the sync read artifacts.
func (g GitHubConfig) ReadsArtifacts() bool { return g.Artifacts == nil || *g.Artifacts }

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
		Agent: AgentConfig{AutoRequest: AutoRequestOff, Notify: NotifyWait}, Store: StoreConfig{Migrate: StoreMigrateAsk}}
}
