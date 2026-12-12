package approvalkey

import (
	"os"
	"path/filepath"
	"testing"
)

// New requires the repository's git folder: a key made without one would check nothing
// (#130). A key meant to be used with no repository says so with NewOutsideRepo.
func TestNewRequiresTheRepository(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("New without the git folder did not stop")
		}
	}()
	New(filepath.Join(t.TempDir(), FileName), Inside{Top: t.TempDir()})
}

// Each of Inside's folders keeps the key out: the work tree, the git folder and the
// folder holding the repository.
func TestNewRefusesEachInsideFolder(t *testing.T) {
	base := t.TempDir()
	top, common, folder := filepath.Join(base, "f", "repo"), filepath.Join(base, "f", "repo", ".git"),
		filepath.Join(base, "f")
	for _, d := range []string{top, common} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	in := Inside{Top: top, Common: common, Folder: folder}
	for name, dir := range map[string]string{"top": top, "common": common, "folder": filepath.Join(folder, "cfg")} {
		t.Run(name, func(t *testing.T) {
			if _, err := New(filepath.Join(dir, FileName), in).Sign([]byte("m")); err == nil {
				t.Errorf("signed with a key in %s", name)
			}
		})
	}
	// Outside all of them it is used.
	if _, err := New(filepath.Join(t.TempDir(), FileName), in).Sign([]byte("m")); err != nil {
		t.Errorf("a key outside the repository: %v", err)
	}
	// A bare repository has no work tree.
	if _, err := New(filepath.Join(t.TempDir(), FileName), Inside{Common: common}).Sign([]byte("m")); err != nil {
		t.Errorf("a bare repository's key: %v", err)
	}
}

// NewOutsideRepo is checked as anywhere else: the place's checks still run.
func TestNewOutsideRepoChecksThePlace(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "cfg")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	if _, err := NewOutsideRepo(filepath.Join(link, FileName)).Sign([]byte("m")); err == nil {
		t.Error("signed with a key reached through a link")
	}
	if _, err := NewOutsideRepo(filepath.Join(t.TempDir(), FileName)).Sign([]byte("m")); err != nil {
		t.Errorf("Sign: %v", err)
	}
}
