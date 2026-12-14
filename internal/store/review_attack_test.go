package store

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

func termsafeString(s string) string { return termsafe.String(s) }

// Ten readings of the same head race: one writes.
func TestAttackSetChangeHeadRace(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	wrote := 0
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var w bool
			err := s.Update(ctx, func(tx *Tx) error {
				var err error
				w, err = tx.SetChangeHead(review.HeadMove{ID: chg1, FromHead: oid("a"), Head: oid(string(rune('c' + i))), Base: oid("b")}, t0)
				return err
			})
			if err != nil {
				t.Error(err)
			}
			if w {
				mu.Lock()
				wrote++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if wrote != 1 {
		t.Errorf("%d readings wrote", wrote)
	}
}

// SetChangeHead of a change that is not there, or with an empty "from", writes nothing.
func TestAttackSetChangeHeadMissing(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) })
	s.Update(ctx, func(tx *Tx) error {
		if w, err := tx.SetChangeHead(review.HeadMove{ID: chg2, FromHead: oid("a"), Head: oid("c"), Base: oid("b")}, t0); w || err != nil {
			t.Errorf("missing change: %v, %v", w, err)
		}
		if w, err := tx.SetChangeHead(review.HeadMove{ID: chg1, FromHead: "", Head: oid("c"), Base: oid("b")}, t0); w || err != nil {
			t.Errorf("empty from: %v, %v", w, err)
		}
		if w, err := tx.SetChangeHead(review.HeadMove{ID: chg1, FromHead: "' OR '1'='1", Head: oid("c"), Base: oid("b")}, t0); w || err != nil {
			t.Errorf("sql from: %v, %v", w, err)
		}
		return nil
	})
}

// FindIDs takes characters of SQL and LIKE as plain text; it never matches more than it says.
func TestAttackFindIDsOddSuffixes(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		return tx.InsertThread(review.Thread{ID: th1, ChangeID: chg1, State: review.ThreadOpen, CreatedBy: actor.AgentCLI, CreatedAt: t0, UpdatedAt: t0})
	})
	err := s.View(ctx, func(tx *Tx) error {
		for _, suf := range []string{"%", "%%%%%%", "______", "AAAA%%", "00000_", "' OR 1=1 --", "", "00000\n", "000001\n", "00000I", "00000i", "00000O", "00000L", "00000U", "０００００１", "000001\x00", "0000012"} {
			if ids, err := tx.FindIDs(review.PrefixThread, suf); err != nil || len(ids) != 0 {
				t.Errorf("FindIDs(%q) = %v, %v", suf, ids, err)
			}
		}
		if ids, _ := tx.FindIDs(review.PrefixThread, "000001"); len(ids) != 1 || ids[0] != th1 {
			t.Errorf("FindIDs(000001) = %v", ids)
		}
		// The same characters under another table do not cross over.
		if ids, _ := tx.FindIDs(review.PrefixChange, "000001"); len(ids) != 0 {
			t.Errorf("a thread's suffix found a change: %v", ids)
		}
		if _, err := tx.FindIDs("th_' OR 1=1 --", "000001"); err == nil {
			t.Error("an unknown prefix is accepted")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Rows with no parent, a second live change on one head, and the same id twice are refused
// by the store itself.
func TestAttackStoreIntegrity(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	err := s.Update(ctx, func(tx *Tx) error {
		return tx.InsertThread(review.Thread{ID: th1, ChangeID: chg1, State: review.ThreadOpen, CreatedBy: actor.AgentCLI, CreatedAt: t0, UpdatedAt: t0})
	})
	if err == nil {
		t.Error("a thread of no change was stored")
	}
	err = s.Update(ctx, func(tx *Tx) error {
		return tx.InsertComment(review.Comment{ID: cm1, ThreadID: th1, Author: actor.AgentCLI, State: review.SentLocal, Body: "x", CreatedAt: t0, UpdatedAt: t0})
	})
	if err == nil {
		t.Error("a comment of no thread was stored")
	}
	s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) })
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/y")) }); err == nil {
		t.Error("the same id twice")
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg2, "feat/x")) }); err == nil {
		t.Error("two live changes on one head")
	}
	// A failed transaction leaves nothing behind.
	err = s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertThread(review.Thread{ID: th1, ChangeID: chg1, State: review.ThreadOpen, CreatedBy: actor.AgentCLI, CreatedAt: t0, UpdatedAt: t0}); err != nil {
			return err
		}
		return fmt.Errorf("fail after the thread")
	})
	if err == nil {
		t.Fatal("no error")
	}
	s.View(ctx, func(tx *Tx) error {
		if ths, _ := tx.Threads(chg1); len(ths) != 0 {
			t.Errorf("a rolled-back thread stayed: %v", ths)
		}
		return nil
	})
}

// A NUL in a body, a long body, and text SQLite might cut or fold are stored as they are.
func TestAttackBodyRoundTrip(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	bodies := []string{"a\x00b", strings.Repeat("あ", 21845), "'; DROP TABLE comments; --", "line1\r\nline2\n", "  ", "𝒳", "x\x1b]52;c;aGk=\x07"}
	s.Update(ctx, func(tx *Tx) error {
		tx.InsertChange(sampleChange(chg1, "feat/x"))
		return tx.InsertThread(review.Thread{ID: th1, ChangeID: chg1, State: review.ThreadOpen, CreatedBy: actor.AgentCLI, CreatedAt: t0, UpdatedAt: t0})
	})
	for i, b := range bodies {
		id := fmt.Sprintf("cm_01J%023d", i+1)
		err := s.Update(ctx, func(tx *Tx) error {
			return tx.InsertComment(review.Comment{ID: review.CommentID(id), ThreadID: th1, Author: actor.AgentCLI, State: review.SentLocal, Body: b, CreatedAt: t0, UpdatedAt: t0})
		})
		if err != nil {
			t.Fatalf("body %d: %v", i, err)
		}
		s.View(ctx, func(tx *Tx) error {
			c, err := tx.Comment(review.CommentID(id))
			if err != nil {
				t.Fatal(err)
			}
			// The store's driver makes what it reads terminal-safe: only that may differ.
			if c.Body != termsafeString(b) {
				t.Errorf("body %d came back as %q, want %q", i, c.Body, termsafeString(b))
			}
			return nil
		})
	}
}

// Two writers (two opened stores on one file, as two processes) never lose an update.
func TestAttackTwoStoresOneFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.db")
	a := openNew(t, path)
	b, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	a.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) })
	var wg sync.WaitGroup
	for i, s := range []*Store{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				id := fmt.Sprintf("th_01J%023d", i*100+j+1)
				err := s.Update(ctx, func(tx *Tx) error {
					return tx.InsertThread(review.Thread{ID: review.ThreadID(id), ChangeID: chg1, State: review.ThreadOpen, CreatedBy: actor.AgentCLI, CreatedAt: t0, UpdatedAt: t0})
				})
				if err != nil {
					t.Errorf("writer %d: %v", i, err)
				}
			}
		}()
	}
	wg.Wait()
	a.View(ctx, func(tx *Tx) error {
		if ths, _ := tx.Threads(chg1); len(ths) != 40 {
			t.Errorf("%d threads, want 40", len(ths))
		}
		return nil
	})
}
