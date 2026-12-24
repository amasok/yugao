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

	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/readmodel"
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
		e.cs, _ = openCross(context.Background(), e.folder, e.env, wire.WithGitHubClient(e.client))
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
	r := startDash(t, opt)
	r.waitFor("yugao ─ ダッシュボード")
	// g reads GitHub (Auto is off), then both readings are waited for: 自分の PR shows a
	// pull request only once its repository's store says it is not linked (UnlinkedMine).
	r.key("g")
	r.waitModel("GitHub and the repository read", func(c *CrossModel) bool {
		for _, x := range c.repos {
			if x.Status == readmodel.CrossOK {
				return c.others != nil
			}
		}
		return false
	})
	r.key("2")
	r.waitFor("Concurrent PR")

	keys := []string{"j", "r", "u", "/", "c", "o", "n", "esc", "z", "Z", "Z", "g", "j", "enter", "n", "esc"}
	want := 2 + len(keys) // (g and 2 above)
	r.key(keys...)
	// The dashboard was on show before the keys too: they are all taken first. (Not settle:
	// at this PlannedPoll a busy machine always has a reading running.)
	r.waitModel("having taken the keys", func(c *CrossModel) bool { return c.pressed >= want })
	r.waitFor("yugao ─ ダッシュボード")
	noGitHubMutations(t, e.fake)
}
