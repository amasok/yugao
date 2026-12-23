package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// Attacks on the arguments of thread draft-reply's rewrite (#253): every mix that is not one
// is refused before the store is opened, and nothing reaches a use case.
func TestAttackDraftReplyRewriteArgs(t *testing.T) {
	dir := t.TempDir()
	note := filepath.Join(dir, "note.md")
	empty := filepath.Join(dir, "empty.md")
	for p, s := range map[string]string{note: "説明", empty: ""} {
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(stdin string, args ...string) (*planReview, bool, error) {
		r := &planReview{}
		opened := false
		root := &cobra.Command{Use: "yugao"}
		root.AddCommand(Commands(func(context.Context) (*Services, error) {
			opened = true
			return &Services{Review: r, Query: planQuery{}, Close: func() error { return nil }}, nil
		})...)
		root.SetArgs(append([]string{"thread", "draft-reply"}, args...))
		root.SetIn(strings.NewReader(stdin))
		root.SetOut(new(strings.Builder))
		root.SetErr(new(strings.Builder))
		err := root.Execute()
		return r, opened, err
	}
	full := []string{"th_1", "--plan-file", note, "--new-title", "t", "--base", "b"}
	with := func(more ...string) []string { return append(append([]string{}, full...), more...) }
	for name, args := range map[string][]string{
		"a body":             with("--body", "x"),
		"an empty body":      with("--body", ""),
		"a body file":        with("--body-file", note),
		"a path":             with("--path", "a.go", "--line", "1"),
		"a side alone":       with("--side", "LEFT"),
		"no thread":          {"--plan-file", note, "--new-title", "t", "--base", "b"},
		"no note":            {"th_1", "--new-title", "t", "--base", "b"},
		"an empty note":      {"th_1", "--plan-file", empty, "--new-title", "t", "--base", "b"},
		"no base":            {"th_1", "--plan-file", note, "--new-title", "t"},
		"an empty base":      {"th_1", "--plan-file", note, "--new-title", "t", "--base", ""},
		"base alone":         {"th_1", "--plan-file", note, "--base", "b"},
		"base with a body":   {"th_1", "--body", "x", "--base", "b"},
		"both stdin":         {"th_1", "--plan-file", "-", "--new-body-file", "-", "--base", "b"},
		"body from nowhere":  {"th_1", "--plan-file", note, "--new-body-file", filepath.Join(dir, "no"), "--base", "b"},
		"an empty body path": {"th_1", "--plan-file", note, "--new-body-file", "", "--base", "b"},
	} {
		r, opened, err := run("x", args...)
		if err == nil || opened || len(r.calls) != 0 {
			t.Errorf("%s: err %v, opened %v, calls %q", name, err, opened, r.calls)
		}
	}
	// An empty body and an empty title are given, not left out: the use case judges them.
	r, _, err := run("", "th_1", "--plan-file", note, "--new-body-file", empty, "--new-title", "", "--base", "b")
	if err != nil || len(r.calls) != 1 || r.calls[0] != "agent:cli|th_1|説明|||b|" {
		t.Errorf("empty texts: %v %q", err, r.calls)
	}
}
