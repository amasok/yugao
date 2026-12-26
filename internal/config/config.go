// Package config loads yugao's settings from $XDG_CONFIG_HOME/yugao/config.toml
// (~/.config/yugao/config.toml). The settings' types are internal/settings's.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/safefile"
	"github.com/amasok/yugao/internal/settings"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/xdg"
)

// Config is settings.Config.
type Config = settings.Config

// MaxFileSize is the largest config.toml that is read: a settings file is small, and a
// bigger one (or a device swapped in) is not read into memory.
const MaxFileSize = 1 << 20

// Load reads the config file (its place read from e), falling back to the defaults when it
// does not exist.
func Load(e env.Env) (Config, error) {
	p := FilePath(e)
	if p == "" {
		return settings.Default(), nil // no home folder: no settings file (CheckHome refuses the rest)
	}
	return LoadFile(p)
}

// ErrNoHome is why yugao does not run without an absolute home folder (#230): its folders
// (the settings, the approval key, the state and the sockets) would be in the working
// directory, a repository an agent may write to.
var ErrNoHome = i18n.Errorf(tNoHome)

// CheckHome is ErrNoHome when a folder of yugao's is not known in e (xdg.Known: HOME
// unset, empty or relative, and the XDG variable not an absolute path).
func CheckHome(e env.Env) error {
	if !xdg.Known(e) {
		return ErrNoHome
	}
	return nil
}

// LoadFile reads the settings at path (see Load).
func LoadFile(path string) (Config, error) {
	cfg := settings.Default()
	b, fi, err := readFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return cfg, nil
	case err != nil:
		return cfg, err
	}
	if err := toml.Unmarshal(b, &cfg); err != nil {
		out := settings.Default()
		if approveProposalSet.Match(b) {
			out.ApproveProposalRefused = tConfigInvalid.In(i18n.Default())
		}
		return out, fmt.Errorf("parse %s: %s", path, termsafe.ErrorText(err))
	}
	if err := validate(cfg); err != nil {
		cfg.Agent.AutoRequest = settings.AutoRequestOff // nothing is asked from settings that were refused
		cfg.WebApproval.Enabled = false
		cfg.MCP.Repos = nil // no other repository from settings that were refused
		if cfg.Review.ApproveProposal {
			cfg.Review.ApproveProposal, cfg.ApproveProposalRefused = false, tConfigInvalid.In(i18n.Default())
		}
		if cfg.Store.Migrate != settings.StoreMigrateAsk {
			// No store is migrated unasked from settings that were refused. Why is said only
			// when it was asked for (a wrong value of it is the error itself).
			if cfg.Store.Auto() {
				cfg.StoreMigrateRefused = tConfigInvalid.In(i18n.Default())
			}
			cfg.Store.Migrate = settings.StoreMigrateAsk
		}
		if len(cfg.Open.Command) > 0 {
			// No command is run from settings that were refused.
			cfg.OpenCommandRefused = tConfigInvalid.In(i18n.Default())
		}
		cfg.Open.Command = nil
		if cfg.Agent.NotifyMode() != settings.NotifyWait {
			// Nothing is put in a terminal from settings that were refused.
			cfg.NotifyRefused = tConfigInvalid.In(i18n.Default())
		}
		cfg.Agent.Notify, cfg.Agent.Terminal = settings.NotifyWait, ""
		return cfg, err
	}
	if hasGoneAgentKeys(b) {
		cfg.AgentKeysUnused = tAgentKeysUnused.In(i18n.Default())
	}
	// [agent] auto_request hands other people's comments to an agent without the user asking
	// (#257): only from a config.toml that no one else can have written. The owner and mode
	// are of the file that was read.
	if cfg.Agent.AutoRequestMode() != settings.AutoRequestOff && writableByOthers(fi) {
		cfg.Agent.AutoRequest, cfg.AutoRequestRefused = settings.AutoRequestOff, tAutoRequestRefused.In(i18n.Default())
	}
	// [web_approval] enabled lets the browser approve (openspec/changes/archive/2026-12-07-web-approval
	// design.md 1 章): it is on only from a config.toml that a sandbox or another user
	// cannot have written.
	if cfg.WebApproval.Enabled && writableByOthers(fi) {
		cfg.WebApproval.Enabled, cfg.WebApprovalRefused = false, tWebApprovalRefused.In(i18n.Default())
	}
	// [ui] editor is run by the TUI's ctrl+e: the same, or a config.toml someone else wrote
	// could run any program. $VISUAL and $EDITOR are used instead.
	if cfg.UI.Editor != "" && writableByOthers(fi) {
		cfg.UI.Editor, cfg.EditorRefused = "", tEditorRefused.In(i18n.Default())
	}
	// [mcp] repos lets an agent reach other repositories (openspec/changes/archive/2026-12-15-mcp-repos
	// design.md 1 章, 6 章): only from a config.toml no one else can have written, whose
	// way from its place is known (the MCP server checks it is not inside a registered
	// repository).
	checkMCPRepos(&cfg, path, fi)
	// [review] approve_proposal lets an agent's APPROVE be a screen's first choice
	// (openspec/changes/archive/2026-12-23-approve-proposal design.md 1 章): the same guards, whatever became of
	// [mcp] repos.
	checkApproveProposal(&cfg, path, fi)
	// [store] migrate = "auto" migrates every registered repository's store without asking
	// (#377, openspec/changes/archive/2026-12-25-store-auto-migrate design.md 5.1): the same guards again.
	checkStoreMigrate(&cfg, path, fi)
	// [open] command is a program the TUI's O runs as the user, outside any sandbox (#395,
	// openspec/changes/archive/2026-12-25-open-command design.md 2 章・5.1): its form, then the same guards. A
	// mistake in its form is not an error of the settings (the TUI opens, and says why).
	checkOpenCommand(&cfg, path, fi)
	// [agent] notify puts text in the input box of an agent's terminal (#433,
	// openspec/changes/archive/2026-12-26-agent-nudge design.md 1 章): the same guards.
	checkNotify(&cfg, path, fi)
	return cfg, nil
}

// goneAgentKeys are the keys [agent] had for running an agent (#353): a config.toml may
// still have them. Whatever their values are, they are read over.
var goneAgentKeys = []string{"command", "exchange_dir", "timeout"}

// hasGoneAgentKeys reports whether b, a config.toml that was read without a mistake, has
// one of goneAgentKeys (in any case, as go-toml matches the keys of a struct).
func hasGoneAgentKeys(b []byte) bool {
	var f struct {
		Agent map[string]any `toml:"agent"`
	}
	if err := toml.Unmarshal(b, &f); err != nil {
		return false
	}
	for k := range f.Agent {
		if slices.Contains(goneAgentKeys, strings.ToLower(k)) {
			return true
		}
	}
	return false
}

// readFile reads path, a regular file of at most MaxFileSize bytes, with what the open
// file is (its owner and mode, for writableByOthers). A config.toml may be a link to the
// user's file elsewhere (dotfiles): the link is resolved first, and the file it leads to
// is read without following a link or waiting on a FIFO put in its place after.
func readFile(path string) ([]byte, fs.FileInfo, error) {
	notRegular := fmt.Errorf("%s is not a regular file", path)
	return safefile.Read(path, safefile.Policy{
		Max:        MaxFileSize,
		FollowLink: true,
		Errors: safefile.Errors{
			Link: notRegular, NotRegular: notRegular, Swapped: notRegular,
			TooLarge: fmt.Errorf("%s is larger than %d bytes", path, MaxFileSize),
		},
	})
}

func validate(c Config) error {
	if !slices.Contains(settings.Themes, c.UI.Theme) {
		return fmt.Errorf("ui.theme: unknown value %q (want auto, dark or light)", termsafe.String(c.UI.Theme))
	}
	if !slices.Contains(settings.Languages, c.UI.Language) {
		return fmt.Errorf("ui.language: unknown value %q (want auto, ja or en)", termsafe.String(c.UI.Language))
	}
	if !slices.Contains(settings.SendModes, c.Review.Send) {
		return fmt.Errorf("review.send: unknown value %q (want submit or pending)", termsafe.String(c.Review.Send))
	}
	for _, s := range c.Merge.Cleanup {
		if !review.ValidCleanupStep(review.CleanupStep(s)) {
			return fmt.Errorf("merge.cleanup: unknown value %q (want gh_branch, base, worktree, branch or fix)", termsafe.Clip(s, 64))
		}
	}
	if !slices.Contains(settings.GhqProtocols, c.Ghq.Protocol) {
		return fmt.Errorf("ghq.protocol: unknown value %q (want https or ssh)", termsafe.String(c.Ghq.Protocol))
	}
	// The names' form and how many (openspec/changes/archive/2026-12-05-request-reviewers design.md 8 章): which
	// one and its name (quoted, 64 bytes) are in the error. Any organization's team may be
	// listed; the screens offer those of the repository's owner.
	if _, err := review.ParseReviewers(c.Review.Reviewers, "", review.MaxReviewerSettings); err != nil {
		return fmt.Errorf("review.reviewers: %s", termsafe.ErrorText(err))
	}
	if !slices.Contains(settings.StoreMigrateModes, c.Store.Migrate) {
		return fmt.Errorf("store.migrate: unknown value %q (want ask or auto)", termsafe.String(c.Store.Migrate))
	}
	if !slices.Contains(settings.AutoRequestModes, c.Agent.AutoRequest) {
		return fmt.Errorf("agent.auto_request: unknown value %q (want off or reply)", termsafe.String(c.Agent.AutoRequest))
	}
	if !slices.Contains(settings.NotifyModes, c.Agent.Notify) {
		return fmt.Errorf("agent.notify: unknown value %q (want wait, paste or submit)", termsafe.Clip(c.Agent.Notify, 64))
	}
	if !slices.Contains(settings.Terminals, c.Agent.Terminal) {
		return fmt.Errorf("agent.terminal: unknown value %q (want herdr or rex)", termsafe.Clip(c.Agent.Terminal, 64))
	}
	return nil
}

// ConfigDir follows XDG: $XDG_CONFIG_HOME/yugao or ~/.config/yugao (also on macOS).
func ConfigDir(e env.Env) string { return xdg.ConfigDir(e) }

// DataDir follows XDG: $XDG_DATA_HOME/yugao or ~/.local/share/yugao.
func DataDir(e env.Env) string { return xdg.DataDir(e) }

// CacheDir follows XDG: $XDG_CACHE_HOME/yugao or ~/.cache/yugao.
func CacheDir(e env.Env) string { return xdg.CacheDir(e) }

// FilePath is the settings file, config.toml in ConfigDir.
func FilePath(e env.Env) string { return xdg.ConfigFile(e) }
