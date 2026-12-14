package app

import (
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// The ids come into review's id types only through their check (C13, #154): a new id from
// the generator, an id of an operation kept as text, and an id a short ref resolves to.

const goodChange = "chg_01J8Z2DWC614PJ03VKDSHABH9Q"

func TestNewIDsAreChecked(t *testing.T) {
	t.Parallel()
	gen := func(s string) idGen { return func(string) (string, error) { return s, nil } }
	if id, err := newChangeID(gen(goodChange)); err != nil || id != goodChange {
		t.Errorf("good = %q, %v", id, err)
	}
	if id, err := newChangeID(gen("th_01J8Z2DWC614PJ03VKDSHABH9Q")); !errors.Is(err, review.ErrBadChangeID) || id != "" {
		t.Errorf("a thread's id as a change's = %q, %v", id, err)
	}
	if id, err := newThreadID(gen("th_x")); !errors.Is(err, review.ErrBadThreadID) || id != "" {
		t.Errorf("bad thread = %q, %v", id, err)
	}
	if id, err := newCommentID(gen("")); !errors.Is(err, review.ErrBadCommentID) || id != "" {
		t.Errorf("empty comment = %q, %v", id, err)
	}
	failed := errors.New("no randomness")
	if _, err := newChangeID(func(string) (string, error) { return "", failed }); !errors.Is(err, failed) {
		t.Errorf("the generator's error = %v", err)
	}
}

// An approved operation names its change and thread as text: one not of an id's form names
// nothing, as a row that is not there.
func TestStoredIDsNotOfTheirFormNameNothing(t *testing.T) {
	t.Parallel()
	if id, err := storedChange(goodChange); err != nil || id != goodChange {
		t.Errorf("good = %q, %v", id, err)
	}
	const goodThread = "th_01J8Z2DWC614PJ03VKDSHABH9Q"
	if id, err := storedThread(goodThread); err != nil || id != goodThread {
		t.Errorf("good thread = %q, %v", id, err)
	}
	for _, s := range []string{"", "chg_x", goodThread, goodChange + "\x00"} {
		if id, err := storedChange(s); !errors.Is(err, review.ErrNotFound) || id != "" {
			t.Errorf("change %q = %q, %v", s, id, err)
		}
	}
	for _, s := range []string{"", "th_x", goodChange, goodThread + "\x00"} {
		if id, err := storedThread(s); !errors.Is(err, review.ErrNotFound) || id != "" {
			t.Errorf("thread %q = %q, %v", s, id, err)
		}
	}
	// storedThreadOf does not read the store for one.
	if _, err := storedThreadOf(nil, "th_x"); !errors.Is(err, review.ErrNotFound) {
		t.Errorf("storedThreadOf = %v", err)
	}
}

// findTx finds ids as a store whose rows were written over would.
type findTx struct {
	ReadTx
	ids []string
}

func (f findTx) FindIDs(string, string) ([]string, error) { return f.ids, nil }

// A short ref resolves to a row's id only when that id is of its form.
func TestResolveIDChecksTheIDFound(t *testing.T) {
	t.Parallel()
	notFound := errors.New("not found")
	id, err := resolveID(findTx{ids: []string{goodChange}}, review.PrefixChange, "ABH9Q0", notFound, review.ParseChangeID)
	if err != nil || id != goodChange {
		t.Errorf("good = %q, %v", id, err)
	}
	id, err = resolveID(findTx{ids: []string{"chg_evil"}}, review.PrefixChange, "ABH9Q0", notFound, review.ParseChangeID)
	if !errors.Is(err, review.ErrBadChangeID) || id != "" {
		t.Errorf("a malformed row = %q, %v", id, err)
	}
	tid, err := resolveID(findTx{}, review.PrefixThread, "th_x", notFound, review.ParseThreadID)
	if !errors.Is(err, notFound) || tid != "" {
		t.Errorf("not a ref = %q, %v", tid, err)
	}
}
