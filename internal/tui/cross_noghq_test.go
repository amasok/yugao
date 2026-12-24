package tui

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/await"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// The cross view never runs ghq (wire.OpenCross): reading the registration, the
// repositories' rows, going into a repository and back, reading again, and the
// registration screen. A ghq first on PATH that leaves a mark and fails says whether it
// ran (#178).
func TestCrossNeverRunsGhq(t *testing.T) {
	t.Parallel()
	bin := t.TempDir()
	mark := filepath.Join(t.TempDir(), "ghq-ran")
	testenv.WriteScript(t, filepath.Join(bin, "ghq"), "#!/bin/sh\necho \"$@\" >> '"+mark+"'\nexit 1\n")
	cf := newCrossFolderWith(t, func(vars map[string]string) {
		vars["PATH"] = bin + string(os.PathListSeparator) + vars["PATH"]
		delete(vars, "GHQ_ROOT")
	})
	cf.register(t, "repo", "web")
	c := newCrossAll(context.Background(), cf.options())
	t.Cleanup(c.Close)
	pump(c, c.loadReg(), 5*time.Second)
	if c.repos[cf.f.repo.Dir].Status != readmodel.CrossOK {
		t.Fatalf("repo = %+v", c.repos[cf.f.repo.Dir])
	}
	crossPress(c, "home", "enter")
	if c.inner == nil {
		t.Fatalf("did not go in:\n%s", crossScreen(c))
	}
	crossPress(c, "esc")
	if c.inner != nil {
		t.Fatalf("did not come back:\n%s", crossScreen(c))
	}
	crossPress(c, "ctrl+r", "R", "esc")
	c.Close()
	if b, err := os.ReadFile(mark); err == nil {
		t.Errorf("ghq ran: %q", b)
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

// pump ends when the commands it waits for have returned, not at its deadline: a command
// slower than pumpQuick ends it as soon as it returns (its end is the signal), and the
// cross view's work (the registration, the readings, its polls) ends it too (#178).
func TestCrossPumpEndsWhenTheCommandsDo(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	cf.register(t, "repo", "web")
	c := newCrossAll(context.Background(), cf.options())
	t.Cleanup(c.Close)
	const d = time.Minute // a pump that waits for it takes slow(d), more than the bounds below
	start := time.Now()
	pump(c, c.loadReg(), d)
	if took := time.Since(start); took > slow(d/2) {
		t.Errorf("pump of the registration took %v", took)
	}
	end, aside := make(chan struct{}), false
	go func() { // it ends once pump set it aside
		defer close(end)
		aside = await.Poll(func() bool { return pumpWaits("TestCrossPumpEndsWhenTheCommandsDo") })
	}()
	start = time.Now()
	pump(c, func() tea.Msg { <-end; return nil }, d)
	select {
	case <-end:
		if !aside {
			t.Error("pump did not wait for the command it set aside")
		}
	default:
		t.Error("pump came back before the command ended")
	}
	if took := time.Since(start); took > slow(d/2) {
		t.Errorf("pump of a command that ended took %v", took)
	}
}
