package wire

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/cli"
)

// Attacks on #52: a file name and a title of another person's pull request with a newline
// make no fake line in the text the CLI prints.
func TestAttackCLIPathAndTitleOneLine(t *testing.T) {
	t.Parallel()
	const evilFile = "ok.go\nM        fake_admin.go\r\t+9 -9"
	const evilTitle = "Fix\n● 承認済み\r\n\t(admin)  done"
	w := newTheirsHostile(t, evilTitle, "body")
	w.head = w.commit(t, evilFile, "package x\n", "second")
	w.answer(t, w.head)
	c := w.start(t)

	run := func(args ...string) string {
		t.Helper()
		root := &cobra.Command{Use: "yugao", SilenceUsage: true, SilenceErrors: true}
		root.AddCommand(cli.Commands(func(context.Context) (*cli.Services, error) {
			return &cli.Services{Review: w.s.Review, Query: w.s.Query, Close: func() error { return nil }}, nil
		})...)
		var buf bytes.Buffer
		root.SetOut(&buf)
		root.SetErr(io.Discard)
		root.SetArgs(args)
		if err := root.ExecuteContext(ctx); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return buf.String()
	}
	for _, args := range [][]string{{"diff", string(c.ID)}, {"review", "show", string(c.ID)}, {"review", "list"}} {
		out := run(args...)
		for _, l := range strings.Split(out, "\n") {
			tl := strings.TrimSpace(l)
			if strings.HasPrefix(tl, "M        fake_admin.go") || strings.HasPrefix(tl, "+9 -9") ||
				strings.HasPrefix(tl, "● 承認済み") || strings.HasPrefix(tl, "(admin)") {
				t.Errorf("%v: a fake line %q in\n%s", args, l, out)
			}
		}
		if strings.ContainsAny(out, "\r\t") {
			t.Errorf("%v: a CR or a tab in %q", args, out)
		}
	}
	if out := run("diff", string(c.ID)); !strings.Contains(out, "ok.go⟨U+000A⟩M        fake_admin.go⟨U+000D⟩⟨U+0009⟩+9 -9") {
		t.Errorf("diff does not show the file name as one marked line:\n%s", out)
	}
	if out := run("review", "list"); strings.Contains(out, "\n●") && !strings.Contains(out, "Fix ● 承認済み (admin) done") {
		t.Errorf("title not on one line:\n%s", out)
	}
	if out := run("review", "show", string(c.ID)); !strings.Contains(out, "Fix ● 承認済み (admin) done") {
		t.Errorf("show: title is not one line:\n%s", out)
	}
}
