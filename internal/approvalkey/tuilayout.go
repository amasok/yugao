package approvalkey

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/safefile"
)

// TUILayoutFile is the file, in yugao's state folder, that keeps how wide the left of the
// TUI's overview is (openspec/changes/archive/2026-12-23-overview-split design.md 3 章): one number for every
// repository. It has nothing of the approvals: here only for the checks of the state
// folder's files.
const TUILayoutFile = "tui-layout.json"

const (
	maxTUILayoutDoc = 4 << 10

	// The left's part of the width, in percent, as the TUI moves it (internal/tui's
	// overview): any other number of the file is not used.
	overviewLeftDefault = 40
	overviewLeftMin     = 20
	overviewLeftMax     = 80
	overviewLeftStep    = 5
)

type tuiLayoutDoc struct {
	Version      int `json:"version"`
	OverviewLeft int `json:"overview_left"`
}

func validOverviewLeft(pct int) bool {
	return pct >= overviewLeftMin && pct <= overviewLeftMax && pct%overviewLeftStep == 0
}

// TUILayout is the layout in memory, read once and shared by all the screens of a TUI, and
// its file.
type TUILayout struct {
	path  string
	uid   int   // the user whose files are trusted (os.Getuid)
	place error // why there is no file (nil: there is a place for it)

	mu    sync.Mutex // left and dirty; never held while the file is written
	left  int
	dirty bool // set here and not in the file yet

	saving sync.Mutex // one write at a time, held before mu
	told   bool       // a failure was answered (under saving)
}

// NewTUILayout reads the layout of the file at path: the default for a file that is not
// there, broken or not to be trusted (it is only how the screen looks). place is why there
// is no state folder (nil: path is good): the layout is then in memory only.
func NewTUILayout(path string, place error) *TUILayout {
	l := &TUILayout{path: path, uid: os.Getuid(), place: place}
	l.left = l.read()
	return l
}

// OverviewLeft is the left's part of the overview, in percent.
func (l *TUILayout) OverviewLeft() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.left
}

// SetOverviewLeft changes it in memory; Save writes it. A number out of its form is not
// taken.
func (l *TUILayout) SetOverviewLeft(pct int) {
	if !validOverviewLeft(pct) {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.left, l.dirty = pct, true
}

// Save writes the number of now to the file when it was set here and is not written yet: a
// TUI that did not touch it does not undo another's. The first failure is answered, the
// later ones are not (the user is told once); each Save tries again.
func (l *TUILayout) Save() error {
	l.saving.Lock()
	defer l.saving.Unlock()
	l.mu.Lock()
	left, dirty := l.left, l.dirty
	l.mu.Unlock()
	if !dirty {
		return nil
	}
	if err := l.write(left); err != nil {
		if l.told {
			return nil
		}
		l.told = true
		return hidePath(err)
	}
	l.mu.Lock()
	if l.left == left {
		l.dirty = false
	}
	l.mu.Unlock()
	return nil
}

func (l *TUILayout) checkDir() error {
	dir := filepath.Dir(l.path)
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	return checkDirAs(tLayoutWhat, dir, fi, l.uid)
}

// read is the file's number, the default when it cannot be used.
func (l *TUILayout) read() int {
	if l.place != nil || l.checkDir() != nil {
		return overviewLeftDefault
	}
	fi, err := os.Lstat(l.path)
	if err != nil || checkFileAs(tLayoutWhat, l.path, fi, l.uid) != nil {
		return overviewLeftDefault
	}
	b, err := readChecked(tLayoutWhat, l.path, fi, l.uid, maxTUILayoutDoc,
		i18n.Errorf(tFileSwapped, tLayoutWhat, shown(l.path)), i18n.Errorf(tFileTooLarge, shown(l.path)))
	if err != nil {
		return overviewLeftDefault
	}
	var d tuiLayoutDoc
	if json.Unmarshal(b, &d) != nil || d.Version != 1 || !validOverviewLeft(d.OverviewLeft) {
		return overviewLeftDefault
	}
	return d.OverviewLeft
}

// write writes left to a new file next to the file and renames it over it. One's own
// regular file is replaced whatever it holds; a link, another kind of file, another user's
// file and a folder others may write are left alone.
func (l *TUILayout) write(left int) error {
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
	b, err := json.Marshal(tuiLayoutDoc{Version: 1, OverviewLeft: left})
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
