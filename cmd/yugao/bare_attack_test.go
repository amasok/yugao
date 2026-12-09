package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// In a worktree of a bare repository of every form, `review start`, `review list` and
// `status` open and the store is made in the bare repository; inside the bare
// repository (also in a folder of it) they stop with "open it inside a worktree" and
// make no G/yugao (ghq-anywhere tasks.md 1.5).
func TestCLIInBareWorktreesAndBare(t *testing.T) {
	forms := map[string]int{"P/.git": gitfixture.FormDotGit, "P/.bare": gitfixture.FormDotBare, "name.git": gitfixture.FormNameGit}
	for name, form := range forms {
		t.Run(name, func(t *testing.T) {
			b := gitfixture.NewBare(t, form)
			b.Feature.Write("a.go", "changed\n")
			b.Feature.Commit("change")
			t.Chdir(b.Feature.Dir)

			var started struct{ Change struct{ ID string } }
			cliJSON(t, "", &started, "review", "start", "--title", "t")
			if started.Change.ID == "" {
				t.Fatal("no change")
			}
			if _, err := os.Lstat(store.Path(b.Common)); err != nil {
				t.Fatalf("no store in the bare repository: %v", err)
			}
			var list struct{ Changes []struct{ ID string } }
			cliJSON(t, "", &list, "review", "list")
			if len(list.Changes) != 1 || list.Changes[0].ID != started.Change.ID {
				t.Errorf("list = %+v", list)
			}
			var st readmodel.Status
			cliJSON(t, "", &st, "status")
			if len(st.Repos) != 1 || len(st.Repos[0].Rows) != 1 {
				t.Errorf("status = %+v", st)
			}
			// The other worktree sees the same change.
			t.Chdir(b.Main.Dir)
			cliJSON(t, "", &list, "review", "list")
			if len(list.Changes) != 1 {
				t.Errorf("list in the other worktree = %+v", list)
			}
		})
	}
	for name, form := range forms {
		t.Run(name+" itself", func(t *testing.T) {
			b := gitfixture.NewBare(t, form)
			sub := filepath.Join(b.Common, "refs")
			for _, dir := range []string{b.Common, sub} {
				t.Chdir(dir)
				for _, args := range [][]string{{"review", "list"}, {"status"}, {"review", "start", "--title", "t"}} {
					var out, errOut bytes.Buffer
					root := newRoot(&out, &errOut)
					root.SetArgs(args)
					err := root.Execute()
					msg := ""
					if err != nil {
						msg = err.Error()
					}
					if err == nil || !strings.Contains(msg+errOut.String(), "bare のリポジトリです。worktree の中で開いてください") {
						t.Errorf("%s in %s: err = %v, stderr %q", strings.Join(args, " "), dir, err, errOut.String())
					}
				}
				if _, err := os.Lstat(filepath.Join(b.Common, store.DirName)); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("G/yugao was made (from %s): %v", dir, err)
				}
			}
		})
	}
}
