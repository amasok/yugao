package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Rows of send_seen as another writer of the .git directory can leave them: read as they
// are, cut short, never an error; and no record without its parts.
func TestAttackSendSeenBrokenRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := Open(ctx, filepath.Join(t.TempDir(), DirName, FileName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.db.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	// (no change row is needed to read one)
	exec(`PRAGMA foreign_keys = OFF`)
	big := strings.Repeat("a", 1<<20)
	for name, v := range map[string][3]any{
		"empty":   {"", "", ""},
		"huge":    {big, big, big},
		"blobs":   {[]byte{0xff, 0x00}, []byte{0x1b}, []byte{0xfe}},
		"numbers": {1, 2, 3},
		"control": {"\x1b[2J", "not a time", "\x00\x1b"},
	} {
		exec(`INSERT OR REPLACE INTO send_seen (change_id, item, digest, seen_at, mac) VALUES ('c', 'push', ?, ?, ?)`, v[0], v[1], v[2])
		err := s.View(ctx, func(tx *Tx) error {
			got, ok, err := tx.SendSeen("c", review.SendPush)
			if err != nil {
				return err
			}
			if !ok || len(got.Digest) > 1024 || len(got.MAC) > 1024 || strings.ContainsRune(got.Digest+got.MAC, 0x1b) {
				t.Errorf("%s: ok %v, %d and %d bytes", name, ok, len(got.Digest), len(got.MAC))
			}
			return nil
		})
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, bad := range []review.SendSeen{
		{ChangeID: "c", Digest: "d", MAC: "m"},
		{ChangeID: "c", Item: review.SendPush, MAC: "m"},
		{ChangeID: "c", Item: review.SendPush, Digest: "d"},
	} {
		if err := s.Update(ctx, func(tx *Tx) error { return tx.PutSendSeen(bad) }); err == nil {
			t.Errorf("put %+v", bad)
		}
	}
}
