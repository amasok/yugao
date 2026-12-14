package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
)

// evil is text with everything that drives a terminal: an OSC 52 clipboard write, an OSC 0
// title, a CSI, a C1 introducer, direction controls, a tag character, a NUL, a bell and a
// carriage return.
const evil = "x\x1b]52;c;aGk=\x07y\x1b]0;pwned\x07z\x1b[2J\u009b31m\u0090q\u009d52‮abc⁦d⁩\U000E0041e\x00f\rg"

// unsafeOutput names what in s would reach a terminal as a control, or "".
func unsafeOutput(s string) string {
	if !utf8.ValidString(s) {
		return "invalid UTF-8"
	}
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
		case r < 0x20 || r == 0x7f:
			return "control character"
		case r >= 0x80 && r <= 0x9f:
			return "C1 control"
		case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			return "direction control"
		case r >= 0xe0000 && r <= 0xe007f:
			return "tag character"
		}
	}
	return ""
}

// strings walks decoded JSON and calls f with every string, key and value.
func jsonStrings(v any, f func(string)) {
	switch v := v.(type) {
	case string:
		f(v)
	case []any:
		for _, x := range v {
			jsonStrings(x, f)
		}
	case map[string]any:
		for k, x := range v {
			f(k)
			jsonStrings(x, f)
		}
	}
}

func bodyFile(t *testing.T, s string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "body")
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAttackTerminalControlsInOutput(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.txt", "1\n2\n3\n4\n5\n")
	r.Commit("base")
	r.Branch("feat/x")
	noNUL := strings.ReplaceAll(evil, "\x00", "") // a NUL makes git call the file binary
	r.Write("a.txt", "1\n2\n"+noNUL+"\n4\n5\n")
	odd := []string{"dir‮fdp.txt", "esc\x1b]52;c;aGk=\x07.txt", "tag\U000E0041.txt", "c1\u009b.txt", "rlo⁦x.txt"}
	var made []string
	for _, p := range odd {
		if err := os.WriteFile(filepath.Join(r.Dir, p), []byte("line "+noNUL+"\n"), 0o644); err == nil {
			made = append(made, p)
		}
	}
	r.Commit("subject " + strings.ReplaceAll(evil, "\x00", "")) // argv has no NUL
	t.Chdir(r.Dir)

	var started struct{ Change struct{ ID string } }
	cliJSON(t, "", &started, "review", "start", "--title", "題 ‮abc ⁦x", "--body-file", bodyFile(t, "説明 "+evil+"\n"))
	id := started.Change.ID

	svc, err := wire.Open(context.Background(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	uth, err := svc.Review.AddComment(context.Background(), actor.UserTUI, app.CommentInput{Change: id, Body: "user " + evil, Path: "a.txt", Line: 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Review.HandOff(context.Background(), actor.UserTUI, id); err != nil {
		t.Fatal(err)
	}

	var cmds [][]string
	cmds = append(cmds,
		[]string{"review", "list"},
		[]string{"review", "show"},
		[]string{"review", "show", id},
		[]string{"thread", "list", "--state", "all"},
		[]string{"thread", "comment", "--path", "a.txt", "--line", "3", "--body-file", bodyFile(t, "agent "+evil)},
		[]string{"thread", "comment", "--body-file", bodyFile(t, "whole "+evil)},
		[]string{"thread", "reply", string(uth.ID), "--body-file", bodyFile(t, "reply "+evil)},
		[]string{"review", "describe", "--body-file", bodyFile(t, "new body "+evil)},
		[]string{"diff"},
		[]string{"diff", "--path", "a.txt"},
		[]string{"thread", "list", "--state", "all"},
		[]string{"review", "request", "--message", "msg " + evil},
		[]string{"review", "show"},
		[]string{"review", "list"},
	)
	sawVisible, succeeded := false, 0
	defer func() {
		if succeeded < 2*len(cmds)-2 {
			t.Errorf("only %d of %d runs worked: the test did not look at their output", succeeded, 2*len(cmds))
		}
	}()
	for _, args := range cmds {
		for _, asJSON := range []bool{false, true} {
			a := append([]string{}, args...)
			if asJSON {
				a = append(a, "--json")
			}
			var out, errOut bytes.Buffer
			root := newRoot(&out, &errOut)
			root.SetIn(strings.NewReader(""))
			root.SetArgs(a)
			if err := root.Execute(); err != nil {
				// The second request or a repeat may be refused; refusals are output too.
				if what := unsafeOutput(errOut.String()); what != "" {
					t.Errorf("%v: stderr has a %s: %q", a, what, errOut.String())
				}
				continue
			}
			succeeded++
			if what := unsafeOutput(out.String()); what != "" {
				t.Errorf("%v: output has a %s: %q", a, what, out.String())
			}
			if what := unsafeOutput(errOut.String()); what != "" {
				t.Errorf("%v: stderr has a %s: %q", a, what, errOut.String())
			}
			if asJSON {
				var v any
				if err := json.Unmarshal(out.Bytes(), &v); err != nil {
					t.Errorf("%v: not JSON: %v\n%s", a, err, out.String())
					continue
				}
				jsonStrings(v, func(s string) {
					if what := unsafeOutput(s); what != "" {
						t.Errorf("%v: a decoded JSON string has a %s: %q", a, what, s)
					}
				})
			}
			if args[0] == "diff" && !asJSON && strings.Contains(out.String(), "⟨U+202E⟩") {
				sawVisible = true
			}
		}
	}
	if len(made) > 0 && !sawVisible {
		t.Errorf("the diff does not show U+202E as ⟨U+202E⟩ (made files %q)", made)
	}
}

// What an argument can say: a change, a thread, a path, a flag or a command made of controls
// is not echoed back raw.
func TestAttackTerminalControlsInErrors(t *testing.T) {
	r := gitfixture.New(t)
	r.Feature("feat/x", "a.txt", "a\n")
	t.Chdir(r.Dir)
	var started struct{ Change struct{ ID string } }
	cliJSON(t, "", &started, "review", "start", "--title", "x")
	for _, args := range [][]string{
		{"review", "show", evil},
		{"thread", "reply", evil, "--body-file", bodyFile(t, "x")},
		{"thread", "list", evil},
		{"thread", "comment", started.Change.ID, "--path", evil, "--line", "1", "--body-file", bodyFile(t, "x")},
		{"thread", "comment", started.Change.ID, "--path", "a.txt", "--line", "1", "--side", evil, "--body-file", bodyFile(t, "x")},
		{"thread", "list", "--state", evil},
		{"diff", "--path", evil},
		{"review", "start", "--title", "x", "--head", evil},
		{"review", "start", "--title", "x", "--base", evil},
		{"review", "start", "--title", evil},
		{"review", "describe", "--title", evil},
		{"review", evil},
		{evil},
		{"thread", "comment", "--" + evil},
		{"thread", "comment", "--body-file", evil},
		{"review", "show", "--" + evil + "=1"},
	} {
		out, errOut, _ := run(t, args...)
		if what := unsafeOutput(errOut); what != "" {
			t.Errorf("%q: stderr has a %s: %q", args, what, errOut)
		}
		if what := unsafeOutput(out); what != "" {
			t.Errorf("%q: output has a %s: %q", args, what, out)
		}
	}
}
