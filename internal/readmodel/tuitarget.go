package readmodel

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// What `yugao tui <where>` (and --approvals) points at (openspec/changes/archive/2026-12-17-external-tools
// design-tui.md 1.1), and what `yugao tui open` and the TUI's socket take
// (openspec/changes/archive/2026-12-18-tui-open design.md 3・5 章): one check of the forms for both.

// TUITarget is a place to open in the TUI, its form checked. The zero value is nothing.
type TUITarget struct {
	// Approvals: section 4 is chosen (--approvals). The other fields are then empty.
	Approvals bool
	// Scope is the registration's owner/name ("": the repository the TUI started in).
	Scope string
	// Change is the change named (its id or its branch), or "" for a pull request.
	Change string
	// Number is the pull request's number (0 for a change).
	Number int
	// Typed is what was typed, as it was: shown (made safe and cut) when it is not found.
	Typed string
}

// TUIChangeMax is how long a change's name (its id or its branch) may be, in bytes.
const TUIChangeMax = 255

// RemoteTargetMax is how long a place to open given to a running TUI may be, in bytes
// (tui-open design.md 3.1).
const RemoteTargetMax = 300

// startTypedMax is how many characters of what was typed a refusal shows.
const startTypedMax = 80

var (
	tStartApprovalsAndTarget = i18n.New("--approvals と開く先は一緒に使えません", "--approvals cannot be used with a place to open")
	tStartBadTarget          = i18n.New("開く先の形が違います: %s (<変更>・<owner/name>:<変更>・<owner/name>#<番号>)",
		"the place to open is not of a known form: %s (<change>, <owner/name>:<change>, <owner/name>#<number>)")
	tRemoteBadTarget = i18n.New("開く先の形が違います: %s (<owner/name>:<変更>・<owner/name>#<番号>)",
		"the place to open is not of a known form: %s (<owner/name>:<change>, <owner/name>#<number>)")
	tStartOutside = i18n.New("リポジトリの外では acme/api:<変更> の形で指してください",
		"outside a repository, point at a change as acme/api:<change>")
)

// The refusals of `yugao tui <where>`'s forms: exit code 2, before the TUI opens
// (external-tools design-tui.md 1.1).
var (
	ErrStartWithApprovals = i18n.Errorf(tStartApprovalsAndTarget)
	ErrStartOutside       = i18n.Errorf(tStartOutside)
)

// StartFormError refuses typed as a place to open: shown safe, on one line and cut.
func StartFormError(typed string) error { return i18n.Errorf(tStartBadTarget, StartTyped(typed)) }

// StartTyped is what was typed, safe and on one line, cut to 80 characters.
func StartTyped(s string) string { return termsafe.Clip(s, startTypedMax) }

// ParseTUITarget is what `yugao tui <arg>` (and --approvals) points at, its form checked:
// <owner/name>#<number>, <owner/name>:<change> (cut at its first colon, as yugao web open
// cuts it), or <change>. The scope must be an owner/name a registration takes
// (ValidScope), the number 1 to 2147483647 in decimal, the change a name the CLI's
// <change> takes. Whether a bare <change> is inside a repository is checked once the
// place is known.
func ParseTUITarget(arg string, approvals bool) (TUITarget, error) {
	if approvals {
		if arg != "" {
			return TUITarget{}, ErrStartWithApprovals
		}
		return TUITarget{Approvals: true}, nil
	}
	if arg == "" {
		return TUITarget{}, nil
	}
	if t, ok := parseScoped(arg); ok {
		return t, nil
	}
	if strings.Contains(arg, "#") || strings.Contains(arg, ":") || !tuiChangeName(arg) {
		return TUITarget{}, StartFormError(arg)
	}
	return TUITarget{Change: arg, Typed: arg}, nil
}

// ParseRemoteTarget is a place to open given to a running TUI (`yugao tui open`, the
// socket, MCP's open_in_tui; tui-open design.md 3.1・5 章): <owner/name>:<change> or
// <owner/name>#<number> only (the TUI may have started anywhere), at most
// RemoteTargetMax bytes.
func ParseRemoteTarget(s string) (TUITarget, error) {
	if len(s) <= RemoteTargetMax {
		if t, ok := parseScoped(s); ok {
			return t, nil
		}
	}
	return TUITarget{}, i18n.Errorf(tRemoteBadTarget, StartTyped(s))
}

// parseScoped reads <owner/name>#<number> or <owner/name>:<change>; ok is false for
// anything else (a bare <change> among it).
func parseScoped(arg string) (TUITarget, bool) {
	if scope, num, ok := strings.Cut(arg, "#"); ok {
		n, ok := tuiNumber(num)
		if !ok || !ValidScope(scope) {
			return TUITarget{}, false
		}
		return TUITarget{Scope: scope, Number: n, Typed: arg}, true
	}
	if scope, change, ok := strings.Cut(arg, ":"); ok {
		if !ValidScope(scope) || !tuiChangeName(change) {
			return TUITarget{}, false
		}
		return TUITarget{Scope: scope, Change: change, Typed: arg}, true
	}
	return TUITarget{}, false
}

// tuiNumber is s as a pull request's number: 1 to 2147483647, digits only.
func tuiNumber(s string) (int, bool) {
	if s == "" || len(s) > 10 || strings.Trim(s, "0123456789") != "" || s[0] == '0' {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 32)
	if err != nil || n < 1 {
		return 0, false
	}
	return int(n), true
}

// tuiChangeName reports whether s may name a change as the CLI's <change> does: its id or
// its branch. It is looked for by name in the store as read, never given to git, a path or
// SQL: here only what no id or branch has is refused (blank, white space, control
// characters, a leading -, the separators : and #, more than TUIChangeMax bytes).
func tuiChangeName(s string) bool {
	if s == "" || len(s) > TUIChangeMax || strings.HasPrefix(s, "-") || strings.ContainsAny(s, ":#") {
		return false
	}
	if !utf8.ValidString(s) || termsafe.String(s) != s {
		return false
	}
	return !strings.ContainsFunc(s, unicode.IsSpace)
}

// TUIInfo is a running TUI as `yugao tui open --json` and `--list --json` show it
// (tui-open design.md 5 章). Its strings were checked by the caller (tuiopen) and are
// terminal-safe.
type TUIInfo struct {
	PID         int    `json:"pid"`
	PPID        int    `json:"ppid"`
	Lane        string `json:"lane"`
	Scope       string `json:"scope"`
	StartedAt   string `json:"started_at"`
	Folder      string `json:"folder"`
	LastInputAt string `json:"last_input_at"`
	// Version and Activity (idle, writing, busy) are in --list --json only, and left out of
	// a TUI that did not say them (#309, openspec/changes/archive/2026-12-24-tui-quit design.md 1.2).
	Version  string `json:"version,omitempty"`
	Activity string `json:"activity,omitempty"`
}

// TUIOpened is what `yugao tui open --json` (and MCP's open_in_tui) answers (tui-open
// design.md 5 章): whether the place was given, to which TUI, and why not.
type TUIOpened struct {
	V         int    `json:"v"`
	Delivered bool   `json:"delivered"`
	State     string `json:"state,omitempty"` // opened, held, queued
	// HeldReason is why the TUI only kept it (held): approval, unfinished, busy, recent_key,
	// just_moved; "" of a TUI that does not say. MCP leaves it empty
	// (openspec/changes/archive/2026-12-23-open-approval-move design.md 4 章).
	HeldReason string `json:"held_reason,omitempty"`
	Reason     string `json:"reason,omitempty"` // not_running, not_answering, refused, lane_mismatch, other_home
	// Detail is the TUI's refusal in snake_case (off, too_many, bad_target, other_repo,
	// not_registered; not_allowed from MCP).
	Detail string `json:"detail,omitempty"`
	PID    int    `json:"pid,omitempty"`
	Lane   string `json:"lane"`
	// Scope is the chosen TUI's scope (nil: none was chosen).
	Scope      *string  `json:"scope,omitempty"`
	ChosenBy   string   `json:"chosen_by,omitempty"` // lane, to, only, repo, recent
	Candidates int      `json:"candidates"`
	TUI        *TUIInfo `json:"tui,omitempty"`
	// Via is where it was opened when not the TUI: "web" for MCP's open_in_tui with
	// web: true only (openspec/changes/archive/2026-12-21-mcp-tool-groups design-text.md 1.3). The CLI leaves
	// it empty.
	Via string `json:"via,omitempty"`
}

// TUIQuit is what `yugao tui quit --json` answers (#308, openspec/changes/archive/2026-12-24-tui-quit design.md
// 1.1): whether the TUI closed, and why not.
type TUIQuit struct {
	V     int    `json:"v"`
	State string `json:"state"` // closed, kept, closing, not_running
	// Reason of kept: writing, busy, recent_input, off, not_answering, old_tui, ambiguous (""
	// when the TUI said another); of not_running: lane_mismatch, other_home, or "".
	Reason string `json:"reason,omitempty"`
	PID    int    `json:"pid,omitempty"` // of the TUI, once it is one
	Lane   string `json:"lane"`
	// Candidates is how many TUIs it may have been (ambiguous only).
	Candidates int `json:"candidates,omitempty"`
}

// TUIList is `yugao tui open --list --json`: the running TUIs, the last used first.
type TUIList struct {
	V    int       `json:"v"`
	TUIs []TUIInfo `json:"tuis"`
}
