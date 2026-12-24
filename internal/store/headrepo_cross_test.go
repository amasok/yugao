//go:build !windows

package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Migration 12 failing on the cross view's way leaves the store at version 11 as it was,
// with a copy made before it. (Off Windows: gitDir is in existing_test.go.)
func TestMigration12FailureLeavesVersion11(t *testing.T) {
	t.Parallel()
	all := migrations
	c := gitDir(t, false)
	s, err := under(all[:11]).openRepoStore(ctx, foundAt(c), false)
	if err != nil {
		t.Fatal(err)
	}
	insertOldChange(t, s, chg1, "feat/x")
	before := changeRow(t, s, chg1)
	s.Close()
	os.RemoveAll(filepath.Join(c, DirName, BackupDir))
	// 12 runs, then a step after it fails: 12 is undone with it.
	_, err = under(append(append([]string{}, all...), "CREATE TABLE broken (")).openMigrateFrom(ctx, foundAt(c), 11)
	var me *MigrateError
	if !errors.As(err, &me) || me.Reached != 11 || me.Step != len(all)+1 {
		t.Fatalf("err = %#v", err)
	}
	s, err = under(all[:11]).openRepoStore(ctx, foundAt(c), false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if userVersion(t, s) != 11 || headRepoColumn(t, s) {
		t.Errorf("user_version = %d, column %v", userVersion(t, s), headRepoColumn(t, s))
	}
	if got := changeRow(t, s, chg1); got != before {
		t.Errorf("the row changed:\n%s\n%s", before, got)
	}
	if ents, _ := os.ReadDir(filepath.Join(c, DirName, BackupDir)); len(ents) == 0 {
		t.Error("no copy was made before migrating")
	}
}
