//go:build unix

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/config"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/fakeherdr"
	"github.com/amasok/yugao/internal/tui"
)

// herdrWith is a herdr with yugao on w1:p1 and a claude on w1:p2 of the same tab, in dir, and
// e with it.
func herdrWith(t *testing.T, e env.Env, dir string) (*fakeherdr.Fake, env.Env) {
	t.Helper()
	f := fakeherdr.New(t)
	vars := map[string]string{}
	for _, kv := range e.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		vars[k] = v
	}
	f.Env(vars)
	vars["HERDR_ENV"], vars["HERDR_PANE_ID"], vars["HERDR_SOCKET_PATH"] = "1", "w1:p1", "/run/herdr/test.sock"
	ok := func(result string) fakeherdr.Answer {
		return fakeherdr.Answer{Out: `{"id":"cli","result":` + result + "}\n"}
	}
	screen := func(n int, extra string) string {
		return fmt.Sprintf(`{"pane_id":"w1:p%d","terminal_id":"term-%d","tab_id":"w1:t1","workspace_id":"w1","cwd":%q,"foreground_cwd":%q%s}`, n, n, dir, dir, extra)
	}
	front := func(group int) fakeherdr.Answer {
		return ok(fmt.Sprintf(`{"process_info":{"foreground_process_group_id":%d,"shell_pid":1}}`, group))
	}
	agent := screen(2, `,"agent":"claude","agent_status":"idle"`)
	f.Answer("agent list", ok(`{"agents":[`+agent+`]}`))
	f.Answer("pane list", ok(`{"panes":[`+screen(1, "")+","+agent+`]}`))
	f.Answer("agent get w1:p2", ok(`{"agent":`+agent+`}`))
	f.Answer("pane process-info --pane w1:p1", front(syscall.Getpgrp()))
	f.Answer("pane process-info --pane w1:p2", front(4242))
	f.Answer("pane send-text", fakeherdr.Answer{})
	f.Answer("agent prompt", ok(`{"type":"agent_prompted"}`))
	return f, env.Map(vars)
}

// put are the texts the fake was given for a screen.
func put(f *fakeherdr.Fake) []string {
	var out []string
	for _, c := range f.Calls() {
		if len(c.Args) > 1 && (c.Args[1] == "send-text" || c.Args[1] == "prompt") {
			out = append(out, strings.Join(c.Args, " "))
		}
	}
	return out
}

// nudgeTheme is what runTUI makes of the user's config.toml for the terminal.
func nudgeTheme(t *testing.T, x *e2e, toml string) (screenOptions, *fakeherdr.Fake) {
	t.Helper()
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "yugao")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(toml), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(x.env)
	if err != nil {
		t.Fatal(err)
	}
	f, e := herdrWith(t, x.env, x.repo.Dir)
	n, stop, refused := newNudge(context.Background(), e, x.repo.Dir, cfg)
	t.Cleanup(stop)
	if refused != "" {
		t.Fatal(refused)
	}
	return screenOptions{env: e, lang: i18n.Ja, theme: tui.ThemeFor(""), nudge: n}, f
}

// From config.toml and the store to herdr and back to the screen: s and y put the line in the
// screen of the agent near, and gn's window reads the same from the store.
func TestNudgeEndToEnd(t *testing.T) {
	cliInLang(t, i18n.Ja)
	x := newE2E(t)
	x.cli(t, "review", "start", "--title", "two を直す", "--body", "a.go の 2 行")
	s := x.open(t, false)
	ov, err := s.Query.Overview(context.Background(), actor.UserTUI, "feat/x")
	if err != nil {
		t.Fatal(err)
	}
	id := ov.ID
	if _, _, err := s.Review.StartThread(context.Background(), actor.UserTUI, app.CommentInput{Change: id, Body: "直して $(touch x)"}); err != nil {
		t.Fatal(err)
	}
	theme, herdr := nudgeTheme(t, x, "[agent]\nnotify = \"paste\"\n")
	r := x.startTUIWith(t, s, theme)
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.key("s")
	r.waitFor("(y/N)")
	if got := put(herdr); len(got) != 0 {
		t.Fatalf("put before y: %q", got)
	}
	r.key("y")
	r.waitFor("エージェントに渡しました ・ claude (w1:p2) に貼りました。その画面で Enter を押してください")
	want := "pane send-text w1:p2 レビューの指摘を yugao の wait_for_review で受け取って対応して: 変更 " + id + " "
	if got := put(herdr); len(got) != 1 || got[0] != want {
		t.Fatalf("put %q, want %q", got, want)
	}
	r.key("g", "n")
	r.waitFor("前に貼った一言がまだ受け取られていません")
	r.waitFor("変更 " + id)
	r.key("esc")
	r.stop()
	if got := put(herdr); len(got) != 1 {
		t.Errorf("put again: %q", got)
	}
}

// With "submit" the line, and Enter with it, reaches herdr only once y is pressed in gn's
// window.
func TestNudgeSubmitEndToEnd(t *testing.T) {
	cliInLang(t, i18n.Ja)
	x := newE2E(t)
	x.cli(t, "review", "start", "--title", "two を直す", "--body", "a.go の 2 行")
	s := x.open(t, false)
	ov, err := s.Query.Overview(context.Background(), actor.UserTUI, "feat/x")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Review.StartThread(context.Background(), actor.UserTUI, app.CommentInput{Change: ov.ID, Body: "直して"}); err != nil {
		t.Fatal(err)
	}
	theme, herdr := nudgeTheme(t, x, "[agent]\nnotify = \"submit\"\n")
	r := x.startTUIWith(t, s, theme)
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.key("s")
	r.waitFor("(y/N)")
	r.key("y")
	r.waitFor("エージェントに渡しました ・ claude (w1:p2) に送れます ・ gn で送る")
	if got := put(herdr); len(got) != 0 {
		t.Fatalf("put with no y in the window: %q", got)
	}
	r.key("g", "n")
	r.waitFor("y 貼って Enter を押す")
	r.key("y")
	r.waitFor("claude (w1:p2) に一言を送りました")
	r.stop()
	want := "agent prompt w1:p2 レビューの指摘を yugao の wait_for_review で受け取って対応して: 変更 " + ov.ID
	if got := put(herdr); len(got) != 1 || got[0] != want {
		t.Errorf("put %q, want %q", got, want)
	}
}

// Without the setting there is no Nudge, and herdr is not run.
func TestNudgeNotSet(t *testing.T) {
	cliInLang(t, i18n.Ja)
	x := newE2E(t)
	for _, toml := range []string{"", "[agent]\nnotify = \"wait\"\n"} {
		theme, herdr := nudgeTheme(t, x, toml)
		if theme.nudge != nil {
			t.Errorf("%q: a nudge", toml)
		}
		if o := repoOptions(x.open(t, false), theme); o.Nudge != nil || o.NudgeRepo != nil {
			t.Errorf("%q: the screens have a nudge", toml)
		}
		if n := len(herdr.Calls()); n != 0 {
			t.Errorf("%q: herdr ran %d times", toml, n)
		}
	}
}
