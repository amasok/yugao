package mcpserver

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// set_change_refs (#216, openspec/changes/change-refs design.md 7.1): the schema refuses
// no refs, null, a value not a string and 17 keys; {} is the use case's "no edits"; a
// call is one of the hour's writes; the result is {"change": …} with refs and refs_by.
func TestSetChangeRefs(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)

	seventeen := map[string]any{}
	for i := range 17 {
		seventeen[fmt.Sprintf("k%d", i)] = "v"
	}
	for name, args := range map[string]map[string]any{
		"no refs":   {"change": id},
		"null":      {"change": id, "refs": nil},
		"a number":  {"change": id, "refs": map[string]any{"prj": 3}},
		"null val":  {"change": id, "refs": map[string]any{"prj": nil}},
		"17 keys":   {"change": id, "refs": seventeen},
		"an array":  {"change": id, "refs": []any{"prj"}},
		"a writer":  {"change": id, "refs": map[string]any{"prj": "a"}, "by": "user:tui"},
		"empty obj": {"change": id, "refs": map[string]any{}},
	} {
		if res := call(t, f.cs, "set_change_refs", args, nil); !res.IsError {
			t.Errorf("%s: %s", name, text(res))
		}
	}

	before := len(f.srv.writes.calls)
	var out readmodel.RefsResult
	sixteen := map[string]any{}
	for i := range 16 {
		sixteen[fmt.Sprintf("k%02d", i)] = ""
	}
	sixteen["k00"] = "a=b,c"
	mustCall(t, f.cs, "set_change_refs", map[string]any{"change": id, "refs": sixteen}, &out)
	if out.Change.ID != id || len(out.Change.Refs) != 1 || out.Change.Refs["k00"] != "a=b,c" || out.Change.RefsBy["k00"] != "agent" {
		t.Fatalf("16 keys = %+v", out.Change)
	}
	if got := len(f.srv.writes.calls); got != before+1 {
		t.Errorf("writes = %d, want %d", got, before+1)
	}
	// Refused keys write nothing, and the error names the first key in order, not the value.
	res := call(t, f.cs, "set_change_refs", map[string]any{"change": id, "refs": map[string]any{"zz": "ok", "bb": "two words", "aa": "x\x7f"}}, nil)
	if !res.IsError || !strings.Contains(text(res), "aa") || strings.Contains(text(res), "two words") || strings.Contains(text(res), "zz") {
		t.Errorf("bad values = %s", text(res))
	}
	var after readmodel.RefsResult
	mustCall(t, f.cs, "set_change_refs", map[string]any{"change": id, "refs": map[string]any{"k00": ""}}, &after)
	if after.Change.ID != id || after.Change.Refs != nil || after.Change.RefsBy != nil {
		t.Errorf("taken away = %+v", after.Change)
	}
}
