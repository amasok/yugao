package main

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
)

// cliInLang runs the rest of the test with the CLI in l (the root decides it from
// YUGAO_LANG, and sets i18n's default to it), and puts the default language back after it.
// Not parallel: it changes the environment and i18n's default.
func cliInLang(t *testing.T, l i18n.Lang) {
	t.Helper()
	t.Setenv("YUGAO_LANG", l.String())
	i18n.SetDefaultForTests(t, l)
}

// noJapanese fails the test when what a command printed has Japanese in it.
func noJapanese(t *testing.T, args []string, outs ...string) {
	t.Helper()
	for _, s := range outs {
		if i18n.HasJapanese(s) {
			t.Errorf("%v printed Japanese in English:\n%s", args, s)
		}
	}
}

// langFlow is a repository with a review of feat/x (ASCII data) whose turn is the
// agent's, with one thread of the user's on a.go:3.
func langFlow(t *testing.T) (threadID string) {
	t.Helper()
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n4\n5\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "1\n2\nthree\n4\n5\n")
	t.Chdir(r.Dir)
	if _, errOut, err := run(t, "review", "start", "--title", "Spell three"); err != nil {
		t.Fatalf("start: %v\n%s", err, errOut)
	}
	user, err := wire.Open(context.Background(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer user.Close()
	th, err := user.Review.AddComment(context.Background(), actor.UserTUI, app.CommentInput{Body: "Use digits", Path: "a.go", Line: 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := user.Review.HandOff(context.Background(), actor.UserTUI, ""); err != nil {
		t.Fatal(err)
	}
	return string(th.ID)
}

// In English, review, thread, diff, wait, status and approval show print no Japanese
// (the data is ASCII), on stdout and stderr, nor their errors (Issue #46 段 12).
func TestCLIInEnglish(t *testing.T) {
	cliInLang(t, i18n.En)
	th := langFlow(t)
	ok := func(args ...string) string {
		t.Helper()
		out, errOut, err := run(t, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s%s", args, err, out, errOut)
		}
		noJapanese(t, args, out, errOut)
		return out
	}
	fails := func(args ...string) {
		t.Helper()
		out, errOut, err := run(t, args...)
		if err == nil {
			t.Fatalf("%v should fail\n%s%s", args, out, errOut)
		}
		noJapanese(t, args, out, errOut, i18n.Message(i18n.En, err))
	}

	if out := ok("review", "wait", "--timeout", "1"); !strings.Contains(out, "It is the agent's turn") {
		t.Errorf("wait in English:\n%s", out)
	}
	ok("review", "list")
	ok("review", "show")
	ok("thread", "list")
	ok("thread", "list", "--state", "all")
	ok("thread", "reply", th, "--body", "Fixed")
	ok("thread", "comment", "--path", "a.go", "--line", "3", "--body", "Also here")
	ok("thread", "addressed", th, "--body", "Done")
	ok("diff")
	ok("review", "reviewers", "--reviewer", "alice")
	ok("review", "reviewers", "--clear")
	ok("review", "request", "--message", "Fixed it")
	if out := ok("status"); !strings.Contains(out, "Approvals open in yugao") {
		t.Errorf("status in English:\n%s", out)
	}
	if out := ok("approval", "show"); !strings.Contains(out, "publish PR") {
		t.Errorf("approval show in English:\n%s", out)
	}

	fails("review", "start")
	fails("thread", "reply", th)
	fails("thread", "comment")
	fails("thread", "reply", th, "--body", "a", "--body-file", "-")
	fails("review", "reviewers")
	fails("review", "reviewers", "--reviewer", "a", "--clear")
	fails("review", "wait", "--timeout", "0")
	fails("review", "ask", "--thread", th, "--path", "a.go", "--question", "why")
	fails("review", "start", "--title", "x", "--pr", "1")
}

// The text fields of status --json and approval show --json: they follow the language
// (design.md 4.3); every other key and value is the same in both.
var langTextKeys = map[string]bool{
	"next_action": true, "note": true, "reason": true, "why_not": true, "why": true,
	"warnings": true, "message": true, "text": true, "changed": true,
	// Not a text: the time of the reading, different in each run.
	"read_at": true,
}

// isText reports whether v is a string or a list of strings: a text field's value (an
// object under one of those keys, as approval's send text, is data and is compared).
func isText(v any) bool {
	switch x := v.(type) {
	case string:
		return true
	case []any:
		for _, e := range x {
			if _, ok := e.(string); !ok {
				return false
			}
		}
		return true
	}
	return false
}

// withoutTexts is v (decoded JSON) without the text values of langTextKeys, anywhere in it.
func withoutTexts(v any) any {
	switch x := v.(type) {
	case map[string]any:
		m := map[string]any{}
		for k, e := range x {
			if !langTextKeys[k] || !isText(e) {
				m[k] = withoutTexts(e)
			}
		}
		return m
	case []any:
		s := make([]any, len(x))
		for i, e := range x {
			s[i] = withoutTexts(e)
		}
		return s
	}
	return v
}

// status --json and approval show --json are the same in Japanese and English but for
// the text fields (Issue #46 段 12, design.md 7 章).
func TestJSONSameInBothLanguages(t *testing.T) {
	langFlow(t)
	i18n.SetDefaultForTests(t, i18n.Ja) // (each root below sets the default)
	read := func(l i18n.Lang, args ...string) (any, string) {
		t.Helper()
		t.Setenv("YUGAO_LANG", l.String())
		var out, errOut bytes.Buffer
		root := newRoot(&out, &errOut)
		root.SetArgs(append(args, "--json"))
		if err := root.Execute(); err != nil {
			t.Fatalf("%v (%v): %v\n%s", args, l, err, errOut.String())
		}
		var v any
		if err := json.Unmarshal(out.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v, out.String()
	}
	for _, args := range [][]string{{"status"}, {"approval", "show"}} {
		ja, jaOut := read(i18n.Ja, args...)
		en, enOut := read(i18n.En, args...)
		// approval show has a text (why_not: the agent's turn), so the two do differ.
		if args[0] == "approval" && !i18n.HasJapanese(jaOut) {
			t.Errorf("%v: no Japanese text in Japanese, nothing compared:\n%s", args, jaOut)
		}
		noJapanese(t, args, enOut)
		if !reflect.DeepEqual(withoutTexts(ja), withoutTexts(en)) {
			t.Errorf("%v differs by language beyond the text fields:\nja %s\nen %s", args, jaOut, enOut)
		}
	}
}
