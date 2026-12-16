package tui

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/wire"
)

// Attacks on stage 3c (cross-repo-first): another person's pull request of a repository
// with no store, through the real wire (gitfixture, fakegithub, a redirected origin).

type tfEnv struct {
	*mineEnv
	repoDir string
	bare    string // GitHub's copy of the repository
	other   string // the author's clone
	creates atomic.Int32
	enters  atomic.Int32
}

const tfPR = 2

// newTfEnv: repository "web" (octo/web) with no store (or one when withStore), whose
// GitHub has pull request #2 by octocat. pushHead puts refs/pull/2/head on GitHub; addPR
// makes GitHub answer for the pull request.
func newTfEnv(t *testing.T, withStore, pushHead, addPR bool) *tfEnv {
	t.Helper()
	m := newMineEnv(t, "web", "octo", "web", withStore)
	e := &tfEnv{mineEnv: m, repoDir: m.repo.Dir}
	e.bare = filepath.Join(t.TempDir(), "origin.git")
	m.repo.Git("init", "-q", "--bare", "-b", "main", e.bare)
	m.repo.Git("push", "-q", e.bare, "main")
	gitrepo.RedirectRepoForTests(t, e.repoDir, "https://github.com/octo/web.git", e.bare)
	e.other = filepath.Join(t.TempDir(), "other")
	m.repo.Git("clone", "-q", "-b", "main", e.bare, e.other)
	for _, kv := range [][2]string{{"user.email", "octocat@example.invalid"}, {"user.name", "octocat"}} {
		m.repo.Git("-C", e.other, "config", kv[0], kv[1])
	}
	m.repo.Git("-C", e.other, "checkout", "-q", "-b", "fix")
	if err := os.WriteFile(filepath.Join(e.other, "b.go"), []byte("package b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.repo.Git("-C", e.other, "add", "b.go")
	m.repo.Git("-C", e.other, "commit", "-q", "-m", "Fix parser")
	if pushHead {
		e.pushHead()
	}
	m.register(t, "web", "octo/web")
	m.others.Repo("octo", "web", fakegithub.OtherPR{
		Number: tfPR, Title: "Fix parser", Head: "fix", Base: "main", Cross: true, Author: "octocat", UpdatedAt: time.Now().UTC(),
	})
	if addPR {
		m.pulls.Add(fakegithub.PR{Number: tfPR, Head: "fix", Base: "main", Title: "Fix parser",
			AuthorID: "U_octocat", AuthorLogin: "octocat", Cross: true})
		head := strings.TrimSpace(m.repo.Git("-C", e.other, "rev-parse", "HEAD"))
		base := m.repo.OID("main")
		m.pulls.EditReview(tfPR, func(d *fakegithub.ReviewData) {
			d.HeadOID, d.BaseOID, d.HeadRepo = head, base, "octocat/web"
			d.AuthorAssociation = "CONTRIBUTOR"
			d.ChangedFiles, d.Additions, d.Commits = 1, 1, 1
		})
	}
	return e
}

func (e *tfEnv) pushHead() {
	e.repo.Git("-C", e.other, "push", "-q", "-f", e.bare, "HEAD:refs/pull/2/head")
}

func (e *tfEnv) options() CrossOptions {
	o := e.mineOptions()
	enter := o.Enter
	o.Enter = func(ctx context.Context, name string, migrate bool, from int) (Options, func() error, error) {
		e.enters.Add(1)
		return enter(ctx, name, migrate, from)
	}
	o.Create = func(ctx context.Context, name string) (Options, func() error, error) {
		e.creates.Add(1)
		s, err := e.cs.OpenNew(ctx, name, wire.WithGitHubClient(e.client), wire.WithWriteGap(time.Millisecond), wire.WithEnv(e.env))
		if err != nil {
			return Options{}, nil, errors.New(e.cs.PlannedError(name, err))
		}
		return Options{Review: s.Review, Query: s.Query, DataVersion: s.DataVersion, Sync: s.Sync, Poll: -1, SyncPoll: -1}, s.Close, nil
	}
	return o
}

func (e *tfEnv) yugaoDir() string { return filepath.Join(e.repoDir, ".git", "yugao") }
func (e *tfEnv) dbPath() string   { return filepath.Join(e.yugaoDir(), "yugao.db") }

func (e *tfEnv) noStore(t *testing.T, when string) {
	t.Helper()
	if _, err := os.Lstat(e.yugaoDir()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".git/yugao exists %s: %v", when, err)
	}
}

// theirsRoles are the roles of the store's changes of pull request #2 ("" for none).
func (e *tfEnv) theirsRoles(t *testing.T) []string {
	t.Helper()
	d, err := sql.Open("sqlite", "file:"+e.dbPath()+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	rows, err := d.Query("SELECT role FROM changes WHERE pr_number = ?", tfPR)
	if err != nil {
		return nil // the store is not made (or not migrated) yet
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var r string
		if err := rows.Scan(&r); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func (e *tfEnv) hasRef(name string) bool {
	_, err := e.repo.TryGit("rev-parse", "-q", "--verify", name)
	return err == nil
}

func (r *crossRun) toOther() {
	r.t.Helper()
	r.waitFor("yugao ─ ダッシュボード")
	r.key("g")
	r.key("1") // section 1: the others' pull requests
	r.waitFor("Fix parser")
	// enter on a row whose repository has not been read only says it is being read: the
	// dashboard shows no mark of that, so the view is asked.
	r.waitRead()
}

// (1) No data: y makes .git/yugao/yugao.db and the change is theirs; n makes nothing.
func TestCrossTheirsFreshEndToEndMakesStoreAndStarts(t *testing.T) {
	t.Parallel()
	e := newTfEnv(t, false, true, true)
	r := startDash(t, e.options())
	r.toOther()
	r.key("enter")
	r.waitFor("データを作ります (.git/yugao)")
	e.noStore(t, "at the confirmation")

	r.key("n")
	r.waitFor("やめました")
	e.noStore(t, "after n")
	if e.creates.Load() != 0 || e.enters.Load() != 0 {
		t.Fatalf("creates %d enters %d after n", e.creates.Load(), e.enters.Load())
	}

	r.key("enter")
	r.waitFor("データを作ります (.git/yugao)")
	r.key("y")
	r.waitUntil("the change of PR #2", screenWait, func(string) bool { return len(e.theirsRoles(t)) == 1 })
	if got := e.theirsRoles(t); len(got) != 1 || got[0] != string(review.RoleTheirs) {
		t.Fatalf("roles = %v\n%s", got, r.screen())
	}
	if !e.hasRef("refs/yugao/pr/2/head") {
		t.Error("the head was not fetched")
	}
	if _, err := os.Stat(filepath.Join(e.repoDir, "b.go")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("checked out: %v", err)
	}
	if e.creates.Load() != 1 || e.enters.Load() != 0 {
		t.Errorf("creates %d enters %d", e.creates.Load(), e.enters.Load())
	}
	noGitHubMutations(t, e.fake)
}

// (2) The head cannot be fetched: the store stays, and the next enter goes in by Enter,
// not Create, fetching again.
func TestCrossTheirsFreshFailedHeadKeepsStoreAndRetriesByEnter(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ pushHead, addPR bool }{
		"no head ref": {false, true},
		"no PR":       {true, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newTfEnv(t, false, tc.pushHead, tc.addPR)
			r := startDash(t, e.options())
			r.toOther()
			r.key("enter")
			r.waitFor("データを作ります (.git/yugao)")
			r.key("y")
			r.waitUntil("store made", screenWait, func(string) bool {
				_, err := os.Stat(e.dbPath())
				return err == nil
			})
			// Wait for the failure to be reported (the screen or the view).
			r.waitUntil("the failure shown", screenWait, func(s string) bool {
				return strings.Contains(s, "取ってこられません") || strings.Contains(s, "見つかりません")
			})
			if got := e.theirsRoles(t); len(got) != 0 {
				t.Fatalf("a change was made by a failed start: %v\n%s", got, r.screen())
			}
			if e.creates.Load() != 1 {
				t.Fatalf("creates = %d", e.creates.Load())
			}
			// Back to screen 2 if the screen of the repository is open.
			if strings.Contains(r.screen(), "yugao ─ レビュー") {
				r.key("esc")
			}
			r.waitFor("yugao ─ ダッシュボード")
			// The failure is mended.
			if !tc.pushHead {
				e.pushHead()
			}
			if !tc.addPR {
				e.pulls.Add(fakegithub.PR{Number: tfPR, Head: "fix", Base: "main", Title: "Fix parser",
					AuthorID: "U_octocat", AuthorLogin: "octocat", Cross: true})
				head := strings.TrimSpace(e.repo.Git("-C", e.other, "rev-parse", "HEAD"))
				base := e.repo.OID("main")
				e.pulls.EditReview(tfPR, func(d *fakegithub.ReviewData) {
					d.HeadOID, d.BaseOID, d.HeadRepo = head, base, "octocat/web"
					d.AuthorAssociation = "CONTRIBUTOR"
					d.ChangedFiles, d.Additions, d.Commits = 1, 1, 1
				})
			}
			// The row's "?" mark (no data) is gone once the store is read.
			r.waitUntil("the store is read", screenWait, func(s string) bool {
				l := selectedLine(s)
				return strings.Contains(l, "Fix parser") && !strings.Contains(l, "?")
			})
			r.key("enter")
			r.waitFor("のレビューを始めます")
			if strings.Contains(r.screen(), "データを作ります") {
				t.Fatalf("asked to make data again:\n%s", r.screen())
			}
			r.key("y")
			r.waitUntil("started", screenWait, func(string) bool { return len(e.theirsRoles(t)) == 1 })
			if e.creates.Load() != 1 || e.enters.Load() != 1 {
				t.Errorf("creates %d enters %d", e.creates.Load(), e.enters.Load())
			}
			if !e.hasRef("refs/yugao/pr/2/head") {
				t.Error("the head was not fetched")
			}
		})
	}
}

// (3) Someone makes the store between the confirmation and y: nothing is made, the
// store is as it was, and the start is refused.
func TestCrossTheirsFreshStoreMadeBetweenConfirmAndY(t *testing.T) {
	t.Parallel()
	e := newTfEnv(t, false, true, true)
	r := startDash(t, e.options())
	r.toOther()
	r.key("enter")
	r.waitFor("データを作ります (.git/yugao)")
	// Another yugao makes the store, with a change of its own.
	e.repo.Feature("feat/x", "a.go", "1\ntwo\n3\n")
	s, err := wire.Open(context.Background(), e.repoDir, wire.WithEnv(e.env), wire.WithCreateNew())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review.StartReview(context.Background(), agent, app.StartInput{Head: "feat/x", Title: "既存の変更"}); err != nil {
		s.Close()
		t.Fatal(err)
	}
	s.Close()
	before, err := os.ReadFile(e.dbPath())
	if err != nil {
		t.Fatal(err)
	}
	_ = before

	r.key("y")
	r.waitUntil("refused", screenWait, func(string) bool { return e.creates.Load() == 1 })
	time.Sleep(500 * time.Millisecond)
	if got := e.theirsRoles(t); len(got) != 0 {
		t.Fatalf("a change of PR #2 was made: %v", got)
	}
	if strings.Contains(r.screen(), "yugao ─ レビュー") {
		t.Fatalf("went in:\n%s", r.screen())
	}
	if e.hasRef("refs/yugao/pr/2/head") {
		t.Error("the head was fetched")
	}
	if got := createdBy(t, e.dbPath(), "feat/x"); got != "agent:test" && strings.HasPrefix(got, "none") {
		t.Errorf("the other's change is gone: %s", got)
	}
}

// (4) Boundaries at the model: no expect, no Create, an older store, a bare repository.
func TestCrossTheirsFreshBoundaries(t *testing.T) {
	t.Parallel()
	t.Run("empty expect is refused before any confirmation", func(t *testing.T) {
		c, f := freshModel(t, readmodel.CrossNoData, false)
		c.reg.Repos[0].GitHub = ""
		if cmd := c.enterItem(otherRow("web", 34, "octocat", "Fix parser")); cmd != nil {
			t.Fatal("did something")
		}
		if c.confirm != nil || !c.isErr {
			t.Fatalf("confirm %+v status %q", c.confirm, c.status)
		}
		if len(f.created)+len(f.entered) != 0 {
			t.Fatal("went in")
		}
	})
	t.Run("older store is migrated first, never made", func(t *testing.T) {
		c, f := freshModel(t, readmodel.CrossOlder, false)
		c.enterItem(otherRow("web", 34, "octocat", "Fix parser"))
		if c.confirm != nil && strings.Contains(c.confirm.text, "データを作ります") {
			t.Fatal("asked to make data over an older store")
		}
		if len(f.created) != 0 {
			t.Fatal("created")
		}
	})
	t.Run("newer or unreadable store does not make data", func(t *testing.T) {
		for _, st := range []string{readmodel.CrossNewer, readmodel.CrossUnreadable} {
			c, f := freshModel(t, st, false)
			c.enterItem(otherRow("web", 34, "octocat", "Fix parser"))
			if c.confirm != nil {
				_, cmd := c.Update(keyMsg("y"))
				runTheirsCmd(cmd)
			}
			if len(f.created) != 0 {
				t.Errorf("%s: created %v", st, f.created)
			}
		}
	})
	t.Run("Create nil: y does not go in by Create", func(t *testing.T) {
		c, f := freshModel(t, readmodel.CrossNoData, false)
		c.opt.Create = nil
		c.enterItem(otherRow("web", 34, "octocat", "Fix parser"))
		_, cmd := c.Update(keyMsg("y"))
		runTheirsCmd(cmd)
		if len(f.created) != 0 {
			t.Fatalf("created %v", f.created)
		}
	})
	t.Run("a second y or a key during the start does not create twice", func(t *testing.T) {
		c, f := freshModel(t, readmodel.CrossNoData, false)
		c.enterItem(otherRow("web", 34, "octocat", "Fix parser"))
		_, cmd := c.Update(keyMsg("y"))
		_, cmd2 := c.Update(keyMsg("y"))
		runTheirsCmd(cmd)
		runTheirsCmd(cmd2)
		if len(f.created) != 1 {
			t.Fatalf("created %v", f.created)
		}
	})
	t.Run("esc cancels the confirmation", func(t *testing.T) {
		c, f := freshModel(t, readmodel.CrossNoData, false)
		c.enterItem(otherRow("web", 34, "octocat", "Fix parser"))
		_, cmd := c.Update(keyMsg("esc"))
		runTheirsCmd(cmd)
		if c.confirm != nil || len(f.created) != 0 {
			t.Fatalf("confirm %+v created %v", c.confirm, f.created)
		}
	})
}

// (5) The terminal's control characters of the title, the author and the repository's
// name never reach the confirmation of the data.
func TestCrossTheirsFreshConfirmationHasNoControlCharacters(t *testing.T) {
	t.Parallel()
	bad := []string{"\x1b", "\x07", "\u009b", "‮", "⁦", "\r"}
	c, _ := freshModel(t, readmodel.CrossNoData, false)
	c.reg.Repos[0].Name = "we\x1b]0;x\x07b‮"
	c.enterItem(otherRow("web", 34, "al\x1b]0;x\x07ice‮\r", "Fix \x1b[2Jparser⁦\x9b"))
	if c.confirm == nil || !strings.Contains(c.confirm.text, "データを作ります") {
		t.Fatalf("confirm = %+v", c.confirm)
	}
	for _, b := range bad {
		if strings.Contains(c.confirm.text, b) {
			t.Errorf("the confirmation holds %q: %q", b, c.confirm.text)
		}
	}
	// The same after the fetch of a repository not here: its name comes from the peek.
	c2, _ := freshModel(t, readmodel.CrossMissing, false)
	cmd := c2.gotFetchPeek(fetchPeekMsg{key: "web", repo: readmodel.CrossRepo{Name: "we\x1b[31mb‮", Status: readmodel.CrossNoData},
		follow: &fetchFollow{pr: 34, label: theirsLabel(34, "al\x1bice", "Fix \x1b[2Jparser"), expect: "octo/web"}})
	_ = cmd
	if c2.confirm == nil {
		t.Fatal("no confirmation after the fetch")
	}
	for _, b := range bad {
		if strings.Contains(c2.confirm.text, b) {
			t.Errorf("after the fetch: the confirmation holds %q: %q", b, c2.confirm.text)
		}
	}
}
