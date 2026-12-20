package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/xdg"
)

// The checked copies a diff reads (checkedStore, ADR 0100) are folders of yugao's own in
// its cache folder, 0700 (checkedStoreRoot, #179, #232):
//   - the same base and head of the same repository, asked again within a short while (an
//     agent paging get_diff, the TUI drawing a diff again), are handed the copy already
//     checked, not checked again. Only a check that passed is kept, under exactly the ids
//     it checked; any other pair is checked anew. What the copy holds are the bytes that
//     hashed to their ids, in a folder outside the repository that the sandbox cannot
//     write, so handing it out again shows what was checked.
//   - a copy left behind by a process that was killed is removed by the next one, the
//     first time it makes a copy: only a folder with yugao's name and mark, owned by this
//     user, and older than any copy in use can be.

const (
	// storePrefix begins the name of every checked copy's folder.
	storePrefix = "yugao-objects-"
	// storeMark is the file every checked copy's folder holds, written before anything
	// else: a folder without it is not removed as stale.
	storeMark = "yugao-checked-objects"
	// checkedStoreTTL is how long a checked copy is handed out again for the same pair.
	checkedStoreTTL = time.Minute
	// maxCachedStores is the most checked copies kept for reuse at a time (each can be up
	// to the check's 1 GiB): past it, the oldest is let go.
	maxCachedStores = 4
	// staleStoreAge is the age past which a checked copy's folder is a leftover: far past
	// checkedStoreTTL and the longest a diff reads one (callTimeout), so no process is
	// still using it.
	staleStoreAge = time.Hour
)

// storeRootName is the folder, in yugao's cache folder, the checked copies are made in.
const storeRootName = "checked-objects"

// checkedStores are the checked copies kept for reuse by this process.
var checkedStores = newStoreCache(checkedStoreTTL, maxCachedStores)

// checkedStore checks every object git diff base head reads (treesOf) and writes them to
// the objects folder of a new bare repository of yugao's own (outside the repository,
// checkedGitDir), for the diff to read alone: what it shows is what was checked, and
// nothing the sandbox can write (the repository's settings, info/attributes, its index
// and working tree) is read. A copy checked for the same repository, base and head a
// moment ago is handed out again (checkedStores). done says the caller is through with
// the folder.
//
// The copies are made in checkedStoreRoot, a folder of this user's that no one else can
// write (#232). When it cannot be had (no home folder, or the folder is not private), a
// copy is made in the temporary folder for this diff alone, and never handed out again:
// a copy another can replace there after its check is not shown twice.
func (r *Repo) checkedStore(ctx context.Context, base, head string) (gitDir string, done func(), err error) {
	root, private := checkedStoreRoot(r.env)
	if !private {
		sweepOnceIn(os.TempDir())
		gitDir, err = r.newCheckedStore(ctx, "", base, head)
		if err != nil {
			return "", nil, err
		}
		return gitDir, onceFunc(func() { _ = os.RemoveAll(gitDir) }), nil
	}
	sweepOnceIn(root)
	// The copies an earlier version left in the temporary folder, for a while.
	sweepOnceIn(os.TempDir())
	key := storeKey{common: r.common, base: base, head: head}
	if gitDir, done, ok := checkedStores.get(key); ok {
		return gitDir, done, nil
	}
	gitDir, err = r.newCheckedStore(ctx, root, base, head)
	if err != nil {
		return "", nil, err
	}
	gitDir, done = checkedStores.put(key, gitDir)
	return gitDir, done, nil
}

// checkedStoreRoot is the folder the checked copies are made in: storeRootName in yugao's
// cache folder (xdg.CacheDir of e), made 0700 if missing. private is false when the cache
// folder is not known (no absolute home folder) or either folder is not a folder of this
// user's (not a link) that no one else can write: yugao's cache folder writable by no
// one else, the copies' folder open to no one else.
func checkedStoreRoot(e env.Env) (root string, private bool) {
	cache := xdg.CacheDir(e)
	if cache == "" {
		return "", false
	}
	root = filepath.Join(cache, storeRootName)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", false
	}
	for _, c := range []struct {
		dir  string
		deny os.FileMode
	}{{cache, 0o022}, {root, 0o077}} {
		fi, err := os.Lstat(c.dir)
		if err != nil || !fi.IsDir() || !ownedByMe(fi) || !permDenies(fi, c.deny) {
			return "", false
		}
	}
	return root, true
}

// sweptRoots are the folders whose leftover copies this process swept already.
var sweptRoots sync.Map

// sweepOnceIn sweeps the leftover copies in root once a process, before its first copy
// there.
func sweepOnceIn(root string) {
	if _, done := sweptRoots.LoadOrStore(root, true); !done {
		sweepStaleStores(root, time.Now())
	}
}

// newCheckedStore makes a checked copy for base..head in root ("" for the temporary
// folder): a new folder, marked as yugao's (storeMark), made a bare repository holding the
// checked objects. On an error, nothing is left.
func (r *Repo) newCheckedStore(ctx context.Context, root, base, head string) (string, error) {
	var s oidSet
	if err := r.treesOf(ctx, &s, base, head); err != nil {
		return "", err
	}
	gitDir, err := os.MkdirTemp(root, storePrefix)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(gitDir, storeMark), nil, 0o600); err != nil {
		_ = os.RemoveAll(gitDir)
		return "", err
	}
	if err := checkedGitDir(gitDir, len(base) == 64); err != nil {
		_ = os.RemoveAll(gitDir)
		return "", err
	}
	if err := r.checkInto(ctx, s.list, filepath.Join(gitDir, "objects")); err != nil {
		_ = os.RemoveAll(gitDir)
		return "", err
	}
	return gitDir, nil
}

// DropCheckedStores lets go of the checked copies kept for reuse: each is removed now, or
// when its last user is through. A process calls it before it exits.
func DropCheckedStores() { checkedStores.dropAll() }

// storeKey is what a checked copy was checked for: exactly these ids, in this repository.
type storeKey struct{ common, base, head string }

// storeEntry is a checked copy kept for reuse.
type storeEntry struct {
	gitDir  string
	users   int  // the callers not yet through with it
	dropped bool // no longer handed out: removed when users is 0
	// made is when the copy was kept, by the wall clock (no monotonic reading): the timer
	// that lets it go counts on a clock that stops while the computer sleeps, the sweep of
	// other processes on the folder's time, so past ttl by this one it is no more handed
	// out.
	made time.Time
}

// storeCache keeps checked copies for ttl after they are made, at most max at a time.
type storeCache struct {
	ttl time.Duration
	max int

	mu      sync.Mutex
	entries map[storeKey]*storeEntry
	order   []storeKey // oldest first
}

func newStoreCache(ttl time.Duration, max int) *storeCache {
	return &storeCache{ttl: ttl, max: max, entries: map[storeKey]*storeEntry{}}
}

// get hands out the copy kept for key, if one is.
func (c *storeCache) get(key storeKey) (string, func(), bool) {
	c.mu.Lock()
	e := c.entries[key]
	if e == nil {
		c.mu.Unlock()
		return "", nil, false
	}
	if age := time.Now().Round(0).Sub(e.made); age >= c.ttl || age < 0 {
		remove := c.dropLocked(key)
		c.mu.Unlock()
		removeAll(remove)
		return "", nil, false
	}
	defer c.mu.Unlock()
	e.users++
	return e.gitDir, c.release(e), true
}

// put keeps gitDir, just made and checked for key, and hands it out. When another copy
// was kept for key meanwhile (a check run at the same time), gitDir is not kept: it is
// removed when its caller is through.
func (c *storeCache) put(key storeKey, gitDir string) (string, func()) {
	c.mu.Lock()
	if c.ttl <= 0 || c.max <= 0 || c.entries[key] != nil {
		c.mu.Unlock()
		return gitDir, onceFunc(func() { _ = os.RemoveAll(gitDir) })
	}
	e := &storeEntry{gitDir: gitDir, users: 1, made: time.Now().Round(0)}
	c.entries[key] = e
	c.order = append(c.order, key)
	var remove []string
	for len(c.order) > c.max {
		remove = append(remove, c.dropLocked(c.order[0])...)
	}
	c.mu.Unlock()
	removeAll(remove)
	time.AfterFunc(c.ttl, func() {
		c.mu.Lock()
		var remove []string
		if c.entries[key] == e {
			remove = c.dropLocked(key)
		}
		c.mu.Unlock()
		removeAll(remove)
	})
	return gitDir, c.release(e)
}

// release is the done of one handing out of e.
func (c *storeCache) release(e *storeEntry) func() {
	return onceFunc(func() {
		c.mu.Lock()
		e.users--
		idle := e.dropped && e.users == 0
		c.mu.Unlock()
		if idle {
			_ = os.RemoveAll(e.gitDir)
		}
	})
}

// dropLocked stops handing out key's copy, and returns its folder when no one uses it
// (to remove once c.mu is let go).
func (c *storeCache) dropLocked(key storeKey) []string {
	e := c.entries[key]
	if e == nil {
		return nil
	}
	delete(c.entries, key)
	for i, k := range c.order {
		if k == key {
			c.order = append(c.order[:i], c.order[i+1:]...)
			break
		}
	}
	e.dropped = true
	if e.users == 0 {
		return []string{e.gitDir}
	}
	return nil
}

// forget stops handing out the copies kept for the repository at common (a test reading
// a repository again as a new process would).
func (c *storeCache) forget(common string) {
	c.mu.Lock()
	var remove []string
	for _, k := range append([]storeKey(nil), c.order...) {
		if k.common == common {
			remove = append(remove, c.dropLocked(k)...)
		}
	}
	c.mu.Unlock()
	removeAll(remove)
}

// dropAll stops handing out every copy kept.
func (c *storeCache) dropAll() {
	c.mu.Lock()
	var remove []string
	for len(c.order) > 0 {
		remove = append(remove, c.dropLocked(c.order[0])...)
	}
	c.mu.Unlock()
	removeAll(remove)
}

func removeAll(dirs []string) {
	for _, d := range dirs {
		_ = os.RemoveAll(d)
	}
}

func onceFunc(f func()) func() {
	var once sync.Once
	return func() { once.Do(f) }
}

// sweepStaleStores removes, from root, the checked copies a process left behind (killed
// before it removed them): a folder (not a link to one) named storePrefix…, owned by this
// user, holding the storeMark file, both last changed more than staleStoreAge before now.
// A younger copy may be in use by another process, and is left.
func sweepStaleStores(root string, now time.Time) {
	ents, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, de := range ents {
		if !strings.HasPrefix(de.Name(), storePrefix) {
			continue
		}
		dir := filepath.Join(root, de.Name())
		fi, err := os.Lstat(dir)
		if err != nil || !fi.IsDir() || !ownedByMe(fi) || now.Sub(fi.ModTime()) < staleStoreAge {
			continue
		}
		mark, err := os.Lstat(filepath.Join(dir, storeMark))
		if err != nil || !mark.Mode().IsRegular() || now.Sub(mark.ModTime()) < staleStoreAge {
			continue
		}
		_ = os.RemoveAll(dir)
	}
}
