package tui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/wire"
)

// The confirmation screen (design.md 3.7, spec pr-publish), on a repository whose origin
// is github.com/octo/hello, pushed to a bare repository in a temporary folder, with a fake
// GitHub.

const originURL = "https://github.com/octo/hello.git"

type pubFixture struct {
	*fixture
	bare   string
	fake   *fakegithub.Server
	pulls  *fakegithub.Pulls
	opened []string
	mu     sync.Mutex
}

func newPubFixture(t *testing.T) *pubFixture {
	t.Helper()
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n4\n5\n")
	r.Commit("base")
	r.Git("remote", "add", "origin", originURL)
	r.Git("update-ref", "refs/remotes/origin/main", r.OID("main"))
	r.Feature("feat/x", "a.go", "1\n2\nthree\nfour\n5\n")
	bare := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "-q", "--bare", bare).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	// GitHub has the base: an approval to publish binds a base GitHub has (ADR 0100).
	r.Git("push", "-q", bare, "main:refs/heads/main")
	gitrepo.RedirectRepoForTests(t, r.Dir, originURL, bare)
	f := &pubFixture{bare: bare, fake: fakegithub.New(t)}
	f.pulls = f.fake.ServePulls("octo", "hello")
	f.pulls.HeadsAt(f.remoteOID)
	f.fixture = openFixture(t, r)
	// The TUI's services, with the fake GitHub.
	s, err := wire.Open(context.Background(), r.Dir, wire.WithGitHubClient(f.client), wire.WithWriteGap(time.Millisecond),
		wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	f.tui = s
	return f
}

// register registers the repository with its GitHub name: only then is a change linked
// without asking (auto_link.go).
func (f *pubFixture) register(t *testing.T) {
	t.Helper()
	cs, err := openCross(context.Background(), filepath.Dir(f.repo.Dir), f.env)
	if err == nil {
		err = cs.Cross.Register(context.Background(), me, []app.RegisteredRepo{{Key: f.repo.Dir, Name: "hello", GitHub: "octo/hello", Path: f.repo.Dir}})
	}
	if err != nil {
		t.Fatal(err)
	}
}

func (f *pubFixture) client(context.Context) (*github.Client, error) {
	return github.New("gho_test", github.WithEndpoint(f.fake.URL+"/graphql"), github.WithHTTPClient(f.fake.Client()))
}

func (f *pubFixture) options() Options {
	o := f.fixture.options()
	o.Publish, o.Seen = f.tui.Publish, f.tui.Review
	o.OpenURL = func(u string) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.opened = append(f.opened, u)
		return nil
	}
	return o
}

func (f *pubFixture) remoteOID(branch string) string {
	out, _ := exec.Command("git", "--git-dir", f.bare, "rev-parse", "-q", "--verify", "refs/heads/"+branch).Output()
	return strings.TrimSpace(string(out))
}

// Approve on the screen: the branch is pushed, one pull request made, the list says so,
// and o opens it.
func TestPublishFlow(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	r := start(t, f.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.key("P")
	r.waitFor("送るもの ─ octo/hello 三と四を英語に (PR はまだ)")
	r.waitFor("@me として送る")
	r.waitFor("→ 新しいブランチ")
	r.waitFor("main ← feat/x ・ draft にしない (D)")
	r.waitFor("a.go の 3 行と 4 行を変える")
	// Nothing is in to begin with, and y sends nothing.
	r.yAgain()
	r.waitFor("まだ何も選んでいません")
	r.readAll()
	if len(f.pulls.Creates()) != 0 || f.remoteOID("feat/x") != "" {
		t.Fatal("sent before y")
	}
	r.waitFor("y 2 件を承認して送る")
	r.yAgain()
	r.waitFor("PR #1 を作りました")
	r.key("esc")
	r.waitFor("PR の作成 ✓ #1 https://github.com/octo/hello/pull/1")
	if got := f.remoteOID("feat/x"); got != f.repo.OID("feat/x") {
		t.Errorf("the bare repository has %q", got)
	}
	cs := f.pulls.Creates()
	if len(cs) != 1 || cs[0].Draft {
		t.Fatalf("creates = %+v", cs)
	}
	r.key("o")
	r.waitFor("ブラウザで開きました")
	f.mu.Lock()
	opened := f.opened
	f.mu.Unlock()
	if len(opened) != 1 || opened[0] != "https://github.com/octo/hello/pull/1" {
		t.Errorf("opened %q", opened)
	}
	r.key("q")
	r.waitFor("PR #1 ")
}

// The confirmation screen draws the description as GitHub will, and m shows the raw text
// that is approved.
func TestPublishBodyMarkdown(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	body := "- a\n- b\n\n[見える文字](https://evil.example/x)"
	if _, err := f.other.Review.UpdateDescription(context.Background(), agent, "", f.change, nil, &body); err != nil {
		t.Fatal(err)
	}
	r := start(t, f.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.groupKey("P")
	r.waitFor("PR を出す ─ octo/hello")
	r.waitFor("• a")
	r.waitFor("見える文字 ⟨https://evil.example/x⟩")
	r.key("m")
	r.waitFor("[見える文字](https://evil.example/x)")
	if strings.Contains(r.screen(), "• a") {
		t.Fatalf("still drawn after m:\n%s", r.screen())
	}
}

func TestPublishDraftKey(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	r := start(t, f.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.key("P")
	r.waitFor("draft にしない (D)")
	r.key("D")
	r.waitFor("draft で出す (D)")
	r.readAll()
	r.yAgain()
	r.waitFor("PR #1 を作りました")
	if cs := f.pulls.Creates(); len(cs) != 1 || !cs[0].Draft {
		t.Errorf("creates = %+v", cs)
	}
}

// The description changed by the agent after the screen opened: nothing is queued, and the
// screen shows the new body.
func TestPublishChangedWhileOpen(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	r := start(t, f.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.key("P")
	r.waitFor("(PR はまだ)")
	r.readAll()
	r.waitFor("y 2 件を承認して送る")
	body := "エージェントが書き換えた本文"
	if _, err := f.other.Review.UpdateDescription(context.Background(), agent, "", f.change, nil, &body); err != nil {
		t.Fatal(err)
	}
	r.yAgain()
	r.waitFor("見ていない")
	r.waitFor(body)
	if len(f.pulls.Creates()) != 0 {
		t.Error("a pull request was made")
	}
	if got := f.remoteOID("feat/x"); got != "" {
		t.Error("the branch was pushed")
	}
}

// What to know before: an unreviewed commit and an unresolved thread.
func TestPublishNotes(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	ctx := context.Background()
	if _, err := f.tui.Review.AddComment(ctx, me, app.CommentInput{Change: f.change, Body: "ここ"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.tui.Review.HandOff(ctx, me, f.change); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.other.Review.RequestReview(ctx, agent, "", f.change, "直した"); err != nil {
		t.Fatal(err)
	}
	f.repo.Switch("feat/x")
	f.repo.Write("b.go", "b\n")
	f.repo.Commit("after the request")
	r := start(t, f.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.groupKey("P")
	r.waitFor("ローカルのスレッド 1 件 (agent との会話を含む) は PR に載りません ・ 未解決 1")
	r.waitFor("レビューしていないコミットが 1 件あります")
	r.waitFor("after the request  ← 最後に頼まれたあとのコミット (未レビュー)")
	r.key("d")
	r.waitFor("+b")
	r.key("d")
	r.waitFor("本文 (全文)")
}

// What runs on push shows before the approval: a hook of the repository, marked (a
// sandboxed agent can write it).
func TestPublishShowsPushRuns(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	hooks := filepath.Join(f.repo.Dir, ".git", "hooks")
	os.MkdirAll(hooks, 0o755)
	testenv.WriteScript(t, filepath.Join(hooks, "pre-push"), "#!/bin/sh\nexit 0\n")
	f.repo.Git("config", "core.sshCommand", "ssh -i key")
	f.repo.Git("config", "http.postBuffer", "1048576")
	r := start(t, f.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.groupKey("P")
	r.waitFor("push のときに動くもの")
	r.waitFor("フック  ")
	r.waitFor("pre-push  (sha256:")
	r.waitFor("設定    core.sshcommand = ssh -i key")
	r.waitFor("⚠ リポジトリの中・コマンドを動かす (local")
	r.waitFor("設定    http.postbuffer = 1048576")
	r.waitFor("⚠ リポジトリの中 (local")
	// Every clone's remote url and fetch are listed, dimmed at the end, not marked: the
	// marks are the hook and the two settings only (issue #14).
	r.waitFor("ふつうの設定")
	r.waitFor("remote.origin.fetch = +refs/heads/*:refs/remotes/origin/*  (local")
	s := r.screen()
	if n := strings.Count(s, "⚠ リポジトリの中"); n != 3 {
		t.Errorf("%d marks, want 3:\n%s", n, s)
	}
	if strings.Index(s, "ふつうの設定") < strings.Index(s, "http.postbuffer") ||
		!strings.Contains(s, "remote.origin.url = https://github.com/octo/hello.git  (local") {
		t.Errorf("the usual ones are not dimmed at the end:\n%s", s)
	}
}

// Not logged in with gh: the screen does not open, and says what to do.
func TestPublishNotLoggedIn(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	s, err := wire.Open(context.Background(), f.repo.Dir, wire.WithGitHubClient(func(context.Context) (*github.Client, error) {
		return nil, &github.GHError{Message: "not logged in"}
	}), wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	o := f.options()
	o.Publish = s.Publish
	r := start(t, o)
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.key("P")
	r.waitFor("GitHub にログインしていません。`gh auth login` を実行してください")
	if strings.Contains(r.screen(), "として作る") {
		t.Error("the screen opened")
	}
}

// A held operation: the overview says so; P approves again, and the new head goes.
func TestPublishHeldAndApproveAgain(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	ctx := context.Background()
	p, err := f.tui.Publish.Prepare(ctx, me, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.tui.Publish.Approve(ctx, me, app.ApproveInput{Change: p.ChangeID, Repo: string(p.Repo), Head: string(p.Head), Base: string(p.Base), PushURL: string(p.PushURL), BaseOID: p.BaseOID,
		HeadOID: p.HeadOID, Title: string(p.Title), Body: string(p.Body), ViewerID: p.ViewerID, Viewer: string(p.Viewer), RepoID: p.RepoID,
		PushRuns: p.PushRunsOf}); err != nil {
		t.Fatal(err)
	}
	f.repo.Switch("feat/x")
	f.repo.Write("b.go", "b\n")
	f.repo.Commit("more")
	r := start(t, f.options()) // sends on start: held
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("⏸ 保留")
	r.waitFor("承認したあとに内容が変わりました: head が")
	r.key("P")
	r.waitFor("承認したあとに変わった点")
	r.readAll()
	r.yAgain()
	r.waitFor("PR #1 を作りました")
	if got := f.remoteOID("feat/x"); got != f.repo.OID("feat/x") {
		t.Errorf("the bare repository has %q", got)
	}
}

// An answer lost: r looks first and links the pull request made, without a second.
func TestPublishLostAnswerAndR(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.fake.CutAfter("CreatePullRequest", 1)
	r := start(t, f.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.sendPR()
	r.waitFor("送れたか分からないので確かめています")
	r.settle()
	r.key("esc")
	r.waitFor("PR の作成 (送れたか分からないので確かめています)")
	// The progress line says it; no note under it says it again (issue #14).
	s := r.screen()
	if i, j := strings.Index(s, "─ PR を出す"), strings.Index(s, "─ コミット"); i < 0 || j < i ||
		strings.Count(s[i:j], "送れたか分からないので確かめています") != 1 {
		t.Errorf("said twice:\n%s", s)
	}
	r.key("r")
	// Found, not made: the status says so (issue #14).
	r.waitFor("PR #1 を見つけて結び付けました")
	if n := len(f.pulls.Creates()); n != 1 {
		t.Errorf("creates = %d", n)
	}
}

// A pull request's URL not of the repository's form is not opened.
func TestOpenURLChecked(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		u  string
		ok bool
	}{
		{"https://github.com/octo/hello/pull/3", true},
		{"https://github.com/Octo/Hello/pull/3", true},
		{"https://github.com/octo/renamed/pull/3", false}, // not the link's repository (2.3)
		{"https://user@github.com/octo/hello/pull/3", false},
		{"https://github.com/octo/%2e%2e/pull/3", false},
		{"https://github.com/octo/hello/pull/3#x", false},
		{"https://github.com:443/octo/hello/pull/3", false},
		{"https://github.com/octo/hello/pull/4", false},
		{"https://github.com/octo/hello/pull/03", false},
		{"https://github.com/octo/hello/pull/3/files", false},
		{"https://evil.example/octo/hello/pull/3", false},
		{"https://github.com.evil.example/octo/hello/pull/3", false},
		{"http://github.com/octo/hello/pull/3", false},
		{"https://github.com/octo/../pull/3", false},
		{"https://github.com/-octo/hello/pull/3", false},
		{"https://github.com/octo/hello/pull/3?x=1", false},
		{"https://github.com/octo/hello/pull/3\n", false},
	} {
		if got := validPRURL(tc.u, "octo/hello", 3); got != tc.ok {
			t.Errorf("validPRURL(%q) = %v", tc.u, got)
		}
	}
}

func TestSplitDescription(t *testing.T) {
	t.Parallel()
	for in, want := range map[string][2]string{
		"題\n\n本文\n続き": {"題", "本文\n続き"},
		"題\n本文":       {"題", "本文"},
		"題":           {"題", ""},
		"題\r\n\r\n本文": {"題", "本文"},
	} {
		if t1, b := splitDescription(in); t1 != want[0] || b != want[1] {
			t.Errorf("splitDescription(%q) = %q, %q", in, t1, b)
		}
	}
}
