package mcpserver

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/wire"
)

// get_status in a worktree of a bare repository of every form reads that repository; in
// the bare repository itself (or a folder of it) the server does not open and makes no
// G/yugao (ghq-anywhere tasks.md 1.5).
func TestGetStatusInBareWorktrees(t *testing.T) {
	t.Parallel()
	forms := map[string]int{"P/.git": gitfixture.FormDotGit, "P/.bare": gitfixture.FormDotBare, "name.git": gitfixture.FormNameGit}
	for name, form := range forms {
		t.Run(name, func(t *testing.T) {
			b := gitfixture.NewBare(t, form)
			b.Feature.Write("a.go", "changed\n")
			b.Feature.Commit("change")
			s, err := wire.OpenMCP(context.Background(), b.Feature.Dir, wire.WithEnv(testenv.New(t)))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { s.Close() })
			srv := &Server{Agent: s.Agent(), Status: s.Status, Version: "test"}
			cs := connect(t, srv, "claude-code")
			var st readmodel.Status
			mustCall(t, cs, "get_status", map[string]any{}, &st)
			if st.Mode != readmodel.StatusRepo || len(st.Repos) != 1 {
				t.Fatalf("status = %+v", st)
			}
			if _, err := os.Lstat(store.Path(b.Common)); err != nil {
				t.Errorf("no store in the bare repository: %v", err)
			}
		})
		t.Run(name+" itself", func(t *testing.T) {
			b := gitfixture.NewBare(t, form)
			for _, dir := range []string{b.Common, filepath.Join(b.Common, "refs")} {
				if _, err := wire.OpenMCP(context.Background(), dir, wire.WithEnv(testenv.New(t))); !errors.Is(err, gitrepo.ErrBare) {
					t.Errorf("OpenMCP(%s) = %v", dir, err)
				}
			}
			if _, err := os.Lstat(filepath.Join(b.Common, store.DirName)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("G/yugao was made: %v", err)
			}
		})
	}
}
