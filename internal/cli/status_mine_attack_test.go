package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on the CLI status output of the viewer's own PRs (Mine)
// (openspec/changes/archive/2026-12-10-cross-organize/design-read.md 2・6・7, design.md 6).

func statusTextInLang(t *testing.T, l i18n.Lang, st readmodel.Status) string {
	t.Helper()
	cmd := StatusCommand(nil)
	SetLang(cmd, l)
	var b bytes.Buffer
	cmd.SetOut(&b)
	writeStatus(cmd, st)
	return b.String()
}

func TestAttackWriteStatusMineHostileTextAndNoFakeLines(t *testing.T) {
	fake := "x\x1b]52;c;aGk=\x07\x1b[2J\u202e\u2066\u200b\ufeff\U000E0041\r\n  #999  偽の PR  evil -> main\t"
	r := readmodel.StatusReviews{
		State:    readmodel.ReviewsOK,
		ReadAt:   time.Date(2026, 12, 10, 10, 0, 0, 0, time.Local),
		External: true,
		Mine: []readmodel.MinePR{{
			Repo: "api" + fake, Number: 12, Title: termsafe.Text("t" + fake),
			Head: termsafe.Text("h" + fake), Base: termsafe.Text("b" + fake), Draft: true, Worktree: termsafe.Text("w" + fake),
		}},
		MineNotes: []readmodel.RepoNote{
			{Repo: "api" + fake, Text: termsafe.Text("fork note" + fake)},
			{Text: termsafe.Text("partial note" + fake)},
		},
	}
	for _, mode := range []string{readmodel.StatusRepo, readmodel.StatusFolder} {
		got := statusTextInLang(t, i18n.Ja, readmodel.Status{Mode: mode, Reviews: &r})
		for _, c := range got {
			if c == 0x1b || c == 0x07 || c == '\r' || c == '\t' ||
				c == 0x202e || c == 0x2066 || c == 0x200b || c == 0xfeff || (c >= 0xE0000 && c <= 0xE007F) {
				t.Errorf("%s: unsafe rune %U in %q", mode, c, got)
				break
			}
		}
		for _, line := range strings.Split(got, "\n") {
			if strings.HasPrefix(strings.TrimLeft(line, " "), "#999") {
				t.Errorf("%s: fake line injected: %q\nfull:\n%s", mode, line, got)
			}
		}
	}
}

func TestAttackWriteStatusMineSectionsNotesAndI18n(t *testing.T) {
	at := time.Date(2026, 12, 10, 10, 0, 0, 0, time.Local)

	t.Run("section order, draft, worktree, and English", func(t *testing.T) {
		st := readmodel.Status{
			Mode: readmodel.StatusFolder,
			Reviews: &readmodel.StatusReviews{
				State:  readmodel.ReviewsOK,
				ReadAt: at,
				Counts: readmodel.ReviewCounts{Mine: 1},
				Mine: []readmodel.MinePR{{
					Repo: "api", Number: 98, Title: "My PR", Head: "docs-98", Base: "main",
					Draft: true, Worktree: ".worktrees/docs-98",
				}},
				MineNotes: []readmodel.RepoNote{{Repo: "api", Text: "fork からの PR 1 件"}},
			},
			Planned: &readmodel.StatusPlanned{State: readmodel.PlannedOK},
		}
		ja := statusTextInLang(t, i18n.Ja, st)
		iMine := strings.Index(ja, "自分の PR (まだ yugao にない) (10:00 に読みました)")
		iPlan := strings.Index(ja, "PR 予定")
		iRev := strings.Index(ja, "レビューを頼まれた PR")
		if iMine < 0 || iPlan < iMine || iRev < iPlan {
			t.Errorf("wrong section order (mine=%d plan=%d rev=%d):\n%s", iMine, iPlan, iRev, ja)
		}
		if !strings.Contains(ja, "下書き") || !strings.Contains(ja, ".worktrees/docs-98") || !strings.Contains(ja, "始めるには TUI で enter (または N)") {
			t.Errorf("missing expected mine texts:\n%s", ja)
		}

		en := statusTextInLang(t, i18n.En, st)
		if !strings.Contains(en, "Your PRs (not in yugao yet) (read at 10:00)") ||
			!strings.Contains(en, "draft") ||
			!strings.Contains(en, "to start one, press enter (or N) in the TUI") {
			t.Errorf("unexpected English output:\n%s", en)
		}
	})

	t.Run("notes only omits start hint; zero ReadAt omits timestamp; non-OK omits section", func(t *testing.T) {
		st := readmodel.Status{
			Mode: readmodel.StatusRepo,
			Reviews: &readmodel.StatusReviews{
				State:     readmodel.ReviewsOK,
				MineNotes: []readmodel.RepoNote{{Repo: "api", Text: "fork note"}},
			},
		}
		got := statusTextInLang(t, i18n.Ja, st)
		if !strings.Contains(got, "自分の PR (まだ yugao にない)\n") || strings.Contains(got, "自分の PR (まだ yugao にない) (") {
			t.Errorf("zero ReadAt header unexpected:\n%s", got)
		}
		if strings.Contains(got, "始めるには") || strings.Contains(got, "api") {
			t.Errorf("notes-only in repo mode leaked hint or repo:\n%s", got)
		}

		wait := readmodel.ReviewsNotRead(readmodel.ReviewsWait, "読んだばかりです", 5*time.Second)
		wait.Mine = []readmodel.MinePR{{Repo: "api", Number: 1, Title: "x", Head: "h", Base: "main"}}
		gotWait := statusTextInLang(t, i18n.Ja, readmodel.Status{Mode: readmodel.StatusFolder, Reviews: &wait})
		if strings.Contains(gotWait, "自分の PR") {
			t.Errorf("non-OK reviews printed Mine section:\n%s", gotWait)
		}
	})
}

type mineTestRepos struct{ repos []app.RegisteredRepo }

func (r mineTestRepos) Load(context.Context) (app.Registration, error) {
	return app.Registration{Repos: r.repos}, nil
}

type mineTestPeeker struct {
	repos map[string]readmodel.CrossRepo
}

func (p mineTestPeeker) Peek(_ context.Context, name string) (readmodel.CrossRepo, error) {
	return p.repos[name], nil
}

type mineTestClock struct{ now time.Time }

func (c mineTestClock) Now() time.Time { return c.now }

func TestAttackStatusCLIMineJSONAndFilters(t *testing.T) {
	now := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	run := func(args ...string) (readmodel.Status, int) {
		t.Helper()
		cmd := StatusCommand(func(_ context.Context, _ app.StatusAsk) (*app.Status, error) {
			folders := mineTestRepos{repos: []app.RegisteredRepo{{Name: "api", GitHub: "octo/api"}}}
			peeker := mineTestPeeker{repos: map[string]readmodel.CrossRepo{
				"api": {Name: "api", Status: readmodel.CrossOK, GitHub: "octo/api"},
			}}
			rev := app.ReviewsReaderFunc(func(context.Context) (readmodel.Others, error) {
				return readmodel.Others{
					ReadAt: now,
					Viewer: "me",
					Mine: []readmodel.MinePR{
						{Repo: "api", Number: 98, Title: "My PR", Head: "add-cache", Base: "main", UpdatedAt: now},
					},
					MineFork: map[string]int{"api": 1},
					PRs: []readmodel.OtherPR{
						{Repo: "api", Number: 7, Title: "Alice PR", Author: "alice", Ask: "direct", UpdatedAt: now},
					},
				}, nil
			})
			pl := app.PlannedReaderFunc(func(context.Context) readmodel.StatusPlanned {
				return readmodel.StatusPlannedOf([]readmodel.PlannedRepo{{
					Name: "api",
					Rows: []readmodel.PlannedRow{{Branch: "add-cache", Worktree: ".worktrees/add-cache"}},
				}})
			})
			return app.NewStatus(readmodel.StatusFolder, folders, peeker, mineTestClock{now: now}).
				WithReviews(rev).WithPlanned(pl), nil
		})
		cmd.SilenceUsage = true
		cmd.SetArgs(append(args, "--json"))
		var out, errBuf bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errBuf)
		err := cmd.Execute()
		if err != nil {
			return readmodel.Status{}, ExitCode(err)
		}
		var st readmodel.Status
		if err := json.Unmarshal(out.Bytes(), &st); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out.String())
		}
		return st, 0
	}

	stMe, code := run("--reviews", "--planned", "--author", "@me")
	if code != 0 || stMe.Reviews == nil || len(stMe.Reviews.Mine) != 1 ||
		stMe.Reviews.Mine[0].Worktree != ".worktrees/add-cache" ||
		stMe.Reviews.Counts.Mine != 1 || len(stMe.Reviews.MineNotes) != 1 ||
		len(stMe.Reviews.PRs) != 0 || len(stMe.Planned.Rows) != 0 ||
		stMe.Filter == nil || stMe.Filter.Before == nil || stMe.Filter.Before.Mine != 1 || stMe.Filter.Before.Direct != 1 {
		t.Fatalf("@me status = %+v, code=%d", stMe, code)
	}

	stAlice, code := run("--reviews", "--planned", "--author", "alice")
	if code != 0 || stAlice.Reviews == nil || len(stAlice.Reviews.Mine) != 0 ||
		len(stAlice.Reviews.MineNotes) != 0 || stAlice.Reviews.Counts.Mine != 0 ||
		len(stAlice.Reviews.PRs) != 1 || stAlice.Filter.Before.Mine != 1 {
		t.Fatalf("alice status = %+v, code=%d", stAlice, code)
	}
}
