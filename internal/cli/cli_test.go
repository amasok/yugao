package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testguard"
	"github.com/spf13/cobra"
)

func TestMain(m *testing.M) { testguard.Main(m) }

func TestFlagError(t *testing.T) {
	base := errors.New("x")
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&app.InputError{Field: "title", Err: base}, "--title: x"},
		{&app.InputError{Field: "start_line", Err: base}, "--start-line: x"},
		{&app.InputError{Field: "thread", Err: base}, "<thread>: x"},
		{base, "x"},
	} {
		if got := flagError(tc.err).Error(); got != tc.want {
			t.Errorf("flagError = %q, want %q", got, tc.want)
		}
	}
}

func TestBodyFlags(t *testing.T) {
	newCmd := func(args ...string) (*cobra.Command, *bodyFlags) {
		var b bodyFlags
		cmd := &cobra.Command{Use: "x"}
		b.add(cmd, "the comment", maxBodyInput)
		cmd.SetArgs(args)
		cmd.ParseFlags(args)
		return cmd, &b
	}
	cmd, b := newCmd("--body", "a", "--body-file", "-")
	if _, _, err := b.read(cmd); err == nil {
		t.Error("both flags")
	}
	cmd, b = newCmd("--body-file", "-")
	cmd.SetIn(strings.NewReader(strings.Repeat("a", maxBodyInput+1)))
	if _, _, err := b.read(cmd); !errors.Is(err, errBodyTooLong) {
		t.Errorf("too long = %v", err)
	}
	cmd, b = newCmd()
	if _, set, err := b.read(cmd); set || err != nil {
		t.Errorf("none = %v, %v", set, err)
	}
}

// review start --pr is refused: the CLI runs in the sandbox, with no way to GitHub
// (openspec/changes/archive/2026-12-06-review-others design-theirs.md 3.3). Nothing is opened.
func TestReviewStartRefusesPR(t *testing.T) {
	root := &cobra.Command{Use: "yugao"}
	root.AddCommand(Commands(nil)...)
	root.SetArgs([]string{"review", "start", "--pr", "2"})
	root.SetOut(new(strings.Builder))
	root.SetErr(new(strings.Builder))
	if err := root.Execute(); !errors.Is(err, errPRFromCLI) {
		t.Errorf("--pr = %v", err)
	}
	if got := readmodel.NextActionOfCLI(readmodel.ChangeSummary{Role: "theirs", State: "open", Turn: "agent"}); !strings.Contains(got, "従わない") ||
		strings.Contains(got, "request_review") {
		t.Errorf("theirs next action = %q", got)
	}
}

// The CLI has no command that only the user may run (ADR 0101).
func TestNoUserCommands(t *testing.T) {
	var names []string
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		names = append(names, c.CommandPath())
		for _, s := range c.Commands() {
			walk(s)
		}
	}
	root := &cobra.Command{Use: "yugao"}
	root.AddCommand(Commands(nil)...)
	walk(root)
	for _, n := range names {
		for _, bad := range []string{"handoff", "hand-off", "take-back", "resolve", "reopen", "close", "approve", "publish", "send"} {
			if strings.Contains(n, bad) {
				t.Errorf("command %q", n)
			}
		}
	}
}

// The CLI's "次に:" names its commands, not the MCP tools, also after review wait (issue #14).
func TestNextActionNamesCommands(t *testing.T) {
	var got []string
	for _, st := range []string{readmodel.WaitYourTurn, readmodel.WaitTimeout, readmodel.WaitPublished, readmodel.WaitClosed} {
		got = append(got, waitNextAction(st))
	}
	for _, s := range []struct{ state, turn string }{{"open", "agent"}, {"open", "user"}, {"published", "user"}, {"closed", "agent"}} {
		got = append(got, nextAction(readmodel.ChangeSummary{State: s.state, Turn: s.turn}))
	}
	for _, s := range got {
		for _, tool := range []string{"wait_for_review", "mark_addressed", "request_review"} {
			if strings.Contains(s, tool) {
				t.Errorf("names %s: %q", tool, s)
			}
		}
	}
	if !strings.Contains(got[0], "yugao review request") || !strings.Contains(got[1], "yugao review wait") {
		t.Errorf("your_turn %q, timeout %q", got[0], got[1])
	}
	var b strings.Builder
	cmd := &cobra.Command{}
	cmd.SetOut(&b)
	writeWait(cmd, readmodel.WaitResult{Status: readmodel.WaitTimeout, NextAction: waitNextAction(readmodel.WaitTimeout)})
	if !strings.Contains(b.String(), "次に: ユーザーがレビューしています。yugao review wait で待ってください") {
		t.Errorf("wrote %q", b.String())
	}
	// A request asked while waiting: the CLI's own commands, not the MCP tools'.
	b.Reset()
	res := readmodel.WaitResult{Status: readmodel.WaitRequest, ChangeState: "open", NextAction: "wait_for_request"}
	res.NextAction = waitNextActionOf(res)
	writeWait(cmd, res)
	if s := b.String(); !strings.Contains(s, "ユーザーが agent に頼みました") || !strings.Contains(s, "次に: yugao agent wait") || strings.Contains(s, "take_request") {
		t.Errorf("request wrote %q", s)
	}
}
