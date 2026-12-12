//go:build unix

package gitrepo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The .asana.json of the head's work tree, read as a file a sandbox can write
// (openspec/changes/archive/2026-12-05-asana-task-linkdesign.md 3 章).

func taskRepo(t *testing.T) (*gitfixture.Repo, *Repo) {
	t.Helper()
	r := gitfixture.New(t)
	r.Write("a", "1\n")
	r.Commit("base")
	r.Feature("feat/x", "a", "2\n")
	repo, err := Open(context.Background(), osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return r, repo
}

func taskWhy(err error) string {
	var te *outbox.TaskFileError
	if errors.As(err, &te) {
		return te.Why
	}
	return ""
}

func TestTaskFileReads(t *testing.T) {
	t.Parallel()
	r, repo := taskRepo(t)
	if _, err := repo.TaskFile(context.Background(), "feat/x"); !errors.Is(err, outbox.ErrNoTaskFile) {
		t.Errorf("no file = %v", err)
	}
	p := filepath.Join(r.Dir, ".asana.json")
	if err := os.WriteFile(p, []byte(`{"task": "1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := repo.TaskFile(context.Background(), "feat/x")
	if err != nil || string(f.Data) != `{"task": "1"}` || f.Where != ".asana.json" {
		t.Errorf("file = %+v, %v", f, err)
	}
	// Another branch, checked out nowhere: nothing is read.
	r.Git("branch", "other", "main")
	if _, err := repo.TaskFile(context.Background(), "other"); !errors.Is(err, outbox.ErrNoTaskFile) {
		t.Errorf("checked out nowhere = %v", err)
	}
}

func TestTaskFileRefusesWhatIsNotAPlainFile(t *testing.T) {
	t.Parallel()
	r, repo := taskRepo(t)
	p := filepath.Join(r.Dir, ".asana.json")
	check := func(name, want string) {
		t.Helper()
		_, err := repo.TaskFile(context.Background(), "feat/x")
		if why := taskWhy(err); !strings.Contains(why, want) || !strings.HasPrefix(why, outbox.TaskUnreadable.F(i18n.Ja, "")) {
			t.Errorf("%s: %v", name, err)
		}
		os.RemoveAll(p)
	}

	target := filepath.Join(t.TempDir(), "t.json")
	os.WriteFile(target, []byte(`{"task": "1"}`), 0o600)
	os.Symlink(target, p)
	check("a link", "シンボリックリンク")

	os.Mkdir(p, 0o700)
	check("a folder", "普通のファイルではありません")

	os.WriteFile(p, []byte(strings.Repeat(" ", outbox.MaxTaskFile+1)), 0o600)
	check("too large", "大きすぎます")

	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { check("a FIFO", "普通のファイルではありません"); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("waited on a FIFO")
	}

	// Exactly the bound: read.
	os.WriteFile(p, []byte(strings.Repeat(" ", outbox.MaxTaskFile)), 0o600)
	if f, err := repo.TaskFile(context.Background(), "feat/x"); err != nil || len(f.Data) != outbox.MaxTaskFile {
		t.Errorf("at the bound: %d, %v", len(f.Data), err)
	}
}

// A work tree that may not be checked: yugao's words, no file read.
func TestTaskFileOfAnUncheckedWorktree(t *testing.T) {
	t.Parallel()
	r, repo := taskRepo(t)
	os.WriteFile(filepath.Join(r.Dir, ".asana.json"), []byte(`{"task": "1"}`), 0o600)
	// The branch is being rebased (head-name names it).
	dir := filepath.Join(r.Dir, ".git", "rebase-merge")
	os.MkdirAll(dir, 0o700)
	os.WriteFile(filepath.Join(dir, "head-name"), []byte("refs/heads/feat/x\n"), 0o600)
	if _, err := repo.TaskFile(context.Background(), "feat/x"); taskWhy(err) != outbox.TaskNoWorktree.In(i18n.Ja) {
		t.Errorf("rebasing = %v", err)
	}
}
