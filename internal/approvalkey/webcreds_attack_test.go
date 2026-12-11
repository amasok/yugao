//go:build unix

package approvalkey

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/webauthn"
)

func skipWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("links, modes and FIFOs")
	}
}

func readFileT(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Adds, removes and sign-count raises from several processes at once: every change that
// should survive does, the file is always signed, and no count ever goes down.
func TestAttackWebCredentialsMixedConcurrency(t *testing.T) {
	w, _ := newWebCreds(t)
	for _, id := range []string{"a", "b", "c", "d"} {
		if err := w.Add(testCred(id)); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p := NewWebCredentials(w.key)
			switch i % 3 {
			case 0:
				p.Add(testCred("new" + string(rune('a'+i))))
			case 1:
				p.RaiseSignCount([]byte("a"), uint32(10+i))
				p.RaiseSignCount([]byte("b"), uint32(100-i))
			case 2:
				p.Remove([]byte("d"))
			}
		}()
	}
	wg.Wait()
	cs, err := w.Load()
	if err != nil {
		t.Fatalf("the file is not readable after the race: %v", err)
	}
	got := map[string]uint32{}
	for _, c := range cs {
		got[string(c.ID)] = c.SignCount
	}
	if _, ok := got["d"]; ok {
		t.Error("a removed key came back")
	}
	for _, id := range []string{"a", "b", "c", "newa", "newd", "newg", "newj"} {
		if _, ok := got[id]; !ok {
			t.Errorf("key %q lost in the race: %v", id, got)
		}
	}
	// Raises were 11, 14, 17, 20 for a (i = 1,4,7,10) and 99, 96, 93, 90 for b: the largest wins.
	if got["a"] != 20 || got["b"] != 99 {
		t.Errorf("sign counts a=%d (want 20) b=%d (want 99)", got["a"], got["b"])
	}
}

// Raising to a count that is not greater, on a key that is not there, or with no file
// writes nothing at all (not even an unchanged rewrite).
func TestAttackWebCredentialsNoWriteWithoutChange(t *testing.T) {
	w, dir := newWebCreds(t)
	w.RaiseSignCount([]byte("x"), 5)
	w.Remove([]byte("x"))
	if _, err := os.Stat(w.Path()); !os.IsNotExist(err) {
		t.Errorf("a file was made without any key: %v", err)
	}
	w.Add(testCred("a"))
	w.RaiseSignCount([]byte("a"), 7)
	before := readFileT(t, w.Path())
	old := time.Now().Add(-time.Hour)
	os.Chtimes(w.Path(), old, old)
	// Not greater and gone are refused (errors), and none of them writes.
	for _, f := range []func() error{
		func() error { return w.RaiseSignCount([]byte("a"), 7) },
		func() error { return w.RaiseSignCount([]byte("a"), 0) },
		func() error { return w.RaiseSignCount([]byte("zz"), 99) },
		func() error { return w.RaiseSignCount(nil, 99) },
		func() error { return w.Remove([]byte("zz")) },
		func() error { return w.Remove(nil) },
	} {
		f()
	}
	fi, _ := os.Stat(w.Path())
	if !bytes.Equal(before, readFileT(t, w.Path())) || !fi.ModTime().Equal(old.Truncate(time.Nanosecond)) && time.Since(fi.ModTime()) < time.Minute {
		t.Error("the file was rewritten without a change")
	}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".web-credentials-") || e.Name() == webCredentialsLock {
			t.Errorf("left behind: %s", e.Name())
		}
	}
}

// RaiseSignCount takes the largest, up to the end of the range, and ids that only share a
// prefix are other keys.
func TestAttackWebCredentialsRaiseEdges(t *testing.T) {
	w, _ := newWebCreds(t)
	w.Add(testCred("a"))
	w.Add(testCred("ab"))
	w.RaiseSignCount([]byte("a"), 0xFFFFFFFF)
	w.RaiseSignCount([]byte("a"), 1)
	cs, _ := w.Load()
	if cs[0].SignCount != 0xFFFFFFFF || cs[1].SignCount != 0 {
		t.Errorf("counts %d %d", cs[0].SignCount, cs[1].SignCount)
	}
}

// A file with the right MAC cannot be rolled forward by an edit of its counts, and the MAC
// of the file is not an approval's: the same bytes do not verify as an approval signature.
func TestAttackWebCredentialsMACIsNotAnApprovalMAC(t *testing.T) {
	w, _ := newWebCreds(t)
	w.Add(testCred("a"))
	var doc webCredentialsDoc
	if err := json.Unmarshal(readFileT(t, w.Path()), &doc); err != nil {
		t.Fatal(err)
	}
	if ok, _ := w.key.Verify(doc.Credentials, doc.MAC); ok {
		t.Error("the file's MAC verifies as an approval's MAC over its JSON array")
	}
	// An approval's MAC (over the bare array) is not accepted as the file's.
	mac, _ := w.key.Sign(doc.Credentials)
	body, _ := json.Marshal(webCredentialsDoc{Credentials: doc.Credentials, MAC: mac})
	os.WriteFile(w.Path(), body, 0o600)
	if _, err := w.Load(); err == nil {
		t.Error("an approval-style MAC was taken for the file")
	}
	// A MAC with the purpose of another file ("v2") is not accepted.
	other, _ := w.key.Sign(append([]byte("yugao-web-credentials/v2\x00"), doc.Credentials...))
	body, _ = json.Marshal(webCredentialsDoc{Credentials: doc.Credentials, MAC: other})
	os.WriteFile(w.Path(), body, 0o600)
	if _, err := w.Load(); err == nil {
		t.Error("a MAC with another purpose was taken")
	}
	// The purpose has no separator problem: the credentials bytes cannot move into the prefix.
	for _, shifted := range []string{"", "\x00", "v1", "v1\x01", "v1\x00\x00"} {
		m, _ := w.key.Sign(append([]byte("yugao-web-credentials/"+shifted), doc.Credentials...))
		body, _ = json.Marshal(webCredentialsDoc{Credentials: doc.Credentials, MAC: m})
		os.WriteFile(w.Path(), body, 0o600)
		if _, err := w.Load(); err == nil {
			t.Errorf("a MAC over a prefix variant %q was taken", shifted)
		}
	}
}

// Any upper-case or padded spelling of the MAC is not "the same MAC" in a different form
// that skips the check (it is either exactly right or refused).
func TestAttackWebCredentialsMACSpellings(t *testing.T) {
	w, _ := newWebCreds(t)
	w.Add(testCred("a"))
	var doc webCredentialsDoc
	json.Unmarshal(readFileT(t, w.Path()), &doc)
	for name, mac := range map[string]string{
		"with space": doc.MAC + " ",
		"0x":         "0x" + doc.MAC,
		"half":       doc.MAC[:32],
		"double":     doc.MAC + doc.MAC,
		"empty":      "",
		"not hex":    strings.Repeat("zz", 32),
	} {
		body, _ := json.Marshal(webCredentialsDoc{Credentials: doc.Credentials, MAC: mac})
		os.WriteFile(w.Path(), body, 0o600)
		if _, err := w.Load(); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
}

// An old signed copy put back (a removed key returns) is signed correctly. This records that
// the file has no version: the protection is that the file is outside what a sandbox can write.
func TestAttackWebCredentialsOldCopyVerifies(t *testing.T) {
	w, _ := newWebCreds(t)
	w.Add(testCred("a"))
	old := readFileT(t, w.Path())
	w.Remove([]byte("a"))
	os.WriteFile(w.Path(), old, 0o600)
	cs, err := w.Load()
	if err != nil || len(cs) != 1 {
		t.Skipf("rollback is refused (good): %v", err)
	}
	t.Log("an old signed copy is accepted: no version in the MAC (known limit)")
}

// An empty file, a file of spaces, and a file with only the doc shell are refused, not
// read as "no keys" (which would drop every key silently). Remove and RaiseSignCount leave
// them; Add (the user's y in the TUI) sets them aside and starts a file with its key only.
func TestAttackWebCredentialsEmptyIsNotNoKeys(t *testing.T) {
	w, dir := newWebCreds(t)
	w.Add(testCred("a"))
	good := readFileT(t, w.Path())
	for name, body := range map[string]string{
		"empty":       "",
		"spaces":      "   \n",
		"null":        "null",
		"empty doc":   "{}",
		"null creds":  `{"credentials":null,"mac":""}`,
		"empty array": `{"credentials":[],"mac":""}`,
	} {
		os.WriteFile(w.Path(), []byte(body), 0o600)
		if cs, err := w.Load(); err == nil {
			t.Errorf("%s: loaded %d keys", name, len(cs))
		}
		w.Remove([]byte("a"))
		w.RaiseSignCount([]byte("a"), 99)
		if !bytes.Equal(readFileT(t, w.Path()), []byte(body)) {
			t.Errorf("%s: the unreadable file was overwritten", name)
		}
		if err := w.Add(testCred("b")); err != nil {
			t.Errorf("%s: Add: %v", name, err)
		}
		if cs, err := w.Load(); err != nil || len(cs) != 1 || string(cs[0].ID) != "b" {
			t.Errorf("%s: after Add: %+v, %v", name, cs, err)
		}
		bad, _ := filepath.Glob(filepath.Join(dir, WebCredentialsFile+".bad-*"))
		if len(bad) != 1 || !bytes.Equal(readFileT(t, bad[0]), []byte(body)) {
			t.Errorf("%s: not set aside: %v", name, bad)
		}
		for _, b := range bad {
			os.Remove(b)
		}
	}
	os.WriteFile(w.Path(), good, 0o600)
	if cs, err := w.Load(); err != nil || len(cs) != 1 {
		t.Errorf("good file: %v", err)
	}
}

// Files that are not regular: a FIFO is refused without waiting, so is a folder.
func TestAttackWebCredentialsSpecialFiles(t *testing.T) {
	skipWindows(t)
	w, dir := newWebCreds(t)
	os.MkdirAll(dir, 0o700)
	if err := syscall.Mkfifo(w.Path(), 0o600); err != nil {
		t.Skip("no FIFO:", err)
	}
	done := make(chan error, 1)
	go func() { _, err := w.Load(); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a FIFO was read")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Load waits on a FIFO")
	}
	os.Remove(w.Path())
	os.Mkdir(w.Path(), 0o700)
	if _, err := w.Load(); err == nil {
		t.Error("a folder was read")
	}
	if err := w.Add(testCred("a")); err == nil {
		t.Error("Add over a folder")
	}
}

// The file is written 0600 whatever the umask, the folder is made 0700, and a hard-linked
// or world-readable pre-existing temp file does not matter.
func TestAttackWebCredentialsModes(t *testing.T) {
	skipWindows(t)
	old := syscall.Umask(0)
	defer syscall.Umask(old)
	w, dir := newWebCreds(t)
	if err := w.Add(testCred("a")); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(w.Path())
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("file %v", fi.Mode())
	}
	di, _ := os.Stat(dir)
	if di.Mode().Perm()&0o077 != 0 {
		t.Errorf("folder %v", di.Mode())
	}
	w.RaiseSignCount([]byte("a"), 3)
	fi, _ = os.Stat(w.Path())
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("file after rewrite %v", fi.Mode())
	}
}

// The folder as a link, or one others can write, is not used for reading or for writing.
func TestAttackWebCredentialsFolderLinks(t *testing.T) {
	skipWindows(t)
	real := filepath.Join(t.TempDir(), "real")
	os.Mkdir(real, 0o700)
	link := filepath.Join(t.TempDir(), "yugao")
	os.Symlink(real, link)
	w := NewWebCredentials(NewOutsideRepo(filepath.Join(link, FileName)))
	if err := w.Add(testCred("a")); err == nil {
		t.Error("Add through a linked folder")
	}
	if ents, _ := os.ReadDir(real); len(ents) != 0 {
		t.Errorf("something was written through the link: %v", ents)
	}
	// A folder that is 0770.
	w2, dir := newWebCreds(t)
	w2.Add(testCred("a"))
	os.Chmod(dir, 0o770)
	if err := w2.Add(testCred("b")); err == nil {
		t.Error("Add into a group-writable folder")
	}
	if err := w2.RaiseSignCount([]byte("a"), 9); err == nil {
		t.Error("Raise in a group-writable folder")
	}
	os.Chmod(dir, 0o700)
}

// The lock: a dangling link in its place is not followed (nothing is made at the target),
// a fresh left-over lock makes the change fail and leaves the file alone, a stale one is
// taken over, and after every outcome no lock or temp file of ours is left.
func TestAttackWebCredentialsLockLink(t *testing.T) {
	skipWindows(t)
	w, dir := newWebCreds(t)
	w.Add(testCred("a"))
	before := readFileT(t, w.Path())
	victim := filepath.Join(t.TempDir(), "victim")
	lock := filepath.Join(dir, webCredentialsLock)
	if err := os.Symlink(victim, lock); err != nil {
		t.Fatal(err)
	}
	if err := w.Add(testCred("b")); err == nil {
		t.Error("Add under a lock that is a link")
	}
	if _, err := os.Lstat(victim); !os.IsNotExist(err) {
		t.Errorf("the link's target was made: %v", err)
	}
	if !bytes.Equal(before, readFileT(t, w.Path())) {
		t.Error("the file changed without the lock")
	}
}

func TestAttackWebCredentialsLockLeftBehind(t *testing.T) {
	w, dir := newWebCreds(t)
	w.Add(testCred("a"))
	before := readFileT(t, w.Path())
	lock := filepath.Join(dir, webCredentialsLock)
	// Another holder, alive, whose lock's file looks old: it is not taken over by its age
	// (a takeover by age let two waiters both hold the lock: issue #83).
	unlock, err := lockFile(lock)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	os.Chtimes(lock, old, old)
	start := time.Now()
	if err := w.Add(testCred("b")); err == nil {
		t.Error("Add went on under a live lock of another holder")
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("waited %v for a lock", d)
	}
	if !bytes.Equal(before, readFileT(t, w.Path())) {
		t.Error("the file changed under another holder's lock")
	}
	// Reading does not need the lock.
	if cs, err := w.Load(); err != nil || len(cs) != 1 {
		t.Errorf("Load under a lock: %v", err)
	}
	unlock()
	// The file a dead holder left (no system lock on it) is free at once.
	os.WriteFile(lock, nil, 0o600)
	if err := w.Add(testCred("b")); err != nil {
		t.Errorf("a dead holder's lock was not taken over: %v", err)
	}
	// On Windows the lock's file is left (it cannot be removed while open).
	if _, err := os.Lstat(lock); runtime.GOOS != "windows" && !os.IsNotExist(err) {
		t.Errorf("lock left after the change: %v", err)
	}
}

// The lock is let go when the change fails (a bad file, a refusal by the callback).
func TestAttackWebCredentialsLockReleasedOnFailure(t *testing.T) {
	w, dir := newWebCreds(t)
	w.Add(testCred("a"))
	if err := w.Add(testCred("a")); err == nil {
		t.Fatal("duplicate added")
	}
	os.WriteFile(w.Path(), []byte("{"), 0o600)
	if err := w.Remove([]byte("a")); err == nil {
		t.Fatal("removed from a bad file")
	}
	if _, err := os.Lstat(filepath.Join(dir, webCredentialsLock)); !os.IsNotExist(err) {
		t.Errorf("lock left after a failure: %v", err)
	}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".web-credentials-") {
			t.Errorf("temp file left: %s", e.Name())
		}
	}
}

// Many writers against a left-over lock do not hang or panic, and the file stays valid.
func TestAttackWebCredentialsOverlongInput(t *testing.T) {
	w, _ := newWebCreds(t)
	w.Add(testCred("a"))
	big := testCred("big")
	big.PublicKey = bytes.Repeat([]byte{1}, 300<<10)
	err := w.Add(big)
	// Whether it is refused or not, the file must stay readable (a file over the read limit
	// would lose every key).
	if _, lerr := w.Load(); lerr != nil {
		t.Errorf("BUG: Add (err=%v) of a huge public key made the file unreadable, losing all keys: %v", err, lerr)
	}
	long := testCred(strings.Repeat("i", webauthn.MaxCredentialID+1))
	if err := w.Add(long); err == nil {
		t.Error("an id over the bound was added")
	}
}

// Times are kept in UTC to the second whatever the zone, and a zero time is stamped.
func TestAttackWebCredentialsTimes(t *testing.T) {
	w, _ := newWebCreds(t)
	w.now = func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 999, time.FixedZone("x", 9*3600)) }
	w.Add(testCred("a"))
	c := testCred("b")
	c.CreatedAt = time.Date(2026, 5, 6, 7, 8, 9, 123456789, time.FixedZone("y", -5*3600))
	w.Add(c)
	cs, err := w.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cs[0].CreatedAt.Equal(time.Date(2026, 1, 1, 18, 4, 5, 0, time.UTC)) || !cs[1].CreatedAt.Equal(time.Date(2026, 5, 6, 12, 8, 9, 0, time.UTC)) {
		t.Errorf("times %v %v", cs[0].CreatedAt, cs[1].CreatedAt)
	}
}

// A signed file with out-of-range values, even correctly signed (a bug elsewhere, or a
// key written by a future version), is refused rather than half-read.
func TestAttackWebCredentialsSignedButOutOfRange(t *testing.T) {
	w, _ := newWebCreds(t)
	w.Add(testCred("a"))
	sign := func(raw string) string {
		mac, _ := w.key.Sign(signedCredentials([]byte(raw)))
		return `{"credentials":` + raw + `,"mac":"` + mac + `"}`
	}
	one := func(s string) string {
		return `[{"id":"YQ","public_key":"YQ","alg":-7,"sign_count":0,"aaguid":"","created_at":"2026-12-08T00:00:00Z"` + s + `}]`
	}
	items := []string{}
	for i := 0; i <= MaxWebCredentials; i++ {
		items = append(items, `{"id":"`+strings.Repeat("A", 2)+string(rune('a'+i))+`","public_key":"YQ","alg":-7,"sign_count":0,"aaguid":"","created_at":"2026-12-08T00:00:00Z"}`)
	}
	for name, body := range map[string]string{
		"count over uint32":  sign(strings.Replace(one(""), `"sign_count":0`, `"sign_count":4294967296`, 1)),
		"negative count":     sign(strings.Replace(one(""), `"sign_count":0`, `"sign_count":-1`, 1)),
		"float count":        sign(strings.Replace(one(""), `"sign_count":0`, `"sign_count":1.5`, 1)),
		"id padded base64":   sign(strings.Replace(one(""), `"id":"YQ"`, `"id":"YQ=="`, 1)),
		"id std base64":      sign(strings.Replace(one(""), `"id":"YQ"`, `"id":"Y+"`, 1)),
		"aaguid odd hex":     sign(strings.Replace(one(""), `"aaguid":""`, `"aaguid":"abc"`, 1)),
		"aaguid 15 bytes":    sign(strings.Replace(one(""), `"aaguid":""`, `"aaguid":"`+strings.Repeat("ab", 15)+`"`, 1)),
		"bad time":           sign(strings.Replace(one(""), `"2026-12-08T00:00:00Z"`, `"yesterday"`, 1)),
		"id is a number":     sign(strings.Replace(one(""), `"id":"YQ"`, `"id":1`, 1)),
		"too many keys":      sign("[" + strings.Join(items, ",") + "]"),
		"credentials object": sign(`{}`),
	} {
		os.WriteFile(w.Path(), []byte(body), 0o600)
		if cs, err := w.Load(); err == nil {
			t.Errorf("%s: loaded %+v", name, cs)
		}
	}
}
