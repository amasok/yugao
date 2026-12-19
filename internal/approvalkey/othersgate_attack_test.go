package approvalkey

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Additional attacks on OthersGate file resistance (broken org_refused, parent symlink,
// directory/permissions, and concurrent updates).

func TestAttackOthersGateBrokenOrgRefusedReplaced(t *testing.T) {
	cases := map[string]string{
		"bad time":       `{"version":1,"reads":{},"org_refused":{"cli":"not-a-time"}}`,
		"number value":   `{"version":1,"reads":{},"org_refused":{"cli":12345}}`,
		"array":          `{"version":1,"reads":{},"org_refused":["cli"]}`,
		"huge org field": `{"version":1,"reads":{},"org_refused":{"` + strings.Repeat("k", 70<<10) + `":"2026-12-10T10:00:00Z"}}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), OthersReadFile)
			if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			called := false
			err := NewOthersGate(p, NoRepo()).Update(func(*OthersRecord) bool {
				called = true
				return true
			})
			if !errors.Is(err, ErrOthersReadBroken) || called {
				t.Fatalf("err=%v called=%v", err, called)
			}
			// Replaced with an empty valid v1 record so the next Update succeeds.
			var got OthersRecord
			if err := NewOthersGate(p, NoRepo()).Update(func(r *OthersRecord) bool {
				got = *r
				return false
			}); err != nil {
				t.Fatalf("after replacement: %v", err)
			}
			if len(got.Reads) != 0 || len(got.OrgRefused) != 0 {
				t.Errorf("replaced record not empty: %+v", got)
			}
		})
	}
}

func TestAttackOthersGateRejectsSymlinkDirAndDirectoryFileAndLoosePerms(t *testing.T) {
	t.Run("parent directory is symlink", func(t *testing.T) {
		root := t.TempDir()
		realDir := filepath.Join(root, "real")
		if err := os.MkdirAll(realDir, 0o700); err != nil {
			t.Fatal(err)
		}
		linkDir := filepath.Join(root, "linkdir")
		if err := os.Symlink(realDir, linkDir); err != nil {
			t.Fatal(err)
		}
		called := false
		err := NewOthersGate(filepath.Join(linkDir, OthersReadFile), NoRepo()).Update(func(*OthersRecord) bool {
			called = true
			return true
		})
		if err == nil || called {
			t.Fatalf("symlink dir allowed: err=%v called=%v", err, called)
		}
	})

	t.Run("target path is a directory", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), OthersReadFile)
		if err := os.Mkdir(p, 0o700); err != nil {
			t.Fatal(err)
		}
		called := false
		err := NewOthersGate(p, NoRepo()).Update(func(*OthersRecord) bool {
			called = true
			return true
		})
		if err == nil || called {
			t.Fatalf("directory allowed: err=%v called=%v", err, called)
		}
	})

	for _, perm := range []os.FileMode{0o640, 0o660, 0o666} {
		t.Run(perm.String(), func(t *testing.T) {
			p := filepath.Join(t.TempDir(), OthersReadFile)
			if err := os.WriteFile(p, []byte(`{"version":1,"reads":{}}`), perm); err != nil {
				t.Fatal(err)
			}
			called := false
			err := NewOthersGate(p, NoRepo()).Update(func(*OthersRecord) bool {
				called = true
				return true
			})
			if err == nil || called {
				t.Fatalf("perm %v allowed: err=%v called=%v", perm, err, called)
			}
		})
	}
}

func TestAttackOthersGateConcurrentOrgRefusedUpdates(t *testing.T) {
	p := filepath.Join(t.TempDir(), OthersReadFile)
	at := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			entry := "cli"
			if idx%2 == 1 {
				entry = "mcp"
			}
			err := NewOthersGate(p, NoRepo()).Update(func(r *OthersRecord) bool {
				r.OrgRefused[entry] = at.Add(time.Duration(idx) * time.Second)
				r.Reads[entry] = at
				return true
			})
			if err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()

	var got OthersRecord
	if err := NewOthersGate(p, NoRepo()).Update(func(r *OthersRecord) bool {
		got = *r
		return false
	}); err != nil {
		t.Fatal(err)
	}
	if _, ok := got.OrgRefused["cli"]; !ok {
		t.Errorf("lost cli org_refused: %+v", got.OrgRefused)
	}
	if _, ok := got.OrgRefused["mcp"]; !ok {
		t.Errorf("lost mcp org_refused: %+v", got.OrgRefused)
	}
}
