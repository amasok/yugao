package cli

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/spf13/cobra"
)

type splitGet struct{ *fakeRepos }

// Get writes what ghq writes in the worst pieces: a multibyte character cut across writes,
// an escape sequence cut across writes, and a bidi override at the end.
func (s splitGet) Get(_ context.Context, _ app.RepoGet, _ io.Reader, out io.Writer, errOut io.Writer, _ bool) error {
	s.fetched = true
	for _, p := range []string{"clone \xe3\x81", "\x82 \xf0\x9f", "\x98\x80 done\n", "x\x1b", "[2Jy\x1b]0;t", "itle\x07z ‮"} {
		_, _ = io.WriteString(out, p)
		_, _ = io.WriteString(errOut, p)
	}
	return nil
}

func TestReposGetAttackSplitWrites(t *testing.T) {
	f := &fakeRepos{get: app.RepoGet{GitHub: "acme/web", Command: "ghq get"}}
	root := &cobra.Command{Use: "yugao", SilenceUsage: true, SilenceErrors: true}
	root.AddCommand(ReposCommand(func(context.Context) (Repos, error) { return splitGet{f}, nil }, func() bool { return true }, StoreMigrateGate{}))
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetIn(strings.NewReader("y\n"))
	root.SetArgs([]string{"repos", "get", "acme/web"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]string{"out": out.String(), "err": errOut.String()} {
		if strings.ContainsAny(s, "\x1b\x07‮") || strings.Contains(s, "[2J") && strings.Contains(s, "\x1b") {
			t.Errorf("%s = %q", name, s)
		}
		if !strings.Contains(s, "clone あ \U0001F600 done") {
			t.Errorf("%s lost a split character: %q", name, s)
		}
	}
}
