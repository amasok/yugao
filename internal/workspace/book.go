package workspace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// Book is the host's registration as the cross-repo view and the status use it (#146):
// the one way wire reads and changes it. Its entries come from repos.toml, or, while
// there is none, from folders.toml, the old form, which is only read (Registry.Load); the
// first change moves it into repos.toml under the lock (Registry.change).
type Book interface {
	// Load reads the registration.
	Load() (Entries, error)
	// Lookup is the entry whose key is key (the first one), as Load reads it.
	Lookup(key string) (Entry, bool)
	// Folder is the folder the view was launched from ("" when none).
	Folder() string
	// Scan is what is right under Folder.
	Scan() (Scan, error)
	// Add registers e (Registry.Add, nothing of folders.toml left behind).
	Add(e Entry) error
	// Remove takes the entries whose key is key out.
	Remove(key string) error
	// Worktrees are the worktrees of the repository whose folder is path, under place
	// (Registry.RepoWorktrees).
	Worktrees(path, place string) (Worktrees, error)
	// SetWorktrees sets [planned] worktrees (Registry.SetPlanned).
	SetWorktrees(dir string) error
}

// NewBook is reg as a Book, launched from folder (nil when none). Load is kept between
// calls while the settings' folder, repos.toml and folders.toml look the same (os.Lstat),
// so reading N repositories does not read the registration N times.
func NewBook(reg *Registry, folder *Folder) *CachedBook {
	return &CachedBook{reg: reg, folder: folder}
}

// CachedBook is the Book of a Registry, with its last Load kept (NewBook).
type CachedBook struct {
	reg    *Registry
	folder *Folder

	mu   sync.RWMutex
	snap *bookSnapshot
}

var _ Book = (*CachedBook)(nil)

type fileStamp struct {
	exists  bool
	mode    fs.FileMode
	size    int64
	modNano int64
}

func lstatStamp(path string) (fileStamp, bool) {
	fi, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fileStamp{}, true
		}
		return fileStamp{}, false
	}
	return fileStamp{
		exists:  true,
		mode:    fi.Mode(),
		size:    fi.Size(),
		modNano: fi.ModTime().UnixNano(),
	}, true
}

type bookSnapshot struct {
	stamp [3]fileStamp
	es    Entries
	byKey map[string]Entry
}

func (b *CachedBook) currentStamp() ([3]fileStamp, bool) {
	var st [3]fileStamp
	dir := b.reg.dir
	if dir == "" {
		return st, false
	}
	var ok bool
	if st[0], ok = lstatStamp(dir); !ok {
		return st, false
	}
	if st[1], ok = lstatStamp(filepath.Join(dir, ReposFile)); !ok {
		return st, false
	}
	if st[2], ok = lstatStamp(filepath.Join(dir, FoldersFile)); !ok {
		return st, false
	}
	return st, true
}

func (b *CachedBook) invalidate() {
	b.mu.Lock()
	b.snap = nil
	b.mu.Unlock()
}

// snapshot is the registration as Load reads it, read again unless the files' stamps are
// those of the kept one. A refused registration, or a folders.toml that may not be used,
// is never kept.
func (b *CachedBook) snapshot() (*bookSnapshot, error) {
	stamp, stampOK := b.currentStamp()
	if stampOK {
		b.mu.RLock()
		s := b.snap
		b.mu.RUnlock()
		if b.fresh(s, stamp) {
			return s, nil
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	stamp, stampOK = b.currentStamp()
	if stampOK && b.fresh(b.snap, stamp) {
		return b.snap, nil
	}
	es, err := b.reg.Load()
	if err != nil {
		b.snap = nil
		return nil, err
	}
	byKey := make(map[string]Entry, len(es.Repos))
	for _, e := range es.Repos {
		k := e.Key()
		if _, ok := byKey[k]; !ok {
			byKey[k] = e
		}
	}
	s := &bookSnapshot{stamp: stamp, es: es, byKey: byKey}
	if stampOK && es.Refused == "" && es.Unmovable.Unusable == "" {
		b.snap = s
	} else {
		b.snap = nil
	}
	return s, nil
}

func (b *CachedBook) Load() (Entries, error) {
	s, err := b.snapshot()
	if err != nil {
		return Entries{}, err
	}
	es := s.es
	es.Repos = slices.Clone(s.es.Repos) // the kept one is not the caller's to change
	return es, nil
}

// fresh reports whether the kept s may be used for stamp: the files look the same, and
// none of its paths has come to hold the settings' folder since (a link on the way
// changed does not change the files' stamps; Registry.Load would refuse it, or leave that
// entry out of what folders.toml gives).
func (b *CachedBook) fresh(s *bookSnapshot, stamp [3]fileStamp) bool {
	return s != nil && s.stamp == stamp && b.reg.insideAny(s.es.Repos) == ""
}

func (b *CachedBook) Lookup(key string) (Entry, bool) {
	s, err := b.snapshot()
	if err != nil || s.es.Refused != "" {
		return Entry{}, false
	}
	e, ok := s.byKey[key]
	return e, ok
}

func (b *CachedBook) Folder() string {
	if b.folder == nil {
		return ""
	}
	return b.folder.Path()
}

// Scan is what is right under the launched folder; with none it is fs.ErrInvalid.
func (b *CachedBook) Scan() (Scan, error) {
	b.invalidate()
	if b.folder == nil {
		return Scan{}, fs.ErrInvalid
	}
	return b.folder.Scan()
}

func (b *CachedBook) Add(e Entry) error {
	defer b.invalidate()
	return b.reg.Add(e, false)
}

func (b *CachedBook) Remove(key string) error {
	defer b.invalidate()
	return b.reg.Remove(key, false)
}

func (b *CachedBook) Worktrees(path, place string) (Worktrees, error) {
	return b.reg.RepoWorktrees(path, place)
}

func (b *CachedBook) SetWorktrees(dir string) error {
	defer b.invalidate()
	return b.reg.SetPlanned(dir, false)
}
