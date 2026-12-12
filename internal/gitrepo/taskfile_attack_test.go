//go:build unix

package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// A valid .asana.json of exactly the bound is read and its gid is found; one byte more
// is refused before it is parsed.
func TestAttackTaskFileExactlyTheBoundParses(t *testing.T) {
	t.Parallel()
	r, repo := taskRepo(t)
	p := filepath.Join(r.Dir, ".asana.json")
	head := `{"task": "42"}`
	os.WriteFile(p, []byte(head+strings.Repeat(" ", outbox.MaxTaskFile-len(head))), 0o600)
	f, err := repo.TaskFile(context.Background(), "feat/x")
	if err != nil || len(f.Data) != outbox.MaxTaskFile {
		t.Fatalf("at the bound: %d, %v", len(f.Data), err)
	}
	if gid, why := outbox.TaskGID(f.Data); gid != "42" || why != "" {
		t.Errorf("gid = %q, %q", gid, why)
	}
	os.WriteFile(p, []byte(head+strings.Repeat(" ", outbox.MaxTaskFile-len(head)+1)), 0o600)
	if _, err := repo.TaskFile(context.Background(), "feat/x"); !strings.Contains(taskWhy(err), "大きすぎます") {
		t.Errorf("over the bound = %v", err)
	}
}

// A file that is a link to a file inside the work tree is still a link.
func TestAttackTaskFileLinkInsideTheWorktree(t *testing.T) {
	t.Parallel()
	r, repo := taskRepo(t)
	os.WriteFile(filepath.Join(r.Dir, "real.json"), []byte(`{"task": "1"}`), 0o600)
	os.Symlink("real.json", filepath.Join(r.Dir, ".asana.json"))
	if _, err := repo.TaskFile(context.Background(), "feat/x"); !strings.Contains(taskWhy(err), "シンボリックリンク") {
		t.Errorf("link = %v", err)
	}
}

// Another branch's name (a prefix, a glob, a ref that is not a branch) reads nothing.
func TestAttackTaskFileOtherBranchNames(t *testing.T) {
	t.Parallel()
	r, repo := taskRepo(t)
	os.WriteFile(filepath.Join(r.Dir, ".asana.json"), []byte(`{"task": "1"}`), 0o600)
	for _, b := range []string{"feat", "feat/*", "feat/x/", "refs/heads/feat/x", "-x", "", "feat/x\n", "HEAD"} {
		if f, err := repo.TaskFile(context.Background(), b); err == nil {
			t.Errorf("TaskFile(%q) = %+v", b, f)
		}
	}
}
