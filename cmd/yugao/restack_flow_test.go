package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
)

// shellWords are the words a POSIX shell reads cmd as, when cmd is made only of words in
// single quotes (with '\” for a quote) and bare words of small letters and '-'. Anything
// else fails the test: the shell would expand it.
func shellWords(t *testing.T, cmd string) []string {
	t.Helper()
	var words []string
	var cur strings.Builder
	in, quoted := false, false
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		switch {
		case quoted && c == '\'':
			quoted = false
		case quoted:
			cur.WriteByte(c)
		case c == '\'':
			quoted, in = true, true
		case c == '\\' && i+1 < len(cmd) && cmd[i+1] == '\'':
			cur.WriteByte('\'')
			in = true
			i++
		case c == ' ':
			if in {
				words = append(words, cur.String())
				cur.Reset()
				in = false
			}
		case c >= 'a' && c <= 'z', c == '-':
			cur.WriteByte(c)
			in = true
		default:
			t.Fatalf("%q: %q is outside the quotes", cmd, c)
		}
	}
	if quoted {
		t.Fatalf("%q: a quote is left open", cmd)
	}
	if in {
		words = append(words, cur.String())
	}
	return words
}

// `yugao review restack` on a real repository (openspec/changes/archive/2026-12-25-stacked-prs tasks 6.3・6.6):
// it prints the commands and runs none of them (no ref moves, the branch checked out stays,
// no rebase is begun), and the commands, run as a shell would read them, stack the layers
// again. The upper branch's name has what a shell would run: it stays one word.
func TestCLIRestackRunsNoGit(t *testing.T) {
	const upper = "feat/y;$(touch${IFS}pwned)'&z"
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n")
	r.Commit("base")
	r.Feature("feat/x", "x.go", "x\n")
	r.Branch(upper)
	r.Write("y.go", "y\n")
	r.Commit("y 1")
	r.Branch("feat/z")
	r.Write("z.go", "z\n")
	r.Commit("z 1")
	t.Chdir(r.Dir)

	ctx := context.Background()
	s, err := wire.Open(ctx, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ids := map[string]string{}
	for _, l := range [][2]string{{"feat/x", "main"}, {upper, "feat/x"}, {"feat/z", upper}} {
		c, err := s.Review.StartReview(ctx, actor.AgentCLI, app.StartInput{Head: l[0], Base: l[1], Title: "t " + l[1]})
		if err != nil {
			t.Fatalf("start %s: %v", l[0], err)
		}
		ids[l[0]] = string(c.ID)
	}
	x := r.OID("feat/x")
	y := r.OID(upper)
	// A commit goes into the lowest layer.
	r.Switch("feat/x")
	r.Write("x2.go", "x2\n")
	x2 := r.Commit("x 2")
	r.Switch("feat/z")
	for _, b := range []string{"feat/x", upper, "feat/z"} {
		if _, err := s.Review.Refresh(ctx, actor.AgentCLI, ids[b]); err != nil {
			t.Fatalf("refresh %s: %v", b, err)
		}
	}

	state := func() string {
		return r.Git("for-each-ref", "--format=%(refname) %(objectname)") + r.Git("symbolic-ref", "HEAD") +
			r.Git("reflog", "show", "--all", "--format=%H %gs") + r.Git("status", "--porcelain")
	}
	before := state()
	var res readmodel.RestackResult
	cliJSON(t, "", &res, "review", "restack", ids[upper], "--json")
	// The change itself (review show --json, and get_review, which gives the same) says
	// what is to be stacked again: the layers, what each goes on, the lower head before.
	var shown readmodel.DetailResult
	cliJSON(t, "", &shown, "review", "show", ids["feat/z"], "--json")
	if rs := shown.Change.Stack; rs == nil || rs.Restack == nil || rs.Restack.Reason != "lower_added" || len(rs.Restack.Layers) != 2 ||
		rs.Restack.Layers[0].Head != upper || rs.Restack.Layers[0].Onto != "feat/x" || rs.Restack.Layers[0].UnderOID != x ||
		rs.Restack.Layers[1].Head != "feat/z" || rs.Restack.Layers[1].UnderOID != y {
		t.Fatalf("review show's stack.restack = %+v", shown.Change.Stack)
	}
	text, err := cliText("review", "restack", ids["feat/z"])
	if err != nil {
		t.Fatalf("review restack: %v\n%s", err, text)
	}
	if after := state(); after != before {
		t.Fatalf("yugao review restack changed the repository:\n--- before\n%s--- after\n%s", before, after)
	}
	for _, d := range []string{"rebase-merge", "rebase-apply"} {
		if _, err := os.Stat(filepath.Join(r.CommonDir(), d)); err == nil {
			t.Errorf("a rebase was begun (%s)", d)
		}
	}

	got := res.Restack
	if got.Reason != "lower_added" || len(got.Commands) != 2 || got.Push != "" || got.Lower == nil || got.Lower.From != x || got.Lower.To != x2 ||
		len(got.Commits) != 1 || got.Commits[0].OID != x2 {
		t.Fatalf("restack = %+v (lower %+v)", got, got.Lower)
	}
	// The text has the same commands on lines of their own; every other line is a comment.
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(text), "\n") {
		if l != "" && !strings.HasPrefix(l, "#") {
			lines = append(lines, l)
		}
	}
	if strings.Join(lines, "\n") != strings.Join(got.Commands, "\n") {
		t.Errorf("the text's commands:\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(got.Commands, "\n"))
	}
	want := [][]string{
		{"git", "rebase", "--onto", "feat/x", x, upper},
		{"git", "rebase", "--onto", upper, y, "feat/z"},
	}
	for i, cmd := range got.Commands {
		words := shellWords(t, cmd)
		if strings.Join(words, "\x00") != strings.Join(want[i], "\x00") {
			t.Fatalf("command %d: %q is read as %q, want %q", i, cmd, words, want[i])
		}
		// The user runs it: the layers are stacked again.
		r.Git(words[1:]...)
	}
	if _, err := os.Stat(filepath.Join(r.Dir, "pwned")); err == nil {
		t.Error("the branch's name ran as a command")
	}
	if base := strings.TrimSpace(r.Git("merge-base", "feat/x", upper)); base != x2 {
		t.Errorf("%s is not on feat/x's head: merge-base %s, want %s", upper, base, x2)
	}
	if n := strings.TrimSpace(r.Git("rev-list", "--count", "feat/x.."+upper)); n != "1" {
		t.Errorf("%s has %s commits over feat/x, want 1", upper, n)
	}
	if base := strings.TrimSpace(r.Git("merge-base", upper, "feat/z")); base != r.OID(upper) {
		t.Errorf("feat/z is not on %s's head", upper)
	}
	if n := strings.TrimSpace(r.Git("rev-list", "--count", upper+"..feat/z")); n != "1" {
		t.Errorf("feat/z has %s commits over %s, want 1", n, upper)
	}
	// Refreshed, nothing is left to stack again.
	for _, b := range []string{upper, "feat/z"} {
		if _, err := s.Review.Refresh(ctx, actor.AgentCLI, ids[b]); err != nil {
			t.Fatalf("refresh %s: %v", b, err)
		}
	}
	var done readmodel.RestackResult
	cliJSON(t, "", &done, "review", "restack", ids["feat/z"], "--json")
	if done.Restack.Reason != "" || len(done.Restack.Commands) != 0 || done.Restack.ChangeID != ids["feat/z"] {
		t.Errorf("after stacking again: %+v", done.Restack)
	}
}
