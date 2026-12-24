// Package tuiopen is the way into a running `yugao tui` from outside (Issue #217,
// openspec/changes/archive/2026-12-18-tui-open design.md 2〜5 章): the TUI's socket in
// $XDG_STATE_HOME/yugao/tui/ (Serve), and the caller's side (List, Choose, ByLane, Send)
// that `yugao tui open` and MCP's open_in_tui use. A TUI's socket is <pid>.sock, or with a
// lane l-<key>.sock, held with l-<key>.lock. Besides a Place to open, a caller can ask for
// the version and what the TUI is doing (Statuses, #309), and ask it to end when nothing
// being written would be lost (quit.go, #308): the connection answered "closing" is held
// till the TUI's process ends, so its being cut tells the caller of the end.
//
// It knows nothing of the TUI: the TUI's side is a Desk (internal/tui's Remote), joined by
// cmd/yugao. Only Linux and macOS, where the peer's uid can be read, have the socket.
package tuiopen

import (
	"crypto/hmac"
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
	// RefBadTab: a tab not known (agent-watch design-status.md 12.3), told apart from the
	// bad request of a TUI too old to know tab.
	RefBadTab = "bad tab"
)

// TabAgent is the one tab a place may be opened on (agent-watch design-status.md 12.1).
const TabAgent = "agent"

// DetailOldTUI is the detail of a refusal of a place with a tab by a TUI too old to know
// tab (design-status.md 12.3): it is not opened on its overview instead.
const DetailOldTUI = "old_tui"

// The states of an open the TUI took (design-tui.md 1 章).
const (
	StateOpened = "opened"
	StateHeld   = "held"
	StateQueued = "queued"
)

// Why the TUI only kept a place (held), told to a caller that asks (request.Why): these
// words only, never what is on the TUI's screen (openspec/changes/archive/2026-12-23-open-approval-move
// design.md 4 章).
const (
	WhyApproval   = "approval"   // a confirmation screen, or a group's, is open
	WhyUnfinished = "unfinished" // an input, a question, a choice or the keys' list is open
	WhyBusy       = "busy"       // something is being sent, synced, written or gone to
	WhyRecentKey  = "recent_key" // a key was pressed just before
	WhyJustMoved  = "just_moved" // it went to another place just before
)

// knownWhy is why when it is one of the Why words, else "".
func knownWhy(why string) string {
	switch why {
	case WhyApproval, WhyUnfinished, WhyBusy, WhyRecentKey, WhyJustMoved:
		return why
	}
	return ""
}

// What a TUI is doing, answered to status (#309, openspec/changes/archive/2026-12-24-tui-quit design.md 1.2):
// these words only, never what is written nor where.
const (
	ActivityIdle    = "idle"    // closing it now loses nothing
	ActivityWriting = "writing" // something is being written, asked or chosen
	ActivityBusy    = "busy"    // something is being sent, synced, written or gone to
)

// knownActivity is a when it is one of the Activity words, else "".
func knownActivity(a string) string {
	switch a {
	case ActivityIdle, ActivityWriting, ActivityBusy:
		return a
	}
	return ""
}

// What a TUI answers to quit (#308, openspec/changes/archive/2026-12-24-tui-quit design.md 1.1・2 章), and what
// `yugao tui quit` says besides: a caller may start a TUI again on closed only.
const (
	QuitClosing    = "closing"     // it ends (its process may still be there)
	QuitKept       = "kept"        // it stays, nothing of it changed
	QuitClosed     = "closed"      // its process ended
	QuitNotRunning = "not_running" // there is none
)

// Why a TUI stayed (kept), with the Activity words writing and busy.
const (
	QuitRecentInput  = "recent_input"  // the user did something just before
	QuitOff          = RefOff          // [ui] remote_open = false
	QuitNotAnswering = "not_answering" // it did not answer in time
	QuitOldTUI       = DetailOldTUI    // too old to know quit
	QuitAmbiguous    = "ambiguous"     // more than one it may be
)

// knownQuitWhy is why when it is one a TUI answers to quit, else "".
func knownQuitWhy(why string) string {
	switch why {
	case ActivityWriting, ActivityBusy, QuitRecentInput, QuitNotAnswering:
		return why
	}
	return ""
}

// QuitCode is `yugao tui quit`'s exit code of state.
func QuitCode(state string) int {
	switch state {
	case QuitClosed:
		return 0
	case QuitKept:
		return 2
	case QuitNotRunning:
		return 3
	}
	return 1
}

// quitUntilMax is how far ahead quit's until may be.
const quitUntilMax = 5 * time.Second

// versionRE is a version as a build has it: no control character, no space, at most 64.
var versionRE = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+_-]{0,63}$`)

// knownVersion is v when it is of a version's form, else "".
func knownVersion(v string) string {
	if versionRE.MatchString(v) {
		return v
	}
	return ""
}

// Place is what a caller asks the TUI to open (approval-lane design-ui.md 2.1): a target
// (with Approval, its approval's screen), or section 4 (Approvals), narrowed to
// ApprovalsLane when it is not "". Exactly one of Target and Approvals. Tab is the tab the
// target is opened on ("" its overview, or TabAgent: agent-watch design-status.md 12 章),
// with a target only and not with Approval.
type Place struct {
	Target        string
	Approval      bool
	Approvals     bool
	ApprovalsLane string
	Tab           string
}

// Desk is the TUI's side of the socket (internal/tui's Remote).
type Desk interface {
	// Deliver gives the TUI a place to open, received at at, and waits for what it did
	// (state) or why it refused (refusal, one of the Ref marks); queued when it did not
	// answer in time. why is why it was only kept (held), one of the Why words. The
	// place's forms were checked by the server.
	Deliver(p Place, from string, at time.Time) (state, why, refusal string)
	// Info is where the TUI started (inside a repository, its owner/name) and when the
	// user last used it (zero: never).
	Info() (inside bool, scope string, lastInput time.Time)
	// Where are the real paths of the work trees the TUI has open (its repositories'
	// screens and the folder it runs in). Only their marks (WorktreeMark) are answered.
	Where() []string
	// Activity is what the TUI is doing, one of the Activity words, as its view last noted
	// it: read at once, without waiting for the view.
	Activity() string
	// Quit asks the TUI to end as q does, when nothing would be lost, and waits for its
	// decision till until, past which it must not end for this request: closing once the
	// ending began, else why it stays (writing, busy, recent_input, not_answering).
	Quit(until time.Time) (closing bool, why string)
	// Remade says once that the lane's socket was replaced and made again; GaveUp that it
	// could not be, and the lane was let go.
	Remade(lane string)
	GaveUp(lane string)
}

// Self is the TUI that waits: what info answers, and what it takes.
type Self struct {
	PID, PPID int
	Lane      string // --lane ("" none)
	Accepts   bool   // [ui] remote_open
	Home      string // localsock.HomeMark
	Folder    string // the real path of the folder it started in
	Started   time.Time
	Version   string // as `yugao version` says it, answered to status
}

// request is one line a caller sends (design.md 3 章).
type request struct {
	V        int    `json:"v"`
	Op       string `json:"op"`
	Home     string `json:"home"`
	From     string `json:"from,omitempty"`
	Target   string `json:"target,omitempty"`
	Approval bool   `json:"approval,omitempty"`
	// Approvals opens section 4 (in place of a target), narrowed to ApprovalsLane when
	// it is given (approval-lane design-ui.md 2.1).
	Approvals     bool   `json:"approvals,omitempty"`
	ApprovalsLane string `json:"approvals_lane,omitempty"`
	// Tab opens the target on a tab (agent only; design-status.md 12.3). A TUI too old to
	// know it refuses the request (bad request: an unknown key).
	Tab string `json:"tab,omitempty"`
	// Why asks why the place was only kept (open-approval-move design.md 4.3); it means
	// something from cli only. A TUI too old to know it refuses the request as with Tab.
	Why bool `json:"why,omitempty"`
	// Until is quit's: the time (Unix milliseconds) past which the TUI must not end for it
	// (tui-quit design.md 2・3.3 章). nil: not given.
	Until *int64 `json:"until,omitempty"`
}

// newerOK reports whether a key not known in the answer to r is passed over: for the ops
// added with it (tui-quit design.md 2 章), so that a key added later needs no op of its own.
// The answers to the ops of before are refused whole, as they always were.
func (r request) newerOK() bool { return r.Op == "status" || r.Op == "quit" }

// Info is what a TUI answers to info (design.md 3.2). No key is added: a caller of a former
// version refuses an answer with one it does not know (a new op says more: status).
type Info struct {
	PID         int    `json:"pid"`
	PPID        int    `json:"ppid"`
	Lane        string `json:"lane"`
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
	Where *where `json:"where,omitempty"`
	// Status is written to status only.
	Status *status `json:"status,omitempty"`
	State  string  `json:"state,omitempty"`
	// Why is written only to a caller that asked: one of a former version refuses an answer
	// with a key it does not know.
	Why   string `json:"why,omitempty"`
	Error string `json:"error,omitempty"`
}

// where is a TUI's answer to where: the marks of the work trees it has open (#258,
// openspec/changes/archive/2026-12-23-pr-followup design-merge.md 3.8), never their paths.
type where struct {
	Marks []string `json:"marks"`
}

// status is a TUI's answer to status (#309): its version and what it is doing.
type status struct {
	Version  string `json:"version"`
	Activity string `json:"activity"`
}

// maxMarks bounds the marks one TUI answers.
const maxMarks = 16

// WorktreeMark is the mark of the work tree whose real path is top, for a caller that runs
// with the same folders (home: localsock.HomeMark): an HMAC of the path with it.
func WorktreeMark(home, top string) string {
	h := hmac.New(sha256.New, []byte(home))
	h.Write([]byte("yugao-worktree\x00" + top))
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// LaneKey is the key of a TUI's lane in its files' names: the first 16 bytes of the
// lane's SHA-256, in hexadecimal.
func LaneKey(lane string) string {
	h := sha256.Sum256([]byte(lane))
	return hex.EncodeToString(h[:16])
}

// The names of the files in the folder (design.md 2.1, approval-lane design-rename.md
// 1 章): any other (an n-<key>.sock of a former version among them) is never read nor
// removed.
var (
	pidSockRE  = regexp.MustCompile(`^[1-9][0-9]{0,9}\.sock$`)
	laneSockRE = regexp.MustCompile(`^l-[0-9a-f]{32}\.sock$`)
)

// pidSock is the socket of the TUI of pid with no lane; laneSock and laneLock a lane's.
func pidSock(dir string, pid int) string { return filepath.Join(dir, strconv.Itoa(pid)+".sock") }
func laneSock(dir, lane string) string   { return filepath.Join(dir, "l-"+LaneKey(lane)+".sock") }
func laneLock(dir, lane string) string   { return filepath.Join(dir, "l-"+LaneKey(lane)+".lock") }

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

// LaneTakenError: a TUI of the lane runs already (exit code 4). PID is 0 when it did not
// answer.
type LaneTakenError struct {
	Lane string
	PID  int
}

func (e *LaneTakenError) Error() string {
	return fmt.Sprintf("a yugao tui of the lane %s runs already (pid %d)", e.Lane, e.PID)
}

// Failure is why a place was not given (design.md 5 章): the exit code and the reason of
// --json (not_running, not_answering, refused, lane_mismatch, other_home), and the TUI's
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
	ReasonLaneMismatch = "lane_mismatch"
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
