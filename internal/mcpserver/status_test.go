package mcpserver

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/wire"
)

// get_status (openspec/changes/archive/2026-12-05-status-jsondesign.md 6a 章): the shape of `yugao status
// --json`, the server's repository only, read only and not counted as a write.
func TestGetStatus(t *testing.T) {
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	s, err := wire.OpenMCP(context.Background(), f.repo.Dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.srv.Status = s.Status
	cs := connect(t, f.srv, "claude-code")

	var st readmodel.Status
	mustCall(t, cs, "get_status", map[string]any{}, &st)
	if st.SchemaVersion != 1 || st.Mode != readmodel.StatusRepo || len(st.Repos) != 1 || len(st.Repos[0].Rows) != 1 ||
		st.Repos[0].Rows[0].ChangeID != id {
		t.Fatalf("status = %+v", st)
	}
	direct, err := s.Status.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	direct.ReadAt, direct.Repos[0].ReadAt = st.ReadAt, st.Repos[0].ReadAt
	a, _ := json.Marshal(st)
	b, _ := json.Marshal(direct)
	if string(a) != string(b) {
		t.Errorf("get_status = %s\nstatus = %s", a, b)
	}

	// An argument is refused (it takes no change, path or folder).
	if res := call(t, cs, "get_status", map[string]any{"folder": ".."}, nil); !res.IsError {
		t.Errorf("get_status with folder = %s", text(res))
	}

	// More calls than the hour's writes: none refused, and the store does not change.
	db := filepath.Join(f.repo.Dir, ".git", "yugao", "yugao.db")
	before := fileSum(t, db)
	for i := range writesPerHour + 100 {
		if res := call(t, cs, "get_status", map[string]any{}, nil); res.IsError {
			t.Fatalf("call %d: %s", i, text(res))
		}
	}
	if fileSum(t, db) != before {
		t.Error("yugao.db changed")
	}
	// The writes are all still there.
	mustCall(t, cs, "update_description", map[string]any{"change": id, "title": "書ける"}, nil)
}

// A server without a status says so.
func TestGetStatusWithoutStatus(t *testing.T) {
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	if res := call(t, f.cs, "get_status", map[string]any{}, nil); !res.IsError {
		t.Errorf("get_status = %s", text(res))
	}
}

// fileSum is the SHA-256 of the store p and its -wal (a write in WAL mode goes there).
func fileSum(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	wal, _ := os.ReadFile(p + "-wal")
	return fmt.Sprintf("%x %x", sha256.Sum256(b), sha256.Sum256(wal))
}
