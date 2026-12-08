package main

import (
	"bytes"
	"encoding/json"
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
	if strings.Contains(text, "レビューを頼まれた PR") {
		t.Errorf("reviews without --reviews:\n%s", text)
	}
}

// `yugao status --reviews` (openspec/changes/archive/2026-12-08-status-reviews design.md 1・2 章) in a
// repository the user did not register: the reviews say so (unavailable), exit 0, and no
// gap's file is made. Without --reviews, the JSON has no reviews key.
func TestStatusReviewsUnregistered(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	r := gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("base")
	t.Chdir(r.Dir)

	var raw map[string]json.RawMessage
	cliJSON(t, "", &raw, "status")
	if _, ok := raw["reviews"]; ok {
		t.Errorf("reviews without --reviews: %s", raw["reviews"])
	}
	var st readmodel.Status
	cliJSON(t, "", &st, "status", "--reviews")
	if st.Reviews == nil || st.Reviews.State != readmodel.ReviewsUnavailable || st.Reviews.Reason == "" || !st.Reviews.External {
		t.Fatalf("reviews = %+v", st.Reviews)
	}

	var out, errOut bytes.Buffer
	root := newRoot(&out, &errOut)
	root.SetArgs([]string{"status", "--reviews"})
	if err := root.Execute(); err != nil {
		t.Fatalf("%v\n%s", err, errOut.String())
	}
	if !strings.Contains(out.String(), "レビューを頼まれた PR: "+st.Reviews.Reason) {
		t.Errorf("text:\n%s", out.String())
	}
	if _, err := os.Lstat(filepath.Join(state, "yugao", "others-read.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("others-read.json was made: %v", err)
	}
}
