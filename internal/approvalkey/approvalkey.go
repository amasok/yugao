// Package approvalkey is the key only the host has, that signs the user's approvals
// (ADR 0100 の 7, design.md 7.5): with Docker Sandboxes the agent can write the store in
// .git/yugao, but not the key, which lives outside the workspace, so a row it adds to the
// outbox has no valid signature and is not sent.
//
// The key is $XDG_CONFIG_HOME/yugao/approval.key (0600). The package also keeps the other
// small files that must be out of a repository's reach, checked the same way:
//   - web-credentials.json: the browser's passkeys, with an HMAC of the key (WebCredentials);
//   - in the state folder, agent-sync.json: how often the agents read GitHub (AgentSyncs);
//     others-read.json: when `status --reviews` and get_status last read it, and GitHub's
//     limit (OthersGate: times and GitHub's points only, no pull request, title or login);
//     repos-read.json and auto-request.json, of the same form: when `repos search` read each
//     owner, and since when [agent] auto_request is on; chrome-writes.json:
//     the writes of Chrome's host, counted across its processes (ChromeWrites);
//     agent-seen.json and agent-watch.json: when an agent was seen, and who waits;
//     tui-layout.json: how the TUI's overview and diff are laid out (TUILayout).
package approvalkey

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/amasok/yugao/internal/filelock"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/safefile"
)

// FileName is the key's file in yugao's config folder.
const FileName = "approval.key"

// Size is the key's length in bytes.
const Size = 32

// Key is the key file at a path. It is read on every use, so that a key that was changed,
// widened or replaced by a link is noticed.
type Key struct {
	path   string
	inside []string // folders the key must not be in (the repository's)
	uid    int      // the user whose files are trusted (os.Getuid; a test pretends another)
	// write writes a new key to its temporary file (nil: writeKey). A test looks at the
	// key's place while it is being written.
	write func(f *os.File, key []byte) error
	// noLock: the last Revoke did not have the list's lock.
	noLock atomic.Bool
}

// Inside is the repository a file must not be in: a sandboxed agent can write it.
type Inside struct {
	Top    string // the work tree ("" for a bare repository)
	Common string // the git folder (required)
	// Folder is a folder holding the repository that an agent may write too (the
	// cross-repo view's opened folder; "" for none).
	Folder string
}

// New is the key at path, which must not be inside the repository in (its work tree and
// git folder: a sandboxed agent can write them). in.Common is required: a key used with
// no repository is NewOutsideRepo's, said so where it is made (#130).
func New(path string, in Inside) *Key {
	if in.Common == "" {
		panic("approvalkey.New: the repository's git folder is not given")
	}
	return newKey(path, in.Top, in.Common, in.Folder)
}

// NewOutsideRepo is the key at path where no repository is open (the cross-repo view):
// there is no folder to keep it out of, and it is checked as anywhere else (not a link,
// the user's own, 0600).
func NewOutsideRepo(path string) *Key { return newKey(path) }

// NoRepo is the repositories of a file kept where no repository is open (no folder to
// keep it out of): the explicit empty list NewAgentSyncs and NewOthersGate take, apart
// from a list that was forgotten (nil).
func NoRepo() []Inside { return []Inside{} }

// insideDirs is the folders of the repositories in, which fn was given: in must not be
// nil (NoRepo for none, #128) and each repository's git folder is required, as in New
// (#130).
func insideDirs(fn string, in []Inside) []string {
	if in == nil {
		panic("approvalkey." + fn + ": the repositories are not given (NoRepo for none)")
	}
	var dirs []string
	for _, r := range in {
		if r.Common == "" {
			panic("approvalkey." + fn + ": a repository's git folder is not given")
		}
		dirs = append(dirs, r.Top, r.Common, r.Folder)
	}
	return dirs
}

// newKey is the key at path, which must not be inside any of inside ("" is skipped).
func newKey(path string, inside ...string) *Key {
	var dirs []string
	for _, d := range inside {
		if d != "" {
			dirs = append(dirs, d)
		}
	}
	return &Key{path: path, inside: dirs, uid: os.Getuid()}
}

// Path is the key's file.
func (k *Key) Path() string { return k.path }

// ErrNoKey is why an approval cannot be checked: there is no key yet.
var ErrNoKey = i18n.Errorf(tNoKey)

// Sign is the HMAC-SHA256 of msg (hex), making the key first if there is none.
func (k *Key) Sign(msg []byte) (string, error) {
	key, err := k.load(true)
	if err != nil {
		return "", err
	}
	return mac(key, msg), nil
}

// Verify reports whether sig is msg's signature. It does not make a key: with none, no
// signature is valid (ErrNoKey).
func (k *Key) Verify(msg []byte, sig string) (bool, error) {
	key, err := k.load(false)
	if err != nil {
		return false, err
	}
	want, err := hex.DecodeString(sig)
	if err != nil || len(want) != sha256.Size {
		return false, nil
	}
	got, _ := hex.DecodeString(mac(key, msg))
	return hmac.Equal(got, want), nil
}

// Check reads the key as Verify does, without making one: ErrNoKey with none, and the
// place's errors (a link, another user's, others may read it, inside the repository).
// `yugao web` starts only when it passes (openspec/changes/archive/2026-12-07-web-approval design.md 1 章).
func (k *Key) Check() error {
	_, err := k.load(false)
	return err
}

func mac(key, msg []byte) string {
	h := hmac.New(sha256.New, key)
	h.Write(msg)
	return hex.EncodeToString(h.Sum(nil))
}

// load reads the key, making it when make is set and there is none.
func (k *Key) load(make bool) (_ []byte, err error) {
	defer func() { err = hidePath(err) }()
	if err := k.checkPlace(); err != nil {
		return nil, err
	}
	key, err := k.read()
	if errors.Is(err, fs.ErrNotExist) {
		if !make {
			return nil, ErrNoKey
		}
		if err := k.create(); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, i18n.Errorf(tKeyNotMade, err)
		}
		key, err = k.read()
	}
	return key, err
}

// checkPlace refuses a key inside the repository.
func (k *Key) checkPlace() error {
	p, err := filepath.Abs(k.path)
	if err != nil {
		return err
	}
	for _, d := range k.inside {
		for _, dd := range []string{d, realPath(d)} {
			ad, err := filepath.Abs(dd)
			if err != nil {
				continue
			}
			for _, pp := range []string{p, realPath(p)} {
				if safefile.Within(pp, ad) {
					return i18n.Errorf(tKeyInRepo, shown(k.path))
				}
			}
		}
	}
	return nil
}

// realPath is p without symbolic links, as far as it exists: the part not made yet is
// joined to the real path of the folder above it that is.
func realPath(p string) string {
	rest := ""
	for q := p; ; {
		if r, err := filepath.EvalSymlinks(q); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(q)
		if parent == q {
			return p
		}
		rest = filepath.Join(filepath.Base(q), rest)
		q = parent
	}
}

// RevokedFile is the list of the approvals that may no longer be sent (discarded, or
// done), next to the key: the store's state of an operation can be written by a sandboxed
// agent, this list cannot.
const RevokedFile = "revoked-approvals"

// maxRevoked bounds the list read (an id and a newline each: some 100,000 approvals).
const maxRevoked = 4 << 20

// nearRevoked is the size from which the user is told that the list nears maxRevoked
// (#239): some 10,000 approvals before it.
const nearRevoked = maxRevoked / 10 * 9

// RevokedNearFull reports whether the list of the revoked nears the size past which Revoke
// writes no more. A list that cannot be looked at is not near it: Revoked and Revoke tell
// what is wrong with it.
func (k *Key) RevokedNearFull() bool {
	fi, err := os.Lstat(filepath.Join(filepath.Dir(k.path), RevokedFile))
	return err == nil && fi.Mode().IsRegular() && fi.Size() >= nearRevoked
}

// Revoke adds approval id to the list of those not to send again.
func (k *Key) Revoke(id string) (err error) {
	defer func() { err = hidePath(err) }()
	if !validID(id) {
		return i18n.Errorf(tBadID)
	}
	if err := k.checkPlace(); err != nil {
		return err
	}
	if _, err := k.load(true); err != nil {
		return err // the folder is checked and made with the key
	}
	path := filepath.Join(filepath.Dir(k.path), RevokedFile)
	// The size is checked and the id written under a lock, so that processes revoking at
	// once do not go past maxRevoked together (#239). A lock not had (a file system without
	// flock) does not stop the revocation: one not written is worse than a list a few ids
	// too long. After one not had, the next are tried without waiting until one is: a send
	// that revokes many waits lockWait once.
	wait := lockWait
	if k.noLock.Load() {
		wait = 0
	}
	unlock, lerr := filelock.Lock(path+".lock", wait, "busy")
	k.noLock.Store(lerr != nil)
	if lerr == nil {
		defer unlock()
	}
	if fi, err := os.Lstat(path); err == nil {
		if err := checkFile(path, fi, k.uid); err != nil {
			return err
		}
		// A list past what is read (maxRevoked) could not be read again, and every
		// approval would be held: it is not written past it (#231).
		if fi.Size()+int64(len(id))+1 > maxRevoked {
			return i18n.Errorf(tFileTooLarge, shown(path))
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY|noFollow, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(id + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// Revoked reports whether approval id was revoked.
func (k *Key) Revoked(id string) (bool, error) {
	lines, err := k.revokedLines()
	if err != nil {
		return false, err
	}
	for _, line := range lines {
		if line == id {
			return true, nil
		}
	}
	return false, nil
}

// RevokedIDs are every id revoked, read at once: for looking at many (#231).
func (k *Key) RevokedIDs() (map[string]bool, error) {
	lines, err := k.revokedLines()
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(lines))
	for _, line := range lines {
		if line != "" {
			out[line] = true
		}
	}
	return out, nil
}

// revokedLines are the lines of the list of those revoked (none when there is no list).
func (k *Key) revokedLines() (_ []string, err error) {
	defer func() { err = hidePath(err) }()
	if err := k.checkPlace(); err != nil {
		return nil, err
	}
	path := filepath.Join(filepath.Dir(k.path), RevokedFile)
	fi, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := checkFile(path, fi, k.uid); err != nil {
		return nil, err
	}
	b, err := readChecked(tKeyWhat, path, fi, k.uid, maxRevoked,
		i18n.Errorf(tFileSwapped, tKeyWhat, shown(path)), i18n.Errorf(tFileTooLarge, shown(path)))
	if err != nil {
		return nil, err
	}
	return strings.Split(string(b), "\n"), nil
}

// validID: an approval's id (apv_ and letters, digits), or one of its operations, the
// approval's id and "#<seq>" (openspec/changes/archive/2026-12-05-request-reviewers design.md 5.2),
// or the cleanup after its merge, "#cleanup" (outbox.RevokeCleanupID).
func validID(id string) bool {
	if a, seq, ok := strings.Cut(id, "#"); ok {
		if seq != "cleanup" && (seq == "" || len(seq) > 2 || seq[0] == '0' || strings.Trim(seq, "0123456789") != "") {
			return false
		}
		id = a
	}
	if !strings.HasPrefix(id, "apv_") || len(id) > 64 || len(id) <= 4 {
		return false
	}
	for _, c := range id[4:] {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// readChecked reads the file what at path, looked at as fi and checked already
// (checkFileAs): opened without following a link or waiting on a FIFO, the same file of
// the user uid's, at most max bytes (else tooLarge).
func readChecked(what i18n.Text, path string, fi fs.FileInfo, uid int, max int64, swapped, tooLarge error) ([]byte, error) {
	b, _, err := safefile.ReadSeen(path, fi, safefile.Policy{
		Max:   max,
		Owner: func(fi fs.FileInfo) bool { return safefile.OwnedBy(fi, uid) },
		Errors: safefile.Errors{
			Link:       i18n.Errorf(tFileSymlink, what, shown(path)),
			NotRegular: i18n.Errorf(tFileNotRegular, what, shown(path)),
			Swapped:    swapped,
			NotMine:    i18n.Errorf(tFileNotMine, what, shown(path)),
			TooLarge:   tooLarge,
		},
	})
	return b, err
}

// read reads the key, refusing a link, another user's file, a file others can read or
// one of the wrong size.
func (k *Key) read() ([]byte, error) {
	dir := filepath.Dir(k.path)
	if fi, err := os.Lstat(dir); err == nil {
		if err := checkDir(dir, fi, k.uid); err != nil {
			return nil, err
		}
	}
	fi, err := os.Lstat(k.path)
	if err != nil {
		return nil, err
	}
	if err := checkFile(k.path, fi, k.uid); err != nil {
		return nil, err
	}
	b, err := readChecked(tKeyWhat, k.path, fi, k.uid, Size,
		i18n.Errorf(tKeySwapped, shown(k.path)), i18n.Errorf(tKeySize, shown(k.path)))
	if err != nil {
		return nil, err
	}
	if len(b) != Size {
		return nil, i18n.Errorf(tKeySize, shown(k.path))
	}
	return b, nil
}

// writeKey writes the new key to its temporary file (Key.write, unless a test set another
// to look at the key's place while it is being written).
func writeKey(f *os.File, key []byte) error {
	_, err := f.Write(key)
	return err
}

// create writes a new random key, only the user's. The key is written whole to a
// temporary file first and then linked to its name, which fails if the name is taken:
// another process never sees a half-written key, and when several make one at once, one
// key wins and all of them read it (Issue #33).
func (k *Key) create() (err error) {
	defer func() { err = hidePath(err) }()
	dir := filepath.Dir(k.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if err := checkDir(dir, fi, k.uid); err != nil {
		return err
	}
	key := make([]byte, Size)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	defer zero(key)
	// CreateTemp opens a new name with O_EXCL (never through a link) and mode 0600.
	f, err := os.CreateTemp(dir, "."+FileName+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	write := k.write
	if write == nil {
		write = writeKey
	}
	err = write(f, key)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	// link does not replace a name that is taken, even by a dangling link (ErrExist).
	if err := os.Link(tmp, k.path); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return err
		}
		return i18n.Errorf(tNoHardLink, hidePath(err))
	}
	syncDir(dir)
	return nil
}

// syncDir makes the folder's new entry durable, where the system allows it.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
}

// checkDir checks the key's folder dir, looked at as fi: not a link, a folder of the user
// uid's (os.Getuid, but for the tests) that neither the group nor others may write.
func checkDir(dir string, fi fs.FileInfo, uid int) error {
	return checkDirAs(tKeyWhat, dir, fi, uid)
}

// checkDirAs is checkDir for the folder of a file called what in the messages.
func checkDirAs(what i18n.Text, dir string, fi fs.FileInfo, uid int) error {
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		return i18n.Errorf(tDirSymlink, what, shown(dir))
	case !fi.IsDir():
		return i18n.Errorf(tDirNotDir, what, shown(dir))
	case !safefile.OwnedBy(fi, uid):
		return i18n.Errorf(tDirNotMine, what, shown(dir))
	case checkPerms && fi.Mode().Perm()&0o022 != 0:
		return i18n.Errorf(tDirWritable, what, shown(dir))
	}
	return nil
}

// hidePath is err with the paths of an error of the operating system (fs.PathError,
// os.LinkError) cut to their last names (the failing name may be any folder above the
// file, so even its parent's name is not given): it still matches what it matched
// (errors.Is).
func hidePath(err error) error {
	switch e := err.(type) {
	case *fs.PathError:
		return &fs.PathError{Op: e.Op, Path: filepath.Base(e.Path), Err: e.Err}
	case *os.LinkError:
		return &os.LinkError{Op: e.Op, Old: filepath.Base(e.Old), New: filepath.Base(e.New), Err: e.Err}
	}
	return err
}

// shown is how a path of this package's files is put in a message: its last two names
// (yugao/approval.key, .config/yugao), never the whole path. The messages reach an agent
// (MCP's errors, get_status's reasons), and the whole path holds the home folder's (the
// user's name).
func shown(p string) string {
	dir, name := filepath.Split(filepath.Clean(p))
	if name == "" {
		return p
	}
	if parent := filepath.Base(dir); parent != "." && parent != string(filepath.Separator) && dir != "" {
		return filepath.Join(parent, name)
	}
	return name
}

// checkFile checks the key's file path, looked at as fi: not a link, a regular file of the
// user uid's that only they may read and write.
func checkFile(path string, fi fs.FileInfo, uid int) error {
	return checkFileAs(tKeyWhat, path, fi, uid)
}

// checkFileAs is checkFile for a file called what in the messages.
func checkFileAs(what i18n.Text, path string, fi fs.FileInfo, uid int) error {
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		return i18n.Errorf(tFileSymlink, what, shown(path))
	case !fi.Mode().IsRegular():
		return i18n.Errorf(tFileNotRegular, what, shown(path))
	case !safefile.OwnedBy(fi, uid):
		return i18n.Errorf(tFileNotMine, what, shown(path))
	case checkPerms && fi.Mode().Perm() != 0o600:
		return i18n.Errorf(tFilePerm, what, shown(path))
	}
	return nil
}
