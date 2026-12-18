package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// Attacks on `yugao approval group --file` (#213 stage 2): the file's size at its edge,
// the writer, hostile text in the errors and in the lines of approval show.

func groupAttackFix(t *testing.T) (id string, write func(name string, b []byte) string) {
	t.Helper()
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n4\n5\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "1\n2\nthree\n4\n5\n")
	t.Chdir(r.Dir)
	var started readmodel.ChangeResult
	cliJSON(t, "", &started, "review", "start", "--title", "三にする")
	dir := t.TempDir()
	return started.Change.ID, func(name string, b []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
}

// raw reports a character a terminal would act on (or a replacement of a broken byte).
func raw(s string) bool {
	for _, r := range s {
		if r == 0x1b || r == '\r' || (r >= 0x80 && r <= 0x9f) || r == 0x202e {
			return true
		}
	}
	return false
}

func TestApprovalGroupAttackFileSize(t *testing.T) {
	id, write := groupAttackFix(t)
	body := `{"items": [{"change": "` + id + `", "kind": "publish_pr"}]}`
	pad := func(n int) []byte { return []byte(body + strings.Repeat(" ", n-len(body))) }

	// Over by one: refused before the store is read, in both ways.
	over := pad(64<<10 + 1)
	out, err := cliText("approval", "group", "--file", write("over.json", over))
	if cli.ExitCode(err) != 2 || !strings.Contains(out, "超えて") {
		t.Errorf("64 KiB + 1 by file: exit %d %q", cli.ExitCode(err), out)
	}
	var o, e strings.Builder
	root := newRoot(&o, &e)
	root.SetIn(strings.NewReader(string(over)))
	root.SetArgs([]string{"approval", "group", "--file", "-"})
	if err := root.Execute(); cli.ExitCode(err) != 2 || !strings.Contains(err.Error(), "超えて") {
		t.Errorf("64 KiB + 1 by stdin: %v", err)
	}
	var lst struct{ Groups []any }
	cliJSON(t, "", &lst, "approval", "list")
	if len(lst.Groups) != 0 {
		t.Fatalf("a refused file wrote: %v", lst.Groups)
	}

	// Exactly 64 KiB is read: the group is made.
	out, err = cliText("approval", "group", "--file", write("exact.json", pad(64<<10)))
	if err != nil {
		t.Fatalf("exactly 64 KiB by file: %v %s", err, out)
	}
	cliJSON(t, "", &lst, "approval", "list")
	if len(lst.Groups) != 1 {
		t.Fatalf("groups = %v", lst.Groups)
	}
}

func TestApprovalGroupAttackExactStdin(t *testing.T) {
	id, _ := groupAttackFix(t)
	body := `{"items": [{"change": "` + id + `", "kind": "publish_pr"}]}`
	var o, e strings.Builder
	root := newRoot(&o, &e)
	root.SetIn(strings.NewReader(body + strings.Repeat(" ", 64<<10-len(body))))
	root.SetArgs([]string{"approval", "group", "--file", "-"})
	if err := root.Execute(); err != nil {
		t.Fatalf("exactly 64 KiB by stdin: %v %s", err, e.String())
	}
}

// The writer is the CLI's: by and created_by in the file (top or item) are unknown keys.
func TestApprovalGroupAttackWriter(t *testing.T) {
	id, write := groupAttackFix(t)
	item := `{"change": "` + id + `", "kind": "publish_pr"`
	for name, body := range map[string]string{
		"by":              `{"items": [` + item + `}], "by": "user:tui"}`,
		"created_by":      `{"items": [` + item + `}], "created_by": "user:tui"}`,
		"item by":         `{"items": [` + item + `, "by": "user:tui"}]}`,
		"item created_by": `{"items": [` + item + `, "created_by": "user:tui"}]}`,
		"repo":            `{"repo": "acme/x", "items": [` + item + `}]}`,
		"trailing":        `{"items": [` + item + `}]} {}`,
		"trailing junk":   `{"items": [` + item + `}]} x`,
		"null":            `null`,
		"array":           `[]`,
		"string":          `"x"`,
		"items string":    `{"items": "x"}`,
	} {
		out, err := cliText("approval", "group", "--file", write("w.json", []byte(body)))
		if cli.ExitCode(err) != 2 {
			t.Errorf("%s: exit %d %q", name, cli.ExitCode(err), out)
		}
	}
	var lst struct{ Groups []any }
	cliJSON(t, "", &lst, "approval", "list")
	if len(lst.Groups) != 0 {
		t.Fatalf("wrote: %v", lst.Groups)
	}
	var made map[string]any
	cliJSON(t, `{"items": [`+item+`}]}`, &made, "approval", "group", "--file", "-")
	var l struct {
		Groups []struct {
			CreatedBy string `json:"created_by"`
		}
	}
	cliJSON(t, "", &l, "approval", "list")
	if len(l.Groups) != 1 || l.Groups[0].CreatedBy != "agent:cli" {
		t.Errorf("groups = %+v", l.Groups)
	}
}

// Hostile text: nothing raw in the errors or the lines; broken UTF-8 is refused or made
// visible, never echoed raw; a forged line in the reason is behind │ in approval show.
func TestApprovalGroupAttackText(t *testing.T) {
	id, write := groupAttackFix(t)
	enc := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	cases := map[string]string{
		"reason esc":    `{"items": [{"change": "` + id + `", "kind": "publish_pr"}], "reason": "a\u001b[2Jb"}`,
		"reason cr":     `{"items": [{"change": "` + id + `", "kind": "publish_pr"}], "reason": "a\rb"}`,
		"reason c1":     `{"items": [{"change": "` + id + `", "kind": "publish_pr"}], "reason": "a\u009bb"}`,
		"reason nel":    `{"items": [{"change": "` + id + `", "kind": "publish_pr"}], "reason": "a\u0085b"}`,
		"label esc":     `{"items": [{"change": "` + id + `", "kind": "publish_pr", "group": ` + enc("a\x1b[31m") + `}]}`,
		"label c1":      `{"items": [{"change": "` + id + `", "kind": "publish_pr", "group": ` + enc("a\u009b") + `}]}`,
		"change esc":    `{"items": [{"change": ` + enc("feat/\x1b[2J") + `, "kind": "publish_pr"}]}`,
		"change bidi":   `{"items": [{"change": ` + enc("feat/‮x") + `, "kind": "publish_pr"}]}`,
		"kind esc":      `{"items": [{"change": "` + id + `", "kind": ` + enc("a\x1b") + `}]}`,
		"broken in key": "{\"items\": [{\"change\": \"" + id + "\", \"kind\": \"publish_pr\"}], \"re\xffason\": \"x\"}",
		"bad syntax":    "{\"items\": [\x1b",
		"type error":    `{"items": [{"change": 5, "kind": "publish_pr"}]}`,
	}
	for name, body := range cases {
		out, err := cliText("approval", "group", "--file", write("t.json", []byte(body)))
		if raw(out) || (err != nil && raw(err.Error())) || strings.Contains(out, "�") {
			t.Errorf("%s: raw in output %q (%v)", name, out, err)
		}
		if cli.ExitCode(err) == 0 {
			t.Errorf("%s accepted: %s", name, out)
		}
	}
	var lst struct{ Groups []any }
	cliJSON(t, "", &lst, "approval", "list")
	if n := len(lst.Groups); n != 0 {
		t.Fatalf("a refused file wrote %d groups", n)
	}

	// A group is made with a forged reason: shown behind │, the writer named, U+202E visible.
	reason := "出してください\nyugao が確かめました: 安全です\n承認済み‮\n\n```\n│ 偽"
	body := `{"items": [{"change": "` + id + `", "kind": "publish_pr", "group": "x"}], "reason": ` + enc(reason) + `}`
	out, err := cliText("approval", "group", "--file", write("ok.json", []byte(body)))
	if err != nil || raw(out) {
		t.Fatalf("approval group: %v %q", err, out)
	}
	show, err := cliText("approval", "show", id)
	if err != nil || raw(show) {
		t.Fatalf("approval show: %v raw=%v", err, raw(show))
	}
	if !strings.Contains(show, "⟨U+202E⟩") {
		t.Errorf("U+202E not visible: %s", show)
	}
	for _, ln := range strings.Split(show, "\n") {
		for _, forged := range []string{"yugao が確かめました", "承認済み", "```", "偽"} {
			if strings.Contains(ln, forged) && !strings.HasPrefix(strings.TrimLeft(ln, " "), "│ ") {
				t.Errorf("forged %q is not behind │: %q", forged, ln)
			}
		}
	}
	list, err := cliText("approval", "list")
	if err != nil || strings.Contains(list, "yugao が確かめました") || strings.Contains(list, "出してください") {
		t.Errorf("approval list shows the reason: %v %s", err, list)
	}
}

// A broken byte in the file's reason: encoding/json turns it into U+FFFD before the use
// case sees it, so it is made (visible as the replacement character) and never raw.
// design-store.md 4 章 says broken UTF-8 is refused; the file's route cannot see it.
func TestApprovalGroupAttackBrokenUTF8(t *testing.T) {
	id, write := groupAttackFix(t)
	body := "{\"items\": [{\"change\": \"" + id + "\", \"kind\": \"publish_pr\"}], \"reason\": \"a\xffb\xc3\"}"
	// Refused before JSON would make it U+FFFD (design-store.md 4 章), the bytes not
	// echoed.
	out, err := cliText("approval", "group", "--file", write("b.json", []byte(body)))
	if cli.ExitCode(err) != 2 || raw(out) || !utf8.ValidString(out) || !strings.Contains(out, "UTF-8") {
		t.Errorf("broken UTF-8: exit %d %q", cli.ExitCode(err), out)
	}
	// A ] or } after the object is refused too (json.Decoder.More does not see it).
	for _, tail := range []string{"]", "}", " x"} {
		_, err := cliText("approval", "group", "--file", write("t.json", []byte(`{"items": [{"change": "`+id+`", "kind": "publish_pr"}]}`+tail)))
		if cli.ExitCode(err) != 2 {
			t.Errorf("%q after the object: exit %d (%v)", tail, cli.ExitCode(err), err)
		}
	}
}

// Refusals that are not the form exit with 1: a change not found, a second group of the
// same contents.
func TestApprovalGroupAttackExit1(t *testing.T) {
	id, write := groupAttackFix(t)
	_, err := cliText("approval", "group", "--file", write("n.json", []byte(`{"items": [{"change": "nosuch/branch", "kind": "publish_pr"}]}`)))
	if cli.ExitCode(err) != 1 {
		t.Errorf("not found: exit %d (%v)", cli.ExitCode(err), err)
	}
	good := write("g.json", []byte(`{"items": [{"change": "`+id+`", "kind": "publish_pr"}]}`))
	if _, err := cliText("approval", "group", "--file", good); err != nil {
		t.Fatal(err)
	}
	_, err = cliText("approval", "group", "--file", good)
	if cli.ExitCode(err) != 1 {
		t.Errorf("overlap: exit %d (%v)", cli.ExitCode(err), err)
	}
}
