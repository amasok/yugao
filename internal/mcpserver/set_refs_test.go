package mcpserver

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// set_change_refs (#216, openspec/changes/archive/2026-12-18-change-refs design.md 7.1): the schema refuses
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
	// The user's key and the key the user cleared are refused each with its own error.
	if _, err := f.user.Review.SetRefs(context.Background(), actor.UserTUI, id, review.RefsInput{
		{Key: "mine", Op: review.RefSet, Value: "u"}, {Key: "gone", Op: review.RefUnset}}); err != nil {
		t.Fatal(err)
	}
	set := i18n.Message(i18n.Ja, review.ErrRefUserSet)
	cleared := i18n.Message(i18n.Ja, review.ErrRefUserCleared)
	res = call(t, f.cs, "set_change_refs", map[string]any{"change": id, "refs": map[string]any{"mine": "a"}}, nil)
	if !res.IsError || !strings.Contains(text(res), set) || strings.Contains(text(res), cleared) {
		t.Errorf("the user's key = %s", text(res))
	}
	res = call(t, f.cs, "set_change_refs", map[string]any{"change": id, "refs": map[string]any{"gone": "a"}}, nil)
	if !res.IsError || !strings.Contains(text(res), cleared) || strings.Contains(text(res), set) {
		t.Errorf("the user's cleared key = %s", text(res))
	}
	var after readmodel.RefsResult
	mustCall(t, f.cs, "set_change_refs", map[string]any{"change": id, "refs": map[string]any{"k00": ""}}, &after)
	if after.Change.ID != id || after.Change.Refs["mine"] != "u" || len(after.Change.Refs) != 1 || after.Change.RefsBy["gone"] != "user" {
		t.Errorf("taken away = %+v", after.Change)
	}
}
