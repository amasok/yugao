package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/termsafe"
)

// A value written as a BLOB (by hand, or by a process that can write the file) is read out
// without control characters too, whether it is scanned as a string or as bytes (#52).
func TestAttackBlobIsTerminalSafe(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, err := under(sample).openPath(ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	evil := []byte("x\x1b]52;c;ZXZpbA==\x07‮\nok")
	if _, err := s.db.ExecContext(ctx, "INSERT INTO notes(body) VALUES (?)", evil); err != nil {
		t.Fatal(err)
	}
	var kind string
	if err := s.db.QueryRowContext(ctx, "SELECT typeof(body) FROM notes").Scan(&kind); err != nil || kind != "blob" {
		t.Fatalf("typeof = %q %v (the test needs a BLOB)", kind, err)
	}
	const want = "x]52;c;ZXZpbA==\nok"
	var str string
	if err := s.db.QueryRowContext(ctx, "SELECT body FROM notes").Scan(&str); err != nil {
		t.Fatal(err)
	}
	if str != want || !termsafe.Safe(str) {
		t.Errorf("as a string: %+q, want %+q", str, want)
	}
	var b []byte
	if err := s.db.QueryRowContext(ctx, "SELECT body FROM notes").Scan(&b); err != nil {
		t.Fatal(err)
	}
	if string(b) != want {
		t.Errorf("as bytes: %+q, want %+q", b, want)
	}
	// A safe BLOB is read as it is.
	if _, err := s.db.ExecContext(ctx, "DELETE FROM notes; INSERT INTO notes(body) VALUES (X'616263')"); err != nil {
		t.Fatal(err)
	}
	if err := s.db.QueryRowContext(ctx, "SELECT body FROM notes").Scan(&b); err != nil || string(b) != "abc" {
		t.Errorf("safe blob = %q %v", b, err)
	}
}
