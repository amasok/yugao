package approvalkey

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// OthersReadFile is the file that keeps when the other people's pull requests were last
// read by `yugao status --reviews` and get_status (openspec/changes/archive/2026-12-08-status-reviews
// design.md 3.1), in yugao's state folder: outside the repository, so that a sandbox
// cannot reset the gap. It keeps times and GitHub's points only: no pull request, title
// or login.
const OthersReadFile = "others-read.json"

// othersWhat is the file's name in the messages.
const othersWhat = "読んだ時刻のファイル"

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

// OthersRecord is what the file keeps: each scope's (a hash) last reading, the pause after
// GitHub's rate limit and its length, and GitHub's points.
type OthersRecord struct {
	Reads      map[string]time.Time `json:"reads"`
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
var ErrOthersReadBroken = errors.New("読んだ時刻のファイルが壊れていたので、空にしました。次から読めます")

// OthersGate keeps the readings' times in a file at path, which must not be inside any of
// inside (the repository's work tree and git folder).
type OthersGate struct {
	path   string
	inside []string
}

// NewOthersGate is the file at path.
func NewOthersGate(path string, inside ...string) *OthersGate {
	k := New(path, inside...)
	return &OthersGate{path: k.path, inside: k.inside}
}

// Update reads the record under the file's lock (3 seconds at most), gives it to fn, and
// writes it back when fn returns true, keeping the MaxOthersReads newest readings. A
// link, another user's file, a file others may read and a file inside the repository are
// refused; a broken one is replaced with an empty one (ErrOthersReadBroken), fn not
// called.
func (g *OthersGate) Update(fn func(r *OthersRecord) bool) error {
	k := &Key{path: g.path, inside: g.inside}
	if err := k.checkPlace(); err != nil {
		return fmt.Errorf("%s がリポジトリの中にあるので使いません。XDG_STATE_HOME をリポジトリの外にしてください", g.path)
	}
	dir := filepath.Dir(g.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if err := checkDirAs(othersWhat, dir, fi); err != nil {
		return err
	}
	unlock, err := lockFileAs(g.path+".lock", "読んだ時刻のファイルを、ほかのプロセスが使っています")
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
	if err := checkFileAs(othersWhat, g.path, fi); err != nil {
		return OthersRecord{}, err
	}
	f, err := os.OpenFile(g.path, os.O_RDONLY|noFollow, 0)
	if err != nil {
		return OthersRecord{}, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxOthersReadDoc+1))
	if err != nil {
		return OthersRecord{}, err
	}
	var d othersDoc
	if len(b) > maxOthersReadDoc || json.Unmarshal(b, &d) != nil || d.Version != 1 {
		return OthersRecord{}, ErrOthersReadBroken
	}
	return d.OthersRecord, nil
}

// write writes rec to a new file next to the record and renames it over it.
func (g *OthersGate) write(rec OthersRecord) error {
	if len(rec.Reads) > MaxOthersReads {
		keys := make([]string, 0, len(rec.Reads))
		for k := range rec.Reads {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return rec.Reads[keys[i]].After(rec.Reads[keys[j]]) })
		kept := make(map[string]time.Time, MaxOthersReads)
		for _, k := range keys[:MaxOthersReads] {
			kept[k] = rec.Reads[k]
		}
		rec.Reads = kept
	}
	if rec.Reads == nil {
		rec.Reads = map[string]time.Time{}
	}
	b, err := json.Marshal(othersDoc{Version: 1, OthersRecord: rec})
	if err != nil {
		return err
	}
	if len(b) > maxOthersReadDoc {
		return fmt.Errorf("%s が大きすぎます", g.path)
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
