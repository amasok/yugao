package approvalkey

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/webauthn"
)

func newWebCreds(t *testing.T) (*WebCredentials, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "yugao")
	w := NewWebCredentials(New(filepath.Join(dir, FileName)))
	return w, dir
}

func testCred(id string) webauthn.Credential {
	return webauthn.Credential{ID: []byte(id), PublicKey: []byte("spki-" + id), Alg: webauthn.AlgES256, AAGUID: bytes.Repeat([]byte{7}, 16)}
}

func TestWebCredentialsRoundTrip(t *testing.T) {
	w, dir := newWebCreds(t)
	if cs, err := w.Load(); err != nil || len(cs) != 0 {
		t.Fatalf("no file: %v, %v", cs, err)
	}
	w.now = func() time.Time { return time.Date(2026, 12, 8, 10, 12, 0, 500, time.UTC) }
	if err := w.Add(testCred("a")); err != nil {
		t.Fatal(err)
	}
	if err := w.Add(testCred("b")); err != nil {
		t.Fatal(err)
	}
	if err := w.Add(testCred("a")); !errors.Is(err, ErrWebCredentialExists) {
		t.Errorf("added twice: %v", err)
	}
	cs, err := w.Load()
	if err != nil || len(cs) != 2 {
		t.Fatalf("load = %v, %v", cs, err)
	}
	c := cs[0]
	if string(c.ID) != "a" || string(c.PublicKey) != "spki-a" || c.Alg != webauthn.AlgES256 || len(c.AAGUID) != 16 ||
		!c.CreatedAt.Equal(time.Date(2026, 12, 8, 10, 12, 0, 0, time.UTC)) {
		t.Errorf("cred = %+v", c)
	}
	if w.Path() != filepath.Join(dir, WebCredentialsFile) {
		t.Errorf("path %s", w.Path())
	}
	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(w.Path())
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("mode %v", fi.Mode())
		}
	}
	if _, err := os.Stat(filepath.Join(dir, webCredentialsLock)); !os.IsNotExist(err) {
		t.Errorf("lock left behind: %v", err)
	}
	if err := w.Remove([]byte("a")); err != nil {
		t.Fatal(err)
	}
	if cs, _ := w.Load(); len(cs) != 1 || string(cs[0].ID) != "b" {
		t.Errorf("after remove: %+v", cs)
	}
}

func TestWebCredentialsRaiseSignCount(t *testing.T) {
	w, _ := newWebCreds(t)
	if err := w.Add(testCred("a")); err != nil {
		t.Fatal(err)
	}
	// Both 0 is fine (Apple's passkeys) and writes nothing.
	if err := w.RaiseSignCount([]byte("a"), 0); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		set, want uint32
		ok        bool
	}{{5, 5, true}, {3, 5, false}, {5, 5, false}, {0, 5, false}, {9, 9, true}} {
		err := w.RaiseSignCount([]byte("a"), c.set)
		if c.ok != (err == nil) || !c.ok && !errors.Is(err, webauthn.ErrSignCount) {
			t.Errorf("raise %d: %v", c.set, err)
		}
		if cs, _ := w.Load(); cs[0].SignCount != c.want {
			t.Errorf("raise %d: %d, want %d", c.set, cs[0].SignCount, c.want)
		}
	}
}

// A key removed in the TUI while yugao web runs is not written back by its sign count.
func TestWebCredentialsRaiseDoesNotAddBack(t *testing.T) {
	w, _ := newWebCreds(t)
	w.Add(testCred("a"))
	w.Add(testCred("b"))
	tui := NewWebCredentials(w.key) // another process on the same file
	if err := tui.Remove([]byte("a")); err != nil {
		t.Fatal(err)
	}
	if err := w.RaiseSignCount([]byte("a"), 10); !errors.Is(err, ErrWebCredentialGone) {
		t.Errorf("raise of a removed key: %v", err)
	}
	cs, err := w.Load()
	if err != nil || len(cs) != 1 || string(cs[0].ID) != "b" {
		t.Errorf("after raise of a removed key: %+v, %v", cs, err)
	}
}

// Changes from several processes at once are all kept (read again under the lock).
func TestWebCredentialsConcurrentAdds(t *testing.T) {
	w, _ := newWebCreds(t)
	w.Add(testCred("first")) // the key exists before the race
	var wg sync.WaitGroup
	errs := make(chan error, 10)
	for i := range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			other := NewWebCredentials(w.key)
			errs <- other.Add(testCred(string(rune('a' + i))))
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	if cs, err := w.Load(); err != nil || len(cs) != 11 {
		t.Errorf("load = %d keys, %v", len(cs), err)
	}
}

// A file whose HMAC does not check (written without the approval key, or edited) is not used.
func TestWebCredentialsRefusesBadSignature(t *testing.T) {
	w, _ := newWebCreds(t)
	w.Add(testCred("a"))
	b, _ := os.ReadFile(w.Path())
	var doc webCredentialsDoc
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	// An agent adds its own key and keeps the old MAC.
	added := strings.Replace(string(doc.Credentials), `[`, `[{"id":"ZXZpbA","public_key":"ZXZpbA","alg":-7,"sign_count":0,"aaguid":"","created_at":"2026-12-08T00:00:00Z"},`, 1)
	for name, body := range map[string]string{
		"key added":   `{"credentials":` + added + `,"mac":"` + doc.MAC + `"}`,
		"mac removed": `{"credentials":` + string(doc.Credentials) + `,"mac":""}`,
		"other mac":   `{"credentials":` + string(doc.Credentials) + `,"mac":"` + strings.Repeat("0", 64) + `"}`,
	} {
		if err := os.WriteFile(w.Path(), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Load(); !errors.Is(err, ErrWebCredentialsSignature) {
			t.Errorf("%s: load = %v", name, err)
		}
		if err := w.RaiseSignCount([]byte("a"), 3); err == nil {
			t.Errorf("%s: raise wrote over a bad file", name)
		}
	}
	// A MAC of the approval key over the same bytes without the purpose does not check.
	mac, _ := w.key.Sign(doc.Credentials)
	os.WriteFile(w.Path(), []byte(`{"credentials":`+string(doc.Credentials)+`,"mac":"`+mac+`"}`), 0o600)
	if _, err := w.Load(); !errors.Is(err, ErrWebCredentialsSignature) {
		t.Errorf("mac without the purpose: %v", err)
	}
	// Signed by another approval key.
	other := NewWebCredentials(New(filepath.Join(t.TempDir(), FileName)))
	other.Add(testCred("a"))
	ob, _ := os.ReadFile(other.Path())
	os.WriteFile(w.Path(), ob, 0o600)
	if _, err := w.Load(); !errors.Is(err, ErrWebCredentialsSignature) {
		t.Errorf("another key's file: %v", err)
	}
}

// With a file but no approval key, nothing is trusted.
func TestWebCredentialsWithoutApprovalKey(t *testing.T) {
	w, _ := newWebCreds(t)
	w.Add(testCred("a"))
	os.Remove(w.key.Path())
	if _, err := w.Load(); !errors.Is(err, ErrNoKey) {
		t.Errorf("load = %v", err)
	}
}

func TestWebCredentialsRefusesUnsafeFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links and modes")
	}
	w, dir := newWebCreds(t)
	w.Add(testCred("a"))
	good, _ := os.ReadFile(w.Path())

	os.Chmod(w.Path(), 0o644)
	if _, err := w.Load(); err == nil || !strings.Contains(err.Error(), "0600") {
		t.Errorf("0644: %v", err)
	}
	if err := w.Add(testCred("b")); err == nil {
		t.Error("0644: added")
	}

	os.Remove(w.Path())
	target := filepath.Join(t.TempDir(), "elsewhere.json")
	os.WriteFile(target, good, 0o600)
	os.Symlink(target, w.Path())
	if _, err := w.Load(); err == nil || !strings.Contains(err.Error(), "シンボリックリンク") {
		t.Errorf("link: %v", err)
	}
	if err := w.RaiseSignCount([]byte("a"), 4); err == nil {
		t.Error("link: written")
	}
	if b, _ := os.ReadFile(target); !bytes.Equal(b, good) {
		t.Error("the link's target was written")
	}

	os.Remove(w.Path())
	os.WriteFile(w.Path(), good, 0o600)
	currentUID = func() int { return os.Getuid() + 1 }
	_, err := w.Load()
	currentUID = os.Getuid
	if err == nil {
		t.Error("another user's file was read")
	}

	os.Chmod(dir, 0o777)
	_, err = w.Load()
	os.Chmod(dir, 0o700)
	if err == nil {
		t.Error("a folder others can write was used")
	}
}

// Inside the repository (a sandboxed agent writes there), the file is not used.
func TestWebCredentialsRefusesInsideRepository(t *testing.T) {
	repo := t.TempDir()
	w := NewWebCredentials(New(filepath.Join(repo, ".config", "yugao", FileName), repo))
	if err := w.Add(testCred("a")); err == nil {
		t.Error("added inside the repository")
	}
	if _, err := w.Load(); err == nil {
		t.Error("loaded inside the repository")
	}
}

func TestWebCredentialsRefusesMalformed(t *testing.T) {
	w, _ := newWebCreds(t)
	w.Add(testCred("a"))
	sign := func(raw string) string {
		mac, _ := w.key.Sign(signedCredentials([]byte(raw)))
		return `{"credentials":` + raw + `,"mac":"` + mac + `"}`
	}
	for name, body := range map[string]string{
		"not JSON":          `{`,
		"unknown field":     `{"credentials":[],"mac":"","x":1}`,
		"trailing":          sign(`[]`) + `{}`,
		"bad alg":           sign(`[{"id":"YQ","public_key":"YQ","alg":-8,"sign_count":0,"aaguid":"","created_at":"2026-12-08T00:00:00Z"}]`),
		"empty id":          sign(`[{"id":"","public_key":"YQ","alg":-7,"sign_count":0,"aaguid":"","created_at":"2026-12-08T00:00:00Z"}]`),
		"duplicate":         sign(`[{"id":"YQ","public_key":"YQ","alg":-7,"sign_count":0,"aaguid":"","created_at":"2026-12-08T00:00:00Z"},{"id":"YQ","public_key":"YQ","alg":-7,"sign_count":0,"aaguid":"","created_at":"2026-12-08T00:00:00Z"}]`),
		"unknown key field": sign(`[{"id":"YQ","public_key":"YQ","alg":-7,"sign_count":0,"aaguid":"","created_at":"2026-12-08T00:00:00Z","secret":"x"}]`),
		"too big":           `{"credentials":[],"mac":"` + strings.Repeat("0", maxWebCredentialsFile) + `"}`,
	} {
		os.WriteFile(w.Path(), []byte(body), 0o600)
		if _, err := w.Load(); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
	// A well-formed signed file reads.
	os.WriteFile(w.Path(), []byte(sign(`[{"id":"YQ","public_key":"YQ","alg":-257,"sign_count":3,"aaguid":"","created_at":"2026-12-08T00:00:00Z"}]`)), 0o600)
	if cs, err := w.Load(); err != nil || len(cs) != 1 || cs[0].SignCount != 3 || cs[0].AAGUID != nil {
		t.Errorf("good file: %+v, %v", cs, err)
	}
}

func TestWebCredentialsBounds(t *testing.T) {
	w, _ := newWebCreds(t)
	for i := range MaxWebCredentials {
		if err := w.Add(testCred(string(rune('A' + i)))); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Add(testCred("z")); !errors.Is(err, ErrTooManyWebCredentials) {
		t.Errorf("one over: %v", err)
	}
	for name, c := range map[string]webauthn.Credential{
		"no id":   {PublicKey: []byte("k"), Alg: webauthn.AlgES256},
		"no key":  {ID: []byte("x"), Alg: webauthn.AlgES256},
		"bad alg": {ID: []byte("x"), PublicKey: []byte("k"), Alg: -8},
		"aaguid":  {ID: []byte("x"), PublicKey: []byte("k"), Alg: webauthn.AlgES256, AAGUID: []byte{1}},
	} {
		if err := w.Remove([]byte("A")); err != nil {
			t.Fatal(err)
		}
		if err := w.Add(c); err == nil {
			t.Errorf("%s: added", name)
		}
	}
}
