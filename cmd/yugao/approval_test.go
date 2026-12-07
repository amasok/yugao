package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// `yugao approval show` (openspec/changes/archive/2026-12-07-approval-show design.md 1 章, design-output.md
// 3 章): read only, the JSON of the promised shape, and short lines without --json.
func TestApprovalShowCommand(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "2\n")
	t.Chdir(r.Dir)

	// No store yet: nodata, exit 0, and none is made.
	var a readmodel.Approval
	cliJSON(t, "", &a, "approval", "show")
	if a.SchemaVersion != 1 || a.Status != readmodel.ApprovalNoData {
		t.Fatalf("approval = %+v", a)
	}
	if _, err := os.Lstat(filepath.Join(r.Dir, ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".git/yugao was made: %v", err)
	}

	var started struct{ Change struct{ ID string } }
	cliJSON(t, "", &started, "review", "start", "--title", "二にする")
	cliJSON(t, "", &a, "approval", "show", "feat/x")
	if a.Status != readmodel.ApprovalOK || len(a.Screens) != 1 || a.Screens[0].Kind != readmodel.ScreenPublish {
		t.Fatalf("approval = %+v", a)
	}

	var out, errOut bytes.Buffer
	root := newRoot(&out, &errOut)
	root.SetArgs([]string{"approval", "show"})
	if err := root.Execute(); err != nil {
		t.Fatalf("%v\n%s", err, errOut.String())
	}
	text := out.String()
	for _, w := range []string{"feat/x → main", "P PR を出す", "TUI の画面が正です"} {
		if !strings.Contains(text, w) {
			t.Errorf("text lacks %q:\n%s", w, text)
		}
	}

	// A change not found fails.
	out.Reset()
	root = newRoot(&out, &errOut)
	root.SetArgs([]string{"approval", "show", "no-such-branch"})
	if err := root.Execute(); err == nil {
		t.Errorf("an unknown change: %s", out.String())
	}
}
