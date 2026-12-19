//go:build !windows

package approvalkey

import (
	"os"
	"path/filepath"
	"testing"
)

// The owner check goes through the uid each of the key's users copies from the key.

func TestUIDAgentSyncsRefusesAnotherOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "agent-sync.json")
	a := NewAgentSyncs(path, NoRepo())
	if a.uid != os.Getuid() {
		t.Fatalf("uid = %d, want %d", a.uid, os.Getuid())
	}
	if err := a.Take(); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	a.uid++
	if err := a.Take(); err == nil {
		t.Error("Take used another user's file")
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("another user's file was written")
	}
	a.uid--
	if err := a.Take(); err != nil {
		t.Errorf("the owner is refused: %v", err)
	}
}

func TestUIDOthersGateRefusesAnotherOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", OthersReadFile)
	g := NewOthersGate(path, NoRepo())
	if g.uid != os.Getuid() {
		t.Fatalf("uid = %d, want %d", g.uid, os.Getuid())
	}
	if err := g.Update(func(r *OthersRecord) bool { return true }); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	g.uid++
	called := false
	if err := g.Update(func(r *OthersRecord) bool { called = true; return true }); err == nil || called {
		t.Errorf("Update used another user's file: err %v, called %v", err, called)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("another user's file was written")
	}
}

// The constructors that take a Key copy its uid, so a Key pretending another user makes
// users that pretend the same.
func TestUIDUsersCopyTheKeys(t *testing.T) {
	dir := t.TempDir()
	k := NewOutsideRepo(filepath.Join(dir, FileName))
	k.uid += 7
	if w := NewWebCredentials(k); w.file.uid != k.uid {
		t.Errorf("WebCredentials uid = %d, want %d", w.file.uid, k.uid)
	}
}
