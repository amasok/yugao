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

// `yugao status` (openspec/changes/archive/2026-12-05-status-jsondesign.md 1・4・5 章): read only, the JSON
// of the promised shape, and short lines without --json.
func TestStatusCommand(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "2\n")
	t.Chdir(r.Dir)

	// No store yet: nodata, and none is made.
	var st readmodel.Status
	cliJSON(t, "", &st, "status")
	if st.SchemaVersion != 1 || st.Mode != "repo" || len(st.Repos) != 1 || st.Repos[0].Status != "nodata" {
		t.Fatalf("status = %+v", st)
	}
	if _, err := os.Lstat(filepath.Join(r.Dir, ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".git/yugao was made: %v", err)
	}

	var started struct{ Change struct{ ID string } }
	cliJSON(t, "", &started, "review", "start", "--title", "二にする")
	cliJSON(t, "", &st, "status")
	if len(st.Repos[0].Rows) != 1 || st.Repos[0].Rows[0].Mark != "user" || st.Totals.NeedsYou != 1 || st.Totals.User != 1 {
		t.Fatalf("status = %+v", st)
	}

	var out, errOut bytes.Buffer
	root := newRoot(&out, &errOut)
	root.SetArgs([]string{"status"})
	if err := root.Execute(); err != nil {
		t.Fatalf("%v\n%s", err, errOut.String())
	}
	text := out.String()
	for _, w := range []string{"● あなたの番", "feat/x", "二にする", "あなたの番・保留・失敗 1 件"} {
		if !strings.Contains(text, w) {
			t.Errorf("text lacks %q:\n%s", w, text)
		}
	}
}
