//go:build !windows

package store

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// The read transactions of a store opened only to read (openspec/changes/archive/2026-12-07-approval-show
// design.md 2 章, tasks.md 1.4).

// The ids of the rows TestReadOnlyViewReads writes.
const (
	roC1 = "chg_01J00000000000000000000RC1"
	roT1 = "th_01J00000000000000000000RT1"
)

// ReadOnly.View reads the rows with ReadTx's functions and changes nothing.
func TestReadOnlyViewReads(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	now := fmtTime(time.Now().UTC())
	rawExec(t, c,
		change+`('`+roC1+`','mine','main','feat/a','o','o','o','user',1,'open','\x1b[2JA','agent:cli','`+now+`','`+now+`')`,
		`INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at) VALUES ('`+roT1+`','`+roC1+`','open','user:tui','x','x')`,
	)
	before := sum(t, Path(c))
	r, err := OpenReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var got review.Change
	var ths []review.Thread
	if err := r.View(bg, func(tx *ReadTx) error {
		var err error
		if got, err = tx.Change(roC1); err != nil {
			return err
		}
		ths, err = tx.Threads(roC1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got.ID != roC1 || got.HeadBranch != "feat/a" || len(ths) != 1 || ths[0].ID != roT1 {
		t.Fatalf("change = %+v, threads = %+v", got, ths)
	}
	if strings.ContainsRune(got.Title, 0x1b) {
		t.Errorf("title not made safe: %q", got.Title)
	}
	// A missing row is review.ErrNotFound, as through Store.View.
	err = r.View(bg, func(tx *ReadTx) error { _, err := tx.Change("nope"); return err })
	if !errors.Is(err, review.ErrNotFound) {
		t.Errorf("missing change: %v", err)
	}
	if sum(t, Path(c)) != before {
		t.Error("yugao.db changed")
	}
}

// A store of another version is not read (nor migrated).
func TestReadOnlyViewOtherVersion(t *testing.T) {
	t.Parallel()
	for _, v := range []int{4, len(migrations) + 1} {
		c := gitDirAt(t, v)
		r, err := OpenReadOnly(bg, foundAt(c))
		if err != nil {
			t.Fatal(err)
		}
		called := false
		err = r.View(bg, func(*ReadTx) error { called = true; return nil })
		r.Close()
		var ve *VersionError
		if !errors.As(err, &ve) || ve.Have != v || called {
			t.Fatalf("v%d: err = %v, called %v", v, err, called)
		}
	}
}

// A trigger written from a sandbox stops the reading before fn.
func TestReadOnlyViewRefusesTriggers(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	rawExec(t, c, `CREATE TRIGGER x AFTER INSERT ON changes BEGIN SELECT 1; END`)
	r, err := OpenReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	called := false
	if err := r.View(bg, func(*ReadTx) error { called = true; return nil }); err == nil || called {
		t.Fatalf("err = %v, called %v", err, called)
	}
}

// ReadTx has no function that writes: only Tx (which embeds it) has them.
func TestReadTxHasNoWriter(t *testing.T) {
	t.Parallel()
	writes := []string{"Insert", "Update", "Delete", "Set", "Put", "Clear", "PostReply", "Add", "Show", "Init"}
	rt := reflect.TypeOf((*ReadTx)(nil))
	for i := range rt.NumMethod() {
		name := rt.Method(i).Name
		for _, w := range writes {
			if strings.HasPrefix(name, w) {
				t.Errorf("ReadTx has %s", name)
			}
		}
	}
	if _, ok := reflect.TypeOf((*Tx)(nil)).MethodByName("InsertChange"); !ok {
		t.Error("Tx lost InsertChange")
	}
	if _, ok := rt.MethodByName("Change"); !ok {
		t.Error("ReadTx lacks Change")
	}
}
