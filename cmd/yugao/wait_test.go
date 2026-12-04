package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// review wait ends with exit code 3 when the time is up, and refuses a timeout out of 1〜1800.
func TestReviewWaitTimeout(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "one\n")
	t.Chdir(r.Dir)
	var started struct{ Change struct{ ID string } }
	cliJSON(t, "", &started, "review", "start", "--title", "t")

	var out, errOut bytes.Buffer
	root := newRoot(&out, &errOut)
	root.SetArgs([]string{"review", "wait", started.Change.ID, "--timeout", "1", "--json"})
	err := root.Execute()
	if cli.ExitCode(err) != cli.ExitTimeout {
		t.Fatalf("exit %d: %v", cli.ExitCode(err), err)
	}
	var res struct{ Status string }
	if json.Unmarshal(out.Bytes(), &res) != nil || res.Status != "timeout" {
		t.Fatalf("out = %s", out.String())
	}

	for _, bad := range []string{"0", "1801"} {
		root := newRoot(&out, &errOut)
		root.SetArgs([]string{"review", "wait", "--timeout", bad})
		if err := root.Execute(); cli.ExitCode(err) != 1 || !strings.Contains(err.Error(), "--timeout: 1〜1800 秒です") {
			t.Errorf("--timeout %s: exit %d, %v", bad, cli.ExitCode(err), err)
		}
	}
}
