// Package herdr runs the herdr program, a terminal workspace manager for coding agents, to
// put one line in the input box of an agent's screen (#433, openspec/changes/archive/2026-12-26-agent-nudge
// design.md 5 章). Only internal/wire imports it.
//
// It runs eight commands and no other. Each runs without a shell and without a terminal, in
// the user's home folder, with nothing on its standard input, for a bounded time and with a
// bounded output; past either it is stopped. What a screen shows is never read, and of a
// screen's processes only two numbers are kept (their arguments may hold secrets). A
// command that puts text in a screen is never run again by itself: when it is not known how
// it ended, the error is ErrUnsure.
//
// Everything herdr answers comes from outside: the ids are checked before they are given
// back to it, a state it does not know is Unknown, and the texts are the caller's to make
// safe to show.
package herdr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/termsafe"
)

// The bounds of a run (design.md 5 章).
const (
	readTimeout  = 3 * time.Second
	writeTimeout = 5 * time.Second

	maxSmall = 64 << 10
	maxFront = 256 << 10
	maxList  = 1 << 20

	// MaxScreens is the most screens a list gives.
	MaxScreens = 200

	maxID      = 64
	maxSocket  = 256
	maxFolder  = 4096
	maxLabel   = 1024
	maxMessage = 200 // characters of herdr's own words shown
)

// The states of an agent (Screen.Status).
const (
	Idle    = "idle"
	Working = "working"
	Blocked = "blocked" // it waits for an answer (a permission, a question)
	Done    = "done"
	Unknown = "unknown" // or not an agent's screen
)

// Why a command failed. Any other failure is a *Failure.
var (
	ErrNoProgram = errors.New("herdr: there is no herdr program")
	ErrNoServer  = errors.New("herdr: the server is not running")
	ErrGone      = errors.New("herdr: the screen or its agent is not there")
	ErrBlocked   = errors.New("herdr: the agent waits for an answer")
	// ErrUnsure: a command that puts text in a screen ended in a way that does not tell
	// whether it did.
	ErrUnsure  = errors.New("herdr: it is not known whether the text was put in the screen")
	ErrBadID   = errors.New("herdr: not the id of a screen")
	ErrBadText = errors.New("herdr: the text cannot be put in a screen")
	// ErrStopped and ErrAnswer are a command that only reads, stopped at its bound of time
	// or output, or whose answer is not of a known form.
	ErrStopped = errors.New("herdr: stopped at its bound of time or output")
	ErrAnswer  = errors.New("herdr: the answer is not of a known form")
	// ErrNoHome: the user's home folder is not known, so nothing was run.
	ErrNoHome = errors.New("herdr: the home folder is not known")
)

// Failure is a failure in herdr's own words or the system's, safe to show: herdr said it did
// not do it, or it was never started.
type Failure struct{ Message termsafe.Text }

func (f *Failure) Error() string { return "herdr: " + f.Message.String() }

// Screen is one screen (herdr's pane) as the lists give it.
type Screen struct {
	ID, Terminal, Tab, Workspace string // herdr's ids: Terminal stays when the screen is moved
	Agent                        string // the kind of agent ("": not known to be one)
	Status                       string
	Focused                      bool
	Cwd, ForegroundCwd           string // absolute, or "" (not known)
	Label, Name, Title           string // as herdr gives them: not made safe to show
}

// List is what a list gave. Whole is false when it had more than MaxScreens, or a screen
// not of its form, which is left out.
type List struct {
	Screens []Screen
	Whole   bool
}

// Front is what runs in the front of a screen: Group is its foreground process group (0:
// not known), and Shell reports whether that is the screen's own shell.
type Front struct {
	Group int
	Shell bool
}

// Client runs herdr. The zero value is not usable (New).
type Client struct {
	env         env.Env
	home        string
	read, write time.Duration
}

// New is a client that finds herdr in e's PATH and runs it in the folder home.
func New(e env.Env, home string) *Client {
	return &Client{env: e, home: home, read: readTimeout, write: writeTimeout}
}

// Server is the socket of herdr's default server; ErrNoServer when none runs.
func (c *Client) Server(ctx context.Context) (string, error) {
	out, err := c.run(ctx, "", c.read, maxSmall, "status", "server", "--json")
	if err != nil {
		return "", err
	}
	var d struct {
		Running bool   `json:"running"`
		Socket  string `json:"socket"`
	}
	if json.Unmarshal(out, &d) != nil {
		return "", ErrAnswer
	}
	if !d.Running {
		return "", ErrNoServer
	}
	if !ValidSocket(d.Socket) {
		return "", ErrAnswer
	}
	return d.Socket, nil
}

// Agents are the screens with an agent of the server at socket.
func (c *Client) Agents(ctx context.Context, socket string) (List, error) {
	return c.list(ctx, socket, "agent", "agents")
}

// Panes are all the screens of the server at socket.
func (c *Client) Panes(ctx context.Context, socket string) (List, error) {
	return c.list(ctx, socket, "pane", "panes")
}

func (c *Client) list(ctx context.Context, socket, noun, field string) (List, error) {
	var res map[string]json.RawMessage
	if err := c.result(ctx, socket, maxList, &res, noun, "list"); err != nil {
		return List{}, err
	}
	var lines []json.RawMessage
	if raw, ok := res[field]; !ok || json.Unmarshal(raw, &lines) != nil {
		return List{}, ErrAnswer
	}
	out := List{Whole: true}
	for _, l := range lines {
		s, ok := screenOf(l)
		if !ok {
			out.Whole = false
			continue
		}
		if len(out.Screens) == MaxScreens {
			out.Whole = false
			break
		}
		out.Screens = append(out.Screens, s)
	}
	return out, nil
}

// Tab is a tab's name.
type Tab struct{ ID, Label string }

// Tabs are the tabs of the server at socket, for their names only: those not of their form,
// and past MaxScreens, are left out.
func (c *Client) Tabs(ctx context.Context, socket string) ([]Tab, error) {
	var res struct {
		Tabs []struct {
			ID    string `json:"tab_id"`
			Label string `json:"label"`
		} `json:"tabs"`
	}
	if err := c.result(ctx, socket, maxList, &res, "tab", "list"); err != nil {
		return nil, err
	}
	var out []Tab
	for _, t := range res.Tabs {
		if ValidID(t.ID) && len(out) < MaxScreens {
			out = append(out, Tab{ID: t.ID, Label: cut(t.Label)})
		}
	}
	return out, nil
}

// Agent is the agent's screen id as it is now; ErrGone when it is not there or has no agent.
func (c *Client) Agent(ctx context.Context, socket, id string) (Screen, error) {
	if !ValidID(id) {
		return Screen{}, ErrBadID
	}
	var res struct {
		Agent json.RawMessage `json:"agent"`
	}
	if err := c.result(ctx, socket, maxSmall, &res, "agent", "get", id); err != nil {
		return Screen{}, err
	}
	s, ok := screenOf(res.Agent)
	if !ok {
		return Screen{}, ErrAnswer
	}
	return s, nil
}

// Front is what runs in the front of the screen id.
func (c *Client) Front(ctx context.Context, socket, id string) (Front, error) {
	if !ValidID(id) {
		return Front{}, ErrBadID
	}
	var res struct {
		Info struct {
			Group int `json:"foreground_process_group_id"`
			Shell int `json:"shell_pid"`
		} `json:"process_info"`
	}
	if err := c.result(ctx, socket, maxFront, &res, "pane", "process-info", "--pane", id); err != nil {
		return Front{}, err
	}
	i := res.Info
	if i.Group <= 0 || i.Shell <= 0 {
		return Front{}, nil
	}
	return Front{Group: i.Group, Shell: i.Group == i.Shell}, nil
}

// Paste puts text in the screen id, as if typed, and presses no Enter.
func (c *Client) Paste(ctx context.Context, socket, id, text string) error {
	return c.put(ctx, socket, id, text, "pane", "send-text")
}

// Submit puts text in the agent's screen id and presses Enter; herdr itself refuses one that
// waits for an answer (ErrBlocked).
func (c *Client) Submit(ctx context.Context, socket, id, text string) error {
	return c.put(ctx, socket, id, text, "agent", "prompt")
}

func (c *Client) put(ctx context.Context, socket, id, text string, cmd ...string) error {
	if !ValidID(id) {
		return ErrBadID
	}
	// (the caller checks its text more closely: this is only what would be another thing
	// than text to herdr or the screen)
	if text == "" || text[0] == '-' || strings.ContainsAny(text, "\r\n\t") || termsafe.String(text) != text {
		return ErrBadText
	}
	if !ValidSocket(socket) {
		return ErrNoServer
	}
	out, err := c.run(ctx, socket, c.write, maxSmall, append(cmd, id, text)...)
	if err != nil {
		if errors.Is(err, ErrStopped) || errors.Is(err, ErrAnswer) {
			return ErrUnsure
		}
		return err
	}
	if len(bytes.TrimSpace(out)) == 0 {
		return nil // (send-text answers nothing)
	}
	var d struct {
		Result json.RawMessage `json:"result"`
	}
	if json.Unmarshal(out, &d) != nil || len(d.Result) == 0 || string(d.Result) == "null" {
		return ErrUnsure
	}
	return nil
}

// result runs a command that only reads and gives its answer's "result" in v.
func (c *Client) result(ctx context.Context, socket string, most int, v any, args ...string) error {
	if !ValidSocket(socket) {
		return ErrNoServer
	}
	out, err := c.run(ctx, socket, c.read, most, args...)
	if err != nil {
		return err
	}
	var d struct {
		Result json.RawMessage `json:"result"`
	}
	if json.Unmarshal(out, &d) != nil || len(d.Result) == 0 || json.Unmarshal(d.Result, v) != nil {
		return ErrAnswer
	}
	return nil
}

// run runs herdr with args for at most timeout, talking to the server at socket ("": the
// default one), and gives its standard output, at most `most` bytes.
//
// Of the HERDR_ variables only HERDR_CONFIG_PATH and the socket are given: every command
// talks to the one server the lists came from, not to one the rest of them would choose.
func (c *Client) run(ctx context.Context, socket string, timeout time.Duration, most int, args ...string) ([]byte, error) {
	if !filepath.IsAbs(c.home) {
		return nil, ErrNoHome
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd, err := env.Command(ctx, c.env, "herdr", args...)
	if err != nil {
		return nil, notStarted(err)
	}
	cmd.Dir = c.home
	cmd.Env = childEnv(cmd.Env, c.home, socket)
	own(cmd)
	cmd.WaitDelay = time.Second // whoever it left behind does not hold the pipes open
	out, errOut := &limited{most: most, over: cancel}, &limited{most: maxSmall, over: cancel}
	cmd.Stdout, cmd.Stderr = out, errOut
	if err := cmd.Start(); err != nil {
		return nil, notStarted(err)
	}
	err = cmd.Wait()
	switch {
	case ctx.Err() != nil || out.cut || errOut.cut:
		return nil, ErrStopped
	case err == nil:
		return out.buf.Bytes(), nil
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return nil, ErrStopped // (the pipes were still held open)
	}
	return nil, answered(errOut.buf.Bytes())
}

// answered is the error of a command that ended with a failure, from its standard error:
// one line of JSON with the error's code and message.
func answered(b []byte) error {
	var d struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(b, &d) == nil && d.Error.Code != "" {
		switch d.Error.Code {
		case "agent_blocked":
			return ErrBlocked
		case "agent_not_found", "pane_not_found", "agent_not_ready":
			return ErrGone
		}
		if m := termsafe.Clip(d.Error.Message, maxMessage); m != "" {
			return &Failure{Message: termsafe.TextOf(m)}
		}
	}
	return ErrAnswer
}

func notStarted(err error) error {
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
		return ErrNoProgram
	}
	return &Failure{Message: termsafe.TextOf(termsafe.Clip(err.Error(), maxMessage))}
}

// childEnv is environ with PWD made home, without GitHub's tokens, and of the HERDR_
// variables only HERDR_CONFIG_PATH and the socket ("" for none).
func childEnv(environ []string, home, socket string) []string {
	out := make([]string, 0, len(environ)+2)
	for _, kv := range environ {
		k, _, _ := strings.Cut(kv, "=")
		if k == "PWD" || k == "GH_TOKEN" || k == "GITHUB_TOKEN" || strings.HasPrefix(k, "HERDR_") && k != "HERDR_CONFIG_PATH" {
			continue
		}
		out = append(out, kv)
	}
	out = append(out, "PWD="+home)
	if socket != "" {
		out = append(out, "HERDR_SOCKET_PATH="+socket)
	}
	return out
}

// limited keeps at most `most` bytes; when more come it calls over once.
type limited struct {
	buf  bytes.Buffer
	most int
	cut  bool
	over func()
}

func (l *limited) Write(p []byte) (int, error) {
	if room := l.most - l.buf.Len(); len(p) > room {
		l.buf.Write(p[:room])
		if !l.cut {
			l.cut = true
			l.over()
		}
		return len(p), nil
	}
	return l.buf.Write(p)
}

// screenOf is the screen of one line of a list; false when its ids are not of their form.
func screenOf(raw json.RawMessage) (Screen, bool) {
	var l struct {
		ID            string `json:"pane_id"`
		Terminal      string `json:"terminal_id"`
		Tab           string `json:"tab_id"`
		Workspace     string `json:"workspace_id"`
		Agent         string `json:"agent"`
		Status        string `json:"agent_status"`
		Focused       bool   `json:"focused"`
		Cwd           string `json:"cwd"`
		ForegroundCwd string `json:"foreground_cwd"`
		Label         string `json:"label"`
		Name          string `json:"name"`
		Title         string `json:"terminal_title_stripped"`
	}
	if json.Unmarshal(raw, &l) != nil || !ValidID(l.ID) || !ValidID(l.Terminal) || !ValidID(l.Tab) || !ValidID(l.Workspace) {
		return Screen{}, false
	}
	if len(l.Agent) > maxID || termsafe.String(l.Agent) != l.Agent {
		return Screen{}, false
	}
	s := Screen{ID: l.ID, Terminal: l.Terminal, Tab: l.Tab, Workspace: l.Workspace, Agent: l.Agent, Status: Unknown,
		Focused: l.Focused, Cwd: folder(l.Cwd), ForegroundCwd: folder(l.ForegroundCwd),
		Label: cut(l.Label), Name: cut(l.Name), Title: cut(l.Title)}
	switch l.Status {
	case Idle, Working, Blocked, Done:
		s.Status = l.Status
	}
	return s, true
}

func folder(p string) string {
	if len(p) > maxFolder || !filepath.IsAbs(p) {
		return ""
	}
	return p
}

func cut(s string) string {
	if len(s) > maxLabel {
		return strings.ToValidUTF8(s[:maxLabel], "")
	}
	return s
}

// ValidSocket reports whether s may be a server's socket: an absolute path of at most 256
// bytes with no control character.
func ValidSocket(s string) bool {
	return len(s) <= maxSocket && filepath.IsAbs(s) && termsafe.String(s) == s && !strings.ContainsAny(s, "\r\n\t")
}

// ValidID reports whether s may be an id of herdr's: at most 64 letters, digits and : _ -,
// the first a letter or a digit (so that it is never read as an option).
func ValidID(s string) bool {
	if s == "" || len(s) > maxID {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case i > 0 && (c == ':' || c == '_' || c == '-'):
		default:
			return false
		}
	}
	return true
}
