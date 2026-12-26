//go:build unix

package herdr

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testsupport/fakeherdr"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

const socket = "/run/herdr/test.sock"

var ctx = context.Background()

func client(t *testing.T) (*Client, *fakeherdr.Fake, string) {
	t.Helper()
	f := fakeherdr.New(t)
	vars := f.Env(testenv.Vars(t))
	vars["HERDR_ENV"], vars["HERDR_PANE_ID"], vars["HERDR_SOCKET_PATH"] = "1", "w9:p9", "/other.sock"
	vars["HERDR_CONFIG_PATH"], vars["HERDR_SESSION"] = "/conf/herdr.toml", "other"
	vars["GH_TOKEN"], vars["GITHUB_TOKEN"] = "not-for-herdr", "not-for-herdr"
	return New(env.Map(vars), vars["HOME"]), f, vars["HOME"]
}

func screen(id, extra string) string {
	return fmt.Sprintf(`{"pane_id":%q,"terminal_id":"term-%s","tab_id":"w1:t1","workspace_id":"w1"%s}`, id, strings.ReplaceAll(id, ":", "-"), extra)
}

func ok(result string) fakeherdr.Answer {
	return fakeherdr.Answer{Out: `{"id":"cli","result":` + result + "}\n"}
}

func fail(code string) fakeherdr.Answer {
	return fakeherdr.Answer{Err: fmt.Sprintf(`{"error":{"code":%q,"message":"why\u001b[31m not"},"id":"cli"}`, code) + "\n", Code: 1}
}

// Each command is run with just these arguments, in the home folder, with nothing on its
// standard input, and of herdr's variables only the config's place and the socket asked for.
func TestCommands(t *testing.T) {
	t.Parallel()
	c, f, home := client(t)
	f.Answer("status server", fakeherdr.Answer{Out: `{"running":true,"socket":"` + socket + `","new_key":1}`})
	f.Answer("agent list", ok(`{"type":"agent_list","agents":[`+screen("w1:p1",
		`,"agent":"claude","agent_status":"idle","focused":true,"cwd":"/a","foreground_cwd":"/a/b","terminal_title_stripped":"T","name":"n"`)+`]}`))
	f.Answer("pane list", ok(`{"type":"pane_list","panes":[`+screen("w1:p1", "")+","+screen("w1:p2", `,"label":"L"`)+`]}`))
	f.Answer("tab list", ok(`{"tabs":[{"tab_id":"w1:t1","label":"main"},{"tab_id":"--x","label":"bad"}]}`))
	f.Answer("agent get", ok(`{"agent":`+screen("w1:p1", `,"agent":"claude","agent_status":"pondering"`)+`}`))
	f.Answer("pane process-info", ok(`{"process_info":{"foreground_process_group_id":42,"shell_pid":7,"foreground_processes":[{"argv":["secret"]}]}}`))
	f.Answer("pane send-text", fakeherdr.Answer{})
	f.Answer("agent prompt", ok(`{"type":"agent_prompted"}`))

	if got, err := c.Server(ctx); err != nil || got != socket {
		t.Errorf("Server = %q, %v", got, err)
	}
	l, err := c.Agents(ctx, socket)
	want := Screen{ID: "w1:p1", Terminal: "term-w1-p1", Tab: "w1:t1", Workspace: "w1", Agent: "claude", Status: Idle,
		Focused: true, Cwd: "/a", ForegroundCwd: "/a/b", Title: "T", Name: "n"}
	if err != nil || !l.Whole || !slices.Equal(l.Screens, []Screen{want}) {
		t.Errorf("Agents = %+v, %v", l, err)
	}
	if l, err = c.Panes(ctx, socket); err != nil || len(l.Screens) != 2 || l.Screens[1].Label != "L" || l.Screens[1].Status != Unknown {
		t.Errorf("Panes = %+v, %v", l, err)
	}
	if tabs, err := c.Tabs(ctx, socket); err != nil || !slices.Equal(tabs, []Tab{{ID: "w1:t1", Label: "main"}}) {
		t.Errorf("Tabs = %+v, %v", tabs, err)
	}
	if s, err := c.Agent(ctx, socket, "w1:p1"); err != nil || s.Status != Unknown || s.Agent != "claude" {
		t.Errorf("Agent = %+v, %v (a state not known is unknown)", s, err)
	}
	if fr, err := c.Front(ctx, socket, "w1:p1"); err != nil || fr != (Front{Group: 42}) {
		t.Errorf("Front = %+v, %v", fr, err)
	}
	const text = "レビューを; $(x) 受け取って "
	if err := c.Paste(ctx, socket, "w1:p1", text); err != nil {
		t.Error(err)
	}
	if err := c.Submit(ctx, socket, "w1:p1", text); err != nil {
		t.Error(err)
	}

	wantArgs := [][]string{
		{"status", "server", "--json"}, {"agent", "list"}, {"pane", "list"}, {"tab", "list"}, {"agent", "get", "w1:p1"},
		{"pane", "process-info", "--pane", "w1:p1"}, {"pane", "send-text", "w1:p1", text}, {"agent", "prompt", "w1:p1", text},
	}
	calls := f.Calls()
	if len(calls) != len(wantArgs) {
		t.Fatalf("%d runs, want %d", len(calls), len(wantArgs))
	}
	realHome, _ := filepath.EvalSymlinks(home)
	for i, call := range calls {
		if !slices.Equal(call.Args, wantArgs[i]) {
			t.Errorf("run %d: %q, want %q", i, call.Args, wantArgs[i])
		}
		if d, _ := filepath.EvalSymlinks(call.Dir); d != realHome || call.Stdin != 0 {
			t.Errorf("run %d: in %s, %d bytes of input", i, call.Dir, call.Stdin)
		}
		wantEnv := []string{"HERDR_CONFIG_PATH=/conf/herdr.toml", "PWD=" + home}
		if i > 0 {
			wantEnv = append(wantEnv, "HERDR_SOCKET_PATH="+socket)
		}
		slices.Sort(wantEnv)
		got := slices.Sorted(slices.Values(call.Env))
		if !slices.Equal(got, wantEnv) {
			t.Errorf("run %d: environment %q, want %q", i, got, wantEnv)
		}
	}
}

func TestServerNotRunning(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		out  string
		want error
	}{
		"stopped":  {`{"running":false,"socket":"` + socket + `"}`, ErrNoServer},
		"relative": {`{"running":true,"socket":"herdr.sock"}`, ErrAnswer},
		"long":     {`{"running":true,"socket":"/` + strings.Repeat("a", 256) + `"}`, ErrAnswer},
		"control":  {`{"running":true,"socket":"/a\u001b[1m"}`, ErrAnswer},
		"lines":    {`{"running":true,"socket":"/a\nb"}`, ErrAnswer},
		"broken":   {`{"running":tr`, ErrAnswer},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, f, _ := client(t)
			f.Answer("status server", fakeherdr.Answer{Out: tc.out})
			if got, err := c.Server(ctx); !errors.Is(err, tc.want) || got != "" {
				t.Errorf("Server = %q, %v, want %v", got, err, tc.want)
			}
		})
	}
}

// A list that is too long, or has a screen not of its form, says that it is not whole.
func TestListsNotWhole(t *testing.T) {
	t.Parallel()
	c, f, _ := client(t)
	many := make([]string, MaxScreens+1)
	for i := range many {
		many[i] = screen(fmt.Sprintf("w1:p%d", i+1), "")
	}
	for name, tc := range map[string]struct {
		lines []string
		n     int
		whole bool
	}{
		"just the most": {many[:MaxScreens], MaxScreens, true},
		"one more":      {many, MaxScreens, false},
		"an option":     {[]string{screen("-p1", ""), many[1]}, 1, false},
		"a space":       {[]string{screen("w1 p1", "")}, 0, false},
		"long":          {[]string{screen(strings.Repeat("p", 65), "")}, 0, false},
		"not a screen":  {[]string{`7`, many[1]}, 1, false},
		"control agent": {[]string{screen("w1:p1", `,"agent":"cl\u001baude"`)}, 0, false},
	} {
		f.Answer("pane list", ok(`{"panes":[`+strings.Join(tc.lines, ",")+`]}`))
		l, err := c.Panes(ctx, socket)
		if err != nil || len(l.Screens) != tc.n || l.Whole != tc.whole {
			t.Errorf("%s: %d screens, whole %v, %v", name, len(l.Screens), l.Whole, err)
		}
	}
}

func TestReadFailures(t *testing.T) {
	t.Parallel()
	c, f, _ := client(t)
	for name, tc := range map[string]struct {
		a    fakeherdr.Answer
		want error
	}{
		"not JSON":    {fakeherdr.Answer{Out: "hello"}, ErrAnswer},
		"no result":   {fakeherdr.Answer{Out: "{}"}, ErrAnswer},
		"null result": {ok("null"), ErrAnswer},
		"no list":     {ok(`{"panes":7}`), ErrAnswer},
		"too much":    {fakeherdr.Answer{Big: maxList + 1}, ErrStopped},
		"no words":    {fakeherdr.Answer{Code: 3}, ErrAnswer},
		"gone":        {fail("pane_not_found"), ErrGone},
	} {
		f.Answer("pane list", tc.a)
		if _, err := c.Panes(ctx, socket); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	f.Answer("pane list", fail("odd"))
	var fl *Failure
	if _, err := c.Panes(ctx, socket); !errors.As(err, &fl) || fl.Message.String() != "why[31m not" {
		t.Errorf("herdr's words: %v", err)
	}
	f.Answer("pane process-info", ok(`{"process_info":{"foreground_process_group_id":7,"shell_pid":7}}`), ok(`{"process_info":{"foreground_process_group_id":7}}`))
	if fr, err := c.Front(ctx, socket, "w1:p1"); err != nil || fr != (Front{Group: 7, Shell: true}) {
		t.Errorf("a shell in front: %+v, %v", fr, err)
	}
	if fr, err := c.Front(ctx, socket, "w1:p1"); err != nil || fr != (Front{}) {
		t.Errorf("not known: %+v, %v", fr, err)
	}
}

// A command that puts text is run once, whatever it answers, and one that does not tell how
// it ended is ErrUnsure.
func TestPutIsNotRunAgain(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		a    fakeherdr.Answer
		want error
	}{
		"blocked":    {fail("agent_blocked"), ErrBlocked},
		"gone":       {fail("agent_not_found"), ErrGone},
		"not ready":  {fail("agent_not_ready"), ErrGone},
		"no words":   {fakeherdr.Answer{Code: 1}, ErrUnsure},
		"not JSON":   {fakeherdr.Answer{Out: "what"}, ErrUnsure},
		"null":       {ok("null"), ErrUnsure},
		"too much":   {fakeherdr.Answer{Big: maxSmall + 1}, ErrUnsure},
		"never ends": {fakeherdr.Answer{Hang: true}, ErrUnsure},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, f, _ := client(t)
			if tc.a.Hang {
				// (the real clock: what is seen is that the program is stopped at its time)
				c.write = 500 * time.Millisecond
			}
			f.Answer("pane send-text", tc.a)
			f.Answer("agent prompt", tc.a)
			if err := c.Paste(ctx, socket, "w1:p1", "x"); !errors.Is(err, tc.want) {
				t.Errorf("Paste: %v, want %v", err, tc.want)
			}
			if err := c.Submit(ctx, socket, "w1:p1", "x"); !errors.Is(err, tc.want) {
				t.Errorf("Submit: %v, want %v", err, tc.want)
			}
			if n := len(f.Calls()); !tc.a.Hang && n != 2 || n > 2 {
				t.Errorf("%d runs, want one each", n)
			}
		})
	}
}

// What is not an id, a text or a socket never reaches herdr.
func TestNothingIsRunWithABadArgument(t *testing.T) {
	t.Parallel()
	c, f, _ := client(t)
	for _, id := range []string{"", "-p1", "--help", "w1 p1", "w1:p1\n", "é", strings.Repeat("a", 65)} {
		_, err1 := c.Agent(ctx, socket, id)
		_, err2 := c.Front(ctx, socket, id)
		for _, err := range []error{err1, err2, c.Paste(ctx, socket, id, "x"), c.Submit(ctx, socket, id, "x")} {
			if !errors.Is(err, ErrBadID) {
				t.Errorf("id %q: %v", id, err)
			}
		}
	}
	for _, text := range []string{"", "-x", "--help", "a\nb", "a\rb", "a\tb", "a\x1b[1mb", "a\x00", "a\u202eb"} {
		if err := c.Paste(ctx, socket, "w1:p1", text); !errors.Is(err, ErrBadText) {
			t.Errorf("text %q: %v", text, err)
		}
	}
	for _, s := range []string{"", "herdr.sock", "/" + strings.Repeat("a", 256)} {
		if err := c.Paste(ctx, s, "w1:p1", "x"); !errors.Is(err, ErrNoServer) {
			t.Errorf("socket %q: %v", s, err)
		}
		if _, err := c.Agents(ctx, s); !errors.Is(err, ErrNoServer) {
			t.Errorf("socket %q: %v", s, err)
		}
	}
	if n := len(f.Calls()); n != 0 {
		t.Errorf("herdr was run %d times", n)
	}
}

func TestNoProgram(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	c := New(env.Map(map[string]string{"PATH": t.TempDir()}), home)
	if err := c.Paste(ctx, socket, "w1:p1", "x"); !errors.Is(err, ErrNoProgram) {
		t.Errorf("no program: %v", err)
	}
	// One that cannot be started is a sure failure: nothing was put anywhere.
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "herdr"), []byte("\x00not a program"), 0o755); err != nil {
		t.Fatal(err)
	}
	c = New(env.Map(map[string]string{"PATH": bin}), home)
	var fl *Failure
	if err := c.Paste(ctx, socket, "w1:p1", "x"); !errors.As(err, &fl) {
		t.Errorf("not a program: %v", err)
	}
	if err := New(env.Map(nil), "").Paste(ctx, socket, "w1:p1", "x"); !errors.Is(err, ErrNoHome) {
		t.Errorf("no home: %v", err)
	}
}
