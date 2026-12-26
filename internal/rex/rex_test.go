//go:build unix

package rex

import (
	"context"
	"encoding/json"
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

const (
	socket   = "/run/a b/rex.sock"
	address  = "unix:///run/a%20b/rex.sock"
	instance = "68eabefd-f99f-490e-a8da-c99aae115bdf"
	host     = "8d700009-c65b-44ca-a99e-5ed7d1807aca"
	session1 = "session:01a2af7a-e8e2-7d94-bd89-36bea2dfea99"
	window1  = "window:01a2af7a-e914-7a6f-91ad-e679eae663a4"
	block1   = "block:01a2af7a-e8e3-70b3-a399-a108e6dbb35b"
	block2   = "block:01a2af7b-3225-72ab-b6ef-504b382f274f"
)

var (
	ctx    = context.Background()
	server = Server{Socket: socket, Instance: instance, Host: host}
)

type answer = fakeherdr.Answer

func client(t *testing.T) (*Client, *fakeherdr.Fake, string) {
	t.Helper()
	f := fakeherdr.NewRex(t)
	vars := f.Env(testenv.Vars(t))
	vars["REX_BLOCK"], vars["REX_SERVER"], vars["REX_CLIENT"], vars["REX_CONFIG"] = block2, "unix:///other.sock", "mac", "/conf/init.lua"
	vars["GH_TOKEN"], vars["GITHUB_TOKEN"] = "not-for-rex", "not-for-rex"
	f.Answer("whoami", whoami(address, instance))
	return New(env.Map(vars), vars["HOME"]), f, vars["HOME"]
}

func whoami(endpoint, instance string) answer {
	return answer{Out: fmt.Sprintf(`{"endpoint":%q,"instance_id":%q,"host_id":%q,"new_key":1}`, endpoint, instance, host)}
}

func proc(pid int, name, more string) string {
	return fmt.Sprintf(`{"pid":%d,"user_id":501,"name":%q%s}`, pid, name, more)
}

// front is a program started from the shell zsh under login.
func front(p string) answer {
	return answer{Out: `{"last_exit":null,"child":` + proc(1, "login", "") + `,"foreground":` + p +
		`,"ancestors":[` + proc(2, "zsh", `,"argv0":"-zsh"`) + `,` + proc(1, "login", "") + `]}`}
}

func record(state string, pid int, name string) string {
	return fmt.Sprintf(`{"state":%q,"app":"x","msg":"m","updated_at":"2026-12-26T08:13:36+09:00","owner":{"pid":%d,"name":%q}}`, state, pid, name)
}

func records(rs ...string) answer { return answer{Out: `{"records":[` + strings.Join(rs, ",") + `]}`} }

// agentFront answers as Claude Code in front of block1, in state.
func agentFront(f *fakeherdr.Fake, state string) {
	f.Answer("block call -b "+block1+" process", front(proc(7, "claude.exe", `,"argv0":"claude","cwd":"/a"`)))
	f.Answer("block call -b "+block1+" program_status", records(record(state, 7, "claude.exe")))
}

// Each command is run with just these arguments, on the server asked for and never starting
// one, in the home folder, with nothing on its standard input and of rex's variables only the
// config's place.
func TestCommands(t *testing.T) {
	t.Parallel()
	c, f, home := client(t)
	agentFront(f, "idle")
	f.Answer("ls", answer{Out: `{"sessions":[{"session_id":"` + session1 + `","label":"x"}]}`})
	f.Answer("session inspect", answer{Out: `{"session_id":"` + session1 + `","windows":[]}`})
	f.Answer("block call -b "+block1+" title", answer{Out: `{"title":"T"}`})
	f.Answer("api call", answer{Out: `{}`})
	f.Answer("block call -b "+block1+" input", answer{Out: `{}`})

	if sv, err := c.Server(ctx, ""); err != nil || sv != server {
		t.Errorf("Server = %+v, %v", sv, err)
	}
	if ids, whole, err := c.Sessions(ctx, server); err != nil || !whole || !slices.Equal(ids, []string{session1}) {
		t.Errorf("Sessions = %q, %v, %v", ids, whole, err)
	}
	if _, err := c.Session(ctx, server, session1); err != nil {
		t.Error(err)
	}
	if s, err := c.Title(ctx, server, block1); err != nil || s != "T" {
		t.Errorf("Title = %q, %v", s, err)
	}
	const text = `レビューを; $(x) "受け取って" `
	if err := c.Paste(ctx, server, block1, text); err != nil {
		t.Error(err)
	}
	if err := c.Submit(ctx, server, block1, text); err != nil {
		t.Error(err)
	}

	at := "--server=" + address
	looks := [][]string{{at, "whoami", "--json"}, {at, "block", "call", "-b", block1, "process"}, {at, "block", "call", "-b", block1, "program_status"}}
	want := [][]string{{"whoami", "--json"}, {at, "ls", "--json"}, {at, "session", "inspect", session1, "--json"}, {at, "block", "call", "-b", block1, "title"}}
	want = append(append(want, looks...), []string{at, "api", "call", "-s", block1, "block.event"})
	want = append(append(want, looks...), []string{at, "block", "call", "-b", block1, "input"})
	calls := f.Calls()
	if len(calls) != len(want) {
		t.Fatalf("%d runs, want %d", len(calls), len(want))
	}
	realHome, _ := filepath.EvalSymlinks(home)
	for i, call := range calls {
		args := call.Args
		if last := len(args) - 1; strings.HasPrefix(args[last], "{") {
			var got, body any
			w := `{"parts":[{"paste":%s},{"key":"enter"}]}`
			if args[last-1] == "block.event" {
				w = `{"block_id":"` + block1 + `","event":{"type":"paste","payload":{"text":%s}}}`
			}
			b, _ := json.Marshal(text)
			if json.Unmarshal([]byte(args[last]), &got) != nil || json.Unmarshal(fmt.Appendf(nil, w, b), &body) != nil || fmt.Sprint(got) != fmt.Sprint(body) {
				t.Errorf("run %d: %s", i, args[last])
			}
			args = args[:last]
		}
		if !slices.Equal(args, append([]string{"--autostart=false"}, want[i]...)) {
			t.Errorf("run %d: %q, want %q", i, args, want[i])
		}
		if d, _ := filepath.EvalSymlinks(call.Dir); d != realHome || call.Stdin != 0 {
			t.Errorf("run %d: in %s, %d bytes of input", i, call.Dir, call.Stdin)
		}
		if got := slices.Sorted(slices.Values(call.Env)); !slices.Equal(got, []string{"PWD=" + home, "REX_CONFIG=/conf/init.lua"}) {
			t.Errorf("run %d: environment %q", i, got)
		}
	}
}

func TestServer(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		socket string
		a      answer
		want   error
	}{
		"another machine":  {"", whoami("https://devbox:7000", instance), ErrFar},
		"ssh":              {"", whoami("ssh://devbox", instance), ErrFar},
		"a host in it":     {"", whoami("unix://devbox/s.sock", instance), ErrFar},
		"relative":         {"", whoami("unix:s.sock", instance), ErrFar},
		"control":          {"", whoami("unix:///a%1b[1m", instance), ErrFar},
		"no address":       {"", answer{Out: `{}`}, ErrAnswer},
		"not an instance":  {"", whoami(address, "1"), ErrAnswer},
		"another answered": {"/run/other.sock", whoami(address, instance), ErrAnswer},
		"not running":      {socket, answer{Code: 4, Err: "Error: no Rex server is running"}, ErrNoServer},
		"relative socket":  {"s.sock", whoami(address, instance), ErrNoServer},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, f, _ := client(t)
			f.Answer("whoami", tc.a)
			if sv, err := c.Server(ctx, tc.socket); !errors.Is(err, tc.want) || sv != (Server{}) {
				t.Errorf("%+v, %v, want %v", sv, err, tc.want)
			}
		})
	}
	if sv, ok := ParseServer(server.String()); !ok || sv.Socket != socket || sv.Instance != instance {
		t.Errorf("ParseServer = %+v, %v", sv, ok)
	}
	for _, v := range []string{"", socket, socket + "#1", "rel#" + instance, "#" + instance} {
		if _, ok := ParseServer(v); ok {
			t.Errorf("%q is a server", v)
		}
	}
}

func inspect(clients string, blocks ...string) answer {
	return answer{Out: `{"session_id":"` + session1 + `","active_window_id":"` + window1 + `","windows":[{"window_id":"` + window1 +
		`","label":"Tab","focused_block_id":"` + block1 + `","layers":[{"blocks":[` + strings.Join(blocks, ",") + `]}]}],"clients":[` + clients + `]}`}
}

func block(id, label, creator string) string {
	return fmt.Sprintf(`{"block_id":%q,"label":%q,"creator_name":%q,"flavor":"com.superlogical.terminal.shell","host_id":%q}`, id, label, creator, host)
}

func TestSession(t *testing.T) {
	t.Parallel()
	c, f, _ := client(t)
	const app, cli, odd = `{"info":{"kind":"app"}}`, `{"info":{"kind":"cli"}}`, `{"info":{}}`
	one, two := block(block1, "shell", terminalBlock), block(block2, "Tests", terminalBlock)
	for name, tc := range map[string]struct {
		a       answer
		n       int
		focused bool
		whole   bool
	}{
		"seen":            {inspect(cli+","+app, one, two), 2, true, true},
		"by rex only":     {inspect(cli, one, two), 2, false, true},
		"not known whose": {inspect(odd, one, two), 2, true, true},
		"not a terminal":  {inspect(app, one, block(block2, "", "com.superlogical.browser")), 1, true, true},
		"a short id":      {inspect(app, one, block("block:ab", "", terminalBlock)), 1, true, false},
	} {
		f.Answer("session inspect", tc.a)
		s, err := c.Session(ctx, server, block1)
		if err != nil || len(s.Blocks) != tc.n || s.Whole != tc.whole {
			t.Errorf("%s: %+v, %v", name, s, err)
			continue
		}
		want := Block{ID: block1, Window: window1, Session: session1, Host: host, WindowLabel: "Tab", Focused: tc.focused}
		if s.Blocks[0] != want || tc.n == 2 && (s.Blocks[1].Label != "Tests" || s.Blocks[1].Focused) {
			t.Errorf("%s: %+v", name, s.Blocks)
		}
	}
}

// What is in front of a screen, and whether it is an agent, by its name alone.
func TestProgram(t *testing.T) {
	t.Parallel()
	c, f, _ := client(t)
	only := func(p string) answer { return answer{Out: `{"child":` + p + `,"foreground":` + p + `}`} }
	for name, tc := range map[string]struct {
		a     answer
		agent string
		shell bool
		pid   int
	}{
		"claude":            {front(proc(7, "claude.exe", `,"argv0":"claude"`)), "claude", false, 7},
		"codex by its path": {front(proc(7, "codex", `,"argv0":"/opt/bin/codex"`)), "codex", false, 7},
		"a script":          {front(proc(7, "node", `,"argv0":"node","script":"/x/bin/codex"`)), "codex", false, 7},
		"the screen's own":  {only(proc(7, "claude.exe", `,"argv0":"claude"`)), "claude", false, 7},
		"another program":   {front(proc(7, "vim", `,"argv0":"vim"`)), "", false, 7},
		"nearly":            {front(proc(7, "claude-wrap", `,"argv0":"my-codex","script":"/claude/x.js"`)), "", false, 7},
		"another shell":     {front(proc(7, "bash", `,"argv0":"bash"`)), "", true, 7},
		"another's own":     {only(proc(7, "vim", "")), "", true, 7},
		"the shell": {answer{Out: `{"child":` + proc(1, "login", "") + `,"foreground":` + proc(2, "odd-shell", "") +
			`,"ancestors":[` + proc(1, "login", "") + `]}`}, "", true, 2},
		"ended":    {answer{Out: `{"last_exit":{"exit_code":0},"home":"/h"}`}, "", false, 0},
		"no group": {front(proc(0, "claude", "")), "", false, 0},
	} {
		f.Answer("block call -b "+block1+" process", tc.a)
		p, err := c.Program(ctx, server, block1)
		if err != nil || p.Agent != tc.agent || p.Shell != tc.shell || p.PID != tc.pid {
			t.Errorf("%s: %+v, %v", name, p, err)
		}
	}
	f.Answer("block call -b "+block1+" process", answer{Out: `{"child":` + proc(1, "zsh", "") + `}`})
	if p, err := c.Program(ctx, server, block1); !errors.Is(err, ErrAnswer) {
		t.Errorf("something not told runs: %+v, %v", p, err)
	}
	f.Answer("block call -b "+block1+" process", answer{Out: `{"child":` + proc(1, "zsh", `,"cwd":"/c"`) + `,"foreground":` + proc(7, "claude", `,"cwd":"rel"`) + `}`})
	if p, err := c.Program(ctx, server, block1); err != nil || p.ChildCwd != "/c" || p.Cwd != "" {
		t.Errorf("folders: %+v, %v", p, err)
	}
}

func TestStatus(t *testing.T) {
	t.Parallel()
	c, f, _ := client(t)
	me := func(state string) string { return record(state, 7, "claude") }
	for name, tc := range map[string]struct {
		a    answer
		want string
	}{
		"idle":                     {records(me("idle")), Idle},
		"done":                     {records(me("idle"), me("done")), Done},
		"a worker works":           {records(me("idle"), me("working")), Working},
		"one waits":                {records(me("working"), me("blocked"), me("idle")), Blocked},
		"none":                     {records(), Unknown},
		"error":                    {records(me("error")), Unknown},
		"error and idle":           {records(me("idle"), me("error")), Unknown},
		"not known":                {records(me("pondering"), me("idle")), Unknown},
		"another process's":        {records(record("idle", 8, "claude")), Unknown},
		"the number used again":    {records(record("idle", 7, "zsh")), Unknown},
		"one gone waited":          {records(record("blocked", 8, "claude"), me("idle")), Idle},
		"it waits, renamed":        {records(record("blocked", 7, "node"), me("idle")), Blocked},
		"no owner":                 {records(`{"state":"idle"}`), Unknown},
		"whoever waits, no owner":  {records(`{"state":"blocked"}`, me("idle")), Blocked},
		"owner of the unknown pid": {records(record("idle", 0, "claude")), Unknown},
	} {
		f.Answer("block call -b "+block1+" program_status", tc.a)
		if s, err := c.Status(ctx, server, block1, Program{PID: 7, Name: "claude"}); err != nil || s != tc.want {
			t.Errorf("%s: %q, %v, want %q", name, s, err, tc.want)
		}
	}
}

func TestReadFailures(t *testing.T) {
	t.Parallel()
	c, f, _ := client(t)
	for name, tc := range map[string]struct {
		a    answer
		want error
	}{
		"not JSON":   {answer{Out: "hello"}, ErrAnswer},
		"null":       {answer{Out: "null"}, ErrAnswer},
		"no list":    {answer{Out: "{}"}, ErrAnswer},
		"too much":   {answer{Big: maxList + 1}, ErrStopped},
		"no words":   {answer{Code: 1}, ErrAnswer},
		"gone":       {answer{Code: 3, Err: "Error: not found"}, ErrGone},
		"no server":  {answer{Code: 4, Err: "Error: none"}, ErrNoServer},
		"both waves": {answer{Err: strings.Repeat("x", maxSmall+1)}, ErrStopped},
	} {
		f.Answer("ls", tc.a)
		if _, _, err := c.Sessions(ctx, server); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	f.Answer("ls", answer{Code: 1, Err: "Error: why\x1b[31m not\n"})
	var fl *Failure
	if _, _, err := c.Sessions(ctx, server); !errors.As(err, &fl) || fl.Message.String() != "why[31m not" {
		t.Errorf("rex's words: %v", err)
	}
}

// putCalls are the runs that put text.
func putCalls(f *fakeherdr.Fake) (n int) {
	for _, call := range f.Calls() {
		if slices.Contains(call.Args, "block.event") || slices.Contains(call.Args, "input") {
			n++
		}
	}
	return n
}

// A command that puts text is run once, whatever it answers, and one that does not tell how
// it ended is ErrUnsure.
func TestPutIsNotRunAgain(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		a    answer
		want error
	}{
		"gone":           {answer{Code: 3, Err: "Error: block not found"}, ErrGone},
		"no server":      {answer{Code: 4, Err: "Error: none"}, ErrUnsure},
		"no such method": {answer{Code: 1, Err: `Error: block x has no method "input"; methods: write`}, ErrOld},
		"other words":    {answer{Code: 1, Err: "Error: the connection was lost"}, ErrUnsure},
		"no words":       {answer{Code: 1}, ErrUnsure},
		"not JSON":       {answer{Out: "what"}, ErrUnsure},
		"null":           {answer{Out: "null"}, ErrUnsure},
		"too much":       {answer{Big: maxSmall + 1}, ErrUnsure},
		"never ends":     {answer{Hang: true}, ErrUnsure},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, f, _ := client(t)
			if tc.a.Hang {
				// (the real clock: what is seen is that the program is stopped at its time)
				c.write = 500 * time.Millisecond
			}
			agentFront(f, "idle")
			f.Answer("api call", tc.a)
			f.Answer("block call -b "+block1+" input", tc.a)
			if err := c.Paste(ctx, server, block1, "x"); !errors.Is(err, tc.want) {
				t.Errorf("Paste: %v, want %v", err, tc.want)
			}
			if err := c.Submit(ctx, server, block1, "x"); !errors.Is(err, tc.want) {
				t.Errorf("Submit: %v, want %v", err, tc.want)
			}
			if n := putCalls(f); !tc.a.Hang && n != 2 || n > 2 {
				t.Errorf("%d runs, want one each", n)
			}
		})
	}
}

// Right before it puts text it looks once more: on another run of the server, a shell, an
// ended program or one that waits for an answer, nothing is put.
func TestPutLooksFirst(t *testing.T) {
	t.Parallel()
	process, status := "block call -b "+block1+" process", "block call -b "+block1+" program_status"
	for name, tc := range map[string]struct {
		set           func(f *fakeherdr.Fake)
		paste, submit error
	}{
		"working":        {func(f *fakeherdr.Fake) { agentFront(f, "working") }, nil, nil},
		"waits":          {func(f *fakeherdr.Fake) { agentFront(f, "blocked") }, ErrBlocked, ErrBlocked},
		"no state":       {func(f *fakeherdr.Fake) { f.Answer(status, records()) }, nil, ErrBlocked},
		"not an agent":   {func(f *fakeherdr.Fake) { f.Answer(process, front(proc(7, "vim", ""))) }, nil, ErrGone},
		"a shell":        {func(f *fakeherdr.Fake) { f.Answer(process, front(proc(7, "zsh", ""))) }, ErrGone, ErrGone},
		"ended":          {func(f *fakeherdr.Fake) { f.Answer(process, answer{Out: `{}`}) }, ErrGone, ErrGone},
		"started again":  {func(f *fakeherdr.Fake) { f.Answer("whoami", whoami(address, host)) }, ErrGone, ErrGone},
		"another server": {func(f *fakeherdr.Fake) { f.Answer("whoami", whoami("unix:///x.sock", instance)) }, ErrAnswer, ErrAnswer},
		"cannot be read": {func(f *fakeherdr.Fake) { f.Answer(status, answer{Out: "x"}) }, ErrAnswer, ErrAnswer},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, f, _ := client(t)
			agentFront(f, "idle")
			f.Answer("api call", answer{Out: `{}`})
			f.Answer("block call -b "+block1+" input", answer{Out: `{}`})
			tc.set(f)
			n := 0
			for _, x := range []struct {
				put  func(context.Context, Server, string, string) error
				want error
			}{{c.Paste, tc.paste}, {c.Submit, tc.submit}} {
				if err := x.put(ctx, server, block1, "x"); !errors.Is(err, x.want) {
					t.Errorf("%v, want %v", err, x.want)
				}
				if x.want == nil {
					n++
				}
			}
			if got := putCalls(f); got != n {
				t.Errorf("put %d times, want %d", got, n)
			}
		})
	}
}

// What is not a whole id, a text or a server never reaches rex.
func TestNothingIsRunWithABadArgument(t *testing.T) {
	t.Parallel()
	c, f, _ := client(t)
	for _, id := range []string{"", "-b", "ab35b", "block:ab35b", "Tests", session1, strings.ToUpper(block1), block1 + "\n", block1[len("block:"):]} {
		_, err1 := c.Program(ctx, server, id)
		_, err2 := c.Status(ctx, server, id, Program{})
		_, err3 := c.Title(ctx, server, id)
		for _, err := range []error{err1, err2, err3, c.Paste(ctx, server, id, "x"), c.Submit(ctx, server, id, "x")} {
			if !errors.Is(err, ErrBadID) {
				t.Errorf("id %q: %v", id, err)
			}
		}
		if _, err := c.Session(ctx, server, id); id != session1 && !errors.Is(err, ErrBadID) {
			t.Errorf("session %q: %v", id, err)
		}
	}
	n := len(f.Calls()) // (the one of session1)
	for _, text := range []string{"", "-x", "a\nb", "a\rb", "a\tb", "a\x1b[201~b", "a\x00", "a\u202eb"} {
		if err := c.Paste(ctx, server, block1, text); !errors.Is(err, ErrBadText) {
			t.Errorf("text %q: %v", text, err)
		}
	}
	for _, s := range []string{"", "rex.sock", "/" + strings.Repeat("a", 200)} {
		sv := Server{Socket: s, Instance: instance}
		if err := c.Paste(ctx, sv, block1, "x"); !errors.Is(err, ErrNoServer) {
			t.Errorf("socket %q: %v", s, err)
		}
		if _, _, err := c.Sessions(ctx, sv); !errors.Is(err, ErrNoServer) {
			t.Errorf("socket %q: %v", s, err)
		}
	}
	if got := len(f.Calls()); n != 1 || got != n {
		t.Errorf("rex was run %d times", got)
	}
}

func TestNoProgram(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	c := New(env.Map(map[string]string{"PATH": t.TempDir()}), home)
	if err := c.Paste(ctx, server, block1, "x"); !errors.Is(err, ErrNoProgram) {
		t.Errorf("no program: %v", err)
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "rex"), []byte("\x00not a program"), 0o755); err != nil {
		t.Fatal(err)
	}
	var fl *Failure
	if err := New(env.Map(map[string]string{"PATH": bin}), home).Paste(ctx, server, block1, "x"); !errors.As(err, &fl) {
		t.Errorf("not a program: %v", err)
	}
	if err := New(env.Map(nil), "").Paste(ctx, server, block1, "x"); !errors.Is(err, ErrNoHome) {
		t.Errorf("no home: %v", err)
	}
}
