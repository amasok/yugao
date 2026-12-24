package cli

import (
	"context"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

var updateDraftUses = flag.Bool("update", false, "write testdata/draft_uses.golden")

// useRec tells which use case thread draft-reply reached (another call panics).
type useRec struct {
	app.AgentReview
	call string
}

func (r *useRec) DraftReplyFor(context.Context, actor.Actor, string, string, string, string) (review.GHReply, error) {
	r.call += "-> reply"
	return review.GHReply{}, nil
}

func (r *useRec) DraftReplyAt(context.Context, actor.Actor, app.DraftAtInput) (review.Thread, review.GHReply, error) {
	r.call += "-> place"
	return review.Thread{}, review.GHReply{}, nil
}

func (r *useRec) DraftRewrite(context.Context, actor.Actor, app.RewriteInput) error {
	r.call += "-> rewrite"
	return nil
}

func (r *useRec) WithdrawDraft(context.Context, actor.Actor, app.WithdrawInput) (bool, error) {
	r.call += "-> discard"
	return false, nil
}

// draftUse runs thread draft-reply with args: the use case it calls, or the words it refuses
// with (in Japanese), before the store is opened.
func draftUse(t *testing.T, args ...string) string {
	t.Helper()
	rec, opened := &useRec{}, false
	root := &cobra.Command{Use: "yugao"}
	root.AddCommand(Commands(func(context.Context) (*Services, error) {
		opened = true
		return &Services{Review: rec, Query: planQuery{}, Close: func() error { return nil }}, nil
	})...)
	root.SetArgs(append([]string{"thread", "draft-reply"}, args...))
	root.SetIn(strings.NewReader("stdin"))
	root.SetOut(new(strings.Builder))
	root.SetErr(new(strings.Builder))
	if err := root.Execute(); err != nil {
		if opened {
			t.Errorf("%q: refused after the store was opened: %v", args, err)
		}
		return i18n.Message(i18n.Ja, err)
	}
	return rec.call
}

const (
	useReasonAlone   = "--reason・--reason-file は --discard と一緒に使います"
	useDiscardAlone  = "--discard は、下書きや対応案を書くフラグ・位置 (--path・--line) とは一緒に使えません"
	useDiscardNeeds  = "--discard には、スレッドの id・--reason か --reason-file・--request が要ります"
	useRewriteAlone  = "--new-title・--new-body-file・--base は、題・本文のスレッドに --plan-file と一緒に渡します。--body・--body-file・--path・--line とは一緒に使えません"
	useRewriteNeeds  = "書き換え案には、スレッドの id・--plan-file (何をどう直したか)・--base と、--new-title か --new-body-file が要ります"
	usePlanAndPlace  = "--plan-file はスレッドに置きます。--path・--line とは一緒に使えません"
	useBodyOrPlan    = "--body・--body-file か --plan-file が要ります"
	useThreadOrPlace = "スレッドの id か、--path と --line が要ります"
	useReasonBoth    = "--reason と --reason-file は一緒に使えません"
	useBothStdin     = "--plan-file と --new-body-file の両方を標準入力から読むことはできません"
)

// What thread draft-reply answers to every mix of its inputs. testdata/draft_uses.golden has
// the same rows as internal/mcpserver's (draft_reply): a diff of the two files is where they
// differ. (With a place, the argument is the change and not a thread.)
func TestDraftReplyUses(t *testing.T) {
	note := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(note, []byte("p"), 0o600); err != nil {
		t.Fatal(err)
	}
	inputs := []struct {
		name string
		args []string
	}{
		{"thread", []string{"th_1"}},
		{"body", []string{"--body", "x"}},
		{"plan", []string{"--plan-file", note}},
		{"place", []string{"--path", "a.go", "--line", "3"}},
		{"title", []string{"--new-title", "t"}},
		{"base", []string{"--base", "b"}},
		{"discard", []string{"--discard"}},
		{"reason", []string{"--reason", "r"}},
		{"request", []string{"--request", "req_1"}},
	}
	words := map[string]string{
		useReasonAlone:   "reason alone",
		useDiscardAlone:  "discard with others",
		useDiscardNeeds:  "discard needs",
		useRewriteAlone:  "rewrite with others",
		useRewriteNeeds:  "rewrite needs",
		usePlanAndPlace:  "plan and place",
		useBodyOrPlan:    "body or plan needed",
		useThreadOrPlace: "thread or place needed",
		"-> reply":       "-> reply",
		"-> place":       "-> place",
		"-> rewrite":     "-> rewrite",
		"-> discard":     "-> discard",
	}
	var got strings.Builder
	for mix := range 1 << len(inputs) {
		var args, names []string
		for i, x := range inputs {
			if mix&(1<<i) != 0 {
				args = append(args, x.args...)
				names = append(names, x.name)
			}
		}
		use := draftUse(t, args...)
		answer := words[use]
		if answer == "" {
			t.Fatalf("%v: other words: %s", names, use)
		}
		got.WriteString(strings.Join(append(names, ""), " ") + "= " + answer + "\n")
	}
	path := filepath.Join("testdata", "draft_uses.golden")
	if *updateDraftUses {
		if err := os.WriteFile(path, []byte(got.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	g, w := strings.Split(got.String(), "\n"), strings.Split(string(want), "\n")
	if len(g) != len(w) {
		t.Fatalf("%d rows, want %d", len(g), len(w))
	}
	for i := range g {
		if g[i] != w[i] {
			t.Errorf("got  %s\nwant %s", g[i], w[i])
		}
	}
}

// What only the command line has: a flag given empty or as 0, a text given twice or read from
// a file, and which of two refusals is said first.
func TestDraftReplyUsesFlags(t *testing.T) {
	dir := t.TempDir()
	note, empty, lost := filepath.Join(dir, "note.md"), filepath.Join(dir, "empty.md"), filepath.Join(dir, "lost.md")
	for p, s := range map[string]string{note: "p", empty: ""} {
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	withdraw := []string{"th_1", "--discard", "--request", "req_1"}
	with := func(base []string, more ...string) []string { return append(append([]string{}, base...), more...) }
	for name, tc := range map[string]struct {
		args []string
		want string // the end of the answer
	}{
		"discard, an empty reason":             {with(withdraw, "--reason", ""), "-> discard"},
		"discard, both reasons":                {with(withdraw, "--reason", "r", "--reason-file", note), useReasonBoth},
		"discard, both reasons, no thread":     {[]string{"--discard", "--reason", "r", "--reason-file", note}, useReasonBoth},
		"discard, both reasons and a body":     {with(withdraw, "--reason", "r", "--reason-file", note, "--body", "x"), useDiscardAlone},
		"discard, line 0":                      {with(withdraw, "--reason", "r", "--line", "0"), useDiscardAlone},
		"discard, an empty path":               {with(withdraw, "--reason", "r", "--path", ""), useDiscardAlone},
		"discard, an empty base":               {with(withdraw, "--reason", "r", "--base", ""), useDiscardAlone},
		"discard, an empty body":               {with(withdraw, "--reason", "r", "--body", ""), useDiscardAlone},
		"discard, a lost plan":                 {with(withdraw, "--reason", "r", "--plan-file", lost), useDiscardAlone},
		"discard, a lost reason, no request":   {[]string{"th_1", "--discard", "--reason-file", lost}, useDiscardNeeds},
		"not discard, an empty reason":         {[]string{"th_1", "--discard=false", "--reason", "", "--body", "x"}, useReasonAlone},
		"not discard, both reasons":            {[]string{"th_1", "--reason", "r", "--reason-file", note}, useReasonAlone},
		"not discard":                          {[]string{"th_1", "--discard=false", "--body", "x"}, "-> reply"},
		"a body, line 0":                       {[]string{"th_1", "--body", "x", "--line", "0"}, "-> reply"},
		"a body, a side":                       {[]string{"--body", "x", "--side", "LEFT"}, "-> place"},
		"a body, a start line":                 {[]string{"--body", "x", "--start-line", "2"}, "-> place"},
		"an empty body":                        {[]string{"th_1", "--body", ""}, "-> reply"},
		"an empty body on a place":             {[]string{"--body", "", "--line", "3"}, "-> place"},
		"an empty plan and a place":            {[]string{"--plan-file", empty, "--line", "3"}, "本文が空です"},
		"a lost plan and a place":              {[]string{"--plan-file", lost, "--line", "3"}, "no such file or directory"},
		"a lost body and a title":              {[]string{"th_1", "--body-file", lost, "--new-title", "t"}, "no such file or directory"},
		"a rewrite, an empty base":             {[]string{"th_1", "--plan-file", note, "--new-title", "t", "--base", ""}, useRewriteNeeds},
		"a rewrite, an empty title":            {[]string{"th_1", "--plan-file", note, "--new-title", "", "--base", "b"}, "-> rewrite"},
		"a rewrite, an empty base with a body": {[]string{"th_1", "--body", "x", "--base", ""}, useRewriteAlone},
		"a rewrite, an empty body given":       {[]string{"th_1", "--plan-file", note, "--body", "", "--base", "b"}, useRewriteAlone},
		"a rewrite, both from stdin":           {[]string{"th_1", "--plan-file", "-", "--new-body-file", "-", "--base", "b"}, useBothStdin},
		"both from stdin, no base":             {[]string{"th_1", "--plan-file", "-", "--new-body-file", "-"}, useRewriteNeeds},
		"both from stdin and a place":          {[]string{"--plan-file", "-", "--new-body-file", "-", "--line", "3"}, useRewriteAlone},
		"a lost new body, no base":             {[]string{"th_1", "--plan-file", note, "--new-body-file", lost}, useRewriteNeeds},
		"a lost new body":                      {[]string{"th_1", "--plan-file", note, "--new-body-file", lost, "--base", "b"}, "no such file or directory"},
	} {
		if got := draftUse(t, tc.args...); !strings.HasSuffix(got, tc.want) {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}
