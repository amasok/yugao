package wire

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/store"
)

// The dashboard's preview opens a store only when it is there and of this version: none
// is made, an older one is not migrated, and what it gets reads and answers proposals
// only (design-dashboard.md 5 章, tasks.md 9b.1).
func TestOpenPeek(t *testing.T) {
	t.Parallel()
	// No store: not made.
	folder, _ := filepath.EvalSymlinks(t.TempDir())
	dir := filepath.Join(folder, "web")
	mkRepo(t, dir)
	common, err := filepath.EvalSymlinks(filepath.Join(dir, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	if s, err := OpenPeek(ctx, dir, WithEnv(tenv(t)), WithCommonDir(foundCommon(common))); !errors.Is(err, store.ErrNoData) {
		if s != nil {
			s.Close()
		}
		t.Errorf("OpenPeek(no store) = %v", err)
	}
	if _, err := os.Lstat(filepath.Join(common, "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf(".git/yugao made: %v", err)
	}

	// An older store: not migrated, and left as it was.
	m := oldStore(t)
	before := sum(t, m.db)
	if s, err := OpenPeek(ctx, m.dir, WithEnv(m.env), WithCommonDir(foundCommon(m.common))); !errors.Is(err, store.ErrVersion) {
		if s != nil {
			s.Close()
		}
		t.Errorf("OpenPeek(older store) = %v", err)
	}
	if sum(t, m.db) != before {
		t.Error("the older store changed")
	}
	m.backupsAbsent(t)

	// Of this version: the reads and the review's use cases, nothing that syncs or sends.
	m.sql(t, fmt.Sprintf("PRAGMA user_version = %d", StoreVersion()))
	s, err := OpenPeek(ctx, m.dir, WithEnv(m.env), WithCommonDir(foundCommon(m.common)))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Review == nil || s.Query == nil {
		t.Error("no Review or Query")
	}
	if s.Sync != nil || s.Publish != nil || s.FastForward != nil {
		t.Errorf("the preview got Sync %v, Publish %v, FastForward %v", s.Sync != nil, s.Publish != nil, s.FastForward != nil)
	}
}
