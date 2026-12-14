package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

type countingReg struct {
	repos []app.RegisteredRepo
}

func (r countingReg) Load(context.Context) (app.Registration, error) {
	return app.Registration{Repos: r.repos}, nil
}

type spyPeeker struct {
	calls atomic.Int64
	data  map[string]readmodel.CrossRepo
}

func (p *spyPeeker) Peek(_ context.Context, key string) (readmodel.CrossRepo, error) {
	p.calls.Add(1)
	if r, ok := p.data[key]; ok {
		return r, nil
	}
	return readmodel.CrossRepo{Key: key, Name: key, Status: readmodel.CrossNoData, Reason: "データなし"}, nil
}

// TestAttackCLIStatusRepoKeyValidationAndExitCode2 tests Stage 4 --repo validation
// (controls, ANSI, bidi, tag chars, >100-rune name, >4096-rune key, nonexistent key,
// ambiguous name across local/missing/duplicate) ensuring ExitUsage (2) and zero reads.
func TestAttackCLIStatusRepoKeyValidationAndExitCode2(t *testing.T) {
	longPathKey := "/work/" + strings.Repeat("d/", 60) + "longrepo" // > 100 runes, <= 4096
	repos := []app.RegisteredRepo{
		{Key: "/a/dup", Name: "dup", GitHub: "octo/dup", Path: "/a/dup"},
		{Key: "other/dup", Name: "dup", GitHub: "other/dup", Form: app.FormMissing},
		{Key: "/b/duplocal", Name: "duplocal", GitHub: "octo/duplocal", Path: "/b/duplocal", Duplicate: true},
		{Key: "/c/duplocal", Name: "duplocal", GitHub: "octo/duplocal", Path: "/c/duplocal", Duplicate: true},
		{Key: "octo/gone", Name: "gone", GitHub: "octo/gone", Form: app.FormMissing},
		{Key: longPathKey, Name: "longrepo", GitHub: "octo/longrepo", Path: longPathKey},
	}

	run := func(args ...string) (string, int, int, int, int) {
		peeker := &spyPeeker{data: map[string]readmodel.CrossRepo{
			"/a/dup":    {Key: "/a/dup", Name: "dup", Status: readmodel.CrossOK},
			longPathKey: {Key: longPathKey, Name: "longrepo", Status: readmodel.CrossOK, Bare: true},
		}}
		revCalls, planCalls := 0, 0
		st := app.NewStatus(readmodel.StatusFolder, countingReg{repos: repos}, peeker, app.SystemClock{}).
			WithReviews(app.ReviewsReaderFunc(func(context.Context) (readmodel.Others, error) {
				revCalls++
				return readmodel.Others{ReadAt: time.Now().UTC()}, nil
			})).
			WithPlanned(app.PlannedReaderFunc(func(context.Context) readmodel.StatusPlanned {
				planCalls++
				return readmodel.StatusPlanned{State: readmodel.PlannedOK}
			}))
		cmd := StatusCommand(func(context.Context, app.StatusAsk) (*app.Status, error) { return st, nil })
		cmd.SilenceUsage = true
		cmd.SilenceErrors = true
		var out, errOut bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)
		cmd.SetArgs(args)
		err := cmd.Execute()
		return out.String(), ExitCode(err), int(peeker.calls.Load()), revCalls, planCalls
	}

	badValues := []string{
		"gone\x00",
		"gone\x07",
		"gone\x1b[31m",
		"gone\n",
		"gone\r",
		"gone\t",
		"gone\u202e",
		"gone\u2066",
		"gone\U000E0041",
		strings.Repeat("a", 101),
		strings.Repeat("k", 4097),
		"/nonexistent/path",
		"octo/nonexistent",
		"nonexistent",
		"dup",      // ambiguous across local and missing
		"duplocal", // ambiguous across duplicate entries
	}
	for _, v := range badValues {
		for _, extra := range [][]string{nil, {"--json", "--reviews", "--planned"}} {
			args := append([]string{"--repo", v}, extra...)
			out, code, peeks, revs, plans := run(args...)
			if code != ExitUsage || peeks != 0 || revs != 0 || plans != 0 || out != "" {
				t.Errorf("--repo %q %v: code=%d peeks=%d revs=%d plans=%d out=%q", v, extra, code, peeks, revs, plans, out)
			}
		}
	}

	// Valid >100-rune path key succeeds with exit 0.
	out, code, peeks, _, _ := run("--repo", longPathKey, "--json")
	if code != 0 || peeks == 0 {
		t.Fatalf("long key: code=%d peeks=%d out=%q", code, peeks, out)
	}
	var st readmodel.Status
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		t.Fatal(err)
	}
	if len(st.Repos) != 1 || !st.Repos[0].Bare || st.Repos[0].Name != "longrepo" {
		t.Errorf("long key status = %+v", st.Repos)
	}

	// Explicit key selects ambiguous/missing entry cleanly.
	outMissing, code, _, _, _ := run("--repo", "octo/gone")
	if code != 0 || !strings.Contains(outMissing, "gone  手元にありません") {
		t.Errorf("missing by key: code=%d out=%q", code, outMissing)
	}
}

// TestAttackCLIStatusMissingBareMoreReposAndTermSafe verifies bare+rows, bare+more,
// missing, MoreRepos singular/plural/zero, and termsafe sanitization of hostile fields.
func TestAttackCLIStatusMissingBareMoreReposAndTermSafe(t *testing.T) {
	at := time.Date(2026, 12, 10, 10, 0, 0, 0, time.FixedZone("JST", 9*3600))
	evil := "\x1b]0;pwn\x07\x1b[2J\u202e\U000E0041\nforged"
	st := readmodel.Status{
		Mode: readmodel.StatusFolder,
		Note: termsafe.TextOf("note" + evil),
		Repos: []readmodel.CrossRepo{
			{Key: "octo/miss", Name: "miss" + evil, Status: readmodel.CrossMissing},
			{
				Key: "/bare/withrows", Name: "bare-rows", Status: readmodel.CrossOK, Bare: true, More: 2,
				Rows: []readmodel.CrossRow{{Repo: "bare-rows", Head: termsafe.VisibleText("feat" + evil), Title: termsafe.VisibleText("title" + evil), Mark: readmodel.MarkUser, Awaiting: 1, Unresolved: 2}},
			},
			{Key: "/bare/onlymore", Name: "bare-more", Status: readmodel.CrossOK, Bare: true, More: 4},
			{Key: "/bare/err", Name: "bare-err", Status: readmodel.CrossUnreadable, Reason: termsafe.TextOf("bad" + evil), Bare: true, Worktrees: -1, WorktreeNote: evil},
		},
		Totals: readmodel.StatusTotals{Changes: 1, NeedsYou: 1, User: 1, Awaiting: 1, More: 6, ReposUnread: 2},
		Reviews: &readmodel.StatusReviews{
			State:     readmodel.ReviewsOK,
			ReadAt:    at,
			Mine:      []readmodel.MinePR{},
			MineNotes: []readmodel.RepoNote{},
			PRs:       []readmodel.ReviewPR{},
			Notes:     []readmodel.RepoNote{},
			MoreRepos: 1,
		},
	}

	var b bytes.Buffer
	cmd := StatusCommand(nil)
	cmd.SetOut(&b)
	SetLang(cmd, i18n.Ja)
	writeStatus(cmd, st)
	ja := b.String()
	for _, want := range []string{
		"miss]0;pwn[2J⟨U+202E⟩⟨U+E0041⟩ forged  手元にありません",
		"bare-rows  bare  ● あなたの番  feat]0;pwn[2J⟨U+202E⟩⟨U+E0041⟩ forged  title]0;pwn[2J⟨U+202E⟩⟨U+E0041⟩ forged  返事がまだ 1・未解決 2",
		"bare-rows  bare  ほか 2 件",
		"bare-more  bare  ほか 4 件",
		"bare-err  bare  bad]0;pwn[2J forged",
		"ほか 1 リポジトリ (1 回で 100 リポジトリ・GitHub の問い合わせ 30 回まで)",
	} {
		if !strings.Contains(ja, want) {
			t.Errorf("ja missing %q in:\n%s", want, ja)
		}
	}
	for _, r := range ja {
		if r == 0x1b || r == 0x07 || r == 0x202e || r == 0xE0041 || (r < 0x20 && r != '\n') {
			t.Fatalf("unsafe rune %U leaked in ja:\n%q", r, ja)
		}
	}

	b.Reset()
	SetLang(cmd, i18n.En)
	writeStatus(cmd, st)
	en := b.String()
	for _, want := range []string{
		"miss]0;pwn[2J⟨U+202E⟩⟨U+E0041⟩ forged  not found locally",
		"  1 more repository (up to 100 repositories and 30 GitHub queries per read)",
	} {
		if !strings.Contains(en, want) {
			t.Errorf("en missing %q in:\n%s", want, en)
		}
	}

	// MoreRepos == 0 omits the line completely.
	b.Reset()
	st.Reviews.MoreRepos = 0
	writeStatus(cmd, st)
	if strings.Contains(b.String(), "GitHub queries per read") {
		t.Errorf("MoreRepos=0 still printed limit line:\n%s", b.String())
	}
}
