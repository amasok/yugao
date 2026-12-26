package wire

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testguard"
	"github.com/amasok/yugao/internal/testsupport/fakeherdr"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

func TestMain(m *testing.M) { testguard.Main(m) }

// The test's binary is also the fake herdr (agent_notify_test.go).
func init() { fakeherdr.Run() }

// The stores' waits are raceSlow times longer (race_test.go, #127), before any test.
func init() { store.SlowForTests(raceSlow) }

var ctx = context.Background()

var (
	user  = actor.UserTUI
	agent = actor.AgentCLI
	mcp   = actor.AgentMCP("claude-code")
)

func lines(n int, change map[int]string) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		if s, ok := change[i]; ok {
			b.WriteString(s + "\n")
			continue
		}
		fmt.Fprintf(&b, "line %d\n", i)
	}
	return b.String()
}

// setup is a repository whose branch feat/x changes line 10 of a.go (of 30), checked out,
// with its services open.
func setup(t *testing.T) (*gitfixture.Repo, *Services) {
	t.Helper()
	r := gitfixture.Prepared(t, "wire:setup", buildSetup)
	newStore(t, r.Dir)
	return r, open(t, r.Dir)
}

// buildSetup makes setup's repository: a.go of 30 lines on main, and feat/x changing line
// 10, checked out.
func buildSetup(r *gitfixture.Repo) {
	r.Write("a.go", lines(30, nil))
	r.Commit("base")
	r.Feature("feat/x", "a.go", lines(30, map[int]string{10: "changed 10"}))
}

func open(t *testing.T, dir string) *Services {
	t.Helper()
	s, err := Open(ctx, dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func start(t *testing.T, s *Services) review.Change {
	t.Helper()
	c, err := s.Review.StartReview(ctx, agent, app.StartInput{Title: "X を足す"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func comment(t *testing.T, s *Services, by actor.Actor, c review.Change, body string) review.Thread {
	t.Helper()
	th, err := s.Review.AddComment(ctx, by, app.CommentInput{Change: string(c.ID), Body: body, Path: "a.go", Line: 10})
	if err != nil {
		t.Fatal(err)
	}
	return th
}

// The whole first flow: start → comment → hand off → reply → request → resolve (stages.md 1-1).
func TestFlow(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	c := start(t, s)
	if c.Turn != review.TurnUser || c.Round != 0 || c.HeadOID != r.OID("feat/x") || c.HeadBranch != "feat/x" || c.BaseBranch != "main" {
		t.Fatalf("started: %+v", c)
	}
	th := comment(t, s, user, c, "境界が違う")
	if _, err := s.Review.HandOff(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	got, err := s.Query.Threads(ctx, mcp, string(c.ID), app.ThreadFilter{})
	if err != nil || len(got) != 1 || !got[0].NeedsAgent || got[0].Comments[0].AuthorKind != "user" || got[0].Comments[0].Round == nil || *got[0].Comments[0].Round != 1 {
		t.Fatalf("agent sees %+v, %v", got, err)
	}
	if _, err := s.Review.Reply(ctx, agent, string(th.ID), "直しました"); err != nil {
		t.Fatal(err)
	}
	r.Write("a.go", lines(30, map[int]string{10: "fixed 10"}))
	fixed := r.Commit("fix")
	if _, _, err := s.Review.RequestReview(ctx, agent, "", string(c.ID), "1 件直しました"); err != nil {
		t.Fatal(err)
	}
	d, err := s.Query.Detail(ctx, user, string(c.ID))
	if err != nil || d.Turn != "user" || d.HeadOID != fixed || d.LastRoundMessage != "1 件直しました" || len(d.Commits) != 2 {
		t.Fatalf("after request: %+v, %v", d, err)
	}
	if _, err := s.Review.Resolve(ctx, user, string(th.ID)); err != nil {
		t.Fatal(err)
	}
	all, _ := s.Query.Threads(ctx, user, string(c.ID), app.ThreadFilter{State: "all"})
	if len(all) != 1 || all[0].State != "resolved" || len(all[0].Comments) != 2 {
		t.Fatalf("threads = %+v", all)
	}
	if open, _ := s.Query.Threads(ctx, user, string(c.ID), app.ThreadFilter{}); len(open) != 0 {
		t.Errorf("open threads = %+v", open)
	}
}

// spec: 書きかけの指摘はエージェントに見えない
func TestDraftsAreHiddenFromAgents(t *testing.T) {
	t.Parallel()
	_, s := setup(t)
	c := start(t, s)
	th := comment(t, s, user, c, "下書き")
	for _, a := range []actor.Actor{agent, mcp} {
		if got, _ := s.Query.Threads(ctx, a, string(c.ID), app.ThreadFilter{State: "all"}); len(got) != 0 {
			t.Errorf("%s sees %+v", a, got)
		}
		if sum, _ := s.Query.Summary(ctx, a, string(c.ID)); sum.Threads.Open != 0 {
			t.Errorf("%s counts %+v", a, sum.Threads)
		}
		if _, err := s.Query.Thread(ctx, a, string(th.ID)); !errors.Is(err, app.ErrThreadNotFound) {
			t.Errorf("%s reads the thread: %v", a, err)
		}
		if _, err := s.Review.Reply(ctx, a, string(th.ID), "x"); !errors.Is(err, app.ErrThreadNotFound) {
			t.Errorf("%s replies to a draft thread: %v", a, err)
		}
	}
	if got, _ := s.Query.Threads(ctx, user, string(c.ID), app.ThreadFilter{}); len(got) != 1 || !got[0].Comments[0].Draft {
		t.Errorf("the user sees %+v", got)
	}
}

// spec: 渡すものがない / 対応済みに納得しない (a reply of the user's opens the thread again).
func TestHandOffRules(t *testing.T) {
	t.Parallel()
	_, s := setup(t)
	c := start(t, s)
	if _, err := s.Review.HandOff(ctx, user, string(c.ID)); !errors.Is(err, review.ErrNothingToHandOff) {
		t.Fatalf("HandOff with nothing = %v", err)
	}
	// An agent's thread only: nothing for the agent.
	ath := comment(t, s, agent, c, "メモ")
	if _, err := s.Review.HandOff(ctx, user, string(c.ID)); !errors.Is(err, review.ErrNothingToHandOff) {
		t.Fatalf("HandOff with the agent's thread only = %v", err)
	}
	// The user replies to the resolved thread: it opens again when handed off.
	if _, err := s.Review.Resolve(ctx, user, string(ath.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review.Reply(ctx, user, string(ath.ID), "やはり違う"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Query.Threads(ctx, agent, string(c.ID), app.ThreadFilter{State: "resolved"}); len(got) != 1 || len(got[0].Comments) != 1 {
		t.Fatalf("before hand-off the agent sees %+v", got)
	}
	if _, err := s.Review.HandOff(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Query.Threads(ctx, agent, string(c.ID), app.ThreadFilter{NeedsAgent: new(true)})
	if len(got) != 1 || got[0].State != "open" || len(got[0].Comments) != 2 {
		t.Fatalf("after hand-off the agent sees %+v", got)
	}
	if _, _, err := s.Review.RequestReview(ctx, user, "", string(c.ID), ""); !errors.Is(err, actor.ErrAgentOnly) {
		t.Errorf("user requests = %v", err)
	}
	if err := s.Review.TakeBack(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Review.RequestReview(ctx, agent, "", string(c.ID), ""); !errors.Is(err, review.ErrUserTurn) {
		t.Errorf("request on the user's turn = %v", err)
	}
}

// The table of ADR 0101 through the real store and git (design.md 10 章): one op of the
// user's and one of the agent's, each refused to the other kind (nothing changes) and then
// done by its own. The whole table (13 ops × user, agent, mcp) is app's TestWriterTable on
// the ports' fakes, and which kind may do an op is actor's TestCan (#156 段 a).
func TestWriterTable(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		op           actor.Op
		refused, own actor.Actor
		want         error
		run          func(s *Services, by actor.Actor, th review.Thread) error
	}{
		{actor.OpResolve, mcp, user, actor.ErrUserOnly, func(s *Services, by actor.Actor, th review.Thread) error {
			_, err := s.Review.Resolve(ctx, by, string(th.ID))
			return err
		}},
		{actor.OpMarkAddressed, user, agent, actor.ErrAgentOnly, func(s *Services, by actor.Actor, th review.Thread) error {
			_, err := s.Review.MarkAddressed(ctx, by, string(th.ID), nil, "直しました")
			return err
		}},
	} {
		t.Run(string(tc.op), func(t *testing.T) {
			_, s := setup(t)
			c := start(t, s)
			th := comment(t, s, agent, c, "エージェントの指摘")
			comment(t, s, user, c, "ユーザーの下書き")
			state := func() string {
				ths, _ := s.Query.Threads(ctx, user, string(c.ID), app.ThreadFilter{State: "all"})
				sums, _ := s.Query.Changes(ctx, user)
				b, _ := json.Marshal([]any{ths, sums})
				return string(b)
			}
			before := state()
			if err := tc.run(s, tc.refused, th); !errors.Is(err, tc.want) {
				t.Fatalf("%s by %s = %v, want %v", tc.op, tc.refused, err, tc.want)
			}
			if after := state(); after != before {
				t.Errorf("a refused call changed the review:\n%s\n%s", before, after)
			}
			if err := tc.run(s, tc.own, th); err != nil {
				t.Errorf("%s by %s = %v", tc.op, tc.own, err)
			}
			if after := state(); after == before {
				t.Errorf("%s by %s changed nothing", tc.op, tc.own)
			}
		})
	}
}

// spec: 同じブランチで 2 度始める / やめた変更を閉じて始め直す
func TestStartTwiceAndAfterClose(t *testing.T) {
	t.Parallel()
	_, s := setup(t)
	c := start(t, s)
	_, err := s.Review.StartReview(ctx, mcp, app.StartInput{Head: "feat/x", Title: "again"})
	var ex *app.ExistsError
	if !errors.As(err, &ex) || ex.ID != string(c.ID) || !strings.Contains(err.Error(), "このブランチのレビューは既にあります") {
		t.Fatalf("second start = %v", err)
	}
	if err := s.Review.Close(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review.AddComment(ctx, agent, app.CommentInput{Change: string(c.ID), Body: "x"}); !errors.Is(err, review.ErrChangeClosed) {
		t.Errorf("comment on a closed change = %v", err)
	}
	c2, err := s.Review.StartReview(ctx, mcp, app.StartInput{Head: "feat/x", Title: "again"})
	if err != nil || c2.ID == c.ID {
		t.Fatalf("start after close = %+v, %v", c2, err)
	}
	list, _ := s.Query.Changes(ctx, user)
	if len(list) != 2 {
		t.Errorf("changes = %+v", list)
	}
}

func TestStartRefusals(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	for _, tc := range []struct {
		in   app.StartInput
		want error
	}{
		{app.StartInput{Head: "main", Title: "x"}, review.ErrSameBranch},
		{app.StartInput{Head: "feat/\U0000202Ex", Title: "x"}, nil}, // このブランチの名前は使えません
		{app.StartInput{Head: "-x", Title: "x"}, nil},
		{app.StartInput{Head: "feat/x", Title: ""}, review.ErrTitle},
		{app.StartInput{Head: "feat/x", Title: "a\nb"}, review.ErrTitle},
	} {
		_, err := s.Review.StartReview(ctx, agent, tc.in)
		if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) {
			t.Errorf("StartReview(%+v) = %v, want %v", tc.in, err, tc.want)
		}
		if tc.want == nil && !strings.Contains(fmt.Sprint(err), "このブランチの名前は使えません") {
			t.Errorf("StartReview(%+v) = %v", tc.in, err)
		}
	}
	// A branch with no commits beyond main.
	r.Switch("main")
	r.Branch("empty")
	if _, err := s.Review.StartReview(ctx, agent, app.StartInput{Title: "x"}); !errors.Is(err, review.ErrNoCommits) {
		t.Errorf("no commits = %v", err)
	}
	if list, _ := s.Query.Changes(ctx, user); len(list) != 0 {
		t.Errorf("made %+v", list)
	}
}

// spec: 差分の外の行
func TestCommentOutsideDiff(t *testing.T) {
	t.Parallel()
	_, s := setup(t)
	c := start(t, s)
	for _, in := range []app.CommentInput{
		{Path: "a.go", Line: 20},
		{Path: "README", Line: 1},
		{Path: "a.go", StartLine: 5, Line: 10},
		{Path: "a.go", Line: 10, Side: "MIDDLE"},
		{Path: "a\U0000202E.go", Line: 10},
		{Line: 10},
	} {
		in.Change, in.Body = string(c.ID), "x"
		if _, err := s.Review.AddComment(ctx, agent, in); err == nil {
			t.Errorf("AddComment(%+v) made a thread", in)
		}
	}
	// Context lines and a range inside the hunk are fine, on both sides.
	for _, in := range []app.CommentInput{{Path: "a.go", StartLine: 7, Line: 13}, {Path: "a.go", Line: 10, Side: "LEFT"}} {
		in.Change, in.Body = string(c.ID), "x"
		if _, err := s.Review.AddComment(ctx, agent, in); err != nil {
			t.Errorf("AddComment(%+v) = %v", in, err)
		}
	}
}

// spec: worktree で同じ store / worktree の中で head を省いて始める
func TestWorktreeSharesStore(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Git("branch", "feat/x")
	wt := filepath.Join(filepath.Dir(r.Dir), "wt")
	r.Git("worktree", "add", "-q", wt, "feat/x")
	w := gitfixture.At(t, wt)
	w.Write("x.txt", "x\n")
	w.Commit("x")
	ws := open(t, wt)
	c, err := ws.Review.StartReview(ctx, agent, app.StartInput{Title: "X"})
	if err != nil || c.HeadBranch != "feat/x" {
		t.Fatalf("start in worktree = %+v, %v", c, err)
	}
	rs := open(t, r.Dir)
	list, _ := rs.Query.Changes(ctx, agent)
	if len(list) != 1 || list[0].ID != string(c.ID) {
		t.Errorf("root sees %+v", list)
	}
	if _, err := os.Stat(filepath.Join(r.CommonDir(), store.DirName, store.FileName)); err != nil {
		t.Errorf("store not under the common directory: %v", err)
	}
}

// spec: submodule
func TestSubmoduleHasItsOwnStore(t *testing.T) {
	t.Parallel()
	sub := gitfixture.New(t)
	sub.Branch("feat/s")
	sub.Write("s.txt", "s\n")
	sub.Commit("s")
	sub.Switch("main")
	parent := gitfixture.New(t)
	parent.Git("-c", "protocol.file.allow=always", "submodule", "add", "-q", sub.Dir, "mod")
	parent.Commit("add submodule")
	modDir := filepath.Join(parent.Dir, "mod")
	m := gitfixture.At(t, modDir)
	m.Git("switch", "-q", "-c", "feat/m", "origin/feat/s")
	ms := open(t, modDir)
	c, err := ms.Review.StartReview(ctx, agent, app.StartInput{Title: "M", Base: "main"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(parent.CommonDir(), "modules", "mod", store.DirName, store.FileName)); err != nil {
		t.Errorf("no store under .git/modules/mod: %v", err)
	}
	ps := open(t, parent.Dir)
	if list, _ := ps.Query.Changes(ctx, agent); len(list) != 0 {
		t.Errorf("the parent sees %+v (submodule's %s)", list, c.ID)
	}
}

// spec: bare リポジトリ — refused, and no yugao/ is made.
func TestBareRefused(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	bare := filepath.Join(filepath.Dir(r.Dir), "bare.git")
	r.Git("clone", "-q", "--bare", r.Dir, bare)
	if _, err := Open(ctx, bare, WithEnv(tenv(t))); err == nil || !strings.Contains(err.Error(), "bare のリポジトリです。worktree の中で開いてください") {
		t.Errorf("Open(bare) = %v", err)
	}
	if _, err := os.Stat(filepath.Join(bare, store.DirName)); err == nil {
		t.Error("made yugao/ in a bare repository")
	}
}

// spec: エージェントの環境に GIT_DIR がある
func TestGitDirInEnvironment(t *testing.T) {
	t.Parallel()
	other := gitfixture.New(t)
	r, s := setup(t)
	c := start(t, s)
	setVar(t, "GIT_DIR", filepath.Join(other.Dir, ".git"))
	setVar(t, "GIT_WORK_TREE", other.Dir)
	s2 := open(t, r.Dir)
	list, _ := s2.Query.Changes(ctx, agent)
	if len(list) != 1 || list[0].ID != string(c.ID) {
		t.Errorf("changes = %+v", list)
	}
	if _, err := os.Stat(filepath.Join(other.Dir, ".git", store.DirName)); err == nil {
		t.Error("made yugao/ in the repository GIT_DIR names")
	}
}
