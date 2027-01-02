package approvalkey

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/filelock"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/safefile"
)

// TUILayoutFile is the file, in yugao's state folder, that keeps how the TUI's screens are
// laid out: how wide the left of its overview is
// (openspec/changes/archive/2026-12-23-overview-split design.md 3 章), and whether its diff is
// side by side (openspec/changes/archive/2027-01-02-side-diff design.md 7 章), one of each for every repository.
// It has nothing of the approvals: here only for the checks of the state folder's files.
const TUILayoutFile = "tui-layout.json"

const (
	maxTUILayoutDoc = 4 << 10
	// layoutLockWait is how long a write waits for another TUI's. It is not refused for the
	// lock (a file system may have none): it is only how the screen looks.
	layoutLockWait = 500 * time.Millisecond

	// The left's part of the width, in percent, as the TUI moves it (internal/tui's
	// overview): any other number of the file is not used.
	overviewLeftDefault = 40
	overviewLeftMin     = 20
	overviewLeftMax     = 80
	overviewLeftStep    = 5
)

// tuiLayout is what the file keeps.
type tuiLayout struct {
	left int // 0: none kept
	side bool
}

// tuiLayoutDoc is the file's form as it is written; an item not in it is as at first.
type tuiLayoutDoc struct {
	Version      int  `json:"version"`
	OverviewLeft int  `json:"overview_left,omitempty"`
	DiffSide     bool `json:"diff_side,omitempty"`
}

func validOverviewLeft(pct int) bool {
	return pct >= overviewLeftMin && pct <= overviewLeftMax && pct%overviewLeftStep == 0
}

// parseTUILayout is what the file's text b keeps, ok when it is of the form. Each item is
// looked at alone: one that cannot be used does not lose the others.
func parseTUILayout(b []byte) (got tuiLayout, ok bool) {
	var d struct {
		Version      int             `json:"version"`
		OverviewLeft json.RawMessage `json:"overview_left"`
		DiffSide     json.RawMessage `json:"diff_side"`
	}
	if json.Unmarshal(b, &d) != nil || d.Version != 1 {
		return got, false
	}
	var left int
	if json.Unmarshal(d.OverviewLeft, &left) == nil && validOverviewLeft(left) {
		got.left = left
	}
	var side bool
	if json.Unmarshal(d.DiffSide, &side) == nil {
		got.side = side
	}
	return got, true
}

// TUILayout is the layout in memory, read once and shared by all the screens of a TUI, and
// its file.
type TUILayout struct {
	path  string
	uid   int   // the user whose files are trusted (os.Getuid)
	place error // why there is no file (nil: there is a place for it)

	mu  sync.Mutex // now and set; never held while the file is written
	now tuiLayout
	set layoutSet

	saving sync.Mutex // one write at a time, held before mu
	told   layoutSet  // the items a failure was answered for (under saving)
}

// layoutSet is which items were set here and are not in the file yet.
type layoutSet struct{ left, side bool }

// NewTUILayout reads the layout of the file at path: as at first for a file that is not
// there, broken or not to be trusted (it is only how the screen looks). place is why there
// is no state folder (nil: path is good): the layout is then in memory only.
func NewTUILayout(path string, place error) *TUILayout {
	l := &TUILayout{path: path, uid: os.Getuid(), place: place}
	l.now, _ = l.read()
	return l
}

// OverviewLeft is the left's part of the overview, in percent.
func (l *TUILayout) OverviewLeft() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.now.left == 0 {
		return overviewLeftDefault
	}
	return l.now.left
}

// SetOverviewLeft changes it in memory; Save writes it. A number out of its form is not
// taken.
func (l *TUILayout) SetOverviewLeft(pct int) {
	if !validOverviewLeft(pct) {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now.left, l.set.left = pct, true
}

// DiffSide is whether the diff is shown side by side.
func (l *TUILayout) DiffSide() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.now.side
}

// SetDiffSide changes it in memory; Save writes it.
func (l *TUILayout) SetDiffSide(on bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now.side, l.set.side = on, true
}

// Save writes to the file the items that were set here and are not written yet, the others
// as the file has them by then: a TUI does not undo what another one set. The first failure
// of an item is answered, the later ones are not (the user is told once of each); each Save
// tries again.
func (l *TUILayout) Save() error {
	l.saving.Lock()
	defer l.saving.Unlock()
	l.mu.Lock()
	now, set := l.now, l.set
	l.mu.Unlock()
	if set == (layoutSet{}) {
		return nil
	}
	if err := l.write(now, set); err != nil {
		told := layoutSet{left: l.told.left || set.left, side: l.told.side || set.side}
		if told == l.told {
			return nil
		}
		l.told = told
		return hidePath(err)
	}
	l.written(now, set)
	return nil
}

// written notes that the items set of now are in the file: one set meanwhile, to another
// value or for the first time, is still to be written.
func (l *TUILayout) written(now tuiLayout, set layoutSet) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if set.left && l.now.left == now.left {
		l.set.left = false
	}
	if set.side && l.now.side == now.side {
		l.set.side = false
	}
}

func (l *TUILayout) checkDir() error {
	dir := filepath.Dir(l.path)
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	return checkDirAs(tLayoutWhat, dir, fi, l.uid)
}

// read is what the file keeps: nothing for one that is not there, and with ok false for one
// that cannot be used.
func (l *TUILayout) read() (got tuiLayout, ok bool) {
	if l.place != nil || l.checkDir() != nil {
		return got, false
	}
	fi, err := os.Lstat(l.path)
	if errors.Is(err, fs.ErrNotExist) {
		return got, true
	}
	if err != nil || checkFileAs(tLayoutWhat, l.path, fi, l.uid) != nil {
		return got, false
	}
	b, err := readChecked(tLayoutWhat, l.path, fi, l.uid, maxTUILayoutDoc,
		i18n.Errorf(tFileSwapped, tLayoutWhat, shown(l.path)), i18n.Errorf(tFileTooLarge, shown(l.path)))
	if err != nil {
		return got, false
	}
	return parseTUILayout(b)
}

// write puts the items set of now in the file, through a new file next to it renamed over
// it. One's own regular file is replaced whatever it holds; a link, another kind of file,
// another user's file and a folder others may write are left alone.
func (l *TUILayout) write(now tuiLayout, set layoutSet) error {
	if l.place != nil {
		return l.place
	}
	dir := filepath.Dir(l.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := l.checkDir(); err != nil {
		return err
	}
	// From the read to the rename no other TUI writes, or what it set would be lost.
	if unlock, err := filelock.Lock(l.path+".lock", layoutLockWait, "busy"); err == nil {
		defer unlock()
	}
	switch fi, err := os.Lstat(l.path); {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	case fi.Mode()&fs.ModeSymlink != 0:
		return i18n.Errorf(tFileSymlink, tLayoutWhat, shown(l.path))
	case !fi.Mode().IsRegular():
		return i18n.Errorf(tFileNotRegular, tLayoutWhat, shown(l.path))
	case !safefile.OwnedBy(fi, l.uid):
		return i18n.Errorf(tFileNotMine, tLayoutWhat, shown(l.path))
	}
	// Of a file that cannot be used by now, what this TUI had of it stays.
	if kept, ok := l.read(); ok {
		if !set.left {
			now.left = kept.left
		}
		if !set.side {
			now.side = kept.side
		}
	}
	b, err := json.Marshal(tuiLayoutDoc{Version: 1, OverviewLeft: now.left, DiffSide: now.side})
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tui-layout-*") // (0600)
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, l.path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}
