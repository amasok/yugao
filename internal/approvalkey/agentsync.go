package approvalkey

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/amasok/yugao/internal/filelock"
	"github.com/amasok/yugao/internal/i18n"
)

// AgentSyncFile is the file that counts the agents' syncs (openspec/changes/archive/2026-12-04-review-response
// design.md 2.1), in yugao's state folder: outside the repository, where a sandboxed agent
// cannot write, so that it cannot reset the count. It counts every repository and every
// MCP server together.
const AgentSyncFile = "agent-sync.json"

// The bounds of the agents' syncs.
const (
	AgentSyncsPerHour = 30
	agentSyncWindow   = time.Hour
	maxAgentSyncFile  = 64 << 10
	lockWait          = 3 * time.Second
)

// ErrAgentSyncLimit is why an agent's sync is refused: AgentSyncsPerHour in the last hour.
type ErrAgentSyncLimit struct{ RetryAfter time.Duration }

func (e *ErrAgentSyncLimit) Error() string { return e.Localize(i18n.Default()) }

// Localize writes the error in l (i18n.Localizer).
func (e *ErrAgentSyncLimit) Localize(l i18n.Lang) string {
	m := max(int((e.RetryAfter+time.Minute-1)/time.Minute), 1)
	return tSyncLimit.N(l, m, m)
}

// AgentSyncs counts the agents' syncs in a file at path, which must not be inside any of
// inside (the repository's work tree and git folder).
type AgentSyncs struct {
	path   string
	inside []string
	uid    int // the user whose files are trusted (os.Getuid)
	now    func() time.Time
}

// NewAgentSyncs is the count kept at path, which must not be inside any of the
// repositories in (NoRepo for none; nil and a repository without its git folder panic).
func NewAgentSyncs(path string, in []Inside) *AgentSyncs {
	k := newKey(path, insideDirs("NewAgentSyncs", in)...) // the same checks of where it is
	return &AgentSyncs{path: k.path, inside: k.inside, uid: k.uid, now: time.Now}
}

// Take counts one sync now, unless AgentSyncsPerHour were counted in the last hour
// (*ErrAgentSyncLimit, with when the oldest of them leaves the hour). The file is read and
// written under a lock, so that MCP servers running at once count together.
func (a *AgentSyncs) Take() error {
	return a.take(1, true)
}

// TakeN counts n readings now at once, unless they do not all fit in the last hour's
// AgentSyncsPerHour (*ErrAgentSyncLimit, with when enough of them leave the hour): a
// reading that knows how many queries it needs takes them all before asking GitHub.
func (a *AgentSyncs) TakeN(n int) error {
	return a.take(max(n, 1), true)
}

// CheckN is TakeN without counting.
func (a *AgentSyncs) CheckN(n int) error {
	return a.take(max(n, 1), false)
}

// Check verifies the place and file and returns *ErrAgentSyncLimit when AgentSyncsPerHour
// were already counted in the last hour, without counting a new reading.
func (a *AgentSyncs) Check() error {
	return a.take(1, false)
}

func (a *AgentSyncs) take(n int, consume bool) error {
	return a.update(func(now time.Time, kept []time.Time, ahead bool) ([]time.Time, bool, error) {
		if len(kept)+n > AgentSyncsPerHour {
			// The time the oldest of those that must leave the hour for n more to fit leaves
			// it (an hour when n never fits).
			slices.SortFunc(kept, func(x, y time.Time) int { return x.Compare(y) })
			retry := agentSyncWindow
			if i := len(kept) + n - AgentSyncsPerHour - 1; n <= AgentSyncsPerHour && i < len(kept) {
				retry = agentSyncWindow - now.Sub(kept[i])
			}
			return kept, ahead, &ErrAgentSyncLimit{RetryAfter: retry}
		}
		if !consume {
			return kept, ahead, nil
		}
		for range n {
			kept = append(kept, now)
		}
		return kept, true, nil
	})
}

// update gives fn the times of the last hour under the file's lock, and writes back what it
// returns when it says so, then returns its error (one of the writing first). ahead is
// whether a time was in the future.
func (a *AgentSyncs) update(fn func(now time.Time, kept []time.Time, ahead bool) ([]time.Time, bool, error)) (err error) {
	defer func() { err = hidePath(err) }()
	k := &Key{path: a.path, inside: a.inside, uid: a.uid}
	if err := k.checkPlace(); err != nil {
		return err
	}
	dir := filepath.Dir(a.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if err := checkDir(dir, fi, a.uid); err != nil {
		return err
	}
	unlock, err := lockFile(a.path + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	times, err := a.read()
	if err != nil {
		return err
	}
	now := a.now()
	var kept []time.Time
	ahead := false
	for _, t := range times {
		// A time in the future (a clock set back) counts as now: it is not dropped, and it
		// is written back as now, so that it leaves the hour an hour later.
		if t.After(now) {
			t, ahead = now, true
		}
		if now.Sub(t) < agentSyncWindow {
			kept = append(kept, t)
		}
	}
	out, write, fnErr := fn(now, kept, ahead)
	if write {
		if err := a.write(out); err != nil {
			return err
		}
	}
	return fnErr
}

type agentSyncDoc struct {
	Times []time.Time `json:"times"`
}

// read is the times of the file (none when there is no file yet), refusing a link,
// another user's file and a file others may read.
func (a *AgentSyncs) read() ([]time.Time, error) {
	fi, err := os.Lstat(a.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := checkFile(a.path, fi, a.uid); err != nil {
		return nil, err
	}
	b, err := readChecked(tKeyWhat, a.path, fi, a.uid, maxAgentSyncFile,
		i18n.Errorf(tFileSwapped, tKeyWhat, shown(a.path)), i18n.Errorf(tFileTooLarge, shown(a.path)))
	if err != nil {
		return nil, err
	}
	var d agentSyncDoc
	if err := json.Unmarshal(b, &d); err != nil {
		// A file that is not ours to read is not a reason to sync without a count: refuse.
		return nil, i18n.Errorf(tFileUnread, shown(a.path), err)
	}
	return d.Times, nil
}

// write writes times to a new file next to the count and renames it over it.
func (a *AgentSyncs) write(times []time.Time) error {
	b, err := json.Marshal(agentSyncDoc{Times: times})
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(a.path), ".agent-sync-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, 0o600)
	}
	if err == nil {
		err = os.Rename(tmp, a.path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// lockFile takes the lock path (the system's lock on the file), waiting up to lockWait.
func lockFile(path string) (func(), error) {
	return lockFileAs(path, tSyncFileBusy)
}

// lockFileAs is lockFile, saying busy when the lock is not had in time. The lock is the
// system's lock on the file (filelock): a lock left by a dead process is free at once, and
// a live holder's lock is never taken over by its age (a takeover by age let two waiters
// both hold it: issue #83).
func lockFileAs(path string, busy i18n.Text) (func(), error) {
	return filelock.LockOr(path, lockWait, i18n.Errorf(busy))
}
