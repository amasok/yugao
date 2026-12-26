// Package archtest checks the direction of the dependencies between the packages of this
// module (docs/design/adr/0003-layers-and-dependency-direction.md and
// docs/design/dependency-rules.md), and that every package runs its tests through
// testguard. It has only test files, so nothing imports it.
//
// This file holds the tables: which layer each package is in, and where each external
// module may be used. deps_test.go reads the module with `go list` and checks it against
// them.
//
// When a check fails:
//   - A new package: add it to layers.
//   - A new external module: add it to external with the packages that may use it
//     (ADR 0004). Only adapters, entry points and the wiring may use one.
//   - A new import that breaks a rule: move the code, do not loosen the rule.
//   - An unused external entry: the package no longer uses the module, so delete it.
package archtest

// layer is one of the layers of ADR 0003.
type layer string

const (
	layerDomain  layer = "domain"  // the standard library (not os, net...) and other domain packages
	layerApp     layer = "app"     // domain, shared types, common
	layerAdapter layer = "adapter" // domain, shared types, common, its own external modules
	layerEntry   layer = "entry"   // app, domain, shared types, common, entry common, entryAdapters
	// What the entry points share (mdrender): domain, shared types, common and its own
	// external modules. Only the entry points and the wiring import it.
	layerEntryCommon layer = "entrycommon"
	layerWire        layer = "wire"   // anything but the tests' packages
	layerShared      layer = "shared" // types only (settings): domain, other shared types, common
	layerCommon      layer = "common" // termsafe, xdg: the standard library only
	layerTest        layer = "test"   // packages with only tests: nothing may import them
	// testguard and testsupport/... (the fake services): the standard library and other
	// test support packages only, imported by tests and by nothing else.
	layerTestSupport layer = "testsupport"
)

// layers assigns every package of the module to a layer. A key ending in "/..." covers the
// directory and everything below it. Packages that do not exist yet are listed so that
// they land in the right layer when they are made.
var layers = map[string]layer{
	"internal/domain/...": layerDomain,
	// The pairs of text in Japanese and English (Issue #46, openspec/changes/archive/2026-12-20-i18n/
	// design-mechanism.md): the standard library only, so every layer may use it.
	"internal/i18n": layerDomain,
	// One JSON value read strictly (Issue #354): the standard library only, and used by the
	// domain too (outbox.TaskGID).
	"internal/strictjson": layerDomain,

	"internal/app": layerApp,

	"internal/store":   layerAdapter,
	"internal/github":  layerAdapter,
	"internal/gitrepo": layerAdapter,
	"internal/browser": layerAdapter,
	"internal/config":  layerAdapter,
	"internal/ghsync":  layerAdapter,
	// The user's own command of [open] command (#395): only cmd/yugao imports it.
	"internal/usercmd": layerAdapter,

	"internal/approvalkey": layerAdapter,
	"internal/workspace":   layerAdapter,
	// ghq root --all (openspec/changes/archive/2026-12-14-ghq-anywhere design.md 5 章): only the wiring
	// imports it.
	"internal/ghq": layerAdapter,
	// The herdr program (#433, openspec/changes/archive/2026-12-26-agent-nudge design.md 5 章): only the wiring
	// imports it.
	"internal/herdr": layerAdapter,
	// The same of the rex program (design-rex.md).
	"internal/rex": layerAdapter,
	// The lock between yugao's processes on a file (flock), for workspace and approvalkey.
	"internal/filelock": layerAdapter,
	// The UNIX sockets on this computer (the folder, the socket, the peer's uid, one line),
	// for the cross-repo web and the TUI (openspec/changes/archive/2026-12-18-tui-open design.md 1 章).
	"internal/localsock": layerAdapter,
	// The running TUI's socket and its callers (openspec/changes/archive/2026-12-18-tui-open design.md 2〜5
	// 章): only the wiring (cmd/yugao) imports it.
	"internal/tuiopen": layerAdapter,
	// What `yugao chrome install` puts and takes away (openspec/changes/chrome-ask
	// design-bridge.md 4 章): only cmd/yugao imports it.
	"internal/chromeinstall": layerAdapter,

	"internal/settings":  layerShared,
	"internal/readmodel": layerShared,

	// WebAuthn's checks for yugao web (openspec/changes/archive/2026-12-07-web-approval design.md 3.2): the
	// standard library only, no file or network. Shared (not common) since its errors are
	// pairs of text (internal/i18n, a domain package; Issue #46).
	"internal/webauthn": layerShared,

	"internal/termsafe": layerCommon,
	"internal/xdg":      layerCommon,
	// Where the environment is read (openspec/changes/archive/2026-12-14-test-env design.md 1 章): the
	// standard library only.
	"internal/env": layerCommon,
	// Text already safe on one line and within n characters (OneLine, Clip), for the
	// packages that used to keep a copy of each (Issue #124).
	"internal/textfit": layerCommon,
	// The count of calls in a sliding window, for every entry that has a rate (Issue #354).
	"internal/ratewindow": layerCommon,
	// Reading a small file someone else may change, in one way (Lstat, O_NOFOLLOW|
	// O_NONBLOCK, the same regular file), with whose it is and whether a path is inside
	// a folder (Issue #131).
	"internal/safefile": layerCommon,
	// A repository's checked paths (its common directory and work tree's root), which only
	// the functions that check them make (Issue #154 段 c).
	"internal/repopath": layerCommon,

	"internal/tui":       layerEntry,
	"internal/webui":     layerEntry, // yugao web (openspec/changes/archive/2026-12-07-web-approval design.md 7 章)
	"internal/cli":       layerEntry,
	"internal/mcpserver": layerEntry,
	// The Chrome extension's host (openspec/changes/chrome-ask, ADR 0120).
	"internal/chromehost": layerEntry,

	"internal/mdrender": layerEntryCommon,
	// Code told apart into its words for the TUI's colours (openspec/changes/archive/2026-12-26-diff-reading
	// design-color.md): chroma, and nothing of this module.
	"internal/codelex": layerEntryCommon,
	// The replies of the TUI's readings, read only at the place they were asked for (Issue
	// #344): the standard library only.
	"internal/tui/late": layerEntryCommon,

	"internal/wire":    layerWire,
	"cmd/yugao":        layerWire,
	"scripts/demodata": layerWire,

	"internal/archtest": layerTest,

	"internal/testguard":       layerTestSupport,
	"internal/testsupport/...": layerTestSupport,
}

// entryAdapters are the adapters an entry point may import directly. The others (store,
// github, gitrepo, config) reach the entry points through the use cases and the wiring.
var entryAdapters = map[string]bool{
	"internal/browser": true,
	// The ground of the sockets (openspec/changes/archive/2026-12-18-tui-open design.md 1 章): webui's socket.
	"internal/localsock": true,
}

// adapterImports are the other adapters an adapter may import. The sender of the outbox
// (ghsync) is the one adapter that drives two others: GitHub and git's push (ADR 0100:
// only it calls GitHub's writing functions and gitrepo's push).
var adapterImports = map[string][]string{
	"internal/ghsync": {"internal/github", "internal/gitrepo"},
	// The lock on the files of yugao's own folders (issues #39, #83).
	"internal/workspace":   {"internal/filelock"},
	"internal/approvalkey": {"internal/filelock"},
	// ghq runs ghq and git in git's one rule of the environment (gitrepo.Environ,
	// openspec/changes/archive/2026-12-14-test-env design-process.md 3.4).
	"internal/ghq": {"internal/gitrepo"},
	// The TUI's socket on localsock's ground, the name's lock by filelock
	// (openspec/changes/archive/2026-12-18-tui-open design.md 2.2).
	"internal/tuiopen": {"internal/localsock", "internal/filelock"},
}

// envImporters may import internal/env although their layer may not import a common
// package otherwise (openspec/changes/archive/2026-12-14-test-env design.md 1 章・7 章): xdg reads the base
// directories from the Env it is given, and testenv makes the tests' Env.
var envImporters = []string{"internal/xdg", "internal/testsupport/testenv"}

// external lists, for each external module, the packages that may import it directly
// (ADR 0004). A module's packages ("modernc.org/sqlite/lib") count as the module.
var external = map[string][]string{
	"modernc.org/sqlite":              {"internal/store"},
	"golang.org/x/sys":                {"internal/store", "internal/filelock", "internal/localsock"}, // localsock: the socket's peer uid and pid
	"github.com/pelletier/go-toml/v2": {"internal/config", "internal/workspace"},
	"github.com/spf13/cobra":          {"cmd/yugao", "internal/cli"},
	"charm.land/glamour/v2":           {"internal/mdrender"},
	"github.com/yuin/goldmark":        {"internal/mdrender"},
	"github.com/yuin/goldmark-emoji":  {"internal/mdrender"}, // GitHub's names of emoji (#313)
	"github.com/alecthomas/chroma/v2": {"internal/codelex"},  // the words of code (#432); glamour has it already
	// The TUI. cmd/yugao runs the editor with tea.ExecProcess (the TUI may not use os/exec).
	"charm.land/bubbletea/v2":         {"internal/tui", "cmd/yugao"},
	"charm.land/bubbles/v2":           {"internal/tui"},
	"charm.land/lipgloss/v2":          {"internal/tui"},
	"github.com/charmbracelet/x/ansi": {"internal/tui", "internal/cli", "internal/mdrender"}, // the CLI's columns (status --reviews); a long URL cut by cells (#313)
	"github.com/charmbracelet/x/term": {"cmd/yugao"},                                         // is it a terminal, before the TUI opens the store
	// The terminal's number of colours, as Bubble Tea tells it (tea.ColorProfileMsg, #432).
	"github.com/charmbracelet/colorprofile": {"internal/tui"},
	"github.com/mattn/go-runewidth":         {"internal/tui"}, // which glyphs are of ambiguous width (#208)
	// The MCP server and the output schemas of its tools.
	"github.com/modelcontextprotocol/go-sdk": {"internal/mcpserver"},
	"github.com/google/jsonschema-go":        {"internal/mcpserver"},
}

// domainForbidden are the standard library packages (and those below them) the domain may
// not import: what reaches files, the network, processes or randomness. The domain gets
// those from its callers (ADR 0004).
var domainForbidden = []string{"os", "net", "database/sql", "syscall", "crypto/rand", "math/rand"}

// entryForbidden are the standard library packages the entry points may not import: they
// run commands through adapters (gitrepo, browser), not os/exec.
var entryForbidden = []string{"os/exec"}
