package approvalkey

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func onlyKeyLeft(t *testing.T, path string, extra ...string) {
	t.Helper()
	want := map[string]bool{FileName: true}
	for _, e := range extra {
		want[e] = true
	}
	left, _ := os.ReadDir(filepath.Dir(path))
	for _, e := range left {
		if !want[e.Name()] {
			t.Errorf("left in the key's folder: %s", e.Name())
		}
	}
}

// Every creator is held in the middle of writing until all have started, so that all of
// them race to the name: one key wins, all read it, and no temporary file is left.
func TestAttackRacersAllWriteBeforeAnyLinks(t *testing.T) {
	const n = 8
	path := filepath.Join(t.TempDir(), "yugao", FileName)
	orig := writeKey
	t.Cleanup(func() { writeKey = orig })
	var arrived sync.WaitGroup
	arrived.Add(n)
	release := make(chan struct{})
	writeKey = func(f *os.File, key []byte) error {
		arrived.Done()
		<-release
		return orig(f, key)
	}
	sigs := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range sigs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sigs[i], errs[i] = New(path).Sign([]byte("m"))
		}()
	}
	arrived.Wait()
	close(release)
	wg.Wait()
	for i := range sigs {
		if errs[i] != nil || sigs[i] != sigs[0] {
			t.Errorf("%d: %q %v (first %q)", i, sigs[i], errs[i], sigs[0])
		}
	}
	onlyKeyLeft(t, path)
	b, err := os.ReadFile(path)
	if err != nil || len(b) != Size {
		t.Errorf("key = %d bytes, %v", len(b), err)
	}
}

// Signers, link signers, verifiers and revokers at once: nobody sees a broken key (only
// "no key yet" or the key), and all of them agree.
func TestAttackMixedConcurrentUse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "yugao", FileName)
	const n = 24
	sigs := make([]string, n)
	links := make([]string, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			k := New(path)
			switch i % 4 {
			case 0:
				s, err := k.Sign([]byte("m"))
				if err != nil {
					t.Errorf("sign: %v", err)
				}
				sigs[i] = s
			case 1:
				s, err := k.SignLink([]byte("m"))
				if err != nil {
					t.Errorf("signlink: %v", err)
				}
				links[i] = s
			case 2:
				if _, err := k.Verify([]byte("m"), strings.Repeat("0", 64)); err != nil && !errors.Is(err, ErrNoKey) {
					t.Errorf("verify saw a broken key: %v", err)
				}
				if _, err := k.VerifyLink([]byte("m"), strings.Repeat("0", 64)); err != nil && !errors.Is(err, ErrNoKey) {
					t.Errorf("verifylink saw a broken key: %v", err)
				}
			case 3:
				if err := k.Revoke("apv_x"); err != nil {
					t.Errorf("revoke: %v", err)
				}
			}
		}()
	}
	close(start)
	wg.Wait()
	var sig, link string
	for i := 0; i < n; i++ {
		if sigs[i] != "" {
			if sig == "" {
				sig = sigs[i]
			}
			if sigs[i] != sig {
				t.Errorf("signers disagree: %q vs %q", sigs[i], sig)
			}
		}
		if links[i] != "" {
			if link == "" {
				link = links[i]
			}
			if links[i] != link {
				t.Errorf("link signers disagree")
			}
		}
	}
	k := New(path)
	if ok, err := k.Verify([]byte("m"), sig); !ok || err != nil {
		t.Errorf("signature of the racers does not verify: %v %v", ok, err)
	}
	if ok, err := k.VerifyLink([]byte("m"), link); !ok || err != nil {
		t.Errorf("link signature of the racers does not verify: %v %v", ok, err)
	}
	if r, err := k.Revoked("apv_x"); !r || err != nil {
		t.Errorf("revoked = %v, %v", r, err)
	}
	onlyKeyLeft(t, path, RevokedFile)
}

// The temporary file is 0600 from the moment it exists, and the key is 0600.
func TestAttackModes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("modes")
	}
	path := filepath.Join(t.TempDir(), "yugao", FileName)
	orig := writeKey
	t.Cleanup(func() { writeKey = orig })
	var tmpMode os.FileMode
	var tmpName string
	writeKey = func(f *os.File, key []byte) error {
		fi, err := f.Stat()
		if err != nil {
			return err
		}
		tmpMode, tmpName = fi.Mode().Perm(), filepath.Base(f.Name())
		return orig(f, key)
	}
	if _, err := New(path).Sign([]byte("m")); err != nil {
		t.Fatal(err)
	}
	if tmpMode != 0o600 {
		t.Errorf("temporary file mode = %o", tmpMode)
	}
	if tmpName == FileName {
		t.Error("the key was written under its own name")
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("key: %v %v", fi, err)
	}
}

// A file already under the key's name is not replaced, whatever it is, and nothing is
// left behind.
func TestAttackTakenNameIsKept(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("modes and links")
	}
	cases := map[string]func(dir, path string) (watch string){
		"a loose regular file": func(dir, path string) string {
			os.WriteFile(path, []byte("mine"), 0o644)
			os.Chmod(path, 0o644)
			return path
		},
		"a short regular file": func(dir, path string) string {
			os.WriteFile(path, []byte("x"), 0o600)
			return path
		},
		"a link to a file": func(dir, path string) string {
			target := filepath.Join(dir, "target")
			os.WriteFile(target, []byte("precious"), 0o600)
			os.Symlink(target, path)
			return target
		},
		"a dangling link": func(dir, path string) string {
			target := filepath.Join(dir, "nowhere")
			os.Symlink(target, path)
			return target
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "yugao")
			os.MkdirAll(dir, 0o700)
			path := filepath.Join(dir, FileName)
			watch := setup(dir, path)
			before, berr := os.ReadFile(watch)
			for _, f := range []func(*Key) error{
				func(k *Key) error { _, err := k.Sign([]byte("m")); return err },
				func(k *Key) error { _, err := k.SignLink([]byte("m")); return err },
				func(k *Key) error { return k.Revoke("apv_x") },
			} {
				if err := f(New(path)); err == nil {
					t.Error("used a key that is not a good key")
				}
			}
			after, aerr := os.ReadFile(watch)
			if (berr == nil) != (aerr == nil) || !bytes.Equal(before, after) {
				t.Errorf("%s changed: %q (%v) -> %q (%v)", watch, before, berr, after, aerr)
			}
			left, _ := os.ReadDir(dir)
			for _, e := range left {
				if strings.Contains(e.Name(), ".tmp-") {
					t.Errorf("temporary file left: %s", e.Name())
				}
			}
			if _, err := os.Lstat(filepath.Join(dir, RevokedFile)); err == nil {
				t.Error("revoked list made beside a bad key")
			}
		})
	}
}

// A good key that is already there is not replaced by create.
func TestAttackExistingKeyUntouched(t *testing.T) {
	path := filepath.Join(t.TempDir(), "yugao", FileName)
	k := New(path)
	first, err := k.Sign([]byte("m"))
	if err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	if err := k.create(); !errors.Is(err, os.ErrExist) {
		t.Errorf("create over a key = %v, want ErrExist", err)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Error("the key was replaced")
	}
	if again, _ := New(path).Sign([]byte("m")); again != first {
		t.Error("another key was made")
	}
	onlyKeyLeft(t, path)
}

// Failing in different ways while writing leaves nothing, the key's name is never taken
// by a partial key, and the next use makes a key.
func TestAttackFailedWritesLeaveNothing(t *testing.T) {
	orig := writeKey
	t.Cleanup(func() { writeKey = orig })
	for name, w := range map[string]func(*os.File, []byte) error{
		"nothing written": func(f *os.File, key []byte) error { return errors.New("boom") },
		"all written but an error": func(f *os.File, key []byte) error {
			f.Write(key)
			return errors.New("boom")
		},
		"closed early": func(f *os.File, key []byte) error { f.Close(); _, err := f.Write(key); return err },
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "yugao", FileName)
			writeKey = w
			k := New(path)
			if _, err := k.Sign([]byte("m")); err == nil {
				t.Fatal("signed")
			}
			if _, err := k.Verify([]byte("m"), strings.Repeat("0", 64)); !errors.Is(err, ErrNoKey) {
				t.Errorf("verify after a failed make = %v, want ErrNoKey", err)
			}
			if left, _ := os.ReadDir(filepath.Dir(path)); len(left) != 0 {
				t.Errorf("left: %v", left)
			}
			writeKey = orig
			if _, err := k.Sign([]byte("m")); err != nil {
				t.Errorf("next use: %v", err)
			}
			onlyKeyLeft(t, path)
		})
	}
}
