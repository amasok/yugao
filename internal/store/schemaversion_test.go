package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// SchemaVersion reads the version the file records now: a migration by another process
// after the store was opened shows (yugao web stops on it, web-approval design.md 1 章).
func TestSchemaVersionSeesAnotherProcessMigrate(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.db")
	s := openNew(t, path)
	v, err := s.SchemaVersion(ctx)
	if err != nil || v != Version() {
		t.Fatalf("SchemaVersion = %d, %v; want %d", v, err, Version())
	}
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, "PRAGMA user_version = 9999"); err != nil {
		t.Fatal(err)
	}
	if v, err := s.SchemaVersion(ctx); err != nil || v != 9999 {
		t.Errorf("SchemaVersion after the other process = %d, %v", v, err)
	}
}
