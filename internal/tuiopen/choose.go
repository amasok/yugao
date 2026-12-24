package tuiopen

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Running is a TUI that answered info, its answer checked (design.md 3.3).
type Running struct {
	Info
	// Version and Activity are its answer to status, checked (Statuses; "" not asked or not
	// known).
	Version, Activity string

	started, last time.Time
	dir, path     string
	home          string // the caller's HomeMark, sent with open
}

// View is r as --json and --list show it.
func (r Running) View() readmodel.TUIInfo {
	return readmodel.TUIInfo{PID: r.PID, PPID: r.PPID, Lane: r.Lane, Scope: r.Scope, StartedAt: r.StartedAt,
		Folder: r.Folder, LastInputAt: r.LastInputAt, Version: r.Version, Activity: r.Activity}
}

// checkInfo checks a TUI's answer to info as one that another process may have made
// (design.md 3.3): pid is the socket's file's (pid > 0) or key the lane's socket's;
// peerPID is the peer's pid, read on connecting (0: not checked here; the callers refuse a
// peer whose pid they could not read). A TUI that fails it is taken as not there.
func checkInfo(in *Info, home string, pid int, key string, peerPID int, now time.Time) (Running, bool) {
	if in == nil || in.PID <= 0 || in.PPID <= 0 || in.Home != home {
		return Running{}, false
	}
	if peerPID > 0 && peerPID != in.PID {
		return Running{}, false
	}
	switch {
	case pid > 0:
		if in.PID != pid || in.Lane != "" {
			return Running{}, false
		}
	default:
		if !review.ValidLane(in.Lane) || LaneKey(in.Lane) != key {
			return Running{}, false
		}
	}
	if in.Scope != "" && !readmodel.ValidScope(in.Scope) {
		return Running{}, false
	}
	if !filepath.IsAbs(in.Folder) || len(in.Folder) > folderMax || termsafe.String(in.Folder) != in.Folder ||
		strings.ContainsAny(in.Folder, "\n\r\t") {
		// (a line break or a tab would make a line of --list's table)
		return Running{}, false
	}
	started, ok := checkTime(in.StartedAt, now)
	if !ok {
		return Running{}, false
	}
	last, ok := checkTime(in.LastInputAt, now)
	if !ok {
		return Running{}, false
	}
	return Running{Info: *in, started: started, last: last}, true
}

// checkTime is s as RFC 3339, not a minute or more ahead of now.
func checkTime(s string, now time.Time) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil || !t.Before(now.Add(futureMax)) {
		return time.Time{}, false
	}
	return t, true
}

// The ways a TUI is chosen (--json's chosen_by).
const (
	ChosenLane   = "lane"
	ChosenTo     = "to"
	ChosenOnly   = "only"
	ChosenRepo   = "repo"
	ChosenRecent = "recent"
)

// Choose chooses the TUI to open scope's place in among list (design.md 4.1): the one of
// pid or ppid to (to > 0), else of the TUIs with no lane that take opens and did not
// start inside another repository, the only one, else the last used of those started
// inside scope, else the last used. candidates is how many there were to choose from.
// scope "" (section 4, which names no repository: approval-lane design-ui.md 2.1) takes
// the TUIs started anywhere, the last used.
func Choose(list []Running, scope string, to int) (r Running, chosenBy string, candidates int, err error) {
	if to > 0 {
		for _, r := range list {
			if r.PID == to {
				return r, ChosenTo, 1, nil
			}
		}
		var by []Running
		for _, r := range list {
			if r.PPID == to {
				by = append(by, r)
			}
		}
		if len(by) != 1 {
			return Running{}, "", len(by), &Failure{Code: 3, Reason: ReasonNotRunning}
		}
		return by[0], ChosenTo, 1, nil
	}
	var cands []Running
	off := false
	for _, r := range list {
		if r.Lane != "" || (scope != "" && r.Inside && !strings.EqualFold(r.Scope, scope)) {
			continue
		}
		if !r.Accepts {
			off = true
			continue
		}
		cands = append(cands, r)
	}
	switch {
	case len(cands) == 0 && off:
		return Running{}, "", 0, &Failure{Code: 2, Reason: ReasonRefused, Detail: Detail(RefOff)}
	case len(cands) == 0:
		return Running{}, "", 0, &Failure{Code: 3, Reason: ReasonNotRunning}
	case len(cands) == 1:
		return cands[0], ChosenOnly, 1, nil
	}
	var inside []Running
	for _, r := range cands {
		if r.Inside && scope != "" {
			inside = append(inside, r)
		}
	}
	if len(inside) > 0 {
		return latest(inside), ChosenRepo, len(cands), nil
	}
	return latest(cands), ChosenRecent, len(cands), nil
}

// ChooseQuit chooses the TUI to close (openspec/changes/archive/2026-12-24-tui-quit design.md 5 章): the one of
// pid or ppid to (to > 0), else the only one with no lane that takes requests. The last used
// is not guessed at: with more than one it may be, none is chosen (ambiguous). silent are
// the pids of the TUIs that do not answer (Silent): counted, so that the one left is not
// taken for the only one. ok is false when none was chosen, and out says why.
func ChooseQuit(list []Running, silent []int, to int) (r Running, out readmodel.TUIQuit, ok bool) {
	none := func(state, reason string, pid, n int) (Running, readmodel.TUIQuit, bool) {
		return Running{}, readmodel.TUIQuit{V: 1, State: state, Reason: reason, PID: pid, Candidates: n}, false
	}
	if to > 0 {
		r, _, n, err := Choose(list, "", to)
		switch {
		case err == nil && (r.PID == to || !slices.Contains(silent, to)):
			return r, readmodel.TUIQuit{}, true
		case slices.Contains(silent, to):
			return none(QuitKept, QuitNotAnswering, to, 0)
		case n > 1:
			return none(QuitKept, QuitAmbiguous, 0, n)
		}
		return none(QuitNotRunning, "", 0, 0)
	}
	var cands []Running
	off := false
	for _, r := range list {
		switch {
		case r.Lane != "":
		case !r.Accepts:
			off = true
		default:
			cands = append(cands, r)
		}
	}
	switch n := len(cands) + len(silent); {
	case n > 1:
		return none(QuitKept, QuitAmbiguous, 0, n)
	case len(cands) == 1:
		return cands[0], readmodel.TUIQuit{}, true
	case n == 1:
		return none(QuitKept, QuitNotAnswering, silent[0], 0)
	case off:
		return none(QuitKept, QuitOff, 0, 0)
	}
	return none(QuitNotRunning, "", 0, 0)
}

// latest is the last used of list: by its last input, then its start, then its pid.
func latest(list []Running) Running {
	return slices.MaxFunc(list, compareUse)
}

// compareUse orders a before b when a was used less lately.
func compareUse(a, b Running) int {
	if c := a.last.Compare(b.last); c != 0 {
		return c
	}
	if c := a.started.Compare(b.started); c != 0 {
		return c
	}
	return cmp.Compare(a.PID, b.PID)
}

// SortByUse orders list the last used first (--list).
func SortByUse(list []Running) {
	slices.SortStableFunc(list, func(a, b Running) int { return compareUse(b, a) })
}
