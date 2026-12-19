package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

func cmdGitOnlyPATH(t *testing.T, ghqMarker string) string {
	t.Helper()
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(gitBin, filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\necho called > \"" + ghqMarker + "\"\nexit 99\n"
	if err := os.WriteFile(filepath.Join(bin, "ghq"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

// TestAttackCmdStatusGlobalBareMissingAndNoGHQ verifies `yugao status` from cmd/yugao
// outside any repository renders all bare forms, missing, and normal repos identically
// with GHQ_ROOT unset and a poison ghq on PATH.
func TestAttackCmdStatusGlobalBareMissingAndNoGHQ(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	b1 := gitfixture.NewBare(t, gitfixture.FormDotGit)
	b2 := gitfixture.NewBare(t, gitfixture.FormDotBare)
	b3 := gitfixture.NewBare(t, gitfixture.FormNameGit)
	norm := gitfixture.New(t)
	norm.Write("a.go", "1\n")
	norm.Commit("init")
	norm.Feature("feat/cmd", "a.go", "2\n")
	t.Chdir(norm.Dir)
	var started struct{ Change struct{ ID string } }
	cliJSON(t, "", &started, "review", "start", "--title", "Cmd change")

	reg := workspace.NewRegistry(xdg.ConfigDir(env.OS()), os.Getenv("HOME"))
	for _, e := range []workspace.Entry{
		{GitHub: "octo/b1", Path: b1.Dir},
		{GitHub: "octo/b2", Path: b2.Dir},
		{GitHub: "octo/b3", Path: b3.Dir},
		{GitHub: "octo/gone"},
		{GitHub: "octo/norm", Path: norm.Dir},
	} {
		if err := reg.Add(e, false); err != nil {
			t.Fatal(err)
		}
	}

	marker := filepath.Join(t.TempDir(), "ghq-called")
	t.Setenv("PATH", cmdGitOnlyPATH(t, marker))
	t.Setenv("GHQ_ROOT", "")
	t.Chdir(t.TempDir())

	var st readmodel.Status
	cliJSON(t, "", &st, "status")
	if st.Mode != readmodel.StatusFolder || len(st.Repos) != 5 {
		t.Fatalf("status = %+v", st)
	}
	for i := range 3 {
		if !st.Repos[i].Bare {
			t.Errorf("repos[%d] (%s) bare=false", i, st.Repos[i].Name)
		}
	}
	if st.Repos[3].Status != readmodel.CrossMissing {
		t.Errorf("repos[3] = %+v, want missing", st.Repos[3])
	}
	if st.Repos[4].Status != readmodel.CrossOK || len(st.Repos[4].Rows) != 1 || st.Repos[4].Rows[0].ChangeID != started.Change.ID {
		t.Errorf("repos[4] = %+v", st.Repos[4])
	}

	var out, errOut bytes.Buffer
	root := newRoot(&out, &errOut)
	root.SetArgs([]string{"status"})
	if err := root.Execute(); err != nil {
		t.Fatalf("status text: %v\n%s", err, errOut.String())
	}
	txt := out.String()
	for _, want := range []string{"b1  bare  データなし", "b2  bare  データなし", "b3  bare  データなし", "gone  手元にありません", "feat/cmd"} {
		if !strings.Contains(txt, want) {
			t.Errorf("text missing %q:\n%s", want, txt)
		}
	}
	if _, err := os.Lstat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("poison ghq was executed: %v", err)
	}
}

// TestAttackCmdStatusRepoValidationLeavesStateUntouched checks that refused --repo
// values exit with code 2 from newRoot and never create store or state files.
func TestAttackCmdStatusRepoValidationLeavesStateUntouched(t *testing.T) {
	cfg := t.TempDir()
	state := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("XDG_STATE_HOME", state)

	r1 := gitfixture.New(t)
	r1.Write("a.go", "1\n")
	r1.Commit("init")
	r2 := gitfixture.New(t)
	r2.Write("a.go", "1\n")
	r2.Commit("init")

	reg := workspace.NewRegistry(xdg.ConfigDir(env.OS()), os.Getenv("HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "octo/dup", Path: r1.Dir}, false); err != nil {
		t.Fatal(err)
	}
	if err := reg.Add(workspace.Entry{GitHub: "other/dup", Path: r2.Dir}, false); err != nil {
		t.Fatal(err)
	}

	// Folder mode refusals.
	t.Chdir(t.TempDir())
	for _, bad := range []string{"dup", "nope", "dup\x1b[31m", "dup\u202e", strings.Repeat("x", 101), "/no/such/path"} {
		var out, errOut bytes.Buffer
		root := newRoot(&out, &errOut)
		root.SetArgs([]string{"status", "--reviews", "--planned", "--repo", bad})
		err := root.Execute()
		if got := cli.ExitCode(err); got != cli.ExitUsage || out.Len() != 0 {
			t.Errorf("folder --repo %q: exit=%d err=%v out=%q", bad, got, err, out.String())
		}
	}

	// Repo mode refusal (--repo inside a repo).
	t.Chdir(r1.Dir)
	var out, errOut bytes.Buffer
	root := newRoot(&out, &errOut)
	root.SetArgs([]string{"status", "--reviews", "--repo", "dup"})
	if got := cli.ExitCode(root.Execute()); got != cli.ExitUsage || out.Len() != 0 {
		t.Errorf("in-repo --repo exit=%d out=%q", got, out.String())
	}

	for _, p := range []string{
		filepath.Join(state, "yugao", approvalkey.OthersReadFile),
		filepath.Join(state, "yugao", approvalkey.AgentSyncFile),
		filepath.Join(r1.Dir, ".git", "yugao"),
		filepath.Join(r2.Dir, ".git", "yugao"),
	} {
		if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("unexpected file created at %s: %v", p, err)
		}
	}
}

// TestAttackCmdStatusReviews101ReposJSONAndText checks the 100/101 cap at the CLI
// command layer (both --json contract keys and text line) and agent-sync.json count.
func TestAttackCmdStatusReviews101ReposJSONAndText(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)

	reg := workspace.NewRegistry(xdg.ConfigDir(env.OS()), os.Getenv("HOME"))
	for i := 1; i <= 101; i++ {
		if err := reg.Add(workspace.Entry{GitHub: fmt.Sprintf("octo/r-%03d", i)}, false); err != nil {
			t.Fatal(err)
		}
	}
	fake := fakegithub.New(t)
	fake.ServeOthers("me").Repo("octo", "r-001", fakegithub.OtherPR{
		Number: 1, Title: "First", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now().UTC(),
	})

	outside := t.TempDir()
	runStatus := func(args ...string) string {
		t.Helper()
		cmd := cli.StatusCommand(func(ctx context.Context, ask app.StatusAsk) (*app.Status, error) {
			opts := []wire.Option{wire.WithGitHubClient(func(context.Context) (*github.Client, error) {
				return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
			})}
			if ask.Reviews {
				opts = append(opts, wire.WithStatusReviews())
			}
			return wire.OpenStatus(ctx, outside, opts...)
		})
		var out, errOut bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, errOut.String())
		}
		return out.String()
	}

	rawJSON := runStatus("--reviews", "--json")
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(rawJSON), &top); err != nil {
		t.Fatal(err)
	}
	var rv map[string]json.RawMessage
	if err := json.Unmarshal(top["reviews"], &rv); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range rv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	wantKeys := []string{"counts", "direct_more", "direct_note", "direct_note_kind", "external", "mine", "mine_notes", "more", "more_repos", "notes", "prs", "read_at", "reason", "retry_after_sec", "state", "team_more", "team_note", "team_note_kind", "viewer_teams_known"}
	if strings.Join(keys, ",") != strings.Join(wantKeys, ",") {
		t.Errorf("reviews JSON keys = %v, want %v", keys, wantKeys)
	}
	if string(rv["more_repos"]) != "1" {
		t.Errorf("more_repos = %s, want 1", rv["more_repos"])
	}

	// Text output (after clearing gap file so reviews render fully).
	_ = os.Remove(filepath.Join(state, "yugao", approvalkey.OthersReadFile))
	txt := runStatus("--reviews")
	if !strings.Contains(txt, "ほか 1 リポジトリ (1 回で 100 リポジトリ・GitHub の問い合わせ 30 回まで)") {
		t.Errorf("missing 100-repo cap notice in text:\n%s", txt)
	}

	// Confirm agent-sync.json recorded every GraphQL query from both reads.
	queries := len(fake.Queries())
	syncs := approvalkey.NewAgentSyncs(filepath.Join(state, "yugao", approvalkey.AgentSyncFile), approvalkey.NoRepo())
	rem := 0
	for range approvalkey.AgentSyncsPerHour + 1 {
		if err := syncs.Take(); err != nil {
			break
		}
		rem++
	}
	if rem != approvalkey.AgentSyncsPerHour-queries {
		t.Errorf("remaining agent sync quota = %d, want %d (queries=%d)", rem, approvalkey.AgentSyncsPerHour-queries, queries)
	}
}

// TestAttackCmdStatusConcurrentRace runs concurrent cli.StatusCommand invocations
// backed by wire.OpenStatus under -race.
func TestAttackCmdStatusConcurrentRace(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	reg := workspace.NewRegistry(xdg.ConfigDir(env.OS()), os.Getenv("HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "octo/bare", Path: b.Dir}, false); err != nil {
		t.Fatal(err)
	}
	if err := reg.Add(workspace.Entry{GitHub: "octo/missing"}, false); err != nil {
		t.Fatal(err)
	}

	fake := fakegithub.New(t)
	fake.ServeOthers("me").Repo("octo", "bare", fakegithub.OtherPR{
		Number: 1, Title: "Concurrent", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now().UTC(),
	})

	outside := t.TempDir()
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cmd := cli.StatusCommand(func(ctx context.Context, ask app.StatusAsk) (*app.Status, error) {
				opts := []wire.Option{wire.WithGitHubClient(func(context.Context) (*github.Client, error) {
					return github.New("gho_test", github.WithEndpoint(fake.URL+"/graphql"), github.WithHTTPClient(fake.Client()))
				})}
				if ask.Reviews {
					opts = append(opts, wire.WithStatusReviews())
				}
				if ask.Planned {
					opts = append(opts, wire.WithStatusPlanned())
				}
				return wire.OpenStatus(ctx, outside, opts...)
			})
			var out, errOut bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&errOut)
			cmd.SetArgs([]string{"--json", "--reviews", "--planned"})
			if err := cmd.Execute(); err != nil {
				t.Errorf("Execute: %v (%s)", err, errOut.String())
				return
			}
			var st readmodel.Status
			if err := json.Unmarshal(out.Bytes(), &st); err != nil {
				t.Errorf("json: %v", err)
			}
		}()
	}
	wg.Wait()
}
