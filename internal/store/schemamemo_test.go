//go:build !windows

package store

import (
	"database/sql"
	"errors"
	"os"
	"sync/atomic"
	"testing"
)

// countedOpening is heldDeadline that counts the checks of the schema CrossSummary runs.
func countedOpening(t *testing.T) (*opening, *atomic.Int64) {
	o := heldDeadline(t)
	var n atomic.Int64
	o.checkSchema = func() { n.Add(1) }
	return o, &n
}

// schemaVersion is the store's PRAGMA schema_version.
func schemaVersion(t *testing.T, c string) int {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+Path(c))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v int
	if err := db.QueryRow("PRAGMA schema_version").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// A store read again with the same schema is not checked again (#157), each reading still
// opening the store anew.
func TestCrossSummaryChecksASchemaOnce(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	o, n := countedOpening(t)
	for i := range 3 {
		if _, err := readSummaryWith(t, o, c); err != nil {
			t.Fatalf("reading %d: %v", i, err)
		}
	}
	if got := n.Load(); got != 1 {
		t.Errorf("schema checked %d times, want 1", got)
	}
}

// A schema changed after it was checked is checked again, also when the change keeps
// PRAGMA schema_version (writable_schema) or when the file is another one put in place.
func TestCrossSummaryChecksAChangedSchemaAgain(t *testing.T) {
	t.Parallel()
	cases := map[string]func(t *testing.T, c string){
		"view": func(t *testing.T, c string) {
			rawExec(t, c, `CREATE VIEW v AS SELECT 1`)
		},
		"trigger": func(t *testing.T, c string) {
			rawExec(t, c, `CREATE TRIGGER tr AFTER INSERT ON changes BEGIN DELETE FROM changes; END`)
		},
		"table as view": func(t *testing.T, c string) {
			rawExec(t, c, `DROP TABLE rounds`, `CREATE VIEW rounds AS SELECT 'x' change_id, 1 number, 'x' handed_off_at, NULL closed_by`)
		},
		"view with writable_schema": func(t *testing.T, c string) {
			before := schemaVersion(t, c)
			rawExec(t, c, `PRAGMA writable_schema = ON`,
				`INSERT INTO sqlite_schema (type, name, tbl_name, rootpage, sql) VALUES ('view', 'v', 'v', 0, 'CREATE VIEW v AS SELECT 1')`)
			if after := schemaVersion(t, c); after != before {
				t.Fatalf("schema_version %d → %d: the case does not test a kept schema_version", before, after)
			}
		},
		"another file in place": func(t *testing.T, c string) {
			before := schemaVersion(t, c)
			other := gitDir(t, true)
			rawExec(t, other, `CREATE VIEW v AS SELECT 1`, `PRAGMA writable_schema = ON`, `PRAGMA schema_version = `+itoa(before))
			if v := schemaVersion(t, other); v != before {
				t.Fatalf("schema_version of the other file = %d, want %d", v, before)
			}
			for _, s := range []string{"-wal", "-shm"} {
				os.Remove(Path(c) + s)
			}
			if err := os.Rename(Path(other), Path(c)); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, spoil := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := gitDir(t, true)
			o, n := countedOpening(t)
			if _, err := readSummaryWith(t, o, c); err != nil {
				t.Fatal(err)
			}
			spoil(t, c)
			if _, err := readSummaryWith(t, o, c); !errors.Is(err, ErrShape) {
				t.Errorf("err = %v, want ErrShape", err)
			}
			if got := n.Load(); got != 2 {
				t.Errorf("schema checked %d times, want 2", got)
			}
		})
	}
}

// A schema whose table name is made a BLOB of the same bytes (writable_schema) is another
// schema: it is checked again, and the check does not find the table.
func TestCrossSummaryChecksABlobNameAgain(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	o, n := countedOpening(t)
	if _, err := readSummaryWith(t, o, c); err != nil {
		t.Fatal(err)
	}
	rawExec(t, c, `PRAGMA writable_schema = ON`, `UPDATE sqlite_schema SET name = CAST(name AS BLOB) WHERE name = 'rounds'`)
	if _, err := readSummaryWith(t, o, c); err == nil {
		t.Error("a schema with a BLOB table name was read")
	}
	if got := n.Load(); got != 2 {
		t.Errorf("schema checked %d times, want 2", got)
	}
}

// A store of another version is told so every time, its schema checked or not.
func TestCrossSummaryVersionEveryTime(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	o, _ := countedOpening(t)
	if _, err := readSummaryWith(t, o, c); err != nil {
		t.Fatal(err)
	}
	rawExec(t, c, `PRAGMA user_version = `+itoa(len(migrations)+1))
	var ve *VersionError
	for i := range 2 {
		if _, err := readSummaryWith(t, o, c); !errors.As(err, &ve) {
			t.Errorf("reading %d: err = %v, want a *VersionError", i, err)
		}
	}
}
