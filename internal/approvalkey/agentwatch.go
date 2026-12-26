package approvalkey

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// AgentWatchFile is the file that keeps which agents wait on what (wait_for_request,
// wait_for_review, list_messages' wait_sec and their commands; openspec/changes/archive/2026-12-22-agent-watch
// design-status.md 10 章), in yugao's state folder: the waits are reads, and the stores of
// the other repositories are opened only to read, so they are not written in a store. It is
// the agents' word: it is shown, and may only hold back what yugao does by itself (putting
// a line in a terminal, #433; removing a worktree), never choose where or what.
const AgentWatchFile = "agent-watch.json"

// The bounds of the file (design-status.md 10.2).
const (
	MaxAgentWatches    = 64
	maxAgentWatchDoc   = 64 << 10
	MaxWatchWriter     = 128
	watchThin          = 10 * time.Second
	maxWatchLength     = 30 * time.Minute
	maxWatchScopeBytes = 256
)

// The waits a record says (WatchRecord.Via).
const (
	WatchViaRequest  = "wait_for_request"
	WatchViaReview   = "wait_for_review"
	WatchViaMessages = "list_messages"
)

// WatchRecord is one agent's wait: who waits (Writer), on what (Scope, the repository's
// owner/name; Lane and Change, the narrowing, "" for none), through what (Via), and when.
// ServerLane is the MCP server's lane (`yugao mcp --lane`), a hint for the screens only.
// Ended is zero while it waits. Idle: it ended with nothing given to the agent (false in a
// record of an earlier yugao, which did not tell).
//
// Pane and Socket are the terminal the agent said it runs in (HERDR_PANE_ID and
// HERDR_SOCKET_PATH, or rex's REX_BLOCK and REX_SERVER, both or neither; #433, openspec/changes/archive/2026-12-26-agent-nudge design-agents.md
// 1.3): the agent's word, so only a mark of the screens. Got is when a wait of the same key
// last gave the agent something (zero: never, or not known); Mark keeps it.
type WatchRecord struct {
	Scope, Writer, Via string
	Lane, Change       string
	ServerLane         string
	Since, Until       time.Time
	Ended              time.Time
	Idle               bool
	Pane, Socket       string
	Got                time.Time
}

// key is what makes two records the same: a newer one is written over the older.
func (r WatchRecord) key() [7]string {
	return [7]string{r.Scope, r.Writer, r.Via, r.Lane, r.Change, r.Pane, r.Socket}
}

// The bounds of a record's terminal.
const (
	maxWatchPane   = 64
	maxWatchSocket = 256
)

// WatchTerminal is pane and socket as a record may keep them: both "" when either is not of
// its form (ValidPaneID; an absolute path of at most 256 bytes that can be shown).
func WatchTerminal(pane, socket string) (string, string) {
	if !ValidPaneID(pane) || !validSocket(socket) {
		return "", ""
	}
	return pane, socket
}

func validSocket(s string) bool {
	return len(s) <= maxWatchSocket && filepath.IsAbs(s) && termsafe.String(s) == s && !strings.ContainsAny(s, "\r\n\t")
}

// ValidPaneID reports whether s may be a terminal's id of a screen: at most 64 letters,
// digits and : _ -, the first a letter or a digit.
func ValidPaneID(s string) bool {
	if s == "" || len(s) > maxWatchPane {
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

// watchDoc and watchLine are the file's form.
type watchDoc struct {
	V       int         `json:"v"`
	Watches []watchLine `json:"watches"`
}

type watchLine struct {
	Scope      string `json:"scope"`
	Writer     string `json:"writer"`
	Via        string `json:"via"`
	Lane       string `json:"lane"`
	Change     string `json:"change"`
	ServerLane string `json:"server_lane"`
	Since      string `json:"since"`
	Until      string `json:"until"`
	Ended      string `json:"ended"`
	Idle       bool   `json:"idle,omitempty"`
	Pane       string `json:"pane,omitempty"`
	Socket     string `json:"socket,omitempty"`
	Got        string `json:"got,omitempty"`
}

func lineOf(r WatchRecord) watchLine {
	l := watchLine{Scope: r.Scope, Writer: r.Writer, Via: r.Via, Lane: r.Lane, Change: r.Change, ServerLane: r.ServerLane,
		Since: r.Since.UTC().Format(time.RFC3339Nano), Until: r.Until.UTC().Format(time.RFC3339Nano),
		Pane: r.Pane, Socket: r.Socket}
	if !r.Ended.IsZero() {
		l.Ended, l.Idle = r.Ended.UTC().Format(time.RFC3339Nano), r.Idle
	}
	if !r.Got.IsZero() {
		l.Got = r.Got.UTC().Format(time.RFC3339Nano)
	}
	return l
}

// record is l when it is of its form (design-status.md 10.2), else false.
func (l watchLine) record() (WatchRecord, bool) {
	r := WatchRecord{Scope: l.Scope, Writer: l.Writer, Via: l.Via, Lane: l.Lane, Change: l.Change, ServerLane: l.ServerLane}
	var err error
	if r.Since, err = time.Parse(time.RFC3339Nano, l.Since); err != nil {
		return WatchRecord{}, false
	}
	if r.Until, err = time.Parse(time.RFC3339Nano, l.Until); err != nil {
		return WatchRecord{}, false
	}
	if l.Ended != "" {
		if r.Ended, err = time.Parse(time.RFC3339Nano, l.Ended); err != nil {
			return WatchRecord{}, false
		}
		r.Idle = l.Idle
	}
	// What a terminal or the last thing given is not of its form is left out, not the record.
	r.Pane, r.Socket = WatchTerminal(l.Pane, l.Socket)
	if got, err := time.Parse(time.RFC3339Nano, l.Got); err == nil {
		r.Got = got
	}
	return r, r.valid()
}

// valid reports whether r is of its form: a scope owner/name, an agent's writer of at most
// MaxWatchWriter bytes, a known wait, lanes and a change of theirs, and times in order
// within maxWatchLength.
func (r WatchRecord) valid() bool {
	switch {
	case !validWatchScope(r.Scope), !validWatchWriter(r.Writer):
		return false
	case r.Via != WatchViaRequest && r.Via != WatchViaReview && r.Via != WatchViaMessages:
		return false
	case r.Lane != "" && !review.ValidLane(r.Lane), r.ServerLane != "" && !review.ValidLane(r.ServerLane):
		return false
	case r.Change != "" && !review.ValidID(review.PrefixChange, r.Change):
		return false
	case r.Since.IsZero() || r.Until.Before(r.Since) || r.Until.Sub(r.Since) > maxWatchLength:
		return false
	case !r.Ended.IsZero() && r.Ended.Before(r.Since):
		return false
	}
	return true
}

// validWatchScope reports whether s is of an owner/name's form: two names of letters,
// digits and - _ . joined by one slash.
func validWatchScope(s string) bool {
	if len(s) > maxWatchScopeBytes {
		return false
	}
	slash := -1
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '_', c == '.':
		case c == '/' && slash < 0:
			slash = i
		default:
			return false
		}
	}
	return slash > 0 && slash < len(s)-1
}

// validWatchWriter reports whether s may be a record's writer: an agent's
// (agent:mcp:<name>, agent:cli), UTF-8, at most MaxWatchWriter bytes.
func validWatchWriter(s string) bool {
	return len(s) > len("agent:") && len(s) <= MaxWatchWriter && s[:len("agent:")] == "agent:" && utf8.ValidString(s)
}

// ClipWatchWriter is s cut to MaxWatchWriter bytes on a character's boundary (a client's
// name is the agent's to choose).
func ClipWatchWriter(s string) string {
	if len(s) <= MaxWatchWriter {
		return s
	}
	s = s[:MaxWatchWriter]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// AgentWatches keeps the records in a file at path, which must not be inside any of
// inside (the repository's work tree and git folder).
type AgentWatches struct {
	path   string
	inside []string
	uid    int // the user whose files are trusted (os.Getuid)

	mu   sync.Mutex
	seen fs.FileInfo   // the file as Read last read it (nil: none read)
	last []WatchRecord // what it read then
}

// NewAgentWatches is the records kept at path, which must not be inside any of the
// repositories in (NoRepo for none; nil and a repository without its git folder panic).
func NewAgentWatches(path string, in []Inside) *AgentWatches {
	k := newKey(path, insideDirs("NewAgentWatches", in)...)
	return &AgentWatches{path: k.path, inside: k.inside, uid: k.uid}
}

// Mark writes r under the file's lock, at now. A wait's start (Ended zero) is not written
// when the same key's record began less than 10 seconds ago and still waits: Mark answers
// false, and the caller writes no end either. A wait's end is written over its own start
// only (the same key and Since): when another has taken the key, nothing is written. Got is
// kept from the key's record before, and made the end's time by an end that gave something
// (r's own Got is not looked at). The
// records past MaxAgentWatches are dropped, the oldest first. A file that is not of its
// form, too large, a link or not the user's is read as no records and written anew.
func (a *AgentWatches) Mark(r WatchRecord, now time.Time) (wrote bool, err error) {
	defer func() { err = hidePath(err) }()
	r.Writer = ClipWatchWriter(r.Writer)
	r.Pane, r.Socket = WatchTerminal(r.Pane, r.Socket)
	r.Got = time.Time{}
	if !r.valid() {
		return false, nil
	}
	k := &Key{path: a.path, inside: a.inside, uid: a.uid}
	if err := k.checkPlace(); err != nil {
		return false, i18n.Errorf(tOthersInRepo, shown(a.path))
	}
	dir := filepath.Dir(a.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return false, err
	}
	if err := checkDirAs(tWatchWhat, dir, fi, a.uid); err != nil {
		return false, err
	}
	unlock, err := lockFileAs(a.path+".lock", tWatchBusy)
	if err != nil {
		return false, err
	}
	defer unlock()
	recs := a.read() // anything not read is no records, written anew
	i := slices.IndexFunc(recs, func(o WatchRecord) bool { return o.key() == r.key() })
	switch {
	case r.Ended.IsZero():
		if i >= 0 {
			o := recs[i]
			// A record of a time ahead (a clock gone back) thins nothing.
			if d := now.Sub(o.Since); o.Ended.IsZero() && o.Until.After(now) && d >= 0 && d < watchThin {
				return false, nil
			}
			r.Got = o.lastGot()
			recs[i] = r
		} else {
			recs = append(recs, r)
		}
	default:
		if i < 0 || !recs[i].Since.Equal(r.Since) {
			return false, nil
		}
		r.Got = recs[i].Got
		r.Got = r.lastGot()
		recs[i] = r
	}
	return true, a.write(recs)
}

// lastGot is when r's agent was last given something: Got, or its end when that gave.
func (r WatchRecord) lastGot() time.Time {
	if !r.Ended.IsZero() && !r.Idle && r.Ended.After(r.Got) {
		return r.Ended
	}
	return r.Got
}

// Read is the records of the file, those not of their form left out; none when there is no
// file, or it is a link, not the user's, too large or not of its form. The file is read
// again only when it changed since the last Read (os.Lstat): the screens read it every
// second.
func (a *AgentWatches) Read() []WatchRecord {
	fi, err := os.Lstat(a.path)
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		a.seen, a.last = nil, nil
		return nil
	}
	if a.seen != nil && os.SameFile(a.seen, fi) && a.seen.ModTime().Equal(fi.ModTime()) && a.seen.Size() == fi.Size() {
		return slices.Clone(a.last)
	}
	a.seen, a.last = fi, a.read()
	return slices.Clone(a.last)
}

// read reads the file (no lock: it is only ever renamed in place whole).
func (a *AgentWatches) read() []WatchRecord {
	if fi, err := os.Lstat(filepath.Dir(a.path)); err != nil || checkDirAs(tWatchWhat, filepath.Dir(a.path), fi, a.uid) != nil {
		return nil
	}
	fi, err := os.Lstat(a.path)
	if err != nil || checkFileAs(tWatchWhat, a.path, fi, a.uid) != nil {
		return nil
	}
	errBig := errors.New("too large")
	b, err := readChecked(tWatchWhat, a.path, fi, a.uid, maxAgentWatchDoc, errBig, errBig)
	if err != nil {
		return nil
	}
	var d watchDoc
	if json.Unmarshal(b, &d) != nil || d.V != 1 {
		return nil
	}
	out := make([]WatchRecord, 0, len(d.Watches))
	for _, l := range d.Watches {
		r, ok := l.record()
		if !ok || slices.ContainsFunc(out, func(o WatchRecord) bool { return o.key() == r.key() }) {
			continue
		}
		out = append(out, r)
		if len(out) == MaxAgentWatches {
			break
		}
	}
	return out
}

// write writes recs, the MaxAgentWatches newest by Since (fewer when they would pass the
// file's bound), to a new file next to the record's and renames it over it: a link put in
// its place is replaced, never followed.
func (a *AgentWatches) write(recs []WatchRecord) error {
	slices.SortStableFunc(recs, func(x, y WatchRecord) int { return y.Since.Compare(x.Since) })
	if len(recs) > MaxAgentWatches {
		recs = recs[:MaxAgentWatches]
	}
	var b []byte
	for {
		d := watchDoc{V: 1, Watches: make([]watchLine, 0, len(recs))}
		for _, r := range recs {
			d.Watches = append(d.Watches, lineOf(r))
		}
		var err error
		if b, err = json.Marshal(d); err != nil {
			return err
		}
		if len(b) <= maxAgentWatchDoc || len(recs) == 0 {
			break
		}
		recs = recs[:len(recs)-1]
	}
	f, err := os.CreateTemp(filepath.Dir(a.path), ".agent-watch-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, 0o600)
	}
	if err == nil {
		err = os.Rename(tmp, a.path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}
