package mcpserver

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

func omittedPlans(ths []readmodel.Thread) []string {
	var out []string
	for _, th := range ths {
		if th.Plan != nil && th.Plan.BodyOmitted {
			out = append(out, th.ID)
		}
	}
	return out
}

func threadsSize(t *testing.T, ths []readmodel.Thread) int {
	t.Helper()
	b, err := json.Marshal(readmodel.ThreadsResult{Threads: ths})
	if err != nil {
		t.Fatal(err)
	}
	safe, ok := termsafe.JSON(b, "")
	if !ok {
		t.Fatal("not JSON")
	}
	var v any
	if err := json.Unmarshal(safe, &v); err != nil {
		t.Fatal(err)
	}
	b, err = result(readmodel.ThreadsResult{Threads: ths}, 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	return len(b)
}

// #259 の境界: ちょうど 512 KiB は何も省かず、1 バイト超えれば省く。省いた後がちょうど
// 512 KiB なら、それ以上は省かない。
func TestAttackFitThreadsExactLimit(t *testing.T) {
	t.Parallel()
	th := func(id string, n int) readmodel.Thread {
		return readmodel.Thread{ID: id, Plan: &readmodel.Plan{Body: termsafe.TextOf(strings.Repeat("x", n))}}
	}
	ths := []readmodel.Thread{th("a", 100), th("b", 1000)}
	pad := maxOutput - threadsSize(t, ths)
	ths[1] = th("b", 1000+pad)
	if n := threadsSize(t, ths); n != maxOutput {
		t.Fatalf("size %d", n)
	}
	if got := omittedPlans(fitThreads(ths, maxOutput)); len(got) != 0 {
		t.Errorf("exactly the limit: left out %v", got)
	}
	ths[1] = th("b", 1000+pad+1)
	if got := omittedPlans(fitThreads(ths, maxOutput)); !reflect.DeepEqual(got, []string{"b"}) {
		t.Errorf("one past the limit: left out %v", got)
	}

	// After leaving out the larger one, exactly at the limit: the other stays.
	ths = []readmodel.Thread{th("small", 1000), th("big", 400000)}
	left := []readmodel.Thread{th("small", 1000), {ID: "big", Plan: &readmodel.Plan{BodyOmitted: true}}}
	want := threadsSize(t, left)
	if got := omittedPlans(fitThreads(ths, want)); !reflect.DeepEqual(got, []string{"big"}) {
		t.Errorf("the rest exactly the limit: left out %v", got)
	}
	if got := omittedPlans(fitThreads(ths, want-1)); !reflect.DeepEqual(got, []string{"small", "big"}) {
		t.Errorf("the rest one past the limit: left out %v", got)
	}
}

// 受け入れ済みの案は、本文だけを省き、状態・版・受け入れた時刻・fixes を残す。渡した
// スレッドは書き換えない。
func TestAttackFitThreadsAcceptedPlanKeepsFixes(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	p := &readmodel.Plan{Body: termsafe.TextOf(strings.Repeat("x", 5000)), State: "accepted", Version: 3, AcceptedAt: &at,
		WrittenBy: "agent:mcp:c", AuthorKind: "agent", Fixes: []readmodel.FixCommit{{OID: strings.Repeat("a", 40), Subject: "直した"}}, Request: "rq"}
	want := *p
	got := fitThreads([]readmodel.Thread{{ID: "a", Plan: p}}, 1000)
	if !reflect.DeepEqual(*p, want) {
		t.Error("the plan given was changed")
	}
	want.Body, want.BodyOmitted = "", true
	if len(got) != 1 || !reflect.DeepEqual(*got[0].Plan, want) {
		t.Errorf("%+v", got[0].Plan)
	}
}

// エスケープで膨らむ本文・制御文字・多バイト文字だけの本文でも、結果は 512 KiB 以内で、
// 残る本文は全文、省いた本文は空。thread で読めば全文。
func TestAttackListThreadsEscapedPlans(t *testing.T) {
	t.Parallel()
	for name, unit := range map[string]string{
		"html": "<>&", "quotes": `"\`, "control": "a\x01\x1b\x7f\n\t", "multibyte": "あ😀",
		"separators": "a\u2028\u2029", "bidi": "a\u202e\u200b",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
			id := f.start(t)
			body := strings.Repeat(unit, review.MaxPlanBytes/len(unit))
			// Enough to go past the limit even when every character is one byte.
			want := map[string]string{}
			for range 36 {
				want[f.planned(t, id, body)] = termsafe.TextOf(body).String()
			}
			var got readmodel.ThreadsResult
			res := call(t, f.cs, "list_threads", map[string]any{"change": id}, &got)
			if res.IsError || len(text(res)) > maxOutput || len(got.Threads) != len(want) {
				t.Fatalf("error %v, %d bytes, %d threads", res.IsError, len(text(res)), len(got.Threads))
			}
			for _, th := range got.Threads {
				if th.Plan.BodyOmitted && th.Plan.Body != "" || !th.Plan.BodyOmitted && th.Plan.Body.String() != want[th.ID] {
					t.Errorf("%s: omitted %v, %d bytes", th.ID, th.Plan.BodyOmitted, len(th.Plan.Body))
				}
			}
			for _, x := range omittedPlans(got.Threads) {
				var one readmodel.ThreadsResult
				mustCall(t, f.cs, "list_threads", map[string]any{"thread": x}, &one)
				if len(one.Threads) != 1 || one.Threads[0].Plan.BodyOmitted || one.Threads[0].Plan.Body.String() != want[x] {
					t.Errorf("%s alone: not whole", x)
				}
				break
			}
		})
	}
}

// 変な thread の値は、無いスレッドと同じ答えで、値を返さない。
func TestAttackListThreadsStrangeThread(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	th, err := f.user.Review.AddComment(context.Background(), actor.UserTUI, app.CommentInput{Change: id, Body: "下書き", Path: "a.go", Line: 3})
	if err != nil {
		t.Fatal(err)
	}
	draft := string(th.ID)
	none := call(t, f.cs, "list_threads", map[string]any{"thread": "th_01J0000000000000000000ZZZZ"}, nil)
	if !none.IsError {
		t.Fatal("no error")
	}
	for _, v := range []string{
		draft, draft[len(draft)-6:], strings.ToLower(draft), " " + draft, draft + "\n", "th_" + strings.Repeat("A", 100000),
		"\x1b[31mSECRET\x07", "%", "______", "' OR 1=1 --", "chg_01J0000000000000000000ZZZZ", id,
	} {
		for _, args := range []map[string]any{{"thread": v}, {"thread": v, "change": id, "state": "all"}} {
			res := call(t, f.cs, "list_threads", args, nil)
			if !res.IsError || text(res) != text(none) {
				t.Errorf("%.40q: %v %.200q, want %q", v, res.IsError, text(res), text(none))
			}
		}
	}
}

// --tool-prefix を付けても thread で読め、大きすぎるエラーが指す道具の名前にも接頭辞が付く。
func TestAttackListThreadsPrefixed(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	th := f.planned(t, id, strings.Repeat("p", review.MaxPlanBytes))
	for range 9 {
		mustCall(t, f.cs, "reply", map[string]any{"thread": th, "body": strings.Repeat("c", 60000)}, nil)
	}
	small := f.planned(t, id, "小さな案")
	f.prefixed(t, "claude", "yg_")
	var one readmodel.ThreadsResult
	mustCall(t, f.cs, "yg_list_threads", map[string]any{"thread": small}, &one)
	if len(one.Threads) != 1 || one.Threads[0].Plan.Body != "小さな案" {
		t.Errorf("%+v", one)
	}
	res := call(t, f.cs, "yg_list_threads", map[string]any{"thread": th}, nil)
	if !res.IsError || !strings.Contains(text(res), "yg_list_drafts") {
		t.Errorf("%v %.300s", res.IsError, text(res))
	}
}

// 1 件で大きすぎるときのエラーは、上限の無い CLI を案内する。list_drafts が本文を省く
// ほど下書きが多くても、案内のとおりに読めば対応案は全文で返る。
func TestAttackTooLargeThreadPlanReadableSomewhere(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	// Drafts made before the thread use up list_drafts' room for bodies.
	for range 6 {
		f.planned(t, id, strings.Repeat("<", review.MaxPlanBytes))
	}
	const plan = "従うべき対応案"
	th := f.planned(t, id, plan)
	for range 9 {
		mustCall(t, f.cs, "reply", map[string]any{"thread": th, "body": strings.Repeat("c", 60000)}, nil)
	}
	res := call(t, f.cs, "list_threads", map[string]any{"thread": th}, nil)
	if !res.IsError {
		t.Fatal("the thread is not too large")
	}
	if !strings.Contains(text(res), "yugao thread list --thread <id> --json") {
		t.Errorf("the error does not name the CLI: %s", text(res))
	}
	got := f.cliThreads(t, "--thread", th)
	if len(got.Threads) != 1 || got.Threads[0].Plan == nil || got.Threads[0].Plan.BodyOmitted || got.Threads[0].Plan.Body.String() != plan {
		t.Errorf("the CLI does not read the plan whole: %d threads", len(got.Threads))
	}
}

// cliThreads is what yugao thread list --json with args reads of f.
func (f *fixture) cliThreads(t *testing.T, args ...string) readmodel.ThreadsResult {
	t.Helper()
	root := &cobra.Command{Use: "yugao"}
	root.AddCommand(cli.Commands(func(context.Context) (*cli.Services, error) {
		return &cli.Services{Query: f.srv.Agent.Query, Close: func() error { return nil }}, nil
	})...)
	var out strings.Builder
	root.SetArgs(append([]string{"thread", "list", "--json"}, args...))
	root.SetOut(&out)
	root.SetErr(new(strings.Builder))
	if err := root.Execute(); err != nil {
		t.Fatalf("%v: %v", args, err)
	}
	var v readmodel.ThreadsResult
	if err := json.Unmarshal([]byte(out.String()), &v); err != nil {
		t.Fatalf("%v: %v", args, err)
	}
	return v
}

// MCP の list_threads と CLI の thread list --json は、同じ引数で同じ中身を返し、CLI は
// 大きくても何も省かない。
func TestAttackListThreadsSameAsCLI(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	var last string
	for range 36 {
		last = f.planned(t, id, strings.Repeat("x", review.MaxPlanBytes))
	}
	run := func(args ...string) readmodel.ThreadsResult { return f.cliThreads(t, args...) }
	all := run(id)
	if len(all.Threads) != 36 || len(omittedPlans(all.Threads)) != 0 || threadsSize(t, all.Threads) <= maxOutput {
		t.Errorf("CLI: %d threads, omitted %d", len(all.Threads), len(omittedPlans(all.Threads)))
	}
	for _, c := range []struct {
		cli []string
		mcp map[string]any
		n   int
	}{
		{[]string{"--thread", last}, map[string]any{"thread": last}, 1},
		{[]string{"--thread", last, "--origin", "github"}, map[string]any{"thread": last, "origin": "github"}, 0},
		{[]string{"--thread", last, "--needs-agent"}, map[string]any{"thread": last, "needs_agent": true}, 0},
		{[]string{id, "--thread", last, "--state", "resolved"}, map[string]any{"change": id, "thread": last, "state": "resolved"}, 0},
	} {
		var m readmodel.ThreadsResult
		mustCall(t, f.cs, "list_threads", c.mcp, &m)
		if got := run(c.cli...); len(got.Threads) != c.n || !reflect.DeepEqual(got, m) {
			t.Errorf("%v: CLI %d threads, MCP %d", c.cli, len(got.Threads), len(m.Threads))
		}
	}
}

// bare の形で登録したリポジトリは、thread だけで (change なしで) 枝の worktree を開いて
// 読める。届かないスレッドは無いものと同じ答え。
func TestAttackListThreadsThreadBare(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/infra"`)
	b := gitfixture.NewBare(t, gitfixture.FormNameGit)
	b.Feature.Write("a.go", "1\n2\nthree\n")
	b.Feature.Commit("change a.go")
	reg := workspace.NewRegistry(xdg.ConfigDir(f.e), env.Get(f.e, "HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "acme/infra", Path: b.Dir, Worktrees: workspace.Places{b.WorktreeDir}}, false); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, f.server(t, f.book(t, f.home)), "c")
	var started readmodel.ChangeResult
	mustCall(t, cs, "start_review", map[string]any{"repo": "acme/infra", "head": "feat/x", "title": "X"}, &started)
	var th readmodel.ThreadResult
	mustCall(t, cs, "add_comment", map[string]any{"repo": "acme/infra", "change": started.Change.ID, "body": "note"}, &th)
	var one readmodel.ThreadsResult
	mustCall(t, cs, "list_threads", map[string]any{"repo": "acme/infra", "thread": th.Thread.ID}, &one)
	if len(one.Threads) != 1 || one.Threads[0].ID != th.Thread.ID {
		t.Errorf("%+v", one)
	}
	res := call(t, cs, "list_threads", map[string]any{"repo": "acme/infra", "thread": "th_01J0000000000000000000ZZZZ"}, nil)
	if !res.IsError || strings.Contains(text(res), b.Dir) || strings.Contains(text(res), b.WorktreeDir) {
		t.Errorf("%v %s", res.IsError, text(res))
	}
}

// [mcp] repos: thread は repo のストアだけを読み、ほかのリポジトリのスレッドは無いものと
// 同じ答え。
func TestAttackListThreadsThreadAcrossRepos(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/web"`)
	cs := connect(t, f.server(t, f.book(t, f.home)), "c")
	var web, api readmodel.ThreadResult
	mustCall(t, cs, "add_comment", map[string]any{"repo": "acme/web", "change": f.webID, "body": "web の秘密"}, &web)
	mustCall(t, cs, "add_comment", map[string]any{"change": f.startApi(t), "body": "api"}, &api)
	var one readmodel.ThreadsResult
	mustCall(t, cs, "list_threads", map[string]any{"repo": "acme/web", "thread": web.Thread.ID}, &one)
	if len(one.Threads) != 1 || one.Threads[0].ID != web.Thread.ID {
		t.Errorf("%+v", one)
	}
	const none = "th_01J0000000000000000000ZZZZ"
	for _, c := range []struct{ repo, thread string }{{"", web.Thread.ID}, {"acme/web", api.Thread.ID}, {"acme/api", web.Thread.ID}} {
		args := func(th string) map[string]any {
			m := map[string]any{"thread": th}
			if c.repo != "" {
				m["repo"] = c.repo
			}
			return m
		}
		want := call(t, cs, "list_threads", args(none), nil)
		res := call(t, cs, "list_threads", args(c.thread), nil)
		if !res.IsError || text(res) != text(want) {
			t.Errorf("repo %q: %v %q, want %q", c.repo, res.IsError, text(res), text(want))
		}
	}
}
