package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/tui"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/xdg"
)

// The overview's split is one for every screen of the TUI and the next one's
// (openspec/changes/archive/2026-12-23-overview-split design.md 3 章): what the screens set is written on
// closing even when their own writes never ran.
func TestLayoutSharedAndSavedOnClose(t *testing.T) {
	e := testenv.New(t)
	theme := screenOptions{env: e, layout: wire.TUILayout(wire.WithEnv(e))}
	a, b := repoOptions(&wire.Services{}, theme).Layout, repoOptions(&wire.Services{}, theme).Layout
	file := filepath.Join(xdg.StateDir(e), "tui-layout.json")
	saveLayout(theme.layout, time.Second)
	if _, err := os.Lstat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("written by a TUI that set nothing: %v", err)
	}
	for _, pct := range []int{45, 50, 55, 60} {
		a.SetOverviewLeft(pct)
	}
	a.SetDiffSide(true)
	if b.OverviewLeft() != 60 || !b.DiffSide() {
		t.Fatalf("another screen has %d, side by side %v", b.OverviewLeft(), b.DiffSide())
	}
	saveLayout(theme.layout, time.Minute)
	if next := wire.TUILayout(wire.WithEnv(e)); next.OverviewLeft() != 60 || !next.DiffSide() {
		t.Errorf("the next TUI has %d, side by side %v", next.OverviewLeft(), next.DiffSide())
	}
}

type stuckLayout struct {
	tui.Layout
	until chan struct{}
}

func (l stuckLayout) Save() error { <-l.until; return nil }

func TestSaveLayoutDoesNotHang(t *testing.T) {
	l := stuckLayout{until: make(chan struct{})}
	defer close(l.until)
	done := make(chan struct{})
	go func() { saveLayout(l, time.Millisecond); close(done) }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("closing waits for the write")
	}
}
