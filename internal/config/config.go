// Package config loads yugao's settings from $XDG_CONFIG_HOME/yugao/config.toml
// (~/.config/yugao/config.toml). The settings' types are internal/settings's.
package config

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"

	"github.com/pelletier/go-toml/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/settings"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/xdg"
)

// Config is settings.Config.
type Config = settings.Config

// MaxFileSize is the largest config.toml that is read: a settings file is small, and a
// bigger one (or a device swapped in) is not read into memory.
const MaxFileSize = 1 << 20

// Load reads the config file, falling back to the defaults when it does not exist.
func Load() (Config, error) {
	return LoadFile(FilePath())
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
		return settings.Default(), fmt.Errorf("parse %s: %s", path, termsafe.String(err.Error()))
	}
	if err := validate(cfg); err != nil {
		cfg.Agent.Command = nil // not run from settings that were refused
		cfg.WebApproval.Enabled = false
		return cfg, err
	}
	// [agent] command is run by yugao: only from a config.toml that no one else can have
	// written (openspec/changes/archive/2026-12-06-ask-agent design.md 2 章). The owner and mode are of the
	// file that was read.
	if len(cfg.Agent.Command) > 0 && writableByOthers(fi) {
		cfg.Agent.Command, cfg.AgentRefused = nil, agentRefusedText
	}
	// [web_approval] enabled lets the browser approve (openspec/changes/archive/2026-12-07-web-approval
	// design.md 1 章): it is on only from a config.toml that a sandbox or another user
	// cannot have written.
	if cfg.WebApproval.Enabled && writableByOthers(fi) {
		cfg.WebApproval.Enabled, cfg.WebApprovalRefused = false, webApprovalRefusedText
	}
	// [ui] editor is run by the TUI's ctrl+e: the same, or a config.toml someone else wrote
	// could run any program. $VISUAL and $EDITOR are used instead.
	if cfg.UI.Editor != "" && writableByOthers(fi) {
		cfg.UI.Editor, cfg.EditorRefused = "", editorRefusedText
	}
	return cfg, nil
}

// editorRefusedText is why [ui] editor is not used when config.toml can be written by
// someone else.
const editorRefusedText = "設定ファイルをほかの人が書けるので [ui] editor を使いません ($VISUAL・$EDITOR を使います)"

// webApprovalRefusedText is why [web_approval] enabled is not taken when config.toml can
// be written by someone else.
const webApprovalRefusedText = "設定ファイルをほかの人が書けるので [web_approval] enabled を使いません"

// readFile reads path, a regular file of at most MaxFileSize bytes, with what the open
// file is (its owner and mode, for [agent] command).
func readFile(path string) ([]byte, fs.FileInfo, error) {
	// Checked before opening too: opening a FIFO would wait for a writer.
	if fi, err := os.Stat(path); err != nil {
		return nil, nil, err
	} else if !fi.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%s is not a regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%s is not a regular file", path)
	}
	b, err := io.ReadAll(io.LimitReader(f, MaxFileSize+1))
	if err != nil {
		return nil, nil, err
	}
	if len(b) > MaxFileSize {
		return nil, nil, fmt.Errorf("%s is larger than %d bytes", path, MaxFileSize)
	}
	return b, fi, nil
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
	// The names' form and how many (openspec/changes/archive/2026-12-05-request-reviewers design.md 8 章): which
	// one and its name (quoted, 64 bytes) are in the error. Any organization's team may be
	// listed; the screens offer those of the repository's owner.
	if _, err := review.ParseReviewers(c.Review.Reviewers, "", review.MaxReviewerSettings); err != nil {
		return fmt.Errorf("review.reviewers: %s", termsafe.String(err.Error()))
	}
	return validateAgent(c.Agent)
}

// ConfigDir follows XDG: $XDG_CONFIG_HOME/yugao or ~/.config/yugao (also on macOS).
func ConfigDir() string { return xdg.ConfigDir() }

// DataDir follows XDG: $XDG_DATA_HOME/yugao or ~/.local/share/yugao.
func DataDir() string { return xdg.DataDir() }

// CacheDir follows XDG: $XDG_CACHE_HOME/yugao or ~/.cache/yugao.
func CacheDir() string { return xdg.CacheDir() }

// FilePath is the settings file, config.toml in ConfigDir.
func FilePath() string { return xdg.ConfigFile() }
