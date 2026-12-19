//go:build linux || darwin

package main

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/tuiopen"
	"github.com/amasok/yugao/internal/xdg"
)

// #224 の 5: `yugao tui --lane -x` (形の違うレーン) は 2 で断り、レーンのロック
// (l-<鍵>.lock) もソケットも作らない。断るのは TUI のフォルダに触る前。
func TestTUIBadLaneMakesNoLock(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	dir := tuiopen.Dir(xdg.StateDir(e))
	for _, args := range [][]string{
		{"tui", "--lane", "-x"},
		{"tui", "--lane=-x"},
		{"--lane", "-x", "tui"},
		{"--lane", "-x"}, // the root alone runs the TUI too
		{"tui", "--lane", "a b"},
		{"tui", "--lane", "../x"},
	} {
		var out, errOut bytes.Buffer
		cmd := newRootEnv(&out, &errOut, e)
		cmd.SetArgs(args)
		err := cmd.ExecuteContext(context.Background())
		if cli.ExitCode(err) != 2 || out.Len() != 0 {
			t.Errorf("%v: code %d (%v), out %q", args, cli.ExitCode(err), err, out.String())
		}
		for _, lane := range []string{"-x", "a b", "../x"} {
			for _, f := range []string{"l-" + tuiopen.LaneKey(lane) + ".lock", "l-" + tuiopen.LaneKey(lane) + ".sock"} {
				if _, err := os.Lstat(filepath.Join(dir, f)); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("%v: %s is there (%v)", args, f, err)
				}
			}
		}
		// Nothing at all in the TUI's folder (it is not even made).
		if ents, err := os.ReadDir(dir); err == nil && len(ents) != 0 {
			t.Errorf("%v: the TUI's folder has %d entries", args, len(ents))
		}
	}
}
