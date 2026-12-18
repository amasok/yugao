// Package tuiopen is the way into a running `yugao tui` from outside (Issue #217,
// openspec/changes/archive/2026-12-18-tui-open design.md 2〜5 章): the TUI's socket in
// $XDG_STATE_HOME/yugao/tui/ (Serve), and the caller's side (List, Choose, ByName, Send)
// that `yugao tui open` and MCP's open_in_tui use.
//
// It knows nothing of the TUI: the TUI's side is a Desk (internal/tui's Remote), joined by
// cmd/yugao. Only Linux and macOS, where the peer's uid can be read, have the socket.
package tuiopen

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The limits of the exchange (design.md 3 章).
const (
	maxRequest = 1024            // one request's line
	maxAnswer  = 4096            // one answer's line
	readWait   = 2 * time.Second // the request's line
	sendWait   = 5 * time.Second // the caller waits for open's answer
	maxConns   = 4               // answered at once
	openRate   = 10              // opens of one kind of from in openWindow
	openWindow = time.Minute     // (info is not counted)
	dialWait   = 300 * time.Millisecond
	listWait   = time.Second // List's whole reading
	listRead   = 128         // sockets read by List
	listKeep   = 32          // TUIs that answered kept by List
	listAtOnce = 8           // sockets dialled at once
	folderMax  = 1024        // info's folder, in bytes
	futureMax  = time.Minute // info's times may be ahead by less than this
)

// The refusals the TUI answers ({"error":…}, design.md 3 章): short marks, never what was
// received.
const (
	RefBadRequest    = "bad request"
	RefOtherHome     = "other home"
	RefTooMany       = "too many"
	RefOff           = "off"
	RefBadTarget     = "bad target"
	RefOtherRepo     = "other repo"
	RefNotRegistered = "not registered"
)

// The states of an open the TUI took (design-tui.md 1 章).
const (
	StateOpened = "opened"
	StateHeld   = "held"
	StateQueued = "queued"
)

// Desk is the TUI's side of the socket (internal/tui's Remote).
type Desk interface {
	// Deliver gives the TUI a place to open, received at at, and waits for what it did
	// (state) or why it refused (refusal, one of the Ref marks); queued when it did not
	// answer in time.
	Deliver(target string, approval bool, from string, at time.Time) (state, refusal string)
	// Info is where the TUI started (inside a repository, its owner/name) and when the
	// user last used it (zero: never).
	Info() (inside bool, scope string, lastInput time.Time)
	// Remade says once that the named socket was replaced and made again; GaveUp that it
	// could not be, and the name was let go.
	Remade(name string)
	GaveUp(name string)
}

// Self is the TUI that waits: what info answers, and what it takes.
type Self struct {
	PID, PPID int
	Name      string // --name ("" none)
	Accepts   bool   // [ui] remote_open
	Home      string // localsock.HomeMark
	Folder    string // the real path of the folder it started in
	Started   time.Time
}

// request is one line a caller sends (design.md 3 章).
type request struct {
	V        int    `json:"v"`
	Op       string `json:"op"`
	Home     string `json:"home"`
	From     string `json:"from,omitempty"`
	Target   string `json:"target,omitempty"`
	Approval bool   `json:"approval,omitempty"`
}

// Info is what a TUI answers to info (design.md 3.2).
type Info struct {
	PID         int    `json:"pid"`
	PPID        int    `json:"ppid"`
	Name        string `json:"name"`
	Accepts     bool   `json:"accepts"`
	Home        string `json:"home"`
	Inside      bool   `json:"inside"`
	Scope       string `json:"scope"`
	StartedAt   string `json:"started_at"`
	Folder      string `json:"folder"`
	LastInputAt string `json:"last_input_at"`
}

// answer is the one line a TUI answers.
type answer struct {
	Info  *Info  `json:"info,omitempty"`
	State string `json:"state,omitempty"`
	Error string `json:"error,omitempty"`
}

// NameKey is the key of a TUI's name in its files' names: the first 16 bytes of the
// name's SHA-256, in hexadecimal.
func NameKey(name string) string {
	h := sha256.Sum256([]byte(name))
	return hex.EncodeToString(h[:16])
}

// The names of the files in the folder (design.md 2.1): any other is never read nor
// removed.
var (
	pidSockRE  = regexp.MustCompile(`^[1-9][0-9]{0,9}\.sock$`)
	nameSockRE = regexp.MustCompile(`^n-[0-9a-f]{32}\.sock$`)
)

// pidSock is the socket of the TUI of pid with no name; nameSock and nameLock a named
// one's.
func pidSock(dir string, pid int) string { return filepath.Join(dir, strconv.Itoa(pid)+".sock") }
func nameSock(dir, name string) string   { return filepath.Join(dir, "n-"+NameKey(name)+".sock") }
func nameLock(dir, name string) string   { return filepath.Join(dir, "n-"+NameKey(name)+".lock") }

// Dir is the folder of the sockets under yugao's state folder (xdg.StateDir).
func Dir(stateDir string) string { return filepath.Join(stateDir, "tui") }

// Errors.
var (
	// ErrUnsupported: no socket on this system (Windows, or the peer's uid cannot be read).
	ErrUnsupported = errors.New("the TUI's socket is not supported on this system")
	// ErrPathLong: the socket's path is longer than a socket's may be.
	ErrPathLong = errors.New("the socket's path is too long")
	// ErrInTheWay: something not a socket of the user's own is at the socket's path.
	ErrInTheWay = errors.New("another file is at the socket's path")
)

// NameTakenError: a TUI of the name runs already (exit code 4). PID is 0 when it did not
// answer.
type NameTakenError struct {
	Name string
	PID  int
}

func (e *NameTakenError) Error() string {
	return fmt.Sprintf("a yugao tui named %s runs already (pid %d)", e.Name, e.PID)
}

// Failure is why a place was not given (design.md 5 章): the exit code and the reason of
// --json (not_running, not_answering, refused, name_mismatch, other_home), and the TUI's
// refusal in snake_case for refused.
type Failure struct {
	Code   int
	Reason string
	Detail string
	// Running is the TUI that refused (refused only).
	Running *Running
}

func (f *Failure) Error() string {
	if f.Detail != "" {
		return f.Reason + ": " + f.Detail
	}
	return f.Reason
}

// The reasons of a Failure.
const (
	ReasonNotRunning   = "not_running"
	ReasonNotAnswering = "not_answering"
	ReasonRefused      = "refused"
	ReasonNameMismatch = "name_mismatch"
	ReasonOtherHome    = "other_home"
)

// Detail is a refusal of the socket in snake_case, as --json and MCP show it.
func Detail(refusal string) string { return strings.ReplaceAll(refusal, " ", "_") }

// fromKind is the kind of a from counted apart (design.md 0.2): cli or mcp; "" when it
// is of neither form.
func fromKind(from string) string {
	if from == "cli" {
		return "cli"
	}
	if name, ok := strings.CutPrefix(from, "mcp:"); ok && clientNameRE.MatchString(name) {
		return "mcp"
	}
	return ""
}

// clientNameRE is an MCP client's name as actor.CleanName keeps it.
var clientNameRE = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
