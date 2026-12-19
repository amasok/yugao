package approvalkey

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

// OthersReadFile is the file that keeps when the other people's pull requests were last
// read by `yugao status --reviews` and get_status (openspec/changes/archive/2026-12-08-status-reviews
// design.md 3.1), in yugao's state folder: outside the repository, so that a sandbox
// cannot reset the gap. It keeps times and GitHub's points only: no pull request, title
// or login.
const OthersReadFile = "others-read.json"

// ReposReadFile is the file of the same form (an OthersGate) that keeps when each owner
// (lower case) was last read by `yugao repos search` and GitHub's pause
// (openspec/changes/archive/2026-12-14-ghq-anywhere design-github.md 2 章): owners' names and times only, no
// repository that was read.
const ReposReadFile = "repos-read.json"

// othersWhat is the file's name in the messages.
var othersWhat = tOthersWhat

// The bounds of the file.
const (
	MaxOthersReads   = 64
	maxOthersReadDoc = 64 << 10
)

// OthersRate is GitHub's points as last seen (Limit 0: not seen).
type OthersRate struct {
	Remaining int       `json:"remaining"`
	Limit     int       `json:"limit"`
	ResetAt   time.Time `json:"reset_at"`
}

// OthersRecord is what the file keeps: each scope's (a hash) last reading, each entry
// point's last refusal of organization teams, the pause after GitHub's rate limit and
// its length, and GitHub's points.
type OthersRecord struct {
	Reads      map[string]time.Time `json:"reads"`
	OrgRefused map[string]time.Time `json:"org_refused,omitempty"`
	Until      time.Time            `json:"until,omitzero"`
	BackoffSec int                  `json:"backoff_sec,omitempty"`
	Rate       OthersRate           `json:"rate,omitzero"`
}

type othersDoc struct {
	Version int `json:"version"`
	OthersRecord
}

// ErrOthersReadBroken is a file that could not be read (not JSON, too large): it was
// replaced with an empty one, used from the next reading on.
var ErrOthersReadBroken = i18n.Errorf(tOthersBroken)

// OthersGate keeps the readings' times in a file at path, which must not be inside any of
// inside (the repository's work tree and git folder).
type OthersGate struct {
	path   string
	inside []string
	uid    int // the user whose files are trusted (os.Getuid)
}

// NewOthersGate is the file at path, which must not be inside any of the repositories in
// (NoRepo for none; nil and a repository without its git folder panic).
func NewOthersGate(path string, in []Inside) *OthersGate {
	k := newKey(path, insideDirs("NewOthersGate", in)...)
	return &OthersGate{path: k.path, inside: k.inside, uid: k.uid}
}

// Update reads the record under the file's lock (3 seconds at most), gives it to fn, and
// writes it back when fn returns true, keeping the MaxOthersReads newest readings. A
// link, another user's file, a file others may read and a file inside the repository are
// refused; a broken one is replaced with an empty one (ErrOthersReadBroken), fn not
// called.
func (g *OthersGate) Update(fn func(r *OthersRecord) bool) (err error) {
	defer func() { err = hidePath(err) }()
	k := &Key{path: g.path, inside: g.inside, uid: g.uid}
	if err := k.checkPlace(); err != nil {
		return i18n.Errorf(tOthersInRepo, shown(g.path))
	}
	dir := filepath.Dir(g.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if err := checkDirAs(othersWhat, dir, fi, g.uid); err != nil {
		return err
	}
	unlock, err := lockFileAs(g.path+".lock", tOthersBusy)
	if err != nil {
		return err
	}
	defer unlock()
	rec, err := g.read()
	if errors.Is(err, ErrOthersReadBroken) {
		if werr := g.write(OthersRecord{}); werr != nil {
			return werr
		}
		return err
	}
	if err != nil {
		return err
	}
	if rec.Reads == nil {
		rec.Reads = map[string]time.Time{}
	}
	if rec.OrgRefused == nil {
		rec.OrgRefused = map[string]time.Time{}
	}
	if !fn(&rec) {
		return nil
	}
	return g.write(rec)
}

// read is the record of the file (an empty one when there is no file yet).
func (g *OthersGate) read() (OthersRecord, error) {
	fi, err := os.Lstat(g.path)
	if errors.Is(err, fs.ErrNotExist) {
		return OthersRecord{}, nil
	}
	if err != nil {
		return OthersRecord{}, err
	}
	if err := checkFileAs(othersWhat, g.path, fi, g.uid); err != nil {
		return OthersRecord{}, err
	}
	b, err := readChecked(othersWhat, g.path, fi, g.uid, maxOthersReadDoc,
		i18n.Errorf(tFileSwapped, othersWhat, shown(g.path)), ErrOthersReadBroken)
	if err != nil {
		return OthersRecord{}, err
	}
	var d othersDoc
	if json.Unmarshal(b, &d) != nil || d.Version != 1 {
		return OthersRecord{}, ErrOthersReadBroken
	}
	return d.OthersRecord, nil
}

// write writes rec to a new file next to the record and renames it over it.
func (g *OthersGate) write(rec OthersRecord) error {
	rec.Reads = newestTimes(rec.Reads, MaxOthersReads)
	if rec.Reads == nil {
		rec.Reads = map[string]time.Time{}
	}
	rec.OrgRefused = newestTimes(rec.OrgRefused, MaxOthersReads)
	if len(rec.OrgRefused) == 0 {
		rec.OrgRefused = nil
	}
	b, err := json.Marshal(othersDoc{Version: 1, OthersRecord: rec})
	if err != nil {
		return err
	}
	if len(b) > maxOthersReadDoc {
		return i18n.Errorf(tFileTooLarge, shown(g.path))
	}
	f, err := os.CreateTemp(filepath.Dir(g.path), ".others-read-*")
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
		err = os.Rename(tmp, g.path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// newestTimes keeps at most limit entries of m, the newest first.
func newestTimes(m map[string]time.Time, limit int) map[string]time.Time {
	if len(m) <= limit {
		return m
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return m[keys[i]].After(m[keys[j]]) })
	kept := make(map[string]time.Time, limit)
	for _, k := range keys[:limit] {
		kept[k] = m[k]
	}
	return kept
}
