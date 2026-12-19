//go:build unix

package approvalkey

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
)

func within(t *testing.T, what string, fn func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- fn() }()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatalf("%s waited on a FIFO", what)
		return nil
	}
}

func privDir(t *testing.T) string {
	d := filepath.Join(t.TempDir(), "yugao")
	if err := os.Mkdir(d, 0o700); err != nil {
		t.Fatal(err)
	}
	return d
}

// A FIFO at each of the five files is refused at once, not waited on.
func TestAttackFIFOAtEveryFile(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(dir string) error
	}{
		{"key", func(dir string) error { return NewOutsideRepo(filepath.Join(dir, "approval.key")).Check() }},
		{"revoked", func(dir string) error {
			_, err := NewOutsideRepo(filepath.Join(dir, "approval.key")).Revoked("apv_x")
			return err
		}},
		{"webcreds", func(dir string) error {
			_, err := NewWebCredentials(NewOutsideRepo(filepath.Join(dir, "approval.key"))).Load()
			return err
		}},
		{"othersgate", func(dir string) error {
			return NewOthersGate(filepath.Join(dir, "others-read.json"), NoRepo()).Update(func(*OthersRecord) bool { return false })
		}},
		{"agentsync", func(dir string) error { return NewAgentSyncs(filepath.Join(dir, "agent-sync.json"), NoRepo()).Check() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := privDir(t)
			name := map[string]string{"key": "approval.key", "revoked": RevokedFile, "webcreds": WebCredentialsFile,
				"othersgate": "others-read.json", "agentsync": "agent-sync.json"}[tc.name]
			if err := syscall.Mkfifo(filepath.Join(dir, name), 0o600); err != nil {
				t.Fatal(err)
			}
			if tc.name == "webcreds" {
				if err := os.WriteFile(filepath.Join(dir, "approval.key"), make([]byte, Size), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := within(t, tc.name, func() error { return tc.run(dir) }); err == nil {
				t.Error("a FIFO was accepted")
			}
		})
	}
}

// readChecked on a file looked at before it was replaced is swapped; the messages are the
// caller's.
func TestAttackReadCheckedSwapped(t *testing.T) {
	dir := privDir(t)
	p := filepath.Join(dir, "f")
	os.WriteFile(p, []byte("abc"), 0o600)
	seen, _ := os.Lstat(p)
	swappedErr, bigErr := i18n.Errorf(tKeySwapped, p), i18n.Errorf(tKeySize, p)

	other := filepath.Join(dir, "g")
	os.WriteFile(other, []byte("zzz"), 0o600)
	os.Rename(other, p) // another file at the path
	if _, err := readChecked(tKeyWhat, p, seen, os.Getuid(), 10, swappedErr, bigErr); err != swappedErr {
		t.Errorf("another file: %v", err)
	}
	// A link put at the path.
	os.Remove(p)
	os.WriteFile(other, []byte("abc"), 0o600)
	os.Symlink(other, p)
	_, err := readChecked(tKeyWhat, p, seen, os.Getuid(), 10, swappedErr, bigErr)
	if err != swappedErr {
		t.Errorf("link at the open: %v", err)
	}
	// A FIFO put at the path.
	os.Remove(p)
	syscall.Mkfifo(p, 0o600)
	if err := within(t, "readChecked", func() error {
		_, err := readChecked(tKeyWhat, p, seen, os.Getuid(), 10, swappedErr, bigErr)
		return err
	}); err != swappedErr {
		t.Errorf("fifo at the open: %v", err)
	}
	// Limit exact.
	os.Remove(p)
	for n, want := range map[int]error{10: nil, 11: bigErr} {
		os.WriteFile(p, []byte(strings.Repeat("a", n)), 0o600)
		s, _ := os.Lstat(p)
		if _, err := readChecked(tKeyWhat, p, s, os.Getuid(), 10, swappedErr, bigErr); err != want {
			t.Errorf("%d bytes: %v", n, err)
		}
	}
	// Another user's file (the uid the test pretends).
	s, _ := os.Lstat(p)
	if _, err := readChecked(tKeyWhat, p, s, os.Getuid()+1, 10, swappedErr, bigErr); err == nil {
		t.Error("another user's file was read")
	}
}
