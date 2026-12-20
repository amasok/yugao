package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// --reviews and --planned are passed to the opener (which makes their readers only then).
func TestStatusReviewsFlagReachesOpener(t *testing.T) {
	stop := errors.New("stop")
	for _, tc := range []struct {
		args []string
		want app.StatusAsk
	}{
		{nil, app.StatusAsk{}},
		{[]string{"--json"}, app.StatusAsk{}},
		{[]string{"--reviews"}, app.StatusAsk{Reviews: true}},
		{[]string{"--json", "--reviews"}, app.StatusAsk{Reviews: true}},
		{[]string{"--planned"}, app.StatusAsk{Planned: true}},
		{[]string{"--json", "--planned", "--reviews"}, app.StatusAsk{Reviews: true, Planned: true}},
	} {
		got := app.StatusAsk{Reviews: !tc.want.Reviews}
		cmd := StatusCommand(func(_ context.Context, ask app.StatusAsk) (*app.Status, error) {
			got = ask
			return nil, stop
		})
		cmd.SetArgs(tc.args)
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		if err := cmd.Execute(); !errors.Is(err, stop) {
			t.Fatalf("%v: %v", tc.args, err)
		}
		if got != tc.want {
			t.Errorf("%v: ask = %+v", tc.args, got)
		}
	}
}

// The planned branches' lines (openspec/changes/cross-planned design.md 5 章).
func TestWritePlanned(t *testing.T) {
	var b bytes.Buffer
	writePlanned(&b, i18n.Ja, readmodel.StatusPlanned{State: readmodel.PlannedOK,
		Rows: []readmodel.PlannedRow{{Repo: "api", Branch: "add-cache", Worktree: ".worktrees/add-cache"},
			{Repo: "web", Branch: "feat/search", Worktree: ".worktrees/search"}},
		More:  2,
		Notes: []readmodel.PlannedNote{{Repo: "web", Excluded: 1, NoBranch: 1}, {Repo: "infra", Text: "読めません: 時間切れ"}}})
	want := "\nPR 予定 (worktree・yugao の変更なし)\n" +
		"  api    add-cache    .worktrees/add-cache\n" +
		"  web    feat/search  .worktrees/search\n" +
		"  ほか 2 件\n" +
		"  web    対象外 1・ブランチなし 1\n" +
		"  infra  読めません: 時間切れ\n"
	if b.String() != want {
		t.Errorf("got\n%q\nwant\n%q", b.String(), want)
	}
	b.Reset()
	writePlanned(&b, i18n.Ja, readmodel.PlannedNotRead("横断の画面の p で PR 予定の場所を設定したリポジトリだけ読めます"))
	if got := b.String(); got != "\nPR 予定: 横断の画面の p で PR 予定の場所を設定したリポジトリだけ読めます\n" {
		t.Errorf("unavailable: %q", got)
	}
	b.Reset()
	writePlanned(&b, i18n.Ja, readmodel.StatusPlanned{State: readmodel.PlannedOK})
	if !strings.Contains(b.String(), "PR 予定のブランチはありません") {
		t.Errorf("none: %q", b.String())
	}
}

// The reviews' lines (openspec/changes/archive/2026-12-08-status-reviews design.md 5 章).
func TestWriteReviews(t *testing.T) {
	at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.Local)
	r := readmodel.StatusReviews{State: readmodel.ReviewsOK, ReadAt: at, External: true, ViewerTeamsKnown: true,
		PRs: []readmodel.ReviewPR{
			{OtherPR: readmodel.OtherPR{Repo: "api", Number: 52, Title: "Add rate limiter", Author: "alice", Ask: "direct", TeamsKnown: true},
				ReviewingChange: "c-8f2a", Answered: 2},
			{OtherPR: readmodel.OtherPR{Repo: "web", Number: 31, Title: "Fix login", Author: "bob", Ask: "team", Teams: []termsafe.Text{"acme/frontend"}, ViewerTeams: []termsafe.Text{"acme/frontend"}, TeamsKnown: true}},
			{OtherPR: readmodel.OtherPR{Repo: "infra", Number: 7, Title: "Bump tf", Author: "carol", Ask: "none", TeamUnsure: true, TeamsKnown: true}},
		},
		TeamNote: "チームへの依頼を確かめられませんでした",
		Notes:    []readmodel.RepoNote{{Repo: "docs", Text: "PR を読めません"}},
	}
	var b bytes.Buffer
	writeReviews(&b, i18n.Ja, r, true)
	got := b.String()
	want := `
レビューを頼まれた PR (10:00 に読みました)
あなたに依頼
  api    #52  Add rate limiter  @alice  ▸ レビュー中・返事あり 2
チームに依頼
  acme/frontend
    web    #31  Fix login         @bob
指定なし・見るだけ
  infra  #7   Bump tf           @carol  チーム?
  docs   PR を読めません
チームへの依頼を確かめられませんでした
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	// In a repository, no repository column.
	b.Reset()
	writeReviews(&b, i18n.Ja, r, false)
	if strings.Contains(b.String(), "api") || !strings.Contains(b.String(), "  #52  Add rate limiter") ||
		!strings.Contains(b.String(), "\n  PR を読めません\n") {
		t.Errorf("repo:\n%s", b.String())
	}

	// Empty sections say なし; what was not shown is counted.
	b.Reset()
	writeReviews(&b, i18n.Ja, readmodel.StatusReviews{State: readmodel.ReviewsOK, ReadAt: at, More: 3, TeamMore: 4}, true)
	if got := b.String(); strings.Count(got, "  なし\n") != 3 || !strings.Contains(got, "ほか 3 件") || !strings.Contains(got, "ほか 4 件") {
		t.Errorf("empty:\n%s", got)
	}
}

// The columns line up on a terminal: a wide (CJK) character takes two columns, and a
// title longer than maxTitlePad is written whole without widening the others.
func TestWriteReviewsDisplayWidth(t *testing.T) {
	at := time.Date(2026, 12, 8, 10, 0, 0, 0, time.Local)
	r := readmodel.StatusReviews{State: readmodel.ReviewsOK, ReadAt: at, PRs: []readmodel.ReviewPR{
		{OtherPR: readmodel.OtherPR{Repo: "日本", Number: 1, Title: "見て", Author: "a", Ask: "direct"}},
		{OtherPR: readmodel.OtherPR{Repo: "abcd", Number: 2, Title: "abcd", Author: "b", Ask: "direct"}},
	}}
	var b bytes.Buffer
	writeReviews(&b, i18n.Ja, r, true)
	for _, want := range []string{"\n  日本  #1  見て  @a\n", "\n  abcd  #2  abcd  @b\n"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("%q not in:\n%s", want, b.String())
		}
	}
	// A note's repository widens the repository column too.
	b.Reset()
	withNote := r
	withNote.Notes = []readmodel.RepoNote{{Repo: "ドキュメント", Text: "PR を読めません"}}
	writeReviews(&b, i18n.Ja, withNote, true)
	for _, want := range []string{"\n  日本          #1  見て  @a\n", "\n  ドキュメント  PR を読めません\n"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("%q not in:\n%s", want, b.String())
		}
	}
	long := strings.Repeat("長", 40)
	r.PRs = append(r.PRs, readmodel.ReviewPR{OtherPR: readmodel.OtherPR{Repo: "x", Number: 3, Title: termsafe.Text(long), Author: "c", Ask: "none"}})
	b.Reset()
	writeReviews(&b, i18n.Ja, r, true)
	pad := strings.Repeat(" ", maxTitlePad-4)
	for _, want := range []string{"\n  abcd  #2  abcd" + pad + "  @b\n", "  " + long + "  @c\n"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("%q not in:\n%s", want, b.String())
		}
	}
}

// Not read: one line, with when to read again for wait.
func TestWriteReviewsNotRead(t *testing.T) {
	for _, tc := range []struct {
		r    readmodel.StatusReviews
		want string
	}{
		{readmodel.ReviewsNotRead(readmodel.ReviewsWait, "読んだばかりです", 42*time.Second), "\nレビューを頼まれた PR: 読んだばかりです (42 秒後に読めます)\n"},
		{readmodel.ReviewsNotRead(readmodel.ReviewsUnavailable, "gh auth login で GitHub にログインしてください", 0), "\nレビューを頼まれた PR: gh auth login で GitHub にログインしてください\n"},
		{readmodel.ReviewsNotRead(readmodel.ReviewsFailed, "時間切れ", 0), "\nレビューを頼まれた PR: 時間切れ\n"},
	} {
		var b bytes.Buffer
		writeReviews(&b, i18n.Ja, tc.r, true)
		if b.String() != tc.want {
			t.Errorf("got %q, want %q", b.String(), tc.want)
		}
	}
}

// With no changes, the reviews are still written (after 変更はありません).
func TestWriteStatusNoChangesWithReviews(t *testing.T) {
	r := readmodel.ReviewsNotRead(readmodel.ReviewsUnavailable, "登録がありません", 0)
	cmd := StatusCommand(nil)
	var b bytes.Buffer
	cmd.SetOut(&b)
	writeStatus(cmd, readmodel.Status{Mode: readmodel.StatusRepo, Reviews: &r})
	if got := b.String(); !strings.Contains(got, "変更はありません") || !strings.Contains(got, "レビューを頼まれた PR: 登録がありません") {
		t.Errorf("got:\n%s", got)
	}
}

func TestWriteReviewsTeamSubheadings(t *testing.T) {
	at := time.Date(2026, 12, 10, 10, 0, 0, 0, time.Local)
	r := readmodel.StatusReviews{
		State:            readmodel.ReviewsOK,
		ReadAt:           at,
		External:         true,
		ViewerTeamsKnown: false,
		PRs: []readmodel.ReviewPR{
			{OtherPR: readmodel.OtherPR{Repo: "web", Number: 12, Title: "Dark mode", Author: "carol", Ask: "team",
				Teams: []termsafe.Text{"acme/frontend", "acme/backend", "acme/ops"}, ViewerTeams: []termsafe.Text{"acme/frontend", "acme/backend"}, TeamsKnown: true}},
			{OtherPR: readmodel.OtherPR{Repo: "api", Number: 77, Title: "Pool size", Author: "bob", Ask: "team",
				Teams: []termsafe.Text{"acme/backend"}, ViewerTeams: []termsafe.Text{"acme/backend"}, TeamsKnown: true}},
			{OtherPR: readmodel.OtherPR{Repo: "infra", Number: 5, Title: "Bump tf", Author: "dave", Ask: "team",
				Teams: []termsafe.Text{"acme/other"}, ViewerTeams: nil, TeamsKnown: true}},
			{OtherPR: readmodel.OtherPR{Repo: "sec", Number: 9, Title: "SSO PR", Author: "eve", Ask: "team",
				Teams: []termsafe.Text{"beta/core", "beta/sec"}, TeamsKnown: false}},
		},
	}
	var b bytes.Buffer
	writeReviews(&b, i18n.Ja, r, true)
	got := b.String()
	want := `
レビューを頼まれた PR (10:00 に読みました)
あなたに依頼
  なし
チームに依頼 (入っているチームを確かめられないので、依頼されたチームをすべて出しています)
  acme/backend
    web    #12  Dark mode  @carol  +frontend
    api    #77  Pool size  @bob
  acme/frontend
    web    #12  Dark mode  @carol  +backend
  beta/core
    sec    #9   SSO PR     @eve  +sec
  beta/sec
    sec    #9   SSO PR     @eve  +core
  どのチームか分かりません
    infra  #5   Bump tf    @dave
指定なし・見るだけ
  なし
`
	if got != want {
		t.Errorf("ja:\n%s\nwant:\n%s", got, want)
	}

	b.Reset()
	writeReviews(&b, i18n.En, r, true)
	en := b.String()
	if !strings.Contains(en, "cannot confirm your teams, so showing all requested teams") ||
		!strings.Contains(en, "  team unknown\n    infra") {
		t.Errorf("en:\n%s", en)
	}
}

func TestWriteStatusMinePRs(t *testing.T) {
	at := time.Date(2026, 12, 10, 10, 0, 0, 0, time.Local)
	r := readmodel.ReviewsOf(readmodel.Others{
		ReadAt:   at,
		MineFork: map[string]int{"api": 1},
		Mine: []readmodel.MinePR{
			{Repo: "api", Number: 98, Title: "Docs\x1b[2J\u202e", Head: "docs-98", Base: "main", Draft: true, Worktree: ".worktrees/docs-98"},
		},
	}, []readmodel.CrossRepo{{Name: "api", Status: readmodel.CrossOK}})
	cmd := StatusCommand(nil)
	var b bytes.Buffer
	cmd.SetOut(&b)
	SetLang(cmd, i18n.Ja)
	writeStatus(cmd, readmodel.Status{Mode: readmodel.StatusFolder, Reviews: &r})
	got := b.String()
	for _, want := range []string{
		"自分の PR (まだ yugao にない) (10:00 に読みました)",
		"#98  Docs[2J⟨U+202E⟩  docs-98 → main  下書き  .worktrees/docs-98",
		"fork からの PR 1 件は出していません",
		"始めるには TUI で enter (または N)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.ContainsAny(got, "\x1b\u202e") {
		t.Errorf("control/bidi in:\n%s", got)
	}

	b.Reset()
	SetLang(cmd, i18n.En)
	writeStatus(cmd, readmodel.Status{Mode: readmodel.StatusRepo, Reviews: &r})
	en := b.String()
	for _, want := range []string{
		"Your PRs (not in yugao yet) (read at 10:00)",
		"  #98  Docs[2J⟨U+202E⟩  docs-98 → main  draft  .worktrees/docs-98",
		"to start one, press enter (or N) in the TUI",
	} {
		if !strings.Contains(en, want) {
			t.Errorf("en missing %q in:\n%s", want, en)
		}
	}

	// Empty Mine and MineNotes omits the section.
	b.Reset()
	SetLang(cmd, i18n.Ja)
	empty := readmodel.ReviewsOf(readmodel.Others{ReadAt: at}, nil)
	writeStatus(cmd, readmodel.Status{Mode: readmodel.StatusRepo, Reviews: &empty})
	if strings.Contains(b.String(), "自分の PR") {
		t.Errorf("unexpected mine section:\n%s", b.String())
	}
}

func TestWriteStatusMissingBareAndMoreRepos(t *testing.T) {
	at := time.Date(2026, 12, 9, 10, 0, 0, 0, time.FixedZone("JST", 9*3600))
	st := readmodel.Status{
		Mode: readmodel.StatusFolder,
		Repos: []readmodel.CrossRepo{
			{Key: "octo/gone", Name: "gone", Status: readmodel.CrossMissing},
			{Key: "/repo/bare", Name: "bare", Status: readmodel.CrossOK, Bare: true, Worktrees: 2},
			{Key: "/repo/badwt", Name: "badwt", Status: readmodel.CrossNoData, Reason: "データなし", Bare: true, Worktrees: -1, WorktreeNote: "bad\x1b[2J\u202e\nline"},
		},
		Reviews: &readmodel.StatusReviews{
			State:     readmodel.ReviewsOK,
			ReadAt:    at,
			Mine:      []readmodel.MinePR{},
			MineNotes: []readmodel.RepoNote{},
			PRs:       []readmodel.ReviewPR{},
			Notes:     []readmodel.RepoNote{},
			MoreRepos: 3,
		},
	}

	var b bytes.Buffer
	cmd := StatusCommand(nil)
	cmd.SetOut(&b)
	SetLang(cmd, i18n.Ja)
	writeStatus(cmd, st)
	ja := b.String()
	for _, want := range []string{
		"gone  手元にありません",
		"bare  bare  変更はありません",
		"badwt  bare  データなし",
		"ほか 3 リポジトリ (1 回で 100 リポジトリ・GitHub の問い合わせ 30 回まで)",
	} {
		if !strings.Contains(ja, want) {
			t.Errorf("ja missing %q in:\n%s", want, ja)
		}
	}
	if strings.ContainsAny(ja, "\x1b\u202e") {
		t.Errorf("control/bidi leaked in ja:\n%s", ja)
	}

	b.Reset()
	SetLang(cmd, i18n.En)
	writeStatus(cmd, st)
	en := b.String()
	for _, want := range []string{
		"gone  not found locally",
		"bare  bare  no changes",
		"badwt  bare  データなし",
		"3 more repositories (up to 100 repositories and 30 GitHub queries per read)",
	} {
		if !strings.Contains(en, want) {
			t.Errorf("en missing %q in:\n%s", want, en)
		}
	}
}

func TestStatusCommandAmbiguousRepoExitsTwo(t *testing.T) {
	st := app.NewStatus(readmodel.StatusFolder, ambiguousRegs{}, nil, app.SystemClock{})
	cmd := StatusCommand(func(context.Context, app.StatusAsk) (*app.Status, error) {
		return st, nil
	})
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs([]string{"--repo", "dup"})
	err := cmd.Execute()
	if got := ExitCode(err); got != ExitUsage {
		t.Fatalf("ExitCode(%v) = %d, want %d", err, got, ExitUsage)
	}
}

type ambiguousRegs struct{}

func (ambiguousRegs) Load(context.Context) (app.Registration, error) {
	return app.Registration{Repos: []app.RegisteredRepo{
		{Key: "/a/dup", Name: "dup", Path: "/a/dup"},
		{Key: "/b/dup", Name: "dup", Path: "/b/dup"},
	}}, nil
}
