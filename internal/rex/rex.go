// Package rex runs the rex program, a terminal with sessions, windows and blocks, to put one
// line in the input box of an agent's screen (#433, openspec/changes/archive/2026-12-26-agent-nudge
// design-rex.md). Only internal/wire imports it.
//
// It runs eight commands and no other, as internal/herdr does: without a shell and without a
// terminal, in the user's home folder, with nothing on the standard input, for a bounded time
// and with a bounded output. None starts a server, and each is given the address of the one
// server on this computer it is for: rex would otherwise fall back to another. Each that is
// for a screen names its block by the whole id; rex would otherwise take the one the person
// is on. What a screen shows is never read. A command that puts text in a screen is never run
// again by itself: when it is not known how it ended, the error is ErrUnsure.
//
// Everything rex answers comes from outside: the ids are checked before they are given back
// to it, a state it does not know is Unknown, and the texts are the caller's to make safe to
// show.
package rex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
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

	// MaxSessions is the most sessions a list gives.
	MaxSessions = 100

	maxSocket  = 200 // (with the instance's id, a kept server's bound of 256)
	maxFolder  = 4096
	maxLabel   = 1024
	maxMessage = 200 // characters of rex's own words shown
)

// The states of the program in front of a screen (Client.Status).
const (
	Idle    = "idle"
	Working = "working"
	Blocked = "blocked" // it waits for an answer (a permission, a question)
	Done    = "done"
	Unknown = "unknown" // or it told none
)

// Why a command failed. Any other failure is a *Failure.
var (
	ErrNoProgram = errors.New("rex: there is no rex program")
	ErrNoServer  = errors.New("rex: the server is not running")
	// ErrFar is a server that is not on this computer's own UNIX socket.
	ErrFar     = errors.New("rex: the server is not on this computer")
	ErrGone    = errors.New("rex: the screen, its program or its server is another or no more")
	ErrBlocked = errors.New("rex: the program waits for an answer")
	// ErrOld is a rex that cannot put text and press Enter in one step: nothing was put.
	ErrOld = errors.New("rex: this rex has no way to put text and press Enter at once")
	// ErrUnsure: a command that puts text in a screen ended in a way that does not tell
	// whether it did.
	ErrUnsure  = errors.New("rex: it is not known whether the text was put in the screen")
	ErrBadID   = errors.New("rex: not the id of a screen")
	ErrBadText = errors.New("rex: the text cannot be put in a screen")
	// ErrStopped and ErrAnswer are a command that only reads, stopped at its bound of time
	// or output, or whose answer is not of a known form.
	ErrStopped = errors.New("rex: stopped at its bound of time or output")
	ErrAnswer  = errors.New("rex: the answer is not of a known form")
	// ErrNoHome: the user's home folder is not known, so nothing was run.
	ErrNoHome = errors.New("rex: the home folder is not known")
)

// Failure is a failure in rex's own words or the system's, safe to show.
type Failure struct {
	Message termsafe.Text
	ran     bool // rex was started: what it did before it failed is not known
}

func (f *Failure) Error() string { return "rex: " + f.Message.String() }

// Server is one run of a rex server on this computer: Instance is another once it is started
// again. Host is the computer, as rex names it.
type Server struct{ Socket, Instance, Host string }

// String is s's socket and instance, as ParseServer reads them: an absolute path, "#" and
// the instance's id.
func (s Server) String() string { return s.Socket + "#" + s.Instance }

// ParseServer is the server of a String (without its Host).
func ParseServer(v string) (Server, bool) {
	i := strings.LastIndexByte(v, '#')
	if i < 0 || !ValidSocket(v[:i]) || !validUUID(v[i+1:]) {
		return Server{}, false
	}
	return Server{Socket: v[:i], Instance: v[i+1:]}, true
}

// Block is one screen of a session: a terminal's block, in a window.
type Block struct {
	ID, Window, Session string
	Host                string
	Label               string // "" when it is only rex's own ("shell")
	WindowLabel         string
	Focused             bool // a person is on it
}

// Session is what a session holds. Whole is false when something of it is not of its form,
// which is left out.
type Session struct {
	Blocks []Block
	Whole  bool
}

// Program is what runs in front of a screen. PID is also its process group (0: not known, or
// nothing runs). Of its arguments nothing is kept.
type Program struct {
	PID   int
	Name  string
	Agent string // the kind of agent, by the program's name ("": not one known)
	// Shell reports whether it is the screen's own shell, or what is in front cannot be told
	// from one.
	Shell    bool
	Cwd      string // absolute, or "" (not known)
	ChildCwd string // the folder of the program the screen was opened with
}

// agents are the programs known to be an agent, by name.
var agents = []string{"claude", "codex"}

// shells are the programs text is never put in: it would be a command.
var shells = []string{"sh", "bash", "zsh", "fish", "dash", "ksh", "csh", "tcsh", "nu", "pwsh", "login"}

// Client runs rex. The zero value is not usable (New).
type Client struct {
	env         env.Env
	home        string
	read, write time.Duration
}

// New is a client that finds rex in e's PATH and runs it in the folder home.
func New(e env.Env, home string) *Client {
	return &Client{env: e, home: home, read: readTimeout, write: writeTimeout}
}

// SocketOf is the socket of a server's address as rex writes it (unix:///…); "" when it is
// not one on this computer, or not of its form.
func SocketOf(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "unix" || u.Host != "" || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.Fragment != "" || !ValidSocket(u.Path) {
		return ""
	}
	return u.Path
}

func addressOf(socket string) string { return (&url.URL{Scheme: "unix", Path: socket}).String() }

// Server is the server at socket ("": the one rex takes by itself); ErrFar when that one is
// not on this computer.
func (c *Client) Server(ctx context.Context, socket string) (Server, error) {
	if socket != "" && !ValidSocket(socket) {
		return Server{}, ErrNoServer
	}
	var d struct {
		Endpoint string `json:"endpoint"`
		Instance string `json:"instance_id"`
		Host     string `json:"host_id"`
	}
	if err := c.answer(ctx, socket, maxSmall, &d, "whoami", "--json"); err != nil {
		return Server{}, err
	}
	at := SocketOf(d.Endpoint)
	switch {
	case d.Endpoint == "":
		return Server{}, ErrAnswer
	case at == "":
		return Server{}, ErrFar
	case socket != "" && at != socket, !validUUID(d.Instance), !validUUID(d.Host):
		return Server{}, ErrAnswer
	}
	return Server{Socket: at, Instance: d.Instance, Host: d.Host}, nil
}

// Now is sv as it runs now, with its Host; ErrGone when another runs at its socket.
func (c *Client) Now(ctx context.Context, sv Server) (Server, error) {
	if sv.Socket == "" {
		return Server{}, ErrNoServer
	}
	now, err := c.Server(ctx, sv.Socket)
	if err != nil {
		return Server{}, err
	}
	if now.Instance != sv.Instance {
		return Server{}, ErrGone
	}
	return now, nil
}

// Sessions are the ids of sv's sessions; whole is false when some are left out.
func (c *Client) Sessions(ctx context.Context, sv Server) (ids []string, whole bool, err error) {
	var d struct {
		Sessions []json.RawMessage `json:"sessions"`
	}
	if err := c.on(ctx, sv, maxList, &d, "ls", "--json"); err != nil {
		return nil, false, err
	}
	if d.Sessions == nil {
		return nil, false, ErrAnswer
	}
	whole = true
	for _, raw := range d.Sessions {
		var s struct {
			ID string `json:"session_id"`
		}
		if json.Unmarshal(raw, &s) != nil || !validID("session:", s.ID) || len(ids) == MaxSessions {
			whole = false
			continue
		}
		ids = append(ids, s.ID)
	}
	return ids, whole, nil
}

// Session is the terminals of the session id, or of the one that holds the block id.
func (c *Client) Session(ctx context.Context, sv Server, id string) (Session, error) {
	if !validID("session:", id) && !ValidBlock(id) {
		return Session{}, ErrBadID
	}
	var d struct {
		ID      string `json:"session_id"`
		Active  string `json:"active_window_id"`
		Windows []struct {
			ID      string `json:"window_id"`
			Label   string `json:"label"`
			Focused string `json:"focused_block_id"`
			Layers  []struct {
				Blocks []struct {
					ID      string `json:"block_id"`
					Label   string `json:"label"`
					Creator string `json:"creator_name"`
					Flavor  string `json:"flavor"`
					Host    string `json:"host_id"`
				} `json:"blocks"`
			} `json:"layers"`
		} `json:"windows"`
		Clients []struct {
			Info struct {
				Kind string `json:"kind"`
			} `json:"info"`
		} `json:"clients"`
	}
	if err := c.on(ctx, sv, maxList, &d, "session", "inspect", id, "--json"); err != nil {
		return Session{}, err
	}
	if !validID("session:", d.ID) {
		return Session{}, ErrAnswer
	}
	seen := false // by a person: the command that asks is a client too
	for _, cl := range d.Clients {
		seen = seen || cl.Info.Kind != "cli"
	}
	out := Session{Whole: true}
	for _, w := range d.Windows {
		if !validID("window:", w.ID) {
			out.Whole = false
			continue
		}
		for _, l := range w.Layers {
			for _, b := range l.Blocks {
				if b.Creator != terminalBlock {
					continue
				}
				if !ValidBlock(b.ID) {
					out.Whole = false
					continue
				}
				if strings.HasSuffix(b.Flavor, "."+b.Label) {
					b.Label = "" // (rex's own, the same on every screen)
				}
				out.Blocks = append(out.Blocks, Block{ID: b.ID, Window: w.ID, Session: d.ID, Host: b.Host, Label: cut(b.Label),
					WindowLabel: cut(w.Label), Focused: seen && w.ID == d.Active && b.ID == w.Focused})
			}
		}
	}
	return out, nil
}

// terminalBlock is the kind of block that is a terminal: no other has a program in it.
const terminalBlock = "com.superlogical.terminal"

type process struct {
	PID    int    `json:"pid"`
	Name   string `json:"name"`
	Argv0  string `json:"argv0"`
	Script string `json:"script"`
	Cwd    string `json:"cwd"`
}

// Program is what runs in front of the block id.
func (c *Client) Program(ctx context.Context, sv Server, id string) (Program, error) {
	var d struct {
		Child      *process  `json:"child"`
		Foreground *process  `json:"foreground"`
		Ancestors  []process `json:"ancestors"` // from the front's parent to the child
	}
	if err := c.call(ctx, sv, id, maxFront, &d, "process"); err != nil {
		return Program{}, err
	}
	f := d.Foreground
	if f == nil && d.Child != nil {
		return Program{}, ErrAnswer // (something runs, and rex could not tell what)
	}
	if f == nil || f.PID <= 0 {
		return Program{}, nil
	}
	p := Program{PID: f.PID, Name: f.Name, Agent: agentOf(*f), Cwd: folder(f.Cwd)}
	if d.Child != nil {
		p.ChildCwd = folder(d.Child.Cwd)
	}
	if p.Agent == "" {
		own := true // nothing but login between it and the screen
		for _, a := range d.Ancestors {
			own = own && a.Name == "login"
		}
		p.Shell = own || isNamed(*f, shells) != ""
	}
	return p, nil
}

func agentOf(p process) string { return isNamed(p, agents) }

// isNamed is the name of names p goes by, by the last part of what it was started as.
func isNamed(p process, names []string) string {
	for _, v := range []string{p.Script, p.Argv0, p.Name} {
		v = strings.TrimSuffix(strings.TrimPrefix(path.Base(filepath.ToSlash(v)), "-"), ".exe")
		if slices.Contains(names, v) {
			return v
		}
	}
	return ""
}

// Status is the state the program p, in front of the block id, told of itself. What another
// program told before it is not counted.
func (c *Client) Status(ctx context.Context, sv Server, id string, p Program) (string, error) {
	var d struct {
		Records []struct {
			State string `json:"state"`
			Owner *struct {
				PID  int    `json:"pid"`
				Name string `json:"name"`
			} `json:"owner"`
		} `json:"records"`
	}
	if err := c.call(ctx, sv, id, maxList, &d, "program_status"); err != nil {
		return Unknown, err
	}
	seen := map[string]bool{}
	for _, r := range d.Records {
		switch {
		case r.State == Blocked && (r.Owner == nil || p.PID > 0 && r.Owner.PID == p.PID):
			// (it may be p's, under another name or none: no answer is given to it)
		case r.Owner == nil || p.PID <= 0 || r.Owner.PID != p.PID || r.Owner.Name != p.Name:
			continue
		}
		switch r.State {
		case Idle, Done, Working, Blocked:
			seen[r.State] = true
		default:
			seen[Unknown] = true
		}
	}
	for _, s := range []string{Blocked, Working, Unknown, Done, Idle} {
		if seen[s] {
			return s, nil
		}
	}
	return Unknown, nil
}

// Title is the title the block's program gave it, not made safe to show.
func (c *Client) Title(ctx context.Context, sv Server, id string) (string, error) {
	var d struct {
		Title string `json:"title"`
	}
	if err := c.call(ctx, sv, id, maxSmall, &d, "title"); err != nil {
		return "", err
	}
	return cut(d.Title), nil
}

// Paste puts text in the block id as a paste, and presses no Enter: a program that asked for
// it is told where the paste begins and ends.
func (c *Client) Paste(ctx context.Context, sv Server, id, text string) error {
	return c.put(ctx, sv, id, text, false)
}

// Submit puts text in the block id and presses Enter, in one step, so that nothing typed
// meanwhile is sent with it: only to an agent whose state is known.
func (c *Client) Submit(ctx context.Context, sv Server, id, text string) error {
	return c.put(ctx, sv, id, text, true)
}

func (c *Client) put(ctx context.Context, sv Server, id, text string, enter bool) error {
	if !ValidBlock(id) {
		return ErrBadID
	}
	if text == "" || text[0] == '-' || strings.ContainsAny(text, "\r\n\t") || termsafe.String(text) != text {
		return ErrBadText
	}
	// rex puts text in whatever is there, where herdr refuses: it is looked at once more.
	if _, err := c.Now(ctx, sv); err != nil {
		return err
	}
	p, err := c.Program(ctx, sv, id)
	if err != nil {
		return err
	}
	if p.PID == 0 || p.Shell || enter && p.Agent == "" {
		return ErrGone
	}
	switch s, err := c.Status(ctx, sv, id, p); {
	case err != nil:
		return err
	case s == Blocked, enter && s == Unknown:
		return ErrBlocked
	}

	type part struct {
		Paste string `json:"paste,omitempty"`
		Key   string `json:"key,omitempty"`
	}
	var args []string
	var body any
	if enter {
		args = []string{"block", "call", "-b", id, "input"}
		body = map[string]any{"parts": []part{{Paste: text}, {Key: "enter"}}}
	} else {
		args = []string{"api", "call", "-s", id, "block.event"}
		body = map[string]any{"block_id": id, "event": map[string]any{"type": "paste", "payload": map[string]string{"text": text}}}
	}
	b, err := json.Marshal(body)
	if err != nil {
		return ErrBadText
	}
	out, err := c.run(ctx, sv.Socket, c.write, maxSmall, append(args, string(b))...)
	if err != nil {
		var f *Failure
		// (the server answered just now: one not reached may have been lost after the text)
		if errors.Is(err, ErrStopped) || errors.Is(err, ErrAnswer) || errors.Is(err, ErrNoServer) || errors.As(err, &f) && f.ran {
			return ErrUnsure
		}
		return err
	}
	var d map[string]json.RawMessage
	if json.Unmarshal(out, &d) != nil || d == nil {
		return ErrUnsure
	}
	return nil
}

// call reads method of the block id of sv in v.
func (c *Client) call(ctx context.Context, sv Server, id string, most int, v any, method string) error {
	if !ValidBlock(id) {
		return ErrBadID
	}
	return c.on(ctx, sv, most, v, "block", "call", "-b", id, method)
}

// on is answer on the server sv.
func (c *Client) on(ctx context.Context, sv Server, most int, v any, args ...string) error {
	if !ValidSocket(sv.Socket) {
		return ErrNoServer
	}
	return c.answer(ctx, sv.Socket, most, v, args...)
}

// answer runs a command that only reads and gives its answer in v.
func (c *Client) answer(ctx context.Context, socket string, most int, v any, args ...string) error {
	out, err := c.run(ctx, socket, c.read, most, args...)
	if err != nil {
		return err
	}
	if b := bytes.TrimSpace(out); len(b) == 0 || b[0] != '{' || json.Unmarshal(b, v) != nil {
		return ErrAnswer
	}
	return nil
}

// run runs rex with args for at most timeout, talking to the server at socket ("": the one
// it takes by itself), and gives its standard output, at most `most` bytes. Of the REX_
// variables only REX_CONFIG is given: the others choose a server, a screen or an app.
func (c *Client) run(ctx context.Context, socket string, timeout time.Duration, most int, args ...string) ([]byte, error) {
	if !filepath.IsAbs(c.home) {
		return nil, ErrNoHome
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	global := []string{"--autostart=false"}
	if socket != "" {
		global = append(global, "--server="+addressOf(socket))
	}
	cmd, err := env.Command(ctx, c.env, "rex", append(global, args...)...)
	if err != nil {
		return nil, notStarted(err)
	}
	cmd.Dir = c.home
	cmd.Env = childEnv(cmd.Env, c.home)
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
	return nil, answered(ee.ExitCode(), errOut.buf.String())
}

// The exit codes of rex that tell why.
const (
	exitNotFound = 3
	exitNoServer = 4
)

// answered is the error of a command that ended with a failure, from its exit code and its
// standard error, a line of words.
func answered(code int, words string) error {
	switch code {
	case exitNotFound:
		return ErrGone
	case exitNoServer:
		return ErrNoServer
	}
	if strings.Contains(words, `has no method "input"`) {
		return ErrOld
	}
	if m := termsafe.Clip(strings.TrimPrefix(strings.TrimSpace(words), "Error: "), maxMessage); m != "" {
		return &Failure{Message: termsafe.TextOf(m), ran: true}
	}
	return ErrAnswer
}

func notStarted(err error) error {
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
		return ErrNoProgram
	}
	return &Failure{Message: termsafe.TextOf(termsafe.Clip(err.Error(), maxMessage))}
}

// childEnv is environ with PWD made home, without GitHub's tokens, and of the REX_ variables
// only REX_CONFIG.
func childEnv(environ []string, home string) []string {
	out := make([]string, 0, len(environ)+1)
	for _, kv := range environ {
		k, _, _ := strings.Cut(kv, "=")
		if k == "PWD" || k == "GH_TOKEN" || k == "GITHUB_TOKEN" || strings.HasPrefix(k, "REX_") && k != "REX_CONFIG" {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "PWD="+home)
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

// ValidSocket reports whether s may be a server's socket: an absolute path of at most 200
// bytes with no control character.
func ValidSocket(s string) bool {
	return len(s) <= maxSocket && filepath.IsAbs(s) && termsafe.String(s) == s && !strings.ContainsAny(s, "\r\n\t")
}

// ValidBlock reports whether s is the whole id of a block: a short one, or a name, may be
// another's.
func ValidBlock(s string) bool { return validID("block:", s) }

func validID(kind, s string) bool {
	id, ok := strings.CutPrefix(s, kind)
	return ok && validUUID(id)
}

func validUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
		} else if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
