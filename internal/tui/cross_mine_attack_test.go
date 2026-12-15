package tui

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
)

// Independent attack tests for the cross-repo view's 「自分の PR」 section and
// start-from-PR flow (openspec/changes/archive/2026-12-10-cross-organize design.md 4 章, design-read.md
// 6 & 8).

func assertSafe80x24(t *testing.T, label, raw string) {
	t.Helper()
	// Raw output must never carry dangerous terminal controls (OSC, clear screen, APC, BEL,
	// 8-bit CSI, raw CR, NUL, DEL).
	for _, bad := range []string{"\x1b]", "\x1b[2J", "\x1b_", "\x07", "\u009b", "\r", "\x00", "\x7f"} {
		if strings.Contains(raw, bad) {
			t.Errorf("%s: raw screen contains %q:\n%q", label, bad, raw)
		}
	}
	stripped := ansi.Strip(raw)
	if strings.Contains(stripped, "\x1b") {
		t.Errorf("%s: stripped screen contains ESC:\n%q", label, stripped)
	}
	for _, bad := range []string{"\u202e", "\u202a", "\u2066", "\u2069", "\u200f", "\u061c", "\u200b", "\u00ad", "\ufeff", "\u2060", "\U000e0041", "\u2028", "\u2029"} {
		if strings.Contains(stripped, bad) {
			t.Errorf("%s: stripped screen leaked invisible/bidi %q:\n%q", label, bad, stripped)
		}
	}
	lines := strings.Split(stripped, "\n")
	if len(lines) != 24 {
		t.Errorf("%s: got %d lines, want 24:\n%s", label, len(lines), stripped)
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w > 80 {
			t.Errorf("%s: line %d width %d > 80: %q", label, i+1, w, l)
		}
	}
}

// GitHub-sourced PR title, head, base, repo name, worktree, notes, and error messages with
// control characters, ANSI escapes, zero-width, bidi, and extreme length are sanitized
// with termsafe and stay within 80x24 in both Japanese and English.
func TestCrossMineAttackUntrustedInputsSanitizedAnd80x24(t *testing.T) {
	nasty := "x\x1b]52;c;aGk=\x07\x1b[2J\x1b_Ga=1\x1b\\\x00\x7f\u009b\r\n\t\u202e\u202a\u2066\u2069\u200f\u061c\u200b\u00ad\ufeff\u2060\U000e0041\u2028\u2029" + strings.Repeat("あ", 280)
	longName := strings.Repeat("r", 90)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		i18n.SetDefaultForTests(t, lang)
		for _, create := range []bool{false, true} {
			c := newCrossAll(context.Background(), CrossOptions{
				Lang:        lang,
				Now:         func() time.Time { return now },
				Poll:        -1,
				Auto:        -1,
				PlannedPoll: -1,
			})

			c.width, c.height = 80, 24
			c.regOK = true
			c.reg.Repos = []app.RegisteredRepo{
				{Name: longName, GitHub: "octo/" + longName},
				{Name: "api", GitHub: "octo/api"},
			}
			st := readmodel.CrossOK
			if create {
				st = readmodel.CrossNoData
			}
			c.repos[longName] = readmodel.CrossRepo{Name: longName, GitHub: "octo/" + longName, Status: st, ReadAt: now}
			c.repos["api"] = readmodel.CrossRepo{Name: "api", GitHub: "octo/api", Status: readmodel.CrossOK, ReadAt: now}
			c.others = &readmodel.Others{
				ReadAt: now.Add(-2 * time.Minute),
				Viewer: "me",
				Mine: []readmodel.MinePR{
					{
						Repo:      longName,
						Number:    98,
						Title:     termsafe.Text(nasty),
						Head:      termsafe.Text("head-" + nasty),
						Base:      termsafe.Text("base-" + nasty),
						Draft:     true,
						UpdatedAt: now.Add(-time.Hour),
						Worktree:  termsafe.Text(".worktrees/" + nasty),
					},
					{
						Repo:      "api",
						Number:    99,
						Title:     termsafe.Text(nasty),
						Head:      termsafe.Text("h2-" + nasty),
						Base:      termsafe.Text("b2-" + nasty),
						UpdatedAt: now.Add(-2 * time.Hour),
					},
				},
				MineNote: "partial " + nasty,
				MineFork: map[string]int{"api": 3},
			}
			c.clamp()

			// 1. Cross-repo list view.
			assertSafe80x24(t, lang.String()+"-cross-list", c.View().Content)

			// 2. With repo, author, and 100-rune text filters showing long/nasty values.
			moveTo(t, c, "n\x00"+longName+"\x0098")
			crossPress(c, "u")
			moveTo(t, c, "n\x00"+longName+"\x0098")
			crossPress(c, "r")
			typeFilter(c, "head"+strings.Repeat("x", 96))
			assertSafe80x24(t, lang.String()+"-cross-filtered-long", c.View().Content)
			crossPress(c, "esc")
			moveTo(t, c, "n\x00"+longName+"\x0098")
			crossPress(c, "r")
			typeFilter(c, "head")
			assertSafe80x24(t, lang.String()+"-cross-filtered", c.View().Content)
			crossPress(c, "esc")

			// 3. Confirmation screen (both with existing store and create=true).
			moveTo(t, c, "n\x00"+longName+"\x0098")
			crossPress(c, "enter")
			if c.mineAsk == nil {
				t.Fatalf("mineAsk did not open (create=%v)", create)
			}
			assertSafe80x24(t, lang.String()+"-mine-ask", c.View().Content)
			crossPress(c, "n")

			// 4. Error bar on CrossModel (enteredMsg failing with nasty MineError / error).
			_, _ = c.Update(enteredMsg{
				gen: c.gen,
				err: errors.New((&app.MineStartError{Reason: app.MineNoBranch, Number: 98, Head: nasty}).Localize(lang)),
			})
			assertSafe80x24(t, lang.String()+"-cross-err", c.View().Content)
			// 5b. Direct checks on mineLine and renderMineAsk with a MinePR as readmodel.MinePROf
			// makes it, not through UnlinkedMine's safeMinePR (#155 段 b: the TUI draws a Text as
			// it is, and a Text is made only by termsafe).
			rawPR := readmodel.MinePROf(longName, review.MinePR{
				Repo:      longName,
				Number:    98,
				Title:     nasty,
				Head:      "head-" + nasty,
				Base:      "base-" + nasty,
				Draft:     true,
				UpdatedAt: now.Add(-time.Hour),
			})
			rawPR.Worktree = termsafe.VisibleText(".worktrees/" + nasty)
			line := c.mineLine(rawPR, now, 14, 80)
			if strings.ContainsAny(ansi.Strip(line), "\x1b\x00\x07\x7f\r\n\t\u202e\u2066\u200f\u200b\u00ad\ufeff\U000e0041\u2028") || ansi.StringWidth(ansi.Strip(line)) > 80 {
				t.Errorf("%s direct mineLine unsafe or >80: %q", lang, line)
			}
			c.mineAsk = &mineAsk{repo: longName, pr: rawPR, expect: "octo/" + longName, create: create}
			assertSafe80x24(t, lang.String()+"-direct-mine-ask", c.View().Content)
			c.mineAsk = nil
			c.Close()
		}

		// 5. Error bar inside repository screen (Model.gotMineStarted at 80x24).
		m := New(context.Background(), Options{Lang: lang, Poll: -1, SyncPoll: -1, Now: func() time.Time { return now }})
		m.width, m.height = 80, 24
		m.boardOK = true
		for _, ms := range []*app.MineStartError{
			{Reason: app.MineNoBranch, Number: 98, Head: nasty},
			{Reason: app.MineOtherRepo, Number: 98, Repo: nasty},
		} {
			_, _ = m.Update(mineStartedMsg{number: 98, err: ms})
			assertSafe80x24(t, lang.String()+"-repo-err", m.View().Content)
			if !termsafe.Safe(m.status) {
				t.Errorf("%s repo status not termsafe: %q", lang, m.status)
			}
		}
	}
}

func attackMineExecSQL(t *testing.T, dbPath, query string, args ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func attackMineCountChanges(t *testing.T, dbPath string) int {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM changes`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Mismatched owner/name (.git/config remote swap vs repo_meta, fake GitHub response),
// fork PRs, other users' PRs, closed/merged PRs, changed base, older stores, and
// CheckStart failures on storeless repos never call StartFromPR, never create changes or
// .git/yugao, and never write to GitHub.
func TestCrossMineAttackRefusalsNeverStartOrWriteGitHub(t *testing.T) {
	t.Parallel()
	t.Run("swapped git remote uses repo_meta and never queries wrong repo", func(t *testing.T) {
		e := newMineEnv(t, "repo", "octo", "hello", true)
		e.repo.Feature("feat/y", "b.go", "b\n")
		e.register(t, "repo", "octo/hello")
		e.others.Repo("octo", "hello", fakegithub.OtherPR{
			Number: 2, Title: "PR 2", Head: "feat/y", Base: "main", Author: "me", UpdatedAt: time.Now().UTC(),
		})
		pr := e.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "PR 2"})
		e.pulls.EditReview(pr.Number, func(d *fakegithub.ReviewData) { d.HeadOID = e.repo.OID("feat/y") })

		// Tamper .git/config remote after store has repo_meta ("octo/hello").
		e.repo.Git("remote", "set-url", "origin", "https://github.com/attacker/evil.git")

		c := newCrossAll(context.Background(), e.mineOptions())
		t.Cleanup(c.Close)
		pump(c, c.loadReg(), 5*time.Second)
		pump(c, c.readOthers(true), 5*time.Second)
		before := len(e.fake.Queries())
		moveTo(t, c, "n\x00"+e.repo.Dir+"\x002")
		crossPress(c, "enter", "y")
		if c.inner == nil || c.inner.changeID == "" {
			t.Fatalf("expected repo_meta to win over swapped .git/config:\n%s", crossScreen(c))
		}
		for _, q := range e.fake.Queries()[before:] {
			if q.Operation == "FindPullRequests" && (q.Variables["o"] != "octo" || q.Variables["n"] != "hello") {
				t.Errorf("queried wrong repo %+v", q.Variables)
			}
		}
		noGitHubMutations(t, e.fake)
	})

	t.Run("repo_meta deleted and git remote swapped refuses before GitHub", func(t *testing.T) {
		e := newMineEnv(t, "repo", "octo", "hello", true)
		e.repo.Feature("feat/y", "b.go", "b\n")
		e.register(t, "repo", "octo/hello")
		e.others.Repo("octo", "hello", fakegithub.OtherPR{
			Number: 2, Title: "PR 2", Head: "feat/y", Base: "main", Author: "me", UpdatedAt: time.Now().UTC(),
		})
		e.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "PR 2"})
		db := filepath.Join(e.repo.Dir, ".git", "yugao", "yugao.db")
		attackMineExecSQL(t, db, `DELETE FROM repo_meta`)
		e.repo.Git("remote", "set-url", "origin", "https://github.com/attacker/evil.git")

		c := newCrossAll(context.Background(), e.mineOptions())
		t.Cleanup(c.Close)
		pump(c, c.loadReg(), 5*time.Second)
		pump(c, c.readOthers(true), 5*time.Second)
		before := len(e.fake.Queries())
		moveTo(t, c, "n\x00"+e.repo.Dir+"\x002")
		crossPress(c, "enter", "y")
		if !strings.Contains(crossScreen(c), "登録の octo/hello と違うので始めません") {
			t.Errorf("unexpected screen:\n%s", crossScreen(c))
		}
		if countFindPullRequests(e.fake, before) != 0 {
			t.Error("FindPullRequests was called despite mismatched remote")
		}
		if got := attackMineCountChanges(t, db); got != 1 {
			t.Errorf("changes count = %d, want 1", got)
		}
		noGitHubMutations(t, e.fake)
	})

	t.Run("repo_meta rewritten refuses before GitHub", func(t *testing.T) {
		e := newMineEnv(t, "repo", "octo", "hello", true)
		e.repo.Feature("feat/y", "b.go", "b\n")
		e.register(t, "repo", "octo/hello")
		e.others.Repo("octo", "hello", fakegithub.OtherPR{
			Number: 2, Title: "PR 2", Head: "feat/y", Base: "main", Author: "me", UpdatedAt: time.Now().UTC(),
		})
		e.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "PR 2"})
		db := filepath.Join(e.repo.Dir, ".git", "yugao", "yugao.db")
		attackMineExecSQL(t, db, `UPDATE repo_meta SET owner = 'attacker', name = 'evil'`)

		c := newCrossAll(context.Background(), e.mineOptions())
		t.Cleanup(c.Close)
		pump(c, c.loadReg(), 5*time.Second)
		pump(c, c.readOthers(true), 5*time.Second)
		before := len(e.fake.Queries())
		moveTo(t, c, "n\x00"+e.repo.Dir+"\x002")
		crossPress(c, "enter", "y")
		if !strings.Contains(crossScreen(c), "登録の octo/hello と違うので始めません") {
			t.Errorf("unexpected screen:\n%s", crossScreen(c))
		}
		if countFindPullRequests(e.fake, before) != 0 {
			t.Error("FindPullRequests was called despite tampered repo_meta")
		}
		if got := attackMineCountChanges(t, db); got != 1 {
			t.Errorf("changes count = %d, want 1", got)
		}
		noGitHubMutations(t, e.fake)
	})

	t.Run("fork PR in FindPullRequests response", func(t *testing.T) {
		e := newMineEnv(t, "repo", "octo", "hello", true)
		e.repo.Feature("feat/y", "b.go", "b\n")
		e.register(t, "repo", "octo/hello")
		e.others.Repo("octo", "hello", fakegithub.OtherPR{
			Number: 2, Title: "Fork PR", Head: "feat/y", Base: "main", Author: "me", UpdatedAt: time.Now().UTC(),
		})
		e.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "Fork PR", Cross: true})

		c := newCrossAll(context.Background(), e.mineOptions())
		t.Cleanup(c.Close)
		pump(c, c.loadReg(), 5*time.Second)
		pump(c, c.readOthers(true), 5*time.Second)
		moveTo(t, c, "n\x00"+e.repo.Dir+"\x002")
		crossPress(c, "enter", "y")
		if !strings.Contains(crossScreen(c), "PR #2 は開いていません") {
			t.Errorf("screen:\n%s", crossScreen(c))
		}
		if got := attackMineCountChanges(t, filepath.Join(e.repo.Dir, ".git", "yugao", "yugao.db")); got != 1 {
			t.Errorf("changes count = %d, want 1", got)
		}
		noGitHubMutations(t, e.fake)
	})

	t.Run("other person's PR in FindPullRequests response", func(t *testing.T) {
		e := newMineEnv(t, "repo", "octo", "hello", true)
		e.repo.Feature("feat/y", "b.go", "b\n")
		e.register(t, "repo", "octo/hello")
		e.others.Repo("octo", "hello", fakegithub.OtherPR{
			Number: 2, Title: "Stolen PR", Head: "feat/y", Base: "main", Author: "me", UpdatedAt: time.Now().UTC(),
		})
		e.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "Stolen PR", AuthorID: "U_alice", AuthorLogin: "alice"})

		c := newCrossAll(context.Background(), e.mineOptions())
		t.Cleanup(c.Close)
		pump(c, c.loadReg(), 5*time.Second)
		pump(c, c.readOthers(true), 5*time.Second)
		moveTo(t, c, "n\x00"+e.repo.Dir+"\x002")
		crossPress(c, "enter", "y")
		if !strings.Contains(crossScreen(c), "PR #2 が変わりました。N で選び直してください") {
			t.Errorf("screen:\n%s", crossScreen(c))
		}
		if got := attackMineCountChanges(t, filepath.Join(e.repo.Dir, ".git", "yugao", "yugao.db")); got != 1 {
			t.Errorf("changes count = %d, want 1", got)
		}
		noGitHubMutations(t, e.fake)
	})

	t.Run("merged after confirmation", func(t *testing.T) {
		e := newMineEnv(t, "repo", "octo", "hello", true)
		e.repo.Feature("feat/y", "b.go", "b\n")
		e.register(t, "repo", "octo/hello")
		e.others.Repo("octo", "hello", fakegithub.OtherPR{
			Number: 2, Title: "PR 2", Head: "feat/y", Base: "main", Author: "me", UpdatedAt: time.Now().UTC(),
		})
		e.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "PR 2"})

		c := newCrossAll(context.Background(), e.mineOptions())
		t.Cleanup(c.Close)
		pump(c, c.loadReg(), 5*time.Second)
		pump(c, c.readOthers(true), 5*time.Second)
		moveTo(t, c, "n\x00"+e.repo.Dir+"\x002")
		crossPress(c, "enter")
		e.pulls.SetState(2, "MERGED")
		crossPress(c, "y")
		if !strings.Contains(crossScreen(c), "PR #2 は開いていません") {
			t.Errorf("merged screen:\n%s", crossScreen(c))
		}
		if got := attackMineCountChanges(t, filepath.Join(e.repo.Dir, ".git", "yugao", "yugao.db")); got != 1 {
			t.Errorf("changes count = %d, want 1", got)
		}
		noGitHubMutations(t, e.fake)
	})

	t.Run("base changed after confirmation", func(t *testing.T) {
		e := newMineEnv(t, "repo", "octo", "hello", true)
		e.repo.Feature("feat/y", "b.go", "b\n")
		e.repo.Git("checkout", "-q", "-b", "develop", "main")
		e.repo.Git("checkout", "-q", "main")
		e.register(t, "repo", "octo/hello")
		e.others.Repo("octo", "hello", fakegithub.OtherPR{
			Number: 2, Title: "PR 2", Head: "feat/y", Base: "main", Author: "me", UpdatedAt: time.Now().UTC(),
		})
		e.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "PR 2"})

		c := newCrossAll(context.Background(), e.mineOptions())
		t.Cleanup(c.Close)
		pump(c, c.loadReg(), 5*time.Second)
		pump(c, c.readOthers(true), 5*time.Second)
		moveTo(t, c, "n\x00"+e.repo.Dir+"\x002")
		crossPress(c, "enter")
		// PR #2's base changed on GitHub (no longer matches feat/y -> main).
		e.fake.Answer("FindPullRequests", `{"viewer":{"id":"U_me","login":"me"},"repository":{"id":"R_1","pullRequests":{"pageInfo":{"hasPreviousPage":false},"nodes":[{"id":"PR_2","number":2,"url":"https://github.com/octo/hello/pull/2","state":"OPEN","title":"PR 2","body":"","createdAt":"2026-12-01T00:00:00Z","baseRefName":"develop","headRefName":"feat/y","isCrossRepository":false,"author":{"id":"U_me","login":"me"}}]}}}`)
		crossPress(c, "y")
		if c.inner == nil || !strings.Contains(crossScreen(c), "PR #2 は開いていません") {
			t.Errorf("retargeted base screen:\n%s", crossScreen(c))
		}
		if got := attackMineCountChanges(t, filepath.Join(e.repo.Dir, ".git", "yugao", "yugao.db")); got != 1 {
			t.Errorf("changes count = %d, want 1", got)
		}
		noGitHubMutations(t, e.fake)
	})

	t.Run("older store swapped in after confirmation does not migrate or query GitHub", func(t *testing.T) {
		e := newMineEnv(t, "repo", "octo", "hello", true)
		e.repo.Feature("feat/y", "b.go", "b\n")
		e.register(t, "repo", "octo/hello")
		e.others.Repo("octo", "hello", fakegithub.OtherPR{
			Number: 2, Title: "PR 2", Head: "feat/y", Base: "main", Author: "me", UpdatedAt: time.Now().UTC(),
		})
		e.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "PR 2"})

		c := newCrossAll(context.Background(), e.mineOptions())
		t.Cleanup(c.Close)
		pump(c, c.loadReg(), 5*time.Second)
		pump(c, c.readOthers(true), 5*time.Second)
		moveTo(t, c, "n\x00"+e.repo.Dir+"\x002")
		crossPress(c, "enter")

		db := filepath.Join(e.repo.Dir, ".git", "yugao", "yugao.db")
		older := wire.StoreVersion() - 1
		attackMineExecSQL(t, db, "PRAGMA user_version = "+itoa(older))

		before := len(e.fake.Queries())
		crossPress(c, "y")
		if c.inner != nil || !strings.Contains(crossScreen(c), "古い yugao のデータ") {
			t.Errorf("older store entered or wrong message:\n%s", crossScreen(c))
		}
		if countFindPullRequests(e.fake, before) != 0 {
			t.Error("FindPullRequests called on older store")
		}
		d, err := sql.Open("sqlite", "file:"+db+"?mode=ro")
		if err != nil {
			t.Fatal(err)
		}
		var v int
		if err := d.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
			t.Fatal(err)
		}
		d.Close()
		if v != older {
			t.Errorf("user_version migrated to %d, want %d", v, older)
		}
		noGitHubMutations(t, e.fake)
	})

	t.Run("create CheckStart failure on non-default base creates no .git/yugao", func(t *testing.T) {
		e := newMineEnv(t, "web", "octo", "web", false)
		e.repo.Feature("feat/only-main", "a.go", "a\n")
		e.repo.Git("checkout", "-q", "main")
		e.repo.Git("checkout", "-q", "-b", "develop", "feat/only-main")
		e.repo.Write("dev.go", "dev\n")
		e.repo.Commit("develop ahead of feat/only-main")
		e.repo.Git("checkout", "-q", "main")
		e.register(t, "web", "octo/web")
		e.others.Repo("octo", "web",
			fakegithub.OtherPR{Number: 41, Title: "Missing base", Head: "feat/only-main", Base: "no-such-base", Author: "me", UpdatedAt: time.Now().UTC()},
			fakegithub.OtherPR{Number: 42, Title: "No commits over develop", Head: "feat/only-main", Base: "develop", Author: "me", UpdatedAt: time.Now().UTC()},
		)
		e.pulls.Add(fakegithub.PR{Number: 41, Head: "feat/only-main", Base: "no-such-base", Title: "Missing base"})
		e.pulls.Add(fakegithub.PR{Number: 42, Head: "feat/only-main", Base: "develop", Title: "No commits over develop"})

		c := newCrossAll(context.Background(), e.mineOptions())
		t.Cleanup(c.Close)
		pump(c, c.loadReg(), 5*time.Second)
		pump(c, c.readOthers(true), 5*time.Second)
		before := len(e.fake.Queries())
		for _, key := range []string{"n\x00" + e.repo.Dir + "\x0041", "n\x00" + e.repo.Dir + "\x0042"} {
			moveTo(t, c, key)
			crossPress(c, "enter", "y")
			if c.inner != nil || !strings.Contains(crossScreen(c), "web で始められません") {
				t.Errorf("%s expected CheckStart refusal:\n%s", key, crossScreen(c))
			}
			if _, err := os.Lstat(filepath.Join(e.repo.Dir, ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s: .git/yugao created on CheckStart failure: %v", key, err)
			}
		}
		if countFindPullRequests(e.fake, before) != 0 {
			t.Error("FindPullRequests called when CheckStart failed")
		}
		noGitHubMutations(t, e.fake)
	})
}

// Spamming enter/y during cross-view sync, on the confirmation prompt, or inside the
// entered screen while startMine is in flight never triggers duplicate starts or writes.
func TestCrossMineAttackEnterSpamAndSyncingLock(t *testing.T) {
	t.Parallel()
	t.Run("spam enter/y while cross sync is running", func(t *testing.T) {
		e := newMineEnv(t, "repo", "octo", "hello", true)
		e.repo.Feature("feat/y", "b.go", "b\n")
		e.register(t, "repo", "octo/hello")
		e.others.Repo("octo", "hello", fakegithub.OtherPR{
			Number: 2, Title: "PR 2", Head: "feat/y", Base: "main", Author: "me", UpdatedAt: time.Now().UTC(),
		})
		pr := e.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "PR 2"})
		e.pulls.EditReview(pr.Number, func(d *fakegithub.ReviewData) { d.HeadOID = e.repo.OID("feat/y") })

		var openCalls atomic.Int32
		opt := e.mineOptions()
		origEnter := opt.Enter
		opt.Enter = func(ctx context.Context, name string, migrate bool, from int) (Options, func() error, error) {
			openCalls.Add(1)
			return origEnter(ctx, name, migrate, from)
		}

		c := newCrossAll(context.Background(), opt)
		t.Cleanup(c.Close)
		pump(c, c.loadReg(), 5*time.Second)
		pump(c, c.readOthers(true), 5*time.Second)

		// Spam enter on mineAsk without y: alternates open/cancel, never enters.
		moveTo(t, c, "n\x00"+e.repo.Dir+"\x002")
		for range 5 {
			crossPress(c, "enter")
		}
		if c.mineAsk == nil || c.opening != "" || openCalls.Load() != 0 {
			t.Fatalf("enter spam opened or lost mineAsk: ask=%v opening=%q calls=%d", c.mineAsk, c.opening, openCalls.Load())
		}

		// Sync running: confirm y once, then spam enter/y/z/r/u/q while waiting.
		c.syncBusy = true
		_, cmd := c.Update(keyMsg("y"))
		if cmd != nil {
			t.Fatal("went in while syncBusy")
		}
		for _, k := range []string{"enter", "y", "enter", "y", "r", "u", "z", "Z", "g", "q"} {
			if kcmd := c.key(keyMsg(k)); kcmd != nil {
				t.Errorf("key %q returned cmd while opening", k)
			}
		}

		before := len(e.fake.Queries())
		_, next := c.Update(crossSyncMsg{gen: c.gen})
		pump(c, next, 5*time.Second)

		if openCalls.Load() != 1 {
			t.Errorf("openCalls = %d, want 1", openCalls.Load())
		}
		if n := countFindPullRequests(e.fake, before); n != 1 {
			t.Errorf("FindPullRequests = %d, want 1", n)
		}
		if got := attackMineCountChanges(t, filepath.Join(e.repo.Dir, ".git", "yugao", "yugao.db")); got != 2 {
			t.Errorf("changes = %d, want 2", got)
		}
		noGitHubMutations(t, e.fake)
	})

	t.Run("spam enter/N/g inside repo screen while startMine blocks on GitHub", func(t *testing.T) {
		e := newMineEnv(t, "repo", "octo", "hello", true)
		e.repo.Feature("feat/y", "b.go", "b\n")
		e.register(t, "repo", "octo/hello")
		e.others.Repo("octo", "hello", fakegithub.OtherPR{
			Number: 2, Title: "Inflight PR", Head: "feat/y", Base: "main", Author: "me", UpdatedAt: time.Now().UTC(),
		})
		pr := e.pulls.Add(fakegithub.PR{Number: 2, Head: "feat/y", Base: "main", Title: "Inflight PR"})
		e.pulls.EditReview(pr.Number, func(d *fakegithub.ReviewData) { d.HeadOID = e.repo.OID("feat/y") })

		entered := make(chan struct{})
		release := make(chan struct{})
		baseClient := e.fake.Client()
		gateClient := &http.Client{Transport: rtFunc(func(req *http.Request) (*http.Response, error) {
			body, _ := io.ReadAll(req.Body)
			req.Body = io.NopCloser(strings.NewReader(string(body)))
			if strings.Contains(string(body), "FindPullRequests") {
				select {
				case <-entered:
				default:
					close(entered)
				}
				<-release
			}
			return baseClient.Transport.RoundTrip(req)
		})}
		e.cs, _ = wire.OpenCross(context.Background(), e.folder, wire.WithGitHubClient(e.client), wire.WithEnv(e.env))
		opt := e.mineOptions()
		gateFn := func(context.Context) (*github.Client, error) {
			return github.New("gho_test", github.WithEndpoint(e.fake.URL+"/graphql"), github.WithHTTPClient(gateClient))
		}
		opt.Enter = func(ctx context.Context, name string, migrate bool, from int) (Options, func() error, error) {
			dir, common, err := e.cs.Repo(name)
			if err != nil {
				return Options{}, nil, err
			}
			s, err := wire.Open(ctx, dir, wire.WithCommonDir(common), wire.WithoutMigrate(), wire.WithGitHubClient(gateFn), wire.WithWriteGap(time.Millisecond), wire.WithEnv(e.env))
			if err != nil {
				return Options{}, nil, err
			}
			return Options{Review: s.Review, Query: s.Query, DataVersion: s.DataVersion, Sync: s.Sync, Poll: -1, SyncPoll: -1}, s.Close, nil
		}

		c := newCrossAll(context.Background(), opt)
		t.Cleanup(c.Close)
		pump(c, c.loadReg(), 5*time.Second)
		pump(c, c.readOthers(true), 5*time.Second)
		before := len(e.fake.Queries())
		moveTo(t, c, "n\x00"+e.repo.Dir+"\x002")
		crossPress(c, "enter")
		_, cmd := c.Update(keyMsg("y"))
		_, inCmd := c.Update(cmd())

		im := inCmd().(innerMsg)
		batch := im.msg.(tea.BatchMsg)
		startDone := make(chan tea.Msg, len(batch))
		for _, sc := range batch {
			sc := sc
			go func() {
				if sc != nil {
					startDone <- c.wrap(im.gen, sc)()
				} else {
					startDone <- nil
				}
			}()
		}
		<-entered
		// Spam enter/j/k on the inner list while startMine is inflight.
		for _, k := range []string{"enter", "j", "enter", "k", "enter"} {
			crossPress(c, k)
		}
		close(release)
		for range len(batch) {
			if m := <-startDone; m != nil {
				_, next := c.Update(m)
				pump(c, next, 5*time.Second)
			}
		}
		if countFindPullRequests(e.fake, before) != 1 {
			t.Errorf("FindPullRequests = %d, want 1", countFindPullRequests(e.fake, before))
		}
		if got := attackMineCountChanges(t, filepath.Join(e.repo.Dir, ".git", "yugao", "yugao.db")); got != 2 {
			t.Errorf("changes = %d, want 2", got)
		}
		noGitHubMutations(t, e.fake)
	})
}

// Composite interactions: minepr + planned overlap (header counts, section counts),
// r/u///@me/@prefix/esc (typing vs non-typing, registration change clearing r), z/Z folding
// and cursor stability across enter+back and rereads, and complete cancellation on n/esc.
func TestCrossMineAttackFiltersOverlapFoldCursorAndCancel(t *testing.T) {
	t.Parallel()
	var enterCalls, startMineCalls int
	c := mineModel(CrossOptions{
		Enter: func(context.Context, string, bool, int) (Options, func() error, error) {
			enterCalls++
			return Options{}, nil, errors.New("unexpected Enter")
		},
		StartMine: func(context.Context, string, int, string, string) (Options, func() error, error) {
			startMineCalls++
			return Options{}, nil, errors.New("unexpected StartMine")
		},
	})
	c.others.Viewer = "MeUser"
	c.reg.Worktrees = ".worktrees"
	// Planned branches: fix-sync overlaps #41 in web; linked overlaps linked #7 in api (so it
	// stays in planned since #7 is not unlinked mine); extra stays in planned.
	c.planned = &readmodel.StatusPlanned{
		State: readmodel.PlannedOK,
		Rows: []readmodel.PlannedRow{
			{Repo: "web", Branch: "fix-sync", Head: "fix-sync", Worktree: ".worktrees/fix-sync"},
			{Repo: "api", Branch: "linked", Head: "linked", Worktree: ".worktrees/linked"},
			{Repo: "api", Branch: "extra", Head: "extra", Worktree: ".worktrees/extra"},
		},
	}
	c.clamp()

	// 1. Header & overlap counts: 自分の PR 2 ・ PR 予定 2 (fix-sync moved to minepr,
	// linked stayed in planned because #7 is linked in api).
	hdr := headerLine(c)
	if !strings.Contains(hdr, "自分の PR 2 ・ PR 予定 2") {
		t.Fatalf("header = %q", hdr)
	}
	s := crossScreen(c)
	if !strings.Contains(s, "▾ 自分の PR (まだ yugao にない) 2") || !strings.Contains(s, "worktree .worktrees/fix-sync") ||
		!strings.Contains(s, "▾ PR 予定 2") || strings.Contains(s, "  fix-sync        .worktrees/fix-sync") {
		t.Errorf("overlap screen:\n%s", s)
	}

	// 2. When all remaining planned branches overlap minepr, PR 予定 vanishes from header.
	c.planned = &readmodel.StatusPlanned{
		State: readmodel.PlannedOK,
		Rows:  []readmodel.PlannedRow{{Repo: "web", Branch: "fix-sync", Head: "fix-sync", Worktree: ".worktrees/fix-sync"}},
	}
	if strings.Contains(headerLine(c), "PR 予定") {
		t.Errorf("header still mentions PR 予定 when 0 left: %q", headerLine(c))
	}
	// Restore 2 planned rows for filter & fold tests.
	c.planned = &readmodel.StatusPlanned{
		State: readmodel.PlannedOK,
		Rows: []readmodel.PlannedRow{
			{Repo: "web", Branch: "fix-sync", Head: "fix-sync", Worktree: ".worktrees/fix-sync"},
			{Repo: "api", Branch: "extra", Head: "extra", Worktree: ".worktrees/extra"},
		},
	}
	c.clamp()
	hdrBefore := headerLine(c)

	// 3. r + u + /@me + /@prefix + typing esc vs outer esc.
	moveTo(t, c, "n\x00web\x0041")
	crossPress(c, "u") // fAuthor = AuthorMe
	moveTo(t, c, "n\x00web\x0041")
	crossPress(c, "r") // fRepo = web
	crossPress(c, "/", "r", "e", "t", "r", "y", "enter")
	s = crossScreen(c)
	if headerLine(c) != hdrBefore {
		t.Errorf("header changed under filters: %q vs %q", headerLine(c), hdrBefore)
	}
	if !strings.Contains(s, "▾ 自分の PR (まだ yugao にない) 1 / 2") || strings.Contains(s, "First import") ||
		strings.Contains(s, "Add rate limiter") || strings.Contains(s, "▾ PR 予定") {
		t.Errorf("3-way filter:\n%s", s)
	}
	// esc while typing clears ONLY the typing text, leaving r and u intact.
	crossPress(c, "/", "x", "esc")
	if c.filtering || c.filter != "" || c.fRepo != "web" || c.fAuthor != readmodel.AuthorMe {
		t.Errorf("typing esc broke filters: filtering=%v text=%q repo=%q author=%q", c.filtering, c.filter, c.fRepo, c.fAuthor)
	}
	// esc outside typing clears all filters.
	crossPress(c, "esc")
	if c.fRepo != "" || c.fAuthor != "" || c.filter != "" {
		t.Errorf("outer esc left filters: %q %q %q", c.fRepo, c.fAuthor, c.filter)
	}

	// 4. Case-insensitive /@ prefix matches viewer "MeUser", and u + /@alice yields empty.
	typeFilter(c, "@meu")
	s = crossScreen(c)
	if !strings.Contains(s, "First import") || !strings.Contains(s, "Fix sync retry") || strings.Contains(s, "Add rate limiter") {
		t.Errorf("/@meu:\n%s", s)
	}
	crossPress(c, "esc")
	moveTo(t, c, "n\x00api\x009")
	crossPress(c, "u") // AuthorMe
	typeFilter(c, "@alice")
	if !strings.Contains(crossScreen(c), "絞り込みに合う行はありません") {
		t.Errorf("AuthorMe + @alice should match nothing:\n%s", crossScreen(c))
	}
	crossPress(c, "esc")

	// 5. z on minepr row folds secMine and puts cursor on heading; filtering keeps it folded.
	moveTo(t, c, "n\x00api\x009")
	crossPress(c, "z")
	if !c.folded[secMine] || cursorKey(t, c) != sectionKey(secMine) {
		t.Fatalf("z on minepr: folded=%v cursor=%q", c.folded[secMine], cursorKey(t, c))
	}
	typeFilter(c, "retry")
	s = crossScreen(c)
	if !c.folded[secMine] || !strings.Contains(s, "▸ 自分の PR (まだ yugao にない) 1 / 2") || strings.Contains(s, "Fix sync retry") {
		t.Errorf("filter while minepr folded:\n%s", s)
	}
	crossPress(c, "esc")
	if !c.folded[secMine] {
		t.Error("esc unfolded secMine")
	}

	// 6. Z folds all from minepr row -> cursor on secMine heading; Z opens all -> stays on heading.
	moveTo(t, c, sectionKey(secMine))
	crossPress(c, "enter") // opens secMine
	moveTo(t, c, "n\x00api\x009")
	crossPress(c, "Z")
	if !c.folded[secMine] || !c.folded[secPlanned] || !c.folded[secOthers] || cursorKey(t, c) != sectionKey(secMine) {
		t.Fatalf("Z fold all from minepr: folded=%v cursor=%q", c.folded, cursorKey(t, c))
	}
	crossPress(c, "Z")
	if c.folded[secMine] || c.folded[secNone] || cursorKey(t, c) != sectionKey(secMine) {
		t.Fatalf("Z open all: folded=%v cursor=%q", c.folded, cursorKey(t, c))
	}

	// 7. Rereading others/planned keeps cursor on n\x00web\x0041.
	moveTo(t, c, "n\x00web\x0041")
	o := *c.others
	o.Mine = append([]readmodel.MinePR{{Repo: "api", Number: 100, Title: "Newer", Head: "n100", Base: "main", UpdatedAt: c.opt.Now()}}, o.Mine...)
	_, _ = c.Update(othersMsg{gen: c.gen, others: o})
	if cursorKey(t, c) != "n\x00web\x0041" {
		t.Errorf("cursor moved after othersMsg: %q", cursorKey(t, c))
	}

	// 8. Complete cancel via esc and n on mineAsk keeps filters, folded state, and cursor.
	crossPress(c, "r") // fRepo = web
	c.folded[secPlanned] = true
	moveTo(t, c, "n\x00web\x0041")
	crossPress(c, "enter")
	if c.mineAsk == nil || !c.mineAsk.create {
		t.Fatalf("mineAsk = %+v", c.mineAsk)
	}
	crossPress(c, "esc")
	if c.mineAsk != nil || c.opening != "" || c.waitIn != nil || c.status != "やめました" || enterCalls != 0 || startMineCalls != 0 || c.fRepo != "web" || !c.folded[secPlanned] || cursorKey(t, c) != "n\x00web\x0041" {
		t.Errorf("incomplete cancel via esc: ask=%v opening=%q wait=%v status=%q enter=%d start=%d fRepo=%q folded=%v cursor=%q",
			c.mineAsk, c.opening, c.waitIn, c.status, enterCalls, startMineCalls, c.fRepo, c.folded[secPlanned], cursorKey(t, c))
	}
	crossPress(c, "enter", "n")
	if c.mineAsk != nil || c.opening != "" || c.waitIn != nil || c.status != "やめました" || enterCalls != 0 || startMineCalls != 0 || c.fRepo != "web" || !c.folded[secPlanned] || cursorKey(t, c) != "n\x00web\x0041" {
		t.Errorf("incomplete cancel via n: ask=%v opening=%q wait=%v status=%q enter=%d start=%d fRepo=%q folded=%v cursor=%q",
			c.mineAsk, c.opening, c.waitIn, c.status, enterCalls, startMineCalls, c.fRepo, c.folded[secPlanned], cursorKey(t, c))
	}

	// 9. Registration update removing fRepo clears fRepo and keeps remaining state.
	reg := c.reg
	reg.Repos = []app.RegisteredRepo{{Name: "api", GitHub: "acme/api"}}
	_, _ = c.Update(regMsg{gen: c.gen, reg: reg})
	if c.fRepo != "" || !strings.Contains(c.status, "web の登録がなくなった") {
		t.Errorf("reg removal: fRepo=%q status=%q", c.fRepo, c.status)
	}

	// 10. Before others is read, /@me does not show minepr.
	c.others = nil
	typeFilter(c, "@me")
	if strings.Contains(crossScreen(c), "自分の PR") {
		t.Errorf("minepr shown with others==nil:\n%s", crossScreen(c))
	}
}

// Folding secMine survives entering a repository change and pressing esc back; GitHub-sourced
// malicious titles from fakegithub Others flow stay sanitized at 80x24.
func TestCrossMineAttackFoldSurvivesEnterAndFakeGitHubTitles80x24(t *testing.T) {
	t.Parallel()
	e := newMineEnv(t, "repo", "octo", "hello", true)
	e.repo.Feature("feat/y", "b.go", "b\n")
	e.register(t, "repo", "octo/hello")
	nastyTitle := "Bug \x1b]52;c;aGk=\x07\x1b[31m\u202e\u200b\U000e0041" + strings.Repeat("漢", 260)
	e.others.Repo("octo", "hello", fakegithub.OtherPR{
		Number: 2, Title: nastyTitle, Head: "feat/y", Base: "main", Author: "me", UpdatedAt: time.Now().UTC(),
	})

	c := newCrossAll(context.Background(), e.mineOptions())
	t.Cleanup(c.Close)
	c.width, c.height = 80, 24
	pump(c, c.loadReg(), 5*time.Second)
	pump(c, c.readOthers(true), 5*time.Second)

	assertSafe80x24(t, "fakegithub-mine-list", c.View().Content)
	moveTo(t, c, "n\x00"+e.repo.Dir+"\x002")
	crossPress(c, "enter")
	assertSafe80x24(t, "fakegithub-mine-ask", c.View().Content)
	crossPress(c, "n")

	// Fold secMine, enter feat/x, come back via esc: secMine remains folded.
	moveTo(t, c, "n\x00"+e.repo.Dir+"\x002")
	crossPress(c, "z")
	if !c.folded[secMine] {
		t.Fatal("z did not fold secMine")
	}
	crossPress(c, "home", "enter")
	if c.inner == nil {
		t.Fatalf("did not enter feat/x:\n%s", crossScreen(c))
	}
	crossPress(c, "esc", "esc")
	if c.inner != nil {
		t.Fatalf("did not return to cross view:\n%s", crossScreen(c))
	}
	pump(c, c.loadReg(), 5*time.Second)
	if !c.folded[secMine] || !strings.Contains(crossScreen(c), "▸ 自分の PR (まだ yugao にない) 1") {
		t.Errorf("secMine did not stay folded after enter+esc:\n%s", crossScreen(c))
	}
	noGitHubMutations(t, e.fake)
}

// Concurrent teatest run driving background peeks, others, planned, sync, and rapid
// filter/fold/enter/cancel keys under -race.
func TestCrossMineAttackConcurrentRace(t *testing.T) {
	t.Parallel()
	e := newMineEnv(t, "repo", "octo", "hello", true)
	e.repo.Feature("feat/y", "b.go", "b\n")
	e.repo.Git("worktree", "add", "-q", "-b", "feat/y-wt", filepath.Join(".worktrees", "wt"), "main")
	wt := gitfixture.At(t, filepath.Join(e.repo.Dir, ".worktrees", "wt"))
	wt.Write("wt.go", "wt\n")
	wt.Commit("wt")

	e.register(t, "repo", "octo/hello")
	if err := e.cs.Cross.SetWorktrees(context.Background(), me, ".worktrees"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.cs.Cross.SetWorktrees(context.Background(), me, "") })

	e.others.Repo("octo", "hello", fakegithub.OtherPR{
		Number: 2, Title: "Concurrent PR", Head: "feat/y", Base: "main", Author: "me", UpdatedAt: time.Now().UTC(),
	}, fakegithub.OtherPR{
		Number: 5, Title: "Alice PR", Head: "alice", Base: "main", Author: "alice", Users: []string{"me"}, UpdatedAt: time.Now().UTC(),
	})

	opt := e.mineOptions()
	opt.Poll = 15 * time.Millisecond
	opt.PlannedPoll = 15 * time.Millisecond
	r := startCross(t, opt)
	r.waitFor("feat/x → main")
	r.key("g")
	r.waitFor("▾ 自分の PR (まだ yugao にない) 1")

	for _, k := range []string{"j", "r", "u", "/", "c", "o", "n", "esc", "z", "Z", "Z", "g", "j", "enter", "n", "esc"} {
		r.key(k)
	}
	r.waitFor("yugao ─ 横断")
	noGitHubMutations(t, e.fake)
}
