package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// withdrawReview records draft-reply --discard's call (another call panics).
type withdrawReview struct {
	app.AgentReview
	calls     []string
	suggested bool // the draft is one the user accepted
}

func (r *withdrawReview) WithdrawDraft(_ context.Context, by actor.Actor, in app.WithdrawInput) (bool, error) {
	r.calls = append(r.calls, string(by)+"|"+in.Thread+"|"+in.Reason+"|"+in.Request)
	return r.suggested, nil
}

// thread draft-reply --discard (#316) takes what the MCP tool's discard takes: a thread, a
// reason (a text or a file) and the request, and nothing else; anything else is refused
// before the store is opened.
func TestDraftReplyDiscard(t *testing.T) {
	suggested := false
	run := func(stdin string, args ...string) (r *withdrawReview, stdout string, opened bool, err error) {
		r = &withdrawReview{suggested: suggested}
		root := &cobra.Command{Use: "yugao"}
		root.AddCommand(Commands(func(context.Context) (*Services, error) {
			opened = true
			return &Services{Review: r, Query: planQuery{}, Close: func() error { return nil }}, nil
		})...)
		var out strings.Builder
		root.SetArgs(append([]string{"thread", "draft-reply"}, args...))
		root.SetIn(strings.NewReader(stdin))
		root.SetOut(&out)
		root.SetErr(new(strings.Builder))
		err = root.Execute()
		return r, out.String(), opened, err
	}
	file := filepath.Join(t.TempDir(), "why.md")
	if err := os.WriteFile(file, []byte("直った\n理由\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		stdin string
		args  []string
		want  string
	}{
		{"", []string{"--reason", "直った"}, "agent:cli|th_1|直った|req_1"},
		{"", []string{"--reason-file", file}, "agent:cli|th_1|直った\n理由|req_1"},
		{"標準入力\n", []string{"--reason-file", "-"}, "agent:cli|th_1|標準入力|req_1"},
	} {
		r, stdout, _, err := run(tc.stdin, append([]string{"th_1", "--discard", "--request", "req_1"}, tc.args...)...)
		if err != nil || len(r.calls) != 1 || r.calls[0] != tc.want {
			t.Errorf("%q: %v %q", tc.args, err, r.calls)
		}
		if !strings.Contains(stdout, "th_1") || strings.Contains(stdout, "{") {
			t.Errorf("for a person: %q", stdout)
		}
	}
	_, stdout, _, err := run("", "th_1", "--discard", "--request", "req_1", "--reason", "x", "--json")
	var res readmodel.ThreadResult
	if err != nil || json.Unmarshal([]byte(stdout), &res) != nil || res.Thread.ID != "th_1" {
		t.Errorf("--json: %v %q", err, stdout)
	}
	// One the user accepted (#318): only suggested, and told so.
	if !strings.Contains(stdout, "th_1") || strings.Contains(stdout, "提案") {
		t.Errorf("withdrawn: %q", stdout)
	}
	suggested = true
	if _, stdout, _, err := run("", "th_1", "--discard", "--request", "req_1", "--reason", "x"); err != nil || stdout != "取り下げを提案しました: th_1 (決めるのはユーザーです)\n" {
		t.Errorf("suggested: %v %q", err, stdout)
	}
	suggested = false
	full := []string{"th_1", "--discard", "--reason", "x", "--request", "req_1"}
	for name, args := range map[string][]string{
		"no thread":           full[1:],
		"no reason":           {"th_1", "--discard", "--request", "req_1"},
		"no request":          {"th_1", "--discard", "--reason", "x"},
		"two reasons":         append([]string{"--reason-file", file}, full...),
		"a lost file":         {"th_1", "--discard", "--reason-file", file + "x", "--request", "req_1"},
		"a body":              append([]string{"--body", "x"}, full...),
		"a body file":         append([]string{"--body-file", file}, full...),
		"a plan":              append([]string{"--plan-file", file}, full...),
		"a title":             append([]string{"--new-title", ""}, full...),
		"a new body":          append([]string{"--new-body-file", file}, full...),
		"a base":              append([]string{"--base", "b"}, full...),
		"a place":             append([]string{"--path", "a.go", "--line", "3"}, full...),
		"a side":              append([]string{"--side", "LEFT"}, full...),
		"a reason alone":      {"th_1", "--reason", "x", "--body", "y"},
		"a reason file alone": {"th_1", "--reason-file", file, "--body", "y"},
	} {
		if r, _, opened, err := run("", args...); err == nil || opened || len(r.calls) != 0 {
			t.Errorf("%s: err %v, opened %v, calls %q", name, err, opened, r.calls)
		}
	}
}
