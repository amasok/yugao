package gitrepo

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// git does not check an object's content against its id when it reads a tree or a blob
// (ADR 0100, the sandbox's consequences): a sandbox that can write .git could put another
// content under an id (a loose object, or a copy in another pack), so that what yugao
// shows is not what the id names, while what a push leaves on GitHub is (GitHub hashes
// what it receives, and keeps what it has). So what yugao shows, and what an approval
// sends, is read again here with git cat-file --batch and hashed again in Go (SHA-1 or
// SHA-256, by the id's length): an object whose content is not its id's is refused
// (ErrObjectMismatch). How many objects, and how many bytes, are checked has a limit:
// past it, nothing is shown or sent (ErrCheckTooLarge), never let through unchecked.

const (
	// maxCheckObjects is the most objects one check reads.
	maxCheckObjects = 200_000
	// maxCheckBytes is the most bytes of content one check reads.
	maxCheckBytes = 1 << 30
	// maxDiffTreeOutput is the most output of the diff-tree that lists a diff's objects
	// (each with its path).
	maxDiffTreeOutput = 64 << 20
	// checkTimeout is the longest the reading of one check's objects may take.
	checkTimeout = 2 * time.Minute
	// maxTreeObject is the most bytes of a tree or a commit File reads on its way to a
	// file (a tree of some ten thousand entries).
	maxTreeObject = 4 << 20
)

var (
	// ErrObjectMismatch is an object whose content does not hash to its id: the
	// repository's objects were changed.
	ErrObjectMismatch = i18n.Errorf(tObjectMismatch)
	// ErrCheckTooLarge is a check with more objects or bytes than it reads.
	ErrCheckTooLarge = i18n.Errorf(tCheckTooLarge, maxCheckObjects, maxCheckBytes>>20)
	// errObjectMissing is an object the repository does not have.
	errObjectMissing = i18n.Errorf(tObjectMissing)
	// errNoSuchPath is a path the commit's tree does not have.
	errNoSuchPath = i18n.Errorf(tNoSuchPath)
)

// diffCheckTooLarge is what Diff returns past the check's limits: ErrCheckTooLarge in
// words, and also ErrDiffTooLarge, so that a caller that goes on past a diff too large to
// read (refresh's threads made outdated) goes on past this one as well.
type diffCheckTooLarge struct{}

func (diffCheckTooLarge) Error() string               { return ErrCheckTooLarge.Error() }
func (diffCheckTooLarge) Localize(l i18n.Lang) string { return i18n.Message(l, ErrCheckTooLarge) }
func (diffCheckTooLarge) Unwrap() []error             { return []error{ErrCheckTooLarge, ErrDiffTooLarge} }

// oidSet is a list of object ids without repeats, at most checkObjects.
type oidSet struct {
	seen map[string]bool
	list []string
}

// add puts oid in s (once): an id that is not one is an error, one past the limit
// ErrCheckTooLarge.
func (s *oidSet) add(oid string) error {
	if !validOID(oid) {
		return i18n.Errorf(tBadOID)
	}
	if s.seen[oid] {
		return nil
	}
	if int64(len(s.list)) >= checkObjects {
		return ErrCheckTooLarge
	}
	if s.seen == nil {
		s.seen = map[string]bool{}
	}
	s.seen[oid] = true
	s.list = append(s.list, oid)
	return nil
}

// checkObjects and checkBytes are the limits a check keeps: maxCheckObjects and
// maxCheckBytes, lower in tests.
var checkObjects, checkBytes int64 = maxCheckObjects, maxCheckBytes

// listLimit is the most output of git that lists ids for a check: checkObjects of them
// and one more, each with its newline.
func listLimit() int { return int(checkObjects+1) * 65 }

// revList adds the ids git rev-list args lists (one per line) to s.
func (r *Repo) revList(ctx context.Context, s *oidSet, args ...string) error {
	out, err := run(ctx, r.env, r.common, listLimit(), append([]string{"--git-dir=" + r.common, "rev-list"}, args...)...)
	if errors.Is(err, ErrTooLarge) {
		return ErrCheckTooLarge
	}
	if err != nil {
		return err
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		if err := s.add(line); err != nil {
			return err
		}
	}
	return nil
}

// treesOf adds commits a and b, their trees, and every tree and blob git diff a b reads
// (both sides of each path that differs, the trees on their way: git diff-tree -r -t,
// without renames, which pair blobs of the same list) to s. A submodule's commit is not
// in this repository, and is left out.
func (r *Repo) treesOf(ctx context.Context, s *oidSet, a, b string) error {
	for _, c := range []string{a, b} {
		if err := s.add(c); err != nil {
			return err
		}
	}
	roots, err := r.git(ctx, "rev-parse", a+"^{tree}", b+"^{tree}")
	if err != nil {
		return err
	}
	for _, t := range strings.Fields(roots) {
		if err := s.add(t); err != nil {
			return err
		}
	}
	out, err := run(ctx, r.env, r.common, maxDiffTreeOutput,
		"--git-dir="+r.common, "diff-tree", "-r", "-t", "-z", "--no-renames", "--raw", "--no-ext-diff", "--no-textconv",
		"--ignore-submodules=none", a, b, "--")
	if errors.Is(err, ErrTooLarge) {
		return ErrCheckTooLarge
	}
	if err != nil {
		return err
	}
	// Each change is ":<mode> <mode> <oid> <oid> <status>" NUL "<path>" NUL.
	parts := strings.Split(string(out), "\x00")
	for i := 0; i < len(parts); i++ {
		meta := parts[i]
		if meta == "" {
			continue
		}
		if !strings.HasPrefix(meta, ":") {
			return i18n.Errorf(tDiffTreeLine)
		}
		f := strings.Fields(meta[1:])
		if len(f) != 5 {
			return i18n.Errorf(tDiffTreeLine)
		}
		for j, oid := range f[2:4] {
			if f[j] == "160000" || strings.Trim(oid, "0") == "" {
				continue // a submodule's commit, or no object on this side
			}
			if err := s.add(oid); err != nil {
				return err
			}
		}
		i++ // the path
	}
	return nil
}

// checkedGitDir makes dir (new and empty) a bare repository with no settings of its own
// but its object format, no info folder and an unborn HEAD: a git run with --git-dir=dir
// reads no attributes from it (no info/attributes, no index, no working tree, no HEAD
// tree), so the diff's binary files are the ones git finds by their bytes.
func checkedGitDir(dir string, sha256 bool) error {
	config := "[core]\n\trepositoryformatversion = 0\n\tbare = true\n"
	if sha256 {
		config = "[core]\n\trepositoryformatversion = 1\n\tbare = true\n[extensions]\n\tobjectformat = sha256\n"
	}
	for _, d := range []string{"objects", "refs"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte(config), 0o600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "HEAD"), []byte("ref: refs/heads/yugao-none\n"), 0o600)
}

// CheckObjects checks the objects an approval to publish head over the remote-tracking
// base shows and sends (ADR 0100): every object of head that its merge base with base
// does not have (what the push may send: commits, trees, blobs), the commits from base
// down to that merge base (so the merge base, and what is left out as the base's, is the
// one GitHub sees), and the commits of head that each of from (a base the screen lists
// the commits from) does not have. The diffs are checked as they are read (Diff).
func (r *Repo) CheckObjects(ctx context.Context, base, head string, from ...string) error {
	if !validOID(base) || !validOID(head) {
		return i18n.Errorf(tBadOID)
	}
	mb, err := r.MergeBaseOf(ctx, base, head)
	if err != nil {
		return err
	}
	var s oidSet
	for _, c := range []string{head, base, mb} {
		if err := s.add(c); err != nil {
			return err
		}
	}
	if err := r.revList(ctx, &s, "--objects", "--no-object-names", head, "^"+mb, "--"); err != nil {
		return err
	}
	if err := r.revList(ctx, &s, base, "^"+mb, "--"); err != nil {
		return err
	}
	for _, d := range from {
		if d == "" || d == head || d == mb {
			continue
		}
		if !validOID(d) {
			return i18n.Errorf(tBadOID)
		}
		if err := s.add(d); err != nil {
			return err
		}
		if err := r.revList(ctx, &s, head, "^"+d, "--"); err != nil {
			return err
		}
	}
	return r.checkAll(ctx, s.list)
}

// catBatch is a git cat-file --batch of the repository, each object it gives hashed again.
type catBatch struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Reader
	stderr *limitedBuffer
	ctx    context.Context
	cancel context.CancelFunc
	total  int64 // the bytes of content read so far
	done   bool
}

// openBatch starts git cat-file --batch on the repository, for at most checkTimeout.
func (r *Repo) openBatch(ctx context.Context) (*catBatch, error) {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	full := append(append([]string{}, safetyArgs...), "--git-dir="+r.common, "cat-file", "--batch")
	c, err := gitCmd(ctx, r.env, Read, nil, full...)
	if err != nil {
		cancel()
		return nil, err
	}
	c.Dir = r.common
	c.WaitDelay = 5 * time.Second
	b := &catBatch{cmd: c, stderr: &limitedBuffer{max: 64 << 10}, ctx: ctx, cancel: cancel}
	c.Stderr = b.stderr
	if b.in, err = c.StdinPipe(); err != nil {
		cancel()
		return nil, err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	b.out = bufio.NewReaderSize(out, 64<<10)
	if err := c.Start(); err != nil {
		cancel()
		return nil, err
	}
	return b, nil
}

// close ends the batch: git is stopped if it is still running.
func (b *catBatch) close() {
	if b.done {
		return
	}
	b.done = true
	_ = b.in.Close()
	b.cancel()
	_ = b.cmd.Wait()
}

// newHash is the hash of git's objects whose ids are as long as oid.
func newHash(oid string) hash.Hash {
	if len(oid) == 64 {
		return sha256.New()
	}
	return sha1.New() // git's own SHA-1 object ids
}

// next reads the answer for oid (asked already): its type, and its content written to the
// writer sink gives (nil: only hashed), checked against oid. sink may refuse the object.
func (b *catBatch) next(oid string, sink func(typ string, size int64) (io.Writer, error)) (string, error) {
	line, err := b.out.ReadSlice('\n')
	if err != nil {
		return "", b.failed(err)
	}
	f := strings.Fields(string(line))
	if len(f) == 2 && f[0] == oid && f[1] == "missing" {
		return "", i18n.Errorf(tWithCause, errObjectMissing, oid)
	}
	if len(f) != 3 || f[0] != oid {
		return "", i18n.Errorf(tCatFileLine)
	}
	typ := f[1]
	switch typ {
	case "commit", "tree", "blob", "tag":
	default:
		return "", i18n.Errorf(tCatFileLine)
	}
	size, err := strconv.ParseInt(f[2], 10, 64)
	if err != nil || size < 0 {
		return "", i18n.Errorf(tCatFileLine)
	}
	if b.total += size; b.total > checkBytes {
		return "", ErrCheckTooLarge
	}
	h := newHash(oid)
	h.Write([]byte(typ + " " + strconv.FormatInt(size, 10) + "\x00"))
	var w io.Writer = h
	if sink != nil {
		to, err := sink(typ, size)
		if err != nil {
			return "", err
		}
		if to != nil {
			w = io.MultiWriter(h, to)
		}
	}
	if _, err := io.CopyN(w, b.out, size); err != nil {
		return "", b.failed(err)
	}
	if c, err := b.out.ReadByte(); err != nil || c != '\n' {
		return "", i18n.Errorf(tCatFileLine)
	}
	if hex.EncodeToString(h.Sum(nil)) != oid {
		return "", i18n.Errorf(tWithCause, ErrObjectMismatch, oid)
	}
	return typ, nil
}

// failed is why reading the batch's output failed: the timeout, or git's own words.
func (b *catBatch) failed(err error) error {
	timedOut := b.ctx.Err() == context.DeadlineExceeded
	b.close()
	if timedOut {
		return i18n.Errorf(tTimedOut, "cat-file --batch", checkTimeout)
	}
	if msg := strings.TrimSpace(b.stderr.buf.String()); msg != "" {
		exit := -1
		if b.cmd.ProcessState != nil {
			exit = b.cmd.ProcessState.ExitCode()
		}
		return &Error{Args: "cat-file --batch", Msg: clip(termsafe.String(msg)), Exit: exit}
	}
	return err
}

// checkAll reads every object of oids and checks each hashes to its id.
func (r *Repo) checkAll(ctx context.Context, oids []string) error {
	return r.checkInto(ctx, oids, "")
}

// checkInto is checkAll that, when store is not "", also writes each object it checked
// as a loose object under store (an objects folder of yugao's own, outside the
// repository): a git that reads only store reads the bytes that were checked, whatever
// copies .git holds and in whatever order git would look for them.
func (r *Repo) checkInto(ctx context.Context, oids []string, store string) error {
	if len(oids) == 0 {
		return nil
	}
	b, err := r.openBatch(ctx)
	if err != nil {
		return err
	}
	defer b.close()
	// Asked all at once from another goroutine: git answers while it is asked, and its
	// output must be read for its input to be taken.
	go func() {
		w := bufio.NewWriter(b.in)
		for _, oid := range oids {
			if _, err := w.WriteString(oid + "\n"); err != nil {
				break
			}
		}
		_ = w.Flush()
		_ = b.in.Close()
	}()
	for _, oid := range oids {
		if store == "" {
			if _, err := b.next(oid, nil); err != nil {
				return r.missing(ctx, err)
			}
			continue
		}
		if err := r.storeNext(ctx, b, oid, store); err != nil {
			return err
		}
	}
	return nil
}

// storeNext reads the batch's answer for oid, checks it, and writes it as a loose object
// under store (only once it is checked: a temporary file renamed into place).
func (r *Repo) storeNext(ctx context.Context, b *catBatch, oid, store string) error {
	dir := filepath.Join(store, oid[:2])
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "tmp-")
	if err != nil {
		return err
	}
	defer func() {
		_ = f.Close()
		_ = os.Remove(f.Name())
	}()
	zw := zlib.NewWriter(f)
	if _, err := b.next(oid, func(typ string, size int64) (io.Writer, error) {
		if _, err := zw.Write([]byte(typ + " " + strconv.FormatInt(size, 10) + "\x00")); err != nil {
			return nil, err
		}
		return zw, nil
	}); err != nil {
		return r.missing(ctx, err)
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, oid[2:]))
}

// missing is err, or, for what is not there (an object, a path) or what git refused to
// read, a *Error that, in a partial clone, is ErrNotFetched (what the clone left out may
// be why, as for run).
func (r *Repo) missing(ctx context.Context, err error) error {
	var ge *Error
	switch {
	case errors.As(err, &ge):
	case errors.Is(err, errObjectMissing), errors.Is(err, errNoSuchPath):
		ge = &Error{Args: "cat-file --batch", Msg: clip(termsafe.String(err.Error())), Exit: 128}
	default:
		return err
	}
	ge.NotFetched = partialClone(ctx, r.env, r.common, nil, []string{"--git-dir=" + r.common})
	return ge
}

// ask asks the batch for oid alone.
func (b *catBatch) ask(oid string) error {
	if _, err := io.WriteString(b.in, oid+"\n"); err != nil {
		return b.failed(err)
	}
	return nil
}

// read is the content of oid, checked, of type want ("" any), at most limit bytes (more is
// tooLarge).
func (b *catBatch) read(oid, want string, limit int64, tooLarge error) (string, []byte, error) {
	if err := b.ask(oid); err != nil {
		return "", nil, err
	}
	var buf bytes.Buffer
	typ, err := b.next(oid, func(typ string, size int64) (io.Writer, error) {
		if want != "" && typ != want {
			return nil, i18n.Errorf(tNotAFile)
		}
		if size > limit {
			return nil, tooLarge
		}
		buf.Grow(int(size))
		return &buf, nil
	})
	if err != nil {
		return "", nil, err
	}
	return typ, buf.Bytes(), nil
}

// verifiedFile is path in commit oid, each object on the way read and checked in Go (the
// commit, the trees, the blob), so that what it gives is the content of the blob the
// commit's id names: at most limit bytes (more is ErrFileTooLarge).
func (r *Repo) verifiedFile(ctx context.Context, oid, path string, limit int) ([]byte, error) {
	names := strings.Split(path, "/")
	for _, n := range names {
		if n == "" || n == "." || n == ".." {
			return nil, i18n.Errorf(tBadPath)
		}
	}
	b, err := r.openBatch(ctx)
	if err != nil {
		return nil, err
	}
	defer b.close()
	typ, data, err := b.read(oid, "", maxTreeObject, ErrCheckTooLarge)
	if err != nil {
		return nil, err
	}
	tree := oid
	if typ == "commit" {
		t, ok := commitTree(data)
		if !ok || len(t) != len(oid) {
			return nil, i18n.Errorf(tCatFileLine)
		}
		tree = t
	} else if typ != "tree" {
		return nil, i18n.Errorf(tNotAFile)
	}
	for i, n := range names {
		if _, data, err = b.read(tree, "tree", maxTreeObject, ErrCheckTooLarge); err != nil {
			return nil, err
		}
		mode, next, ok := treeEntry(data, n, len(oid)/2)
		if !ok {
			return nil, errNoSuchPath
		}
		last := i == len(names)-1
		switch {
		case !last && mode != "40000":
			return nil, errNoSuchPath
		case last && (mode == "40000" || mode == "160000"):
			return nil, i18n.Errorf(tNotAFile)
		}
		tree = next
	}
	_, data, err = b.read(tree, "blob", int64(limit), ErrFileTooLarge)
	return data, err
}

// commitHead is what is shown of a commit's content: its subject, and when it was
// committed (zero: it does not read).
type commitHead struct {
	subject string
	at      time.Time
}

// verifiedSubjects are the subjects and the times of commits oids (in their order), each
// commit read and hashed again: both are taken from the bytes checked, the subject as
// git's %s takes it (the message's first paragraph, its lines joined by a space).
func (r *Repo) verifiedSubjects(ctx context.Context, oids []string) ([]commitHead, error) {
	out := make([]commitHead, 0, len(oids))
	if len(oids) == 0 {
		return out, nil
	}
	b, err := r.openBatch(ctx)
	if err != nil {
		return nil, err
	}
	defer b.close()
	go func() {
		w := bufio.NewWriter(b.in)
		for _, oid := range oids {
			if _, err := w.WriteString(oid + "\n"); err != nil {
				break
			}
		}
		_ = w.Flush()
		_ = b.in.Close()
	}()
	for _, oid := range oids {
		var buf bytes.Buffer
		if _, err := b.next(oid, func(typ string, size int64) (io.Writer, error) {
			if typ != "commit" || size > maxTreeObject {
				return nil, i18n.Errorf(tCatFileLine)
			}
			return &buf, nil
		}); err != nil {
			return nil, err
		}
		out = append(out, commitHead{subject: commitSubject(buf.Bytes()), at: commitTime(buf.Bytes(), time.Now())})
	}
	return out, nil
}

// commitTime is when a commit's content says it was committed, from its committer line
// ("committer <name> <<mail>> <seconds> <+hhmm>"; the zone does not move the time): zero for
// a line that is not of that form, and for a time after now.
func commitTime(data []byte, now time.Time) time.Time {
	headers, _, _ := bytes.Cut(data, []byte("\n\n"))
	for _, l := range bytes.Split(headers, []byte("\n")) {
		who, ok := bytes.CutPrefix(l, []byte("committer "))
		if !ok {
			continue // (a signature's lines begin with a space)
		}
		f := bytes.Fields(who[bytes.LastIndexByte(who, '>')+1:])
		if len(f) != 2 || !validZone(string(f[1])) {
			return time.Time{}
		}
		sec, err := strconv.ParseUint(string(f[0]), 10, 62)
		if err != nil || sec == 0 || int64(sec) > now.Unix() {
			return time.Time{}
		}
		return time.Unix(int64(sec), 0).UTC()
	}
	return time.Time{}
}

// validZone reports whether s is a time zone as git writes one: +hhmm or -hhmm.
func validZone(s string) bool {
	if len(s) != 5 || s[0] != '+' && s[0] != '-' {
		return false
	}
	_, err := strconv.ParseUint(s[1:], 10, 16)
	return err == nil
}

// commitSubject is the subject of a commit's content: after the headers (up to the first
// empty line), the lines up to the next empty one, joined by a space.
func commitSubject(data []byte) string {
	_, msg, ok := bytes.Cut(data, []byte("\n\n"))
	if !ok {
		return ""
	}
	var lines []string
	for _, l := range strings.Split(string(msg), "\n") {
		if strings.TrimSpace(l) == "" {
			if len(lines) > 0 {
				break
			}
			continue
		}
		lines = append(lines, strings.TrimSpace(l))
	}
	return strings.Join(lines, " ")
}

// commitTree is the tree a commit's content names on its first line.
func commitTree(data []byte) (string, bool) {
	line, _, _ := bytes.Cut(data, []byte("\n"))
	t, ok := bytes.CutPrefix(line, []byte("tree "))
	if !ok || !validOID(string(t)) {
		return "", false
	}
	return string(t), true
}

// treeEntry is the mode and id of name in a tree's content ("<mode> <name>" NUL and the
// id's n bytes, for each entry).
func treeEntry(data []byte, name string, n int) (mode, oid string, ok bool) {
	for len(data) > 0 {
		sp := bytes.IndexByte(data, ' ')
		nul := bytes.IndexByte(data, 0)
		if sp < 0 || nul < sp || len(data) < nul+1+n {
			return "", "", false
		}
		m, entry, id := string(data[:sp]), string(data[sp+1:nul]), data[nul+1:nul+1+n]
		data = data[nul+1+n:]
		if entry == name {
			return m, hex.EncodeToString(id), true
		}
	}
	return "", "", false
}
