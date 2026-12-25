package mcpserver

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/wire"
)

// get_approval (openspec/changes/archive/2026-12-07-approval-show design.md 1・2 章): the shape of `yugao
// approval show --json`, read only, not counted as a write, said to be read only.
func TestGetApproval(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	s, err := wire.OpenMCP(context.Background(), f.repo.Dir, wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.srv.Approval = s.Approval
	cs := connect(t, f.srv, "claude-code")

	var a readmodel.Approval
	mustCall(t, cs, "get_approval", map[string]any{"change": id}, &a)
	if a.SchemaVersion != 3 || a.Status != readmodel.ApprovalOK || a.Change == nil || a.Change.ChangeID != id || len(a.Screens) != 1 ||
		a.Screens[0].Kind != readmodel.ScreenPublish {
		t.Fatalf("approval = %+v", a)
	}
	direct, err := s.Approval.Show(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	direct.ReadAt = a.ReadAt
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(direct)
	if string(x) != string(y) {
		t.Errorf("get_approval = %s\napproval show = %s", x, y)
	}

	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range tools.Tools {
		if tl.Name == "get_approval" && (!strings.Contains(tl.Description, "読むだけ") || tl.Annotations == nil || !tl.Annotations.ReadOnlyHint) {
			t.Errorf("get_approval = %+v", tl)
		}
	}

	// The hour's writes used up: get_approval is still answered (it is no write), and the
	// store does not change. (Each call reads git: the writes are taken here rather than
	// made by 700 calls.)
	db := filepath.Join(f.repo.Dir, ".git", "yugao", "yugao.db")
	before := fileSum(t, db)
	for f.srv.writes.take(f.srv.Now(), writesPerHour) {
	}
	if res := call(t, cs, "add_comment", map[string]any{"change": id, "body": "x"}, nil); !res.IsError {
		t.Fatalf("the writes are not used up: %s", text(res))
	}
	for i := range 3 {
		if res := call(t, cs, "get_approval", map[string]any{}, nil); res.IsError {
			t.Fatalf("call %d: %s", i, text(res))
		}
	}
	if fileSum(t, db) != before {
		t.Error("yugao.db changed")
	}
	// A change not found is the tool's error.
	if res := call(t, cs, "get_approval", map[string]any{"change": "no-such-branch"}, nil); !res.IsError {
		t.Errorf("unknown change = %s", text(res))
	}
	// schema_version (openspec/changes/archive/2026-12-15-pr-edit design-ui.md 3 章): 1 is written as asked;
	// anything but 1, 2 and 3 is an input error.
	var v1, v2 readmodel.Approval
	mustCall(t, cs, "get_approval", map[string]any{"change": id, "schema_version": 1}, &v1)
	if v1.SchemaVersion != 1 || len(v1.Screens) != 1 {
		t.Errorf("v1 = %+v", v1)
	}
	mustCall(t, cs, "get_approval", map[string]any{"change": id, "schema_version": 2}, &v2)
	if v2.SchemaVersion != 2 || len(v2.Screens) != 1 {
		t.Errorf("v2 = %+v", v2)
	}
	for _, v := range []int{0, 4, -1} {
		if res := call(t, cs, "get_approval", map[string]any{"change": id, "schema_version": v}, nil); !res.IsError ||
			!strings.Contains(text(res), "schema_version") {
			t.Errorf("schema_version %d = %s", v, text(res))
		}
	}
}
