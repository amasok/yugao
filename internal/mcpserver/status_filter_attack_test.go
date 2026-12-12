package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/wire"
)

// Attacks on get_status {author}.
func TestGetStatusAuthorAttack(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	f.start(t)
	s, err := wire.OpenMCP(context.Background(), f.repo.Dir, wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.srv.Status = s.Status
	cs := connect(t, f.srv, "claude-code")

	for _, ok := range []string{strings.Repeat("a", 39), "@ME", "Alice-1"} {
		var st readmodel.Status
		mustCall(t, cs, "get_status", map[string]any{"author": ok}, &st)
		if st.Filter == nil {
			t.Errorf("author %q: no filter", ok)
		}
	}
	for _, bad := range []string{"@alice", "a\nb", "ａlice", "‮alice", "alice ", "@", "x[bot]", "a\x00", strings.Repeat("a", 40), strings.Repeat("a", 5000)} {
		res := call(t, cs, "get_status", map[string]any{"author": bad}, nil)
		if !res.IsError {
			t.Errorf("author %q = %s", bad, text(res))
		}
		if strings.Contains(text(res), "\x1b") || strings.Contains(text(res), "‮") {
			t.Errorf("author %q echoed raw: %q", bad, text(res))
		}
	}
	// A refusal leaves the tool usable, and without an author there is no filter.
	var plain readmodel.Status
	mustCall(t, cs, "get_status", map[string]any{}, &plain)
	if plain.Filter != nil || len(plain.Repos) != 1 {
		t.Errorf("plain %+v", plain)
	}
	var empty readmodel.Status
	mustCall(t, cs, "get_status", map[string]any{"author": ""}, &empty)
	if empty.Filter != nil {
		t.Errorf("empty author filter %+v", empty.Filter)
	}
}
