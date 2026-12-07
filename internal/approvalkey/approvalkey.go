// Package approvalkey is the key only the host has, that signs the user's approvals
// (ADR 0100 の 7, design.md 7.5): with Docker Sandboxes the agent can write the store in
// .git/yugao, but not the key, which lives outside the workspace, so a row it adds to the
// outbox has no valid signature and is not sent.
package approvalkey

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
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
}

// New is the key at path, which must not be inside any of inside (the repository's work
// tree and git folder: a sandboxed agent can write them).
func New(path string, inside ...string) *Key {
	var dirs []string
	for _, d := range inside {
		if d != "" {
			dirs = append(dirs, d)
		}
	}
	return &Key{path: path, inside: dirs}
}

// Path is the key's file.
func (k *Key) Path() string { return k.path }

// ErrNoKey is why an approval cannot be checked: there is no key yet.
var ErrNoKey = errors.New("承認の鍵がありません")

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
func (k *Key) load(make bool) ([]byte, error) {
	if err := k.checkPlace(); err != nil {
		return nil, err
	}
	key, err := k.read()
	if errors.Is(err, fs.ErrNotExist) {
		if !make {
			return nil, ErrNoKey
		}
		if err := k.create(); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("承認の鍵を作れません: %w", err)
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
				if within(pp, ad) {
					return fmt.Errorf("承認の鍵 (%s) がリポジトリの中にあるので使いません。XDG_CONFIG_HOME をリポジトリの外にしてください", k.path)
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

// Revoke adds approval id to the list of those not to send again.
func (k *Key) Revoke(id string) error {
	if !validID(id) {
		return fmt.Errorf("承認の id の形ではありません")
	}
	if err := k.checkPlace(); err != nil {
		return err
	}
	if _, err := k.load(true); err != nil {
		return err // the folder is checked and made with the key
	}
	path := filepath.Join(filepath.Dir(k.path), RevokedFile)
	if fi, err := os.Lstat(path); err == nil {
		if err := checkFile(path, fi); err != nil {
			return err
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
	if err := k.checkPlace(); err != nil {
		return false, err
	}
	path := filepath.Join(filepath.Dir(k.path), RevokedFile)
	fi, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := checkFile(path, fi); err != nil {
		return false, err
	}
	f, err := os.OpenFile(path, os.O_RDONLY|noFollow, 0)
	if err != nil {
		return false, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxRevoked+1))
	if err != nil {
		return false, err
	}
	if len(b) > maxRevoked {
		return false, fmt.Errorf("%s が大きすぎます", path)
	}
	for _, line := range strings.Split(string(b), "\n") {
		if line == id {
			return true, nil
		}
	}
	return false, nil
}

// validID: an approval's id (apv_ and letters, digits), or one of its operations, the
// approval's id and "#<seq>" (openspec/changes/archive/2026-12-05-request-reviewers design.md 5.2).
func validID(id string) bool {
	if a, seq, ok := strings.Cut(id, "#"); ok {
		if seq == "" || len(seq) > 2 || seq[0] == '0' || strings.Trim(seq, "0123456789") != "" {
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

func within(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// read reads the key, refusing a link, another user's file, a file others can read or
// one of the wrong size.
func (k *Key) read() ([]byte, error) {
	dir := filepath.Dir(k.path)
	if fi, err := os.Lstat(dir); err == nil {
		if err := checkDir(dir, fi); err != nil {
			return nil, err
		}
	}
	fi, err := os.Lstat(k.path)
	if err != nil {
		return nil, err
	}
	if err := checkFile(k.path, fi); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(k.path, os.O_RDONLY|noFollow, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi2, err := f.Stat(); err != nil || !os.SameFile(fi, fi2) {
		return nil, fmt.Errorf("承認の鍵 (%s) が読む間にすり替わったので使いません", k.path)
	}
	b, err := io.ReadAll(io.LimitReader(f, Size+1))
	if err != nil {
		return nil, err
	}
	if len(b) != Size {
		return nil, fmt.Errorf("承認の鍵 (%s) の大きさが違うので使いません", k.path)
	}
	return b, nil
}

// writeKey writes the new key to its temporary file (a variable so that a test can look
// at the key's place while it is being written).
var writeKey = func(f *os.File, key []byte) error {
	_, err := f.Write(key)
	return err
}

// create writes a new random key, only the user's. The key is written whole to a
// temporary file first and then linked to its name, which fails if the name is taken:
// another process never sees a half-written key, and when several make one at once, one
// key wins and all of them read it (Issue #33).
func (k *Key) create() error {
	dir := filepath.Dir(k.path)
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
	err = writeKey(f, key)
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
		return fmt.Errorf("%w (承認の鍵のフォルダのファイルシステムがハードリンクを作れないかもしれません)", err)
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

func checkDir(dir string, fi fs.FileInfo) error {
	return checkDirAs("承認の鍵", dir, fi)
}

// checkDirAs is checkDir for the folder of a file called what in the messages.
func checkDirAs(what, dir string, fi fs.FileInfo) error {
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		return fmt.Errorf("%sのフォルダ (%s) がシンボリックリンクなので使いません", what, dir)
	case !fi.IsDir():
		return fmt.Errorf("%sのフォルダ (%s) がフォルダではないので使いません", what, dir)
	case !ownedByMe(fi):
		return fmt.Errorf("%sのフォルダ (%s) の持ち主が今の利用者ではないので使いません", what, dir)
	case checkPerms && fi.Mode().Perm()&0o022 != 0:
		return fmt.Errorf("%sのフォルダ (%s) をほかの利用者が書けるので使いません", what, dir)
	}
	return nil
}

func checkFile(path string, fi fs.FileInfo) error {
	return checkFileAs("承認の鍵", path, fi)
}

// checkFileAs is checkFile for a file called what in the messages.
func checkFileAs(what, path string, fi fs.FileInfo) error {
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		return fmt.Errorf("%s (%s) がシンボリックリンクなので使いません", what, path)
	case !fi.Mode().IsRegular():
		return fmt.Errorf("%s (%s) が普通のファイルではないので使いません", what, path)
	case !ownedByMe(fi):
		return fmt.Errorf("%s (%s) の持ち主が今の利用者ではないので使いません", what, path)
	case checkPerms && fi.Mode().Perm() != 0o600:
		return fmt.Errorf("%s (%s) の権限が 0600 ではないので使いません", what, path)
	}
	return nil
}
