package store

import (
	"path/filepath"
	"slices"
	"testing"
)

// Migration 32 failing at its last statement leaves the store at 31 with none of its
// columns or tables, and it is made whole the next time.
func TestMigration32FailsWhole(t *testing.T) {
	t.Parallel()
	all := migrations
	o := under(all[:31])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()

	o.migs = append(slices.Clone(all[:31]), all[31]+"\nSELECT no_such_column;")
	if s, err = o.openPath(ctx, path); err == nil {
		s.Close()
		t.Fatal("a broken migration was applied")
	}
	o.migs = all[:32]
	if s, err = o.openPath(ctx, path); err != nil {
		t.Fatalf("after the failure: %v", err)
	}
	defer s.Close()
	var n int
	if err := s.db.QueryRow(`SELECT (SELECT count(*) FROM pragma_table_info('threads') WHERE name IN ('about','about_quote'))
  + (SELECT count(*) FROM sqlite_master WHERE name = 'body_texts')
  + (SELECT count(*) FROM pragma_table_info('proposal_versions') WHERE name = 'new_body')`).Scan(&n); err != nil || n != 4 {
		t.Errorf("%d of 4, %v", n, err)
	}
}
