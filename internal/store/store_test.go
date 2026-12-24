package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/termsafe"
)

// sample are migrations for the tests of the mechanism (the real list may still be empty).
var sample = []string{
	`CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT NOT NULL);`,
	`ALTER TABLE notes ADD COLUMN title TEXT NOT NULL DEFAULT '';`,
}

// under is osOpening with migs in place of the package's migrations: another build's, for
// this opening only. A test that opens again with others sets its migs.
func under(migs []string) *opening {
	o := osOpening()
	o.migs = migs
	return o
}

// The program opens stores with the package's migrations only: osOpening, which the
// exported functions use, sets no others, and nothing but the tests sets opening.migs.
func TestOnlyTheTestsSetMigrations(t *testing.T) {
	t.Parallel()
	for name, o := range map[string]*opening{"osOpening": osOpening(), "no opening": nil} {
		if o != nil && o.migs != nil {
			t.Errorf("%s sets migs", name)
		}
		if got := o.migrations(); len(got) != len(migrations) || &got[0] != &migrations[0] {
			t.Errorf("%s: not the package's migrations", name)
		}
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	found := map[string]int{} // the function (or "field") of each use of the name migs of an opening
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			in := name
			if fn, ok := d.(*ast.FuncDecl); ok {
				in = fn.Name.Name
			}
			ast.Inspect(d, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.SelectorExpr:
					if n.Sel.Name == "migs" {
						found[in]++
					}
				case *ast.KeyValueExpr:
					if k, ok := n.Key.(*ast.Ident); ok && k.Name == "migs" {
						t.Errorf("%s: migs set in a literal", fset.Position(n.Pos()))
					}
				case *ast.CompositeLit:
					// opening{uid, …} without the names would set it unseen.
					if id, ok := n.Type.(*ast.Ident); ok && id.Name == "opening" && len(n.Elts) > 0 {
						if _, ok := n.Elts[0].(*ast.KeyValueExpr); !ok {
							t.Errorf("%s: an opening made without the names of its fields", fset.Position(n.Pos()))
						}
					}
				case *ast.AssignStmt:
					for _, l := range n.Lhs {
						if id, ok := l.(*ast.Ident); ok && id.Name == "migrations" {
							t.Errorf("%s: the package's migrations are replaced", fset.Position(n.Pos()))
						}
					}
				}
				return true
			})
		}
	}
	// Read (compared with nil, returned) by opening.migrations and by nothing else.
	if len(found) != 1 || found["migrations"] != 2 {
		t.Errorf("opening.migs is used in %v, want only in migrations (2 readings)", found)
	}
}

func userVersion(t *testing.T, s *Store) int {
	t.Helper()
	var v int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// A new file is made with 0600 (and its folder with 0700), and every migration is applied.
func TestOpenCreatesAndMigrates(t *testing.T) {
	t.Parallel()
	o := under(sample)
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sub", "store.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Path() != path {
		t.Errorf("Path = %q", s.Path())
	}
	if v := userVersion(t, s); v != len(sample) {
		t.Errorf("user_version = %d, want %d", v, len(sample))
	}
	if _, err := s.db.Exec("INSERT INTO notes(body, title) VALUES ('b', 't')"); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("file mode = %v", fi.Mode().Perm())
		}
		di, err := os.Stat(filepath.Dir(path))
		if err != nil {
			t.Fatal(err)
		}
		if di.Mode().Perm() != 0o700 {
			t.Errorf("folder mode = %v", di.Mode().Perm())
		}
	}
}

// A store made with fewer migrations gets only the new ones, and its rows are kept.
func TestOpenAppliesOnlyNewMigrations(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	o := under(sample[:1])
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec("INSERT INTO notes(body) VALUES ('keep')"); err != nil {
		t.Fatal(err)
	}
	s.Close()

	o.migs = sample
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var body, title string
	if err := s.db.QueryRow("SELECT body, title FROM notes").Scan(&body, &title); err != nil || body != "keep" || title != "" {
		t.Errorf("row = %q %q, %v", body, title, err)
	}
	if v := userVersion(t, s); v != 2 {
		t.Errorf("user_version = %d", v)
	}
}

// A store written by a newer build is refused, and left as it was.
func TestOpenNewerSchemaFails(t *testing.T) {
	t.Parallel()
	o := under(sample)
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(sample)+3)); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := o.openPath(ctx, path); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("Open = %v, want ErrNewerSchema", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != len(sample)+3 {
		t.Errorf("user_version = %d, %v", v, err)
	}
}

// A migration that fails is rolled back with the ones applied before it in the same open
// (they are one transaction, #86): the version stays, and nothing of them is left.
func TestFailedMigrationRollsBack(t *testing.T) {
	t.Parallel()
	o := under([]string{
		sample[0],
		`CREATE TABLE half (id INTEGER); SELECT * FROM no_such_table;`,
	})
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	if _, err := o.openPath(ctx, path); err == nil {
		t.Fatal("Open succeeded")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v, n int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != 0 {
		t.Errorf("user_version = %d, %v", v, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name IN ('half', 'notes')").Scan(&n); err != nil || n != 0 {
		t.Errorf("half-made table left: %d, %v", n, err)
	}
}

// Several processes (here, stores) opening a new file at once each apply every migration
// exactly once. They wait for the one that migrates as long as the test runs (heldBusy),
// whatever the load.
func TestConcurrentOpenMigratesOnce(t *testing.T) {
	t.Parallel()
	o := heldBusy(t)
	o.migs = sample
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "store.db")
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := o.openPath(ctx, path)
			if err != nil {
				errs <- err
				return
			}
			errs <- s.Close()
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v := userVersion(t, s); v != len(sample) {
		t.Errorf("user_version = %d", v)
	}
}

// The real migrations open: an empty path becomes a store at their version.
func TestOpenWithTheRealMigrations(t *testing.T) {
	t.Parallel()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v := userVersion(t, s); v != len(migrations) {
		t.Errorf("user_version = %d, want %d", v, len(migrations))
	}
}

// Text is read out of the store without terminal control characters, however it got in;
// tx commits, and rolls back on an error.
func TestReadsAreTerminalSafeAndTx(t *testing.T) {
	t.Parallel()
	o := under(sample)
	ctx := context.Background()
	s, err := o.openPath(ctx, filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	evil := "x\x1b]52;c;ZXZpbA==\x07\u009b2J‮"
	if err := s.tx(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO notes(body) VALUES (?)", evil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	if err := s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO notes(body) VALUES ('rolled back')"); err != nil {
			return err
		}
		return boom
	}); !errors.Is(err, boom) {
		t.Fatalf("tx = %v", err)
	}
	var bodies []string
	// both the direct query and a prepared statement go through the safe driver
	rows, err := s.db.QueryContext(ctx, "SELECT body FROM notes")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var b string
		if err := rows.Scan(&b); err != nil {
			t.Fatal(err)
		}
		bodies = append(bodies, b)
	}
	rows.Close()
	stmt, err := s.db.PrepareContext(ctx, "SELECT body FROM notes WHERE id = ?")
	if err != nil {
		t.Fatal(err)
	}
	defer stmt.Close()
	var b string
	if err := stmt.QueryRowContext(ctx, 1).Scan(&b); err != nil {
		t.Fatal(err)
	}
	bodies = append(bodies, b)
	if len(bodies) != 2 {
		t.Fatalf("bodies = %q (the rolled-back row must not be there)", bodies)
	}
	for _, b := range bodies {
		if b != "x]52;c;ZXZpbA==2J" || !termsafe.Safe(b) {
			t.Errorf("body = %q", b)
		}
	}
}
