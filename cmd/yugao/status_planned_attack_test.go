package main

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

var readAtRe = regexp.MustCompile(`"read_at": "[^"]*"`)

// `yugao status --planned` at the entrance (openspec/changes/cross-planned design.md 5 章):
// without the flag the output is what it was whatever is set; with it the planned section
// comes after the changes, GitHub hears nothing.
func TestAttackStatusPlannedEntryBytes(t *testing.T) {
	x := newReviewsEntry(t)
	plainText := x.run(t, x.repo.Dir)
	plainJSON := x.run(t, x.repo.Dir, "--json")

	fo, err := workspace.New(xdg.ConfigDir(env.OS()), x.folder)
	if err != nil {
		t.Fatal(err)
	}
	if err := fo.SetWorktrees(".worktrees"); err != nil {
		t.Fatal(err)
	}
	x.repo.Git("worktree", "add", "-q", "-b", "plan-a", filepath.Join(".worktrees", "plan-a"), "main")

	if got := x.run(t, x.repo.Dir); got != plainText {
		t.Errorf("text without the flag changed:\n%s\nvs\n%s", got, plainText)
	}
	if got := x.run(t, x.repo.Dir, "--json"); readAtRe.ReplaceAllString(got, "T") != readAtRe.ReplaceAllString(plainJSON, "T") {
		t.Errorf("json without the flag changed:\n%s\nvs\n%s", got, plainJSON)
	}
	if strings.Contains(plainJSON, "planned") {
		t.Errorf("planned in the plain json: %s", plainJSON)
	}

	got := x.run(t, x.repo.Dir, "--planned")
	if !strings.HasPrefix(got, plainText) {
		t.Errorf("the changes' lines changed:\n%s", got)
	}
	if rest := strings.TrimPrefix(got, plainText); !strings.Contains(rest, "PR 予定") || !strings.Contains(rest, "plan-a") ||
		!strings.Contains(rest, ".worktrees/plan-a") {
		t.Errorf("the planned lines:\n%s", rest)
	}
	js := x.run(t, x.repo.Dir, "--json", "--planned")
	if !strings.Contains(js, `"planned"`) || !strings.Contains(js, `"branch": "plan-a"`) {
		t.Errorf("json = %s", js)
	}
	if len(x.fake.Queries()) != 0 {
		t.Errorf("GitHub was asked: %d", len(x.fake.Queries()))
	}
}
