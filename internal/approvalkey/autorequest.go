package approvalkey

import (
	"errors"
	"io/fs"
	"os"
	"time"
)

// AutoRequestFile is the file, of an OthersGate's form, that keeps since when [agent]
// auto_request is on (#257, openspec/changes/archive/2026-12-23-pr-followup design-respond.md 2.2): the
// comments read before are not asked by themselves. It is in yugao's state folder, outside
// the repository, and keeps a time only.
const AutoRequestFile = "auto-request.json"

// AutoRequestKey is the reading AutoRequestFile keeps its time under.
const AutoRequestKey = "reply"

// AutoRequestSince is since when the setting is on, in g (AutoRequestFile's gate): now, kept
// there, when it was not known, or when what is kept is after now (the clock was set back).
func AutoRequestSince(g *OthersGate, now time.Time) (time.Time, error) {
	var since time.Time
	err := g.Update(func(r *OthersRecord) bool {
		if t, ok := r.Reads[AutoRequestKey]; ok && !t.IsZero() && !t.After(now) {
			since = t
			return false
		}
		since = now.UTC()
		r.Reads[AutoRequestKey] = since
		return true
	})
	if err != nil {
		return time.Time{}, err
	}
	return since, nil
}

// ClearAutoRequest forgets since when the setting was on (it is off now): on again, it
// counts from then. Without the file nothing is made.
func ClearAutoRequest(g *OthersGate) error {
	if _, err := os.Lstat(g.path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return g.Update(func(r *OthersRecord) bool {
		if _, ok := r.Reads[AutoRequestKey]; !ok {
			return false
		}
		delete(r.Reads, AutoRequestKey)
		return true
	})
}
