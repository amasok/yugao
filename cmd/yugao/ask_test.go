package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
)

// askCLI runs the command in the current directory with stdin, and returns its output.
func askCLI(stdin string, args ...string) (string, error) {
	var out, errOut bytes.Buffer
	root := newRoot(&out, &errOut)
	root.SetIn(strings.NewReader(stdin))
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

// storeSum is a digest of the files of the repository's store.
func storeSum(t *testing.T, dir string) [32]byte {
	t.Helper()
	h := sha256.New()
	for _, name := range []string{"yugao.db", "yugao.db-wal"} {
		b, err := os.ReadFile(filepath.Join(dir, ".git", "yugao", name))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		h.Write([]byte(name))
		h.Write(b)
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

// review ask prints the text and runs nothing (openspec/changes/archive/2026-12-06-ask-agent design-entry.md
// 7 章): not a command left in the settings' [agent] (#353), and it writes nothing to the store.
func TestCLIReviewAsk(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n4\n5\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "1\n2\nthree\n4\n5\n")
	t.Chdir(r.Dir)

	cfg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	ran := filepath.Join(t.TempDir(), "ran")
	agent := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(agent, []byte("#!/bin/sh\ntouch "+ran+"\ncat\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cfg, "yugao"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "yugao", "config.toml"), []byte("[agent]\ncommand = [\""+agent+"\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := askCLI("", "review", "start", "--title", "三を漢字に"); err != nil {
		t.Fatal(err)
	}
	user, err := wire.Open(context.Background(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	th, err := user.Review.AddComment(context.Background(), actor.UserTUI, app.CommentInput{Body: "数字にそろえて", Path: "a.go", Line: 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := user.Review.HandOff(context.Background(), actor.UserTUI, ""); err != nil {
		t.Fatal(err)
	}
	user.Close()

	before := storeSum(t, r.Dir)
	text, err := askCLI("", "review", "ask", "--thread", string(th.ID), "-q", "返し方の案は？")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "## 質問\n返し方の案は？\n") || !strings.Contains(text, "数字にそろえて") || !strings.Contains(text, "<<<YUGAO-MATERIAL-") {
		t.Errorf("text = %s", text)
	}
	// The question on the standard input; a range of the diff.
	text, err = askCLI("この行は？\n", "review", "ask", "--path", "a.go", "--line", "3")
	if err != nil || !strings.Contains(text, "## 質問\nこの行は？\n") || !strings.Contains(text, "> +three") {
		t.Errorf("stdin and range: %v %s", err, text)
	}
	if _, err := os.Stat(ran); !os.IsNotExist(err) {
		t.Errorf("the settings' command ran: %v", err)
	}
	if storeSum(t, r.Dir) != before {
		t.Error("review ask wrote to the store")
	}

	for _, args := range [][]string{
		{"review", "ask", "--thread", string(th.ID), "--path", "a.go", "--line", "3", "-q", "q"},
		{"review", "ask", "--line", "3", "-q", "q"},
		{"review", "ask", "-q", ""},
		{"review", "ask"}, // no question on the standard input
	} {
		if _, err := askCLI("", args...); err == nil {
			t.Errorf("%v was taken", args)
		}
	}
	if _, err := askCLI(strings.Repeat("あ", app.MaxAskQuestion+1), "review", "ask"); err == nil {
		t.Error("a question too long was taken")
	}
}
