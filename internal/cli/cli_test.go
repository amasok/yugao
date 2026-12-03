package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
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
		b.add(cmd, "本文")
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
