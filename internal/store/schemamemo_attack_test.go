//go:build !windows

package store

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"strconv"
	"sync"
	"testing"
)

// Attacks on the schemas CrossSummary checked once (#157 段 b): a schema that was changed
// is never taken for the one checked.

func openRaw(t *testing.T, c string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+Path(c))
	if err != nil {
		t.Fatal(err)
	}
	return db
}

// A schema that failed the checks is not kept: it fails every time, and once mended it
// passes.
func TestAttackSchemaFailureNotKept(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	o, n := countedOpening(t)
	rawExec(t, c, `CREATE VIEW v AS SELECT 1`)
	for i := range 3 {
		if _, err := readSummaryWith(t, o, c); !errors.Is(err, ErrShape) {
			t.Fatalf("reading %d: err = %v, want ErrShape", i, err)
		}
	}
	if got := n.Load(); got != 3 {
		t.Errorf("schema checked %d times, want 3 (a failed one is not kept)", got)
	}
	rawExec(t, c, `DROP VIEW v`)
	if _, err := readSummaryWith(t, o, c); err != nil {
		t.Errorf("after the view was dropped: %v", err)
	}
	rawExec(t, c, `CREATE VIEW v AS SELECT 1`)
	if _, err := readSummaryWith(t, o, c); !errors.Is(err, ErrShape) {
		t.Errorf("view back: err = %v, want ErrShape", err)
	}
}

// What the checks read of a table (its columns) changing after the store was checked: the
// ALTERs that change schema_version and the text of a table written by hand that does not.
func TestAttackSchemaColumnsChangedAfterChecked(t *testing.T) {
	t.Parallel()
	cases := map[string][]string{
		"rename column":    {`ALTER TABLE changes RENAME COLUMN title TO titel`},
		"drop column":      {`ALTER TABLE changes DROP COLUMN title`},
		"rename table":     {`ALTER TABLE rounds RENAME TO rounds2`},
		"hand-made column": {`PRAGMA writable_schema = ON`, `UPDATE sqlite_schema SET sql = replace(sql, ' title ', ' titel ') WHERE name = 'changes'`},
		"hand-made drop":   {`PRAGMA writable_schema = ON`, `DELETE FROM sqlite_schema WHERE name = 'rounds'`},
	}
	for name, stmts := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := gitDir(t, true)
			o, _ := countedOpening(t)
			if _, err := readSummaryWith(t, o, c); err != nil {
				t.Fatal(err)
			}
			before := schemaVersion(t, c)
			rawExec(t, c, stmts...)
			if name[:4] == "hand" && schemaVersion(t, c) != before {
				t.Logf("schema_version changed: %d → %d", before, schemaVersion(t, c))
			}
			if _, err := readSummaryWith(t, o, c); !errors.Is(err, ErrShape) {
				t.Errorf("err = %v, want ErrShape (the changed schema was not checked again)", err)
			}
		})
	}
}

// One store's schema checked is not another's: a bad store read after a good one (and the
// good one read again) is still told.
func TestAttackSchemaPerStore(t *testing.T) {
	t.Parallel()
	good, bad := gitDir(t, true), gitDir(t, true)
	rawExec(t, bad, `CREATE VIEW v AS SELECT 1`)
	o, _ := countedOpening(t)
	for range 3 {
		if _, err := readSummaryWith(t, o, good); err != nil {
			t.Fatal(err)
		}
		if _, err := readSummaryWith(t, o, bad); !errors.Is(err, ErrShape) {
			t.Fatalf("bad store: err = %v, want ErrShape", err)
		}
	}
}

// Readers running while a writer adds a view: once the view is committed, no reader that
// starts after it is given the summary.
func TestAttackSchemaConcurrentSpoil(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	o, _ := countedOpening(t)
	if _, err := readSummaryWith(t, o, c); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				// errors while it is written (busy, a shape) are fine here.
				r, err := o.openReadOnly(bg, foundAt(c))
				if err != nil {
					continue
				}
				r.CrossSummary(bg)
				r.Close()
			}
		}()
	}
	rawExec(t, c, `CREATE TRIGGER tr AFTER INSERT ON changes BEGIN DELETE FROM changes; END`)
	var after sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		after.Add(1)
		go func() {
			defer after.Done()
			for range 5 {
				if _, err := readSummaryWith(t, o, c); !errors.Is(err, ErrShape) {
					errs <- err
					return
				}
			}
		}()
	}
	after.Wait()
	close(stop)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("a reader after the trigger was written: err = %v, want ErrShape", err)
	}
}

// The digest differs with the version, with every part of a row, and with how the rows
// split their texts (a length is written with each).
func TestAttackSchemaDigestSeparates(t *testing.T) {
	t.Parallel()
	read := func(c string, v int) [sha256.Size]byte {
		t.Helper()
		db := openRaw(t, c)
		defer db.Close()
		tx, err := db.BeginTx(bg, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		d, err := schemaDigest(bg, tx, v)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	c := gitDir(t, true)
	base := read(c, len(migrations))
	if read(c, len(migrations)) != base {
		t.Error("the digest of the same schema differs")
	}
	if read(c, len(migrations)+1) == base {
		t.Error("the digest does not depend on user_version")
	}
	// Two tables whose names and texts split differently.
	a, b := gitDir(t, true), gitDir(t, true)
	rawExec(t, a, `CREATE TABLE ab (c)`, `CREATE TABLE d (e)`)
	rawExec(t, b, `CREATE TABLE a (bc)`, `CREATE TABLE b (de)`)
	if read(a, 1) == read(b, 1) {
		t.Error("different schemas have the same digest")
	}
}

// The memo is bounded: past the limit it starts again and a path put again does not make
// it start again.
func TestAttackSchemaMemoBound(t *testing.T) {
	t.Parallel()
	m := schemaMemo{m: map[string][sha256.Size]byte{}}
	var d [sha256.Size]byte
	for i := range maxCheckedSchemas {
		m.put("p"+strconv.Itoa(i), d)
	}
	m.put("p0", [sha256.Size]byte{1})
	if len(m.m) != maxCheckedSchemas {
		t.Fatalf("len = %d after an update, want %d", len(m.m), maxCheckedSchemas)
	}
	if m.checked("p0", d) || !m.checked("p0", [sha256.Size]byte{1}) {
		t.Error("an update did not replace the digest")
	}
	m.put("new", d)
	if len(m.m) > maxCheckedSchemas {
		t.Errorf("len = %d, over %d", len(m.m), maxCheckedSchemas)
	}
	if !m.checked("new", d) {
		t.Error("the path put past the limit is not kept")
	}
}
