package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/testguard"
	"github.com/amasok/yugao/internal/wire"
)

func TestMain(m *testing.M) { testguard.Main(m) }

// The made-up repository has the three reviews the screenshots and the GIF walk through.
func TestRunMakesTheReviews(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "work")
	if err := run(ctx, dir); err != nil {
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
	if len(items) != len(wants) {
		t.Fatalf("%d changes, want %d: %+v", len(items), len(wants), items)
	}
	for _, it := range items {
		w, ok := wants[it.Head]
		if !ok {
			t.Errorf("unexpected change %s", it.Head)
			continue
		}
		got := want{turn: it.Turn, round: it.Round, unresolved: it.Unresolved, need: it.NeedsAgent}
		if got != w {
			t.Errorf("%s: %+v, want %+v", it.Head, got, w)
		}
	}
	// The overview of feat/due-date shows the agent's summary and its fix commit.
	ov, err := s.Query.Overview(ctx, actor.UserTUI, "feat/due-date")
	if err != nil {
		t.Fatal(err)
	}
	if ov.LastRoundMessage == "" {
		t.Error("feat/due-date has no summary of the agent")
	}
}

func TestRunRefusesAFolderThatIsThere(t *testing.T) {
	dir := t.TempDir()
	if err := run(context.Background(), dir); err == nil {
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
