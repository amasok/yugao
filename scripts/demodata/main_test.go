package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/testguard"
	"github.com/amasok/yugao/internal/wire"
)

func TestMain(m *testing.M) { testguard.Main(m) }

// The made-up repository has the three reviews the screenshots and the GIF walk through,
// in the language asked for (-lang).
func TestRunMakesTheReviews(t *testing.T) {
	for _, lang := range []string{"ja", "en"} {
		t.Run(lang, func(t *testing.T) { testRunMakesTheReviews(t, lang) })
	}
}

func testRunMakesTheReviews(t *testing.T, lang string) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "work")
	w := wordsOf[lang]
	if err := run(ctx, dir, w); err != nil {
		t.Fatal(err)
	}
	s, err := wire.Open(ctx, filepath.Join(dir, RepoName))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	items, err := s.Query.Board(ctx, actor.UserTUI)
	if err != nil {
		t.Fatal(err)
	}
	type want struct {
		turn                    string
		round, unresolved, need int
	}
	wants := map[string]want{
		"feat/due-date":   {turn: "user", round: 1, unresolved: 2},
		"fix/empty-title": {turn: "agent", round: 1, unresolved: 1, need: 1},
		"docs/usage":      {turn: "user", round: 0},
	}
	titles := map[string]string{"feat/due-date": w.dueTitle, "fix/empty-title": w.emptyTitle, "docs/usage": w.usageTitle}
	if len(items) != len(wants) {
		t.Fatalf("%d changes, want %d: %+v", len(items), len(wants), items)
	}
	for _, it := range items {
		wantIt, ok := wants[string(it.Head)]
		if !ok {
			t.Errorf("unexpected change %s", it.Head)
			continue
		}
		got := want{turn: it.Turn, round: it.Round, unresolved: it.Unresolved, need: it.NeedsAgent}
		if got != wantIt {
			t.Errorf("%s: %+v, want %+v", it.Head, got, wantIt)
		}
		if it.Title.String() != titles[string(it.Head)] {
			t.Errorf("%s: title %q, want %q", it.Head, it.Title, titles[string(it.Head)])
		}
	}
	// The overview of feat/due-date shows the agent's summary and its fix commit.
	ov, err := s.Query.Overview(ctx, actor.UserTUI, "feat/due-date")
	if err != nil {
		t.Fatal(err)
	}
	if ov.LastRoundMessage.String() != w.dueRequest {
		t.Errorf("feat/due-date: the agent's summary is %q, want %q", ov.LastRoundMessage, w.dueRequest)
	}
}

// git's own variables of the environment (a hook's or a worktree's GIT_DIR) do not make
// demodata write another repository.
func TestRunLeavesTheRepositoryOfGitDirAlone(t *testing.T) {
	other := filepath.Join(t.TempDir(), "other")
	if out, err := exec.Command("git", "init", "-q", other).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(other, ".git", "index"))
	if err := run(context.Background(), filepath.Join(t.TempDir(), "work"), wordsOf["ja"]); err != nil {
		t.Fatal(err)
	}
	refs, err := os.ReadDir(filepath.Join(other, ".git", "refs", "heads"))
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 0 {
		t.Errorf("branches were made in the repository of GIT_DIR: %v", refs)
	}
	if _, err := os.Stat(filepath.Join(other, ".git", "index")); err == nil {
		t.Error("the index of the repository of GIT_DIR was written")
	}
	if entries, _ := os.ReadDir(other); len(entries) != 1 {
		t.Errorf("files were written in the work tree of GIT_DIR: %v", entries)
	}
}

func TestRunRefusesAFolderThatIsThere(t *testing.T) {
	dir := t.TempDir()
	if err := run(context.Background(), dir, wordsOf["ja"]); err == nil {
		t.Fatal("a folder that is there was used")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("wrote into the folder: %v", entries)
	}
}

func TestCheckPlaces(t *testing.T) {
	tmp := t.TempDir()
	for _, c := range []struct {
		name, dir, config string
		ok                bool
	}{
		{"both in tmp", filepath.Join(tmp, "work"), filepath.Join(tmp, "config"), true},
		{"no settings folder", filepath.Join(tmp, "work"), "", false},
		{"folder outside tmp", "/var/empty/work", filepath.Join(tmp, "config"), false},
		{"settings outside tmp", filepath.Join(tmp, "work"), "/var/empty/config", false},
		{"tmp itself", tmp + "/.", filepath.Join(tmp, "config"), false},
		{"out of tmp through ..", filepath.Join(tmp, "..", "work"), filepath.Join(tmp, "config"), false},
	} {
		err := checkPlaces(c.dir, c.config, tmp)
		if (err == nil) != c.ok {
			t.Errorf("%s: err %v, want ok %v", c.name, err, c.ok)
		}
	}
}
