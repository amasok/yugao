//go:build !windows

package store

import (
	"fmt"
	"testing"
)

// BenchmarkCrossSummaryTalks is the cross-repo reading of a store of 50 changes of 1,000
// messages each (local-canvas design-dash.md 4.1): with a fifth of them on no thread, and
// with none on no thread (the times of the change's own talk are then looked for through
// every message), of short bodies and of long ones (one message a page); and of 50 changes
// with no message, where preparing the queries is most of the time.
func BenchmarkCrossSummaryTalks(b *testing.B) {
	for _, tc := range []struct {
		name                  string
		messages, whole, body int // every whole-th message is on no thread
	}{{"whole", 1000, 5, 400}, {"threads_only", 1000, 1 << 30, 400}, {"threads_only_long", 1000, 1 << 30, 3000}, {"none", 0, 1, 1}} {
		b.Run(tc.name, func(b *testing.B) {
			c := gitDir(b, true)
			rawExec(b, c,
				`CREATE TABLE seq AS WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 1000) SELECT i FROM n`,
				`INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state, title,
  created_by, created_at, updated_at) SELECT printf('chg_01J%023d', i), 'mine', 'main', 'feat/'||i, 'o', 'o', 'o', 'user', 1, 'open', 'T',
  'user:cli', 'x', '2026-01-01T00:00:00Z' FROM seq WHERE i <= 50`,
				`INSERT INTO threads (id, change_id, state, path, line, created_by, created_at, updated_at)
  SELECT printf('th_01J%023d', c.i*100+t.i), printf('chg_01J%023d', c.i), 'open', 'a.go', t.i, 'agent:mcp:claude', 'x', '2026-01-01T00:00:00Z'
  FROM seq c, seq t WHERE c.i <= 50 AND t.i <= 20`,
				`INSERT INTO comments (id, thread_id, author, state, body, round, created_at, updated_at)
  SELECT 'cm_'||id, id, 'agent:mcp:claude', 'sent_local', 'b', 1, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z' FROM threads`,
				fmt.Sprintf(`INSERT INTO agent_messages (id, change_id, author, kind, body, thread_id, created_at)
  SELECT printf('msg_01J%%022d', c.i*10000+m.i), printf('chg_01J%%023d', c.i), iif(m.i %% 2, 'user:tui', 'agent:mcp:claude'), 'say',
  printf('%%.*c', %d, 'x'), iif(m.i %% %d, printf('th_01J%%023d', c.i*100+m.i%%20+1), NULL),
  strftime('%%Y-%%m-%%dT%%H:%%M:%%fZ', '2026-01-01', '+'||m.i||' seconds')
  FROM seq c, seq m WHERE c.i <= 50 AND m.i <= %d`, tc.body, tc.whole, tc.messages),
				`DROP TABLE seq`)
			r, err := OpenReadOnly(bg, foundAt(c))
			if err != nil {
				b.Fatal(err)
			}
			defer r.Close()
			b.ResetTimer()
			for range b.N {
				s, err := r.CrossSummary(bg)
				if err != nil || len(s.Changes) != 50 || s.DashMany {
					b.Fatalf("%d changes, many %v: %v", len(s.Changes), s.DashMany, err)
				}
			}
		})
	}
}
