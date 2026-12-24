package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/termsafe"
)

// BLOB edges (#52): NULL and the empty BLOB stay as they are, invalid UTF-8 and a Cf
// character are made safe, and the value read as any, NullString or RawBytes is safe too.
func TestAttackBlobEdges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := under(sample).openPath(ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.db.ExecContext(ctx, "INSERT INTO notes(body) VALUES (X''), (X'61c2ad62'), (X'61ff62'), (X'611b5b324a62')"); err != nil {
		t.Fatal(err)
	}
	var got []string
	rows, err := s.db.QueryContext(ctx, "SELECT body FROM notes ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var v any
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		b, ok := v.([]byte)
		if !ok {
			t.Fatalf("a BLOB came as %T", v)
		}
		got = append(got, string(b))
	}
	rows.Close()
	want := []string{"", "ab", "a�b", "a[2Jb"}
	for i := range want {
		if got[i] != want[i] || !termsafe.Safe(got[i]) {
			t.Errorf("row %d = %+q, want %+q", i, got[i], want[i])
		}
	}
	var raw sql.RawBytes
	r, err := s.db.QueryContext(ctx, "SELECT body FROM notes WHERE id = 4")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if !r.Next() || r.Scan(&raw) != nil || string(raw) != want[3] {
		t.Errorf("RawBytes = %+q", raw)
	}
	var ns sql.NullString
	if err := s.db.QueryRowContext(ctx, "SELECT NULL").Scan(&ns); err != nil || ns.Valid {
		t.Errorf("NULL = %+v %v", ns, err)
	}
	var b []byte
	if err := s.db.QueryRowContext(ctx, "SELECT NULL").Scan(&b); err != nil || b != nil {
		t.Errorf("NULL as bytes = %+q %v", b, err)
	}
	// An integer and a TEXT are as they were.
	var n int64
	var txt string
	if err := s.db.QueryRowContext(ctx, "SELECT 7, 'x'||char(27)||'[2Jy'").Scan(&n, &txt); err != nil || n != 7 || txt != "x[2Jy" {
		t.Errorf("int/text = %d %+q %v", n, txt, err)
	}
}
