//go:build unix

package wire

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/herdr"
	"github.com/amasok/yugao/internal/testsupport/fakeherdr"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// [agent] notify through the real config.toml, store and a fake herdr (#433,
// openspec/changes/archive/2026-12-26-agent-nudge design.md 1 章・4 章・5 章).

const herdrSocket = "/run/herdr/test.sock"

func herdrOK(result string) fakeherdr.Answer {
	return fakeherdr.Answer{Out: `{"id":"cli","result":` + result + "}\n"}
}

func herdrScreen(id, tab, dir, extra string) string {
	return fmt.Sprintf(`{"pane_id":%q,"terminal_id":"term-%s","tab_id":%q,"workspace_id":"w1","cwd":%q,"foreground_cwd":%q%s}`,
		id, strings.ReplaceAll(id, ":", "-"), tab, dir, dir, extra)
}

// fakeHerdrIn is a herdr yugao runs in, on w1:p1, with a claude on w1:p2 of the same tab in
// dir; and the test's variables with it.
func fakeHerdrIn(t *testing.T, dir string) (*fakeherdr.Fake, env.Env) {
	t.Helper()
	f := fakeherdr.New(t)
	vars := map[string]string{}
	for _, kv := range tenv(t).Environ() {
		k, v, _ := strings.Cut(kv, "=")
		vars[k] = v
	}
	f.Env(vars)
	vars["HERDR_ENV"], vars["HERDR_PANE_ID"], vars["HERDR_SOCKET_PATH"] = "1", "w1:p1", herdrSocket
	agent := herdrScreen("w1:p2", "w1:t1", dir, `,"agent":"claude","agent_status":"idle"`)
	f.Answer("agent list", herdrOK(`{"agents":[`+agent+`]}`))
	f.Answer("pane list", herdrOK(`{"panes":[`+herdrScreen("w1:p1", "w1:t1", dir, "")+","+agent+`]}`))
	f.Answer("agent get w1:p2", herdrOK(`{"agent":`+agent+`}`))
	front := func(group int) fakeherdr.Answer {
		return herdrOK(fmt.Sprintf(`{"process_info":{"foreground_process_group_id":%d,"shell_pid":1}}`, group))
	}
	f.Answer("pane process-info --pane w1:p1", front(ownGroup()))
	f.Answer("pane process-info --pane w1:p2", front(4242))
	f.Answer("pane send-text", fakeherdr.Answer{})
	f.Answer("agent prompt", herdrOK(`{"type":"agent_prompted"}`))
	return f, env.Map(vars)
}

func withNudge(change func(*app.NudgeDeskOptions)) Option {
	return func(o *options) { o.nudge = change }
}

// A change handed over reaches herdr's arguments, from the real store and the real settings.
func TestNudgeReachesTheAgent(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		mode  string
		alone bool
		put   []string     // the words before the screen's id, by itself or by the user's y
		why   app.NudgeWhy // NudgeByHand: nothing before y
	}{
		"paste":                  {"paste", true, []string{"pane", "send-text"}, app.NudgePasted},
		"submit":                 {"submit", true, []string{"agent", "prompt"}, app.NudgeByHand},
		"by hand only":           {"paste", false, []string{"pane", "send-text"}, app.NudgeByHand},
		"as it is built, paste":  {"paste", app.NudgeAlone, []string{"pane", "send-text"}, app.NudgePasted},
		"as it is built, submit": {"submit", app.NudgeAlone, []string{"agent", "prompt"}, app.NudgeByHand},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, s := setup(t)
			c := start(t, s)
			comment(t, s, user, c, "直してください $(touch x)")
			if _, err := s.Review.HandOff(ctx, user, string(c.ID)); err != nil {
				t.Fatal(err)
			}
			ask, err := s.Query.NudgeHandOff(ctx, string(c.ID))
			if err != nil {
				t.Fatal(err)
			}
			ask.Repo = s.NudgeRepo()
			writeConfig(t, "[agent]\nnotify = \""+tc.mode+"\"\n")
			cfg, _ := config.Load(tenv(t))
			herdr, e := fakeHerdrIn(t, r.Dir)
			desk, refused := NudgeDesk(ctx, r.Dir, cfg, WithEnv(e), withNudge(func(o *app.NudgeDeskOptions) { o.Alone = tc.alone }))
			if desk == nil || refused != "" {
				t.Fatalf("no desk: %q", refused)
			}
			desk.Start(ask, s.Query.NudgeLook)
			news := desk.Tick(ctx)
			if len(news) != 1 || news[0].Why != tc.why || news[0].Pane.ID.String() != "w1:p2" {
				t.Fatalf("news = %+v", news)
			}
			puts := func() (put [][]string) {
				for _, call := range herdr.Calls() {
					if len(call.Args) == 4 && (call.Args[1] == "send-text" || call.Args[1] == "prompt") {
						put = append(put, call.Args)
					}
					if !slices.Contains(call.Env, "HERDR_SOCKET_PATH="+herdrSocket) {
						t.Errorf("%q was run on another server: %q", call.Args, call.Env)
					}
				}
				return put
			}
			if tc.why == app.NudgeByHand {
				if got := puts(); len(got) != 0 {
					t.Fatalf("put with no y: %q", got)
				}
				desk.Paste(ctx, desk.View(ctx, ask), s.Query.NudgeLook) // (gn, y)
			}
			put := puts()
			line := "レビューの指摘を yugao の wait_for_review で受け取って対応して: 変更 " + string(c.ID)
			if tc.mode == "paste" {
				line += " "
			}
			if len(put) != 1 || !slices.Equal(put[0], append(slices.Clone(tc.put), "w1:p2", line)) {
				t.Errorf("put %q, want %q", put, line)
			}
		})
	}
}

// The user's choice is kept outside the repository, and read by the next TUI.
func TestNudgeChoiceIsKept(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	c := start(t, s)
	writeConfig(t, "[agent]\nnotify = \"paste\"\n")
	cfg, _ := config.Load(tenv(t))
	_, e := fakeHerdrIn(t, r.Dir)
	ask := app.NudgeAsk{Kind: app.NudgeHandOff, Change: c.ID, Repo: s.NudgeRepo()}
	desk, _ := NudgeDesk(ctx, r.Dir, cfg, WithEnv(e))
	ch := desk.Choices(ctx, ask, false)
	if len(ch.Panes) != 1 {
		t.Fatalf("choices = %+v", ch)
	}
	if _, err := desk.ChoosePane(ctx, ask, ch.Panes[0]); err != nil {
		t.Fatal(err)
	}
	next, _ := NudgeDesk(ctx, r.Dir, cfg, WithEnv(e))
	if !next.Picked(c.ID) {
		t.Error("the choice is forgotten")
	}
	// The registration that cannot be read any more: whether one is chosen is not known.
	repos := filepath.Join(xdg.ConfigDir(tenv(t)), workspace.ReposFile)
	write(t, repos, "not toml [")
	if v := next.View(ctx, ask); v.Why != app.NudgeFailed {
		t.Errorf("view with a broken registration = %+v", v)
	}
	if err := os.Remove(repos); err != nil {
		t.Fatal(err)
	}
	if err := next.Forget(c.ID); err != nil || desk.Picked(c.ID) {
		t.Errorf("still chosen: %v", err)
	}
}

// A state folder inside a repository, registered or the one the TUI started in, keeps no
// choice, and one written there is not read.
func TestAttackNudgeChoiceInsideARepository(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ state, from string }{
		"here":                       {"api/state", "api"},
		"registered":                 {"web/state", "out"},
		"a work tree, registered":    {"wt/state", "out"},
		"a work tree of this one":    {"side/state", "api"},
		"this one, from a work tree": {"api/state", "side"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			base := realTemp(t)
			mkRepo(t, filepath.Join(base, "api"))
			mkRepo(t, filepath.Join(base, "web"))
			gitRun(t, filepath.Join(base, "web"), "worktree", "add", "-q", "-b", "wt", filepath.Join(base, "wt"))
			gitRun(t, filepath.Join(base, "api"), "worktree", "add", "-q", "-b", "side", filepath.Join(base, "side"))
			if err := os.Mkdir(filepath.Join(base, "out"), 0o755); err != nil {
				t.Fatal(err)
			}
			registerMCP(t, workspace.Entry{GitHub: "acme/web", Path: filepath.Join(base, "web")})
			state := filepath.Join(base, tc.state)
			if err := os.Mkdir(state, 0o700); err != nil {
				t.Fatal(err)
			}
			setVar(t, "XDG_STATE_HOME", state)
			writeConfig(t, "[agent]\nnotify = \"paste\"\n")
			cfg, _ := config.Load(tenv(t))
			_, e := fakeHerdrIn(t, filepath.Join(base, "api"))
			c := nudgeTestChange
			ask := app.NudgeAsk{Kind: app.NudgeHandOff, Change: c, Repo: filepath.Join(base, "api", ".git")}
			desk, refused := NudgeDesk(ctx, filepath.Join(base, tc.from), cfg, WithEnv(e))
			if desk == nil {
				t.Fatalf("no desk: %q", refused)
			}
			if _, err := desk.ChoosePane(ctx, ask, desk.Choices(ctx, ask, false).Panes[0]); err == nil {
				t.Error("chosen")
			}
			file := filepath.Join(state, "yugao", approvalkey.AgentTargetsFile)
			if _, err := os.Lstat(file); !os.IsNotExist(err) {
				t.Errorf("a file was made: %v", err)
			}
			if err := approvalkey.NewAgentTargets(file, approvalkey.NoRepo()).Set(approvalkey.AgentTarget{Change: string(c), Kind: "herdr",
				Socket: herdrSocket, Terminal: "term-w1-p2", Pane: "w1:p2", Agent: "claude", Group: 4242, At: time.Now()}); err != nil {
				t.Fatal(err)
			}
			if desk.Picked(c) {
				t.Error("read")
			}
		})
	}
}

const nudgeTestChange = review.ChangeID("chg_01JGZ3K7W2QX5N8R4T6V9Y0B1C")

// A screen that waits for an answer is not written to, though no list says an agent is there.
func TestNudgeBlockedWithoutAnAgent(t *testing.T) {
	t.Parallel()
	f, e := fakeHerdrIn(t, "/src")
	f.Answer("agent list", herdrOK(`{"agents":[]}`))
	f.Answer("pane list", herdrOK(`{"panes":[`+herdrScreen("w1:p2", "w1:t1", "/src", `,"agent_status":"blocked"`)+","+
		herdrScreen("w1:p3", "w1:t1", "/src", `,"agent_status":"idle"`)+`]}`))
	l, err := herdrPanes{c: herdr.New(e, env.Get(e, "HOME")), socket: herdrSocket}.List(ctx, false)
	if err != nil || len(l.Panes) != 2 || l.Panes[0].Status != app.PaneBlocked || l.Panes[1].Status != app.PaneUnknown {
		t.Errorf("%+v, %v", l, err)
	}
}

func deskOf(t *testing.T, dir string) (*app.NudgeDesk, string) {
	t.Helper()
	cfg, _ := config.Load(tenv(t))
	return NudgeDesk(ctx, dir, cfg, WithEnv(tenv(t)))
}

func TestNudgeDeskSetting(t *testing.T) {
	t.Parallel()
	base := realTemp(t)
	api := filepath.Join(base, "api")
	mkRepo(t, api)
	for body, want := range map[string]struct {
		desk    bool
		refused string
	}{
		"":                              {},
		"[agent]\nnotify = \"wait\"\n":  {},
		"[agent]\nterminal = \"rex\"\n": {},
		"[agent]\nnotify = \"paste\"\n": {desk: true},
		"[agent]\nnotify = \"submit\"\nterminal = \"rex\"\n": {desk: true},
	} {
		writeConfig(t, body)
		if d, refused := deskOf(t, api); (d != nil) != want.desk || refused != want.refused {
			t.Errorf("%q: desk %v, %q", body, d != nil, refused)
		}
	}
	writeConfig(t, "[agent]\nnotify = \"paste\"\n")
	if d, _ := deskOf(t, api); d.View(ctx, app.NudgeAsk{}).Why != app.NudgeNoTerminal {
		t.Error("outside a terminal, one was found")
	}
}

func TestAttackNudgeDeskSettingRefused(t *testing.T) {
	t.Parallel()
	inRepo := "[agent] notify を使いません: config.toml がリポジトリの中にあります"
	for name, tc := range map[string]struct {
		prepare func(t *testing.T, base, api string) (dir string)
		why     string
	}{
		"writable by others": {func(t *testing.T, base, _ string) string {
			if err := os.Chmod(xdg.ConfigFile(tenv(t)), 0o666); err != nil {
				t.Fatal(err)
			}
			return base
		}, "[agent] notify を使いません: config.toml をほかの人が書けます"},
		"in the repository it runs in": {func(t *testing.T, _, api string) string {
			linkConfig(t, filepath.Join(api, "dots", "config.toml"))
			return api
		}, inRepo},
		"in a registered repository": {func(t *testing.T, base, _ string) string {
			web := filepath.Join(base, "web")
			mkRepo(t, web)
			registerMCP(t, workspace.Entry{GitHub: "acme/web", Path: web})
			linkConfig(t, filepath.Join(web, "config.toml"))
			return base
		}, inRepo},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			base := realTemp(t)
			api := filepath.Join(base, "api")
			mkRepo(t, api)
			writeConfig(t, "[agent]\nnotify = \"submit\"\nterminal = \"herdr\"\n")
			dir := tc.prepare(t, base, api)
			if d, why := deskOf(t, dir); d != nil || !strings.HasPrefix(why, tc.why) {
				t.Errorf("desk %v, %q", d != nil, why)
			}
		})
	}
}

func TestTerminalOf(t *testing.T) {
	t.Parallel()
	herdr := map[string]string{"HERDR_ENV": "1", "HERDR_SOCKET_PATH": herdrSocket}
	rex := map[string]string{"REX_BLOCK": "b"}
	both := map[string]string{"HERDR_ENV": "1", "HERDR_SOCKET_PATH": herdrSocket, "REX_BLOCK": "b"}
	for _, tc := range []struct {
		vars map[string]string
		set  string
		want terminalAt
	}{
		{herdr, "", terminalAt{kind: "herdr", inside: true, socket: herdrSocket}},
		{rex, "", terminalAt{kind: "rex", inside: true}},
		{both, "", terminalAt{missing: app.NudgeTwo}},
		{nil, "", terminalAt{missing: app.NudgeNoTerminal}},
		{both, "herdr", terminalAt{kind: "herdr", inside: true, socket: herdrSocket}},
		{both, "rex", terminalAt{kind: "rex", inside: true}},
		{nil, "herdr", terminalAt{kind: "herdr"}},
		{rex, "herdr", terminalAt{kind: "herdr"}},
		{map[string]string{"REX_BLOCK": "b", "REX_SERVER": "unix:///a%20b/s.sock"}, "", terminalAt{kind: "rex", inside: true, socket: "/a b/s.sock"}},
		{map[string]string{"REX_SERVER": "ssh://devbox"}, "rex", terminalAt{kind: "rex", far: true}},
		{map[string]string{"REX_SERVER": "devbox"}, "rex", terminalAt{kind: "rex", far: true}},
		// A server that is not said, or not of its form: the user chooses.
		{map[string]string{"HERDR_ENV": "1"}, "", terminalAt{kind: "herdr"}},
		{map[string]string{"HERDR_ENV": "1", "HERDR_SOCKET_PATH": "herdr.sock"}, "", terminalAt{kind: "herdr"}},
		{map[string]string{"HERDR_SOCKET_PATH": herdrSocket}, "herdr", terminalAt{kind: "herdr"}},
	} {
		if got := terminalOf(env.Map(tc.vars), tc.set); got != tc.want {
			t.Errorf("%v, %q: %+v, want %+v", tc.vars, tc.set, got, tc.want)
		}
	}
}

// Which repository a folder is in, by git's files alone.
func TestRepoPlaces(t *testing.T) {
	t.Parallel()
	base := realTemp(t)
	at := func(p ...string) string { return filepath.Join(append([]string{base}, p...)...) }
	mkdir := func(p string) string {
		t.Helper()
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	mkRepo(t, at("api"))
	mkRepo(t, at("web"))
	mkRepo(t, at("api", "inner"))
	gitRun(t, at("api"), "worktree", "add", "-q", "-b", "side", at("wt"))
	gitRun(t, at("api"), "worktree", "add", "-q", "-b", "in", at("api", "wts", "in"))
	gitRun(t, "", "clone", "-q", "--bare", at("api"), at("bare.git"))
	gitRun(t, at("api"), "-c", "protocol.file.allow=always", "submodule", "add", "-q", at("web"), "sub")
	mkdir(at("api", "deep", "er"))
	mkdir(at("wt", "deep"))
	mkdir(at("out"))
	mkdir(at("api", "plain", ".git")) // (no repository: git goes on up)
	mkdir(at("broken"))
	write(t, at("broken", ".git"), "nonsense\n")
	mkdir(at("dangling"))
	write(t, at("dangling", ".git"), "gitdir: "+at("nowhere")+"\n")
	mkdir(at("long"))
	write(t, at("long", ".git"), "gitdir: /"+strings.Repeat("a", 5000)+"\n")
	for from, to := range map[string]string{"link-in": at("api", "deep"), "api/link-out": at("web")} {
		if err := os.Symlink(to, at(from)); err != nil {
			t.Fatal(err)
		}
	}
	common := at("api", ".git")
	for folder, want := range map[string]string{
		"api": "yes", "api/deep/er": "yes", "wt": "yes", "wt/deep": "yes", "api/wts/in": "yes", "link-in": "yes", "api/plain": "yes", "api/.git": "yes",
		"web": "no", "api/inner": "no", "out": "no", "api/link-out": "no", "api/sub": "no", "bare.git": "no",
		"broken": "unknown", "dangling": "unknown", "long": "unknown", "gone": "unknown",
	} {
		in, err := repoPlaces{}.InRepo(common, at(folder))
		got := map[bool]string{true: "yes", false: "no"}[in]
		if err != nil {
			got = "unknown"
		}
		if got != want {
			t.Errorf("%s: %s, want %s (%v)", folder, got, want, err)
		}
	}
	if in, err := (repoPlaces{}).InRepo(at("bare.git"), at("bare.git", "refs")); err != nil || !in {
		t.Errorf("in a bare repository: %v, %v", in, err)
	}
	if p := (repoPlaces{}); !p.Within(at("api"), at("link-in")) || p.Within(at("api"), at("api", "link-out")) || p.Within(at("ap"), at("api")) {
		t.Error("Within")
	}
}
