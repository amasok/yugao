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

// UIConfig is [ui]: how the TUI looks and what it starts.
type UIConfig struct {
	// Editor is the command used to write review comments (default: $VISUAL, $EDITOR).
	Editor string `toml:"editor"`
	// Theme is "auto" (follow the terminal background), "dark" or "light".
	Theme string `toml:"theme"`
}

// Themes are the values UIConfig.Theme may take ("" is "auto").
var Themes = []string{"", "auto", "dark", "light"}

// Default is the settings when config.toml sets nothing.
func Default() Config {
	return Config{UI: UIConfig{Theme: "auto"}, Review: ReviewConfig{Send: SendSubmit}}
}
