//go:build !windows

package wire

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// Other people's open changes, written to the store as a sandbox could, come through the
// cross-repo read (peekStoreHeads) as TheirsOpen and TheirsFetch: checked, bounded, and
// with 新しい push only where GitHub's head is a valid, different one.
func TestAttackCrossTheirsOpenThroughWire(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	if _, err := f.s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	f.quiesce(t)
	id := func(tail string) string { return "chg_01M942345S9R3877DVM4VNZB" + tail }
	oidA, oidB := strings.Repeat("a", 40), strings.Repeat("b", 40)
	db := f.rawDB(t)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	theirs := func(tail, n, title, updated string) {
		exec(`INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state, title,
  created_by, created_at, updated_at, pr_number) VALUES (?, 'theirs', 'main', ?, 'o', 'o', ?, 'user', 0, 'open', ?, 'agent:cli', 'x', ?, ?)`,
			id(tail), "t-"+tail, oidA, title, updated, n)
	}
	snap := func(tail, n, head string) {
		exec(`INSERT INTO pr_snapshots (change_id, number, node_id, state, is_draft, head_oid, base_branch, review_decision, mergeable, merge_state,
  merge_methods, checks, reviewers, viewer_id, viewer_login, complete, read_at, synced_at, author)
  VALUES (?, ?, 'PR_9', 'OPEN', 0, ?, 'main', NULL, NULL, NULL, '[]', '{"state":"","items":[]}', '[]', 'U', 'me', 1, 'x', 'x', '')`,
			id(tail), n, head)
	}
	theirs("T1", "41", "Fix\x1b]52;c;aGk=\x07 parser", "2026-01-03T00:00:00Z")
	theirs("T2", "42", strings.Repeat("あ", 5000), "2026-01-02T00:00:00Z")
	theirs("T3", "43", "bad number", "2026-01-01T00:00:00Z")
	exec(`UPDATE changes SET pr_number = 'seven' WHERE id = ?`, id("T3"))
	snap("T1", "41", oidB) // a newer head
	snap("T2", "42", oidA) // the same head
	db.Close()

	cs := f.crossRegistered(t)
	r := crossRow(t, cs, "hello")
	if r.Status != readmodel.CrossOK {
		t.Fatalf("status = %q", r.Status)
	}
	if len(r.TheirsOpen) != 2 || r.TheirsOpen[0].Number != 41 || r.TheirsOpen[1].Number != 42 {
		t.Fatalf("TheirsOpen = %+v", r.TheirsOpen)
	}
	if !r.TheirsFetch[41] || r.TheirsFetch[42] || len(r.TheirsFetch) != 1 {
		t.Errorf("TheirsFetch = %v, want only #41", r.TheirsFetch)
	}
	if s := r.TheirsOpen[0].Title.String(); strings.ContainsAny(s, "\x1b\x07") || !strings.Contains(s, "parser") {
		t.Errorf("title = %q", s)
	}
	if n := len([]rune(r.TheirsOpen[1].Title.String())); n > 257 {
		t.Errorf("title is %d characters", n)
	}
	s := readmodel.SummarizeRepos([]readmodel.CrossRepo{r}, nil, nil, nil)[0]
	if s.TheirsUser != 2 || s.NewPush != 1 || s.Attention != readmodel.AttentionYou {
		t.Errorf("summary = %+v", s)
	}
}
