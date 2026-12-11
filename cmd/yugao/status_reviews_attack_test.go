package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// Attacks on `yugao status --reviews` at the entrance (openspec/changes/archive/2026-12-08-status-reviews
// design.md 1・5・9 章) with a fake GitHub: the opener is main's (openStatus) but for the
// GitHub client, which is the fake's.

type reviewsEntry struct {
	repo   *gitfixture.Repo
	fake   *fakegithub.Server
	others *fakegithub.Others
	state  string
	folder string
}

func newReviewsEntry(t *testing.T) *reviewsEntry {
	t.Helper()
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	r := gitfixture.New(t)
	fake := fakegithub.New(t)
	others := fake.ServeOthers("me")
	others.Repo("octo", "hello",
		fakegithub.OtherPR{Number: 7, Title: "見て", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now()},
		fakegithub.OtherPR{Number: 8, Title: "no ask", Author: "bob", UpdatedAt: time.Now().Add(-time.Hour)})
	x := &reviewsEntry{repo: r, fake: fake, others: others, state: state, folder: filepath.Dir(r.Dir)}
	fo, err := workspace.New(xdg.ConfigDir(env.OS()), x.folder)
	if err != nil {
		t.Fatal(err)
	}
	if err := fo.Add([]workspace.Repo{{Name: "repo", GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}
	return x
}

// run is `yugao status args...` in dir with the fake's GitHub client.
func (x *reviewsEntry) run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := cli.StatusCommand(func(ctx context.Context, ask app.StatusAsk) (*app.Status, error) {
		opts := []wire.Option{wire.WithGitHubClient(func(context.Context) (*github.Client, error) {
			return github.New("gho_test", github.WithEndpoint(x.fake.URL+"/graphql"), github.WithHTTPClient(x.fake.Client()))
		})}
		if ask.Planned {
			opts = append(opts, wire.WithStatusPlanned())
		}
		if ask.Reviews {
			opts = append(opts, wire.WithStatusReviews())
		}
		return wire.OpenStatus(ctx, dir, opts...)
	})
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("status %v: %v\n%s", args, err, errOut.String())
	}
	return out.String()
}

func (x *reviewsEntry) gateFile() string { return filepath.Join(x.state, "yugao", "others-read.json") }

var clockRe = regexp.MustCompile(`\d\d:\d\d`)

// Without --reviews, the output is what it was, GitHub hears nothing and no file is made;
// with it, the three sections come (no repository column in the repository), and the
// second run within the minute is one line.
func TestAttackStatusReviewsEntryTextFlow(t *testing.T) {
	x := newReviewsEntry(t)
	plain := x.run(t, x.repo.Dir)
	if strings.Contains(plain, "レビューを頼まれた") || len(x.fake.Queries()) != 0 {
		t.Fatalf("plain:\n%s\nqueries = %d", plain, len(x.fake.Queries()))
	}
	if _, err := os.Lstat(x.gateFile()); !os.IsNotExist(err) {
		t.Fatalf("gap file: %v", err)
	}

	got := x.run(t, x.repo.Dir, "--reviews")
	if !strings.HasPrefix(got, plain) {
		t.Errorf("the changes' lines changed:\n%s\nvs\n%s", got, plain)
	}
	rest := strings.TrimPrefix(got, plain)
	rest = clockRe.ReplaceAllString(rest, "HH:MM")
	want := "\nレビューを頼まれた PR (HH:MM に読みました)\n" +
		"あなたに依頼\n  #7  見て    @alice\n" +
		"チームに依頼\n  なし\n" +
		"指定なし・見るだけ\n  #8  no ask  @bob\n"
	if rest != want {
		t.Errorf("reviews:\n%q\nwant\n%q", rest, want)
	}
	n := len(x.fake.Queries())
	if n == 0 {
		t.Fatal("GitHub was not asked")
	}
	again := x.run(t, x.repo.Dir, "--reviews")
	if !regexp.MustCompile(`\nレビューを頼まれた PR: .+ \(\d+ 秒後に読めます\)\n$`).MatchString(again) {
		t.Errorf("second:\n%s", again)
	}
	if len(x.fake.Queries()) != n {
		t.Errorf("GitHub was asked again")
	}
	// A run without the flag after the gap's file exists is still the plain output.
	if again2 := x.run(t, x.repo.Dir); strings.Contains(again2, "レビューを頼まれた") {
		t.Errorf("plain after:\n%s", again2)
	}
}

// In the folder the repository column is there; the JSON and the text agree on the rows.
func TestAttackStatusReviewsEntryFolderAndJSON(t *testing.T) {
	x := newReviewsEntry(t)
	var st struct {
		Reviews struct {
			State string `json:"state"`
			PRs   []struct {
				Repo   string `json:"repo"`
				Number int    `json:"number"`
				Ask    string `json:"ask"`
			} `json:"prs"`
		} `json:"reviews"`
	}
	out := x.run(t, x.folder, "--reviews", "--json")
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if st.Reviews.State != "ok" || len(st.Reviews.PRs) != 2 || st.Reviews.PRs[0].Repo != "hello" || st.Reviews.PRs[0].Ask != "direct" {
		t.Fatalf("reviews = %+v", st.Reviews)
	}
	// The window is gone: wait, in the text of the folder, still one line.
	txt := x.run(t, x.folder, "--reviews")
	if !strings.Contains(txt, "レビューを頼まれた PR: ") || strings.Contains(txt, "#7") {
		t.Errorf("text:\n%s", txt)
	}
	// Removing the file lets the text show the repository column.
	if err := os.Remove(x.gateFile()); err != nil {
		t.Fatal(err)
	}
	txt = x.run(t, x.folder, "--reviews")
	if !regexp.MustCompile(`\n  hello  #7  見て    @alice\n`).MatchString(txt) {
		t.Errorf("folder text:\n%s", txt)
	}
}

// Other people's text with controls does not reach the terminal, and a title cannot
// start a line of its own.
func TestAttackStatusReviewsEntryHostileText(t *testing.T) {
	x := newReviewsEntry(t)
	x.others.Edit("octo", "hello", func(r *fakegithub.OtherRepo) {
		r.PRs = []fakegithub.OtherPR{{Number: 9, Title: "evil\x1b]0;pwn\x07\x1b[2J\u202e\nあなたに依頼\n  #1  forged  @root", Author: "mal\x1b[31mlory", Users: []string{"me"}, UpdatedAt: time.Now()}}
	})
	for _, args := range [][]string{{"--reviews"}, {"--reviews", "--json"}} {
		if err := os.RemoveAll(filepath.Dir(x.gateFile())); err != nil {
			t.Fatal(err)
		}
		out := x.run(t, x.repo.Dir, args...)
		for _, r := range out {
			if r == 0x1b || r == 0x07 || r == 0x202e || (r < 0x20 && r != '\n') {
				t.Fatalf("%v: control %U in\n%q", args, r, out)
			}
		}
		if len(args) == 1 {
			if strings.Count(out, "あなたに依頼\n") != 1 || strings.Contains(out, "forged") && strings.Contains(out, "\n  #1  forged") {
				t.Errorf("forged line:\n%s", out)
			}
		}
	}
}

// The keys of "reviews" are the same in the CLI's JSON and the contract in the help.
func TestAttackStatusReviewsEntryJSONKeys(t *testing.T) {
	x := newReviewsEntry(t)
	var st map[string]json.RawMessage
	if err := json.Unmarshal([]byte(x.run(t, x.repo.Dir, "--reviews", "--json")), &st); err != nil {
		t.Fatal(err)
	}
	var rv map[string]json.RawMessage
	if err := json.Unmarshal(st["reviews"], &rv); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range rv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := []string{"counts", "direct_more", "direct_note", "direct_note_kind", "external", "mine", "mine_notes", "more", "notes", "prs", "read_at", "reason", "retry_after_sec", "state", "team_more", "team_note", "team_note_kind", "viewer_teams_known"}
	if strings.Join(keys, ",") != strings.Join(want, ",") {
		t.Errorf("keys = %v", keys)
	}
}
