package approvalkey

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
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
	staleLock         = 30 * time.Second
)

// ErrAgentSyncLimit is why an agent's sync is refused: AgentSyncsPerHour in the last hour.
type ErrAgentSyncLimit struct{ RetryAfter time.Duration }

func (e *ErrAgentSyncLimit) Error() string {
	m := int((e.RetryAfter + time.Minute - 1) / time.Minute)
	return fmt.Sprintf("取り込みの上限です。%d 分後に", max(m, 1))
}

// AgentSyncs counts the agents' syncs in a file at path, which must not be inside any of
// inside (the repository's work tree and git folder).
type AgentSyncs struct {
	path   string
	inside []string
	now    func() time.Time
}

// NewAgentSyncs is the count kept at path.
func NewAgentSyncs(path string, inside ...string) *AgentSyncs {
	k := New(path, inside...) // the same checks of where it is
	return &AgentSyncs{path: k.path, inside: k.inside, now: time.Now}
}

// Take counts one sync now, unless AgentSyncsPerHour were counted in the last hour
// (*ErrAgentSyncLimit, with when the oldest of them leaves the hour). The file is read and
// written under a lock, so that MCP servers running at once count together.
func (a *AgentSyncs) Take() error {
	k := &Key{path: a.path, inside: a.inside}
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
	if err := checkDir(dir, fi); err != nil {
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
	if len(kept) >= AgentSyncsPerHour {
		oldest := kept[len(kept)-AgentSyncsPerHour]
		if ahead {
			if err := a.write(kept); err != nil {
				return err
			}
		}
		return &ErrAgentSyncLimit{RetryAfter: agentSyncWindow - now.Sub(oldest)}
	}
	kept = append(kept, now)
	return a.write(kept)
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
	if err := checkFile(a.path, fi); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(a.path, os.O_RDONLY|noFollow, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxAgentSyncFile+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxAgentSyncFile {
		return nil, fmt.Errorf("%s が大きすぎます", a.path)
	}
	var d agentSyncDoc
	if err := json.Unmarshal(b, &d); err != nil {
		// A file that is not ours to read is not a reason to sync without a count: refuse.
		return nil, fmt.Errorf("%s を読めません: %w", a.path, err)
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

// lockFile takes the lock path (a file made with O_EXCL), waiting up to lockWait; a lock
// older than staleLock (its holder died) is taken over.
func lockFile(path string) (func(), error) {
	return lockFileAs(path, "取り込みの回数のファイルを、ほかのプロセスが使っています")
}

// lockFileAs is lockFile, saying busy when the lock is not had in time.
func lockFileAs(path, busy string) (func(), error) {
	deadline := time.Now().Add(lockWait)
	for {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY|noFollow, 0o600)
		if err == nil {
			// The lock holds a random mark, and is removed only while it still holds it: a
			// holder slower than staleLock does not remove the lock another took over.
			mark := rand.Text()
			_, werr := f.WriteString(mark)
			f.Close()
			if werr != nil {
				os.Remove(path)
				return nil, werr
			}
			return func() {
				if b, err := os.ReadFile(path); err == nil && string(b) == mark {
					os.Remove(path)
				}
			}, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		if fi, err := os.Lstat(path); err == nil && fi.Mode().IsRegular() && time.Since(fi.ModTime()) > staleLock {
			os.Remove(path)
			continue
		}
		if time.Now().After(deadline) {
			return nil, errors.New(busy)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
