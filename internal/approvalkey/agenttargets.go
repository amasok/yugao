package approvalkey

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// AgentTargetsFile is the file, in yugao's state folder, that keeps which terminal screen
// the user chose for each change, to tell its agent of what was handed over (#433,
// openspec/changes/archive/2026-12-26-agent-nudge design.md 4.2). Only the TUI writes and reads it. An agent
// running as the same user outside a sandbox can write it too: what it says is checked
// against the terminal before anything is put there, and is no proof of who chose it.
const AgentTargetsFile = "agent-targets.json"

// The bounds of the file (design.md 4.2).
const (
	MaxAgentTargets    = 200
	maxAgentTargetsDoc = 256 << 10
	maxTargetFolder    = 4096
	maxTargetAgent     = 64
)

// AgentTarget is the screen chosen for one change.
type AgentTarget struct {
	Change   string // the change's id
	Kind     string // the terminal program: "herdr" or "rex"
	Socket   string // its server's socket
	Terminal string // the screen's id that stays when it is moved
	Pane     string // the screen's id as it was chosen
	Agent    string // the kind of agent on it ("": not known to be one)
	Folder   string // the folder it worked in ("": not known)
	Group    int    // the foreground process group
	At       time.Time
}

type targetsDoc struct {
	V       int          `json:"v"`
	Targets []targetLine `json:"targets"`
}

type targetLine struct {
	Change   string `json:"change"`
	Kind     string `json:"terminal"`
	Socket   string `json:"socket"`
	Terminal string `json:"terminal_id"`
	Pane     string `json:"pane_id"`
	Agent    string `json:"agent"`
	Folder   string `json:"folder"`
	Group    int    `json:"group"`
	At       string `json:"at"`
}

// valid reports whether t is of its form.
func (t AgentTarget) valid() bool {
	switch {
	case !review.ValidID(review.PrefixChange, t.Change), t.Kind != "herdr" && t.Kind != "rex":
		return false
	case !ValidPaneID(t.Terminal), !ValidPaneID(t.Pane), t.Group <= 0, t.At.IsZero():
		return false
	case !validSocket(t.Socket):
		return false
	case len(t.Agent) > maxTargetAgent || termsafe.String(t.Agent) != t.Agent:
		return false
	case t.Folder != "" && (len(t.Folder) > maxTargetFolder || !filepath.IsAbs(t.Folder) || !utf8.ValidString(t.Folder)):
		return false
	}
	return true
}

func (l targetLine) target() (AgentTarget, bool) {
	at, err := time.Parse(time.RFC3339Nano, l.At)
	if err != nil {
		return AgentTarget{}, false
	}
	t := AgentTarget{Change: l.Change, Kind: l.Kind, Socket: l.Socket, Terminal: l.Terminal, Pane: l.Pane,
		Agent: l.Agent, Folder: l.Folder, Group: l.Group, At: at}
	return t, t.valid()
}

// ErrBadTarget is a target not of its form: nothing is written.
var ErrBadTarget = errors.New("approvalkey: the terminal's screen is not of its form")

// AgentTargets keeps the targets in a file at path, on the conditions of AgentWatches.
type AgentTargets struct {
	path   string
	inside []string
	uid    int // the user whose files are trusted (os.Getuid)
}

// NewAgentTargets is the targets kept at path, which must not be inside any of the
// repositories in (NoRepo for none; nil and a repository without its git folder panic).
func NewAgentTargets(path string, in []Inside) *AgentTargets {
	k := newKey(path, insideDirs("NewAgentTargets", in)...)
	return &AgentTargets{path: k.path, inside: k.inside, uid: k.uid}
}

// All are the targets of the file, none when it cannot be read.
func (a *AgentTargets) All() []AgentTarget {
	ts, _ := a.read()
	return ts
}

// Target is the change's target, false when there is none. An error: the file is there and
// is not to be trusted or not of its form, so whether the user chose one is not known.
func (a *AgentTargets) Target(change string) (AgentTarget, bool, error) {
	ts, err := a.read()
	if err != nil {
		return AgentTarget{}, false, hidePath(err)
	}
	i := slices.IndexFunc(ts, func(t AgentTarget) bool { return t.Change == change })
	if i < 0 {
		return AgentTarget{}, false, nil
	}
	return ts[i], true, nil
}

// Set makes t its change's target, over the one before. The targets past MaxAgentTargets are
// dropped, the oldest first.
func (a *AgentTargets) Set(t AgentTarget) error {
	if !t.valid() {
		return ErrBadTarget
	}
	return a.change(func(ts []AgentTarget) ([]AgentTarget, bool) {
		ts = slices.DeleteFunc(ts, func(o AgentTarget) bool { return o.Change == t.Change })
		return append(ts, t), true
	})
}

// Forget drops the change's target (nil when it has none).
func (a *AgentTargets) Forget(change string) error {
	if _, err := os.Lstat(a.path); errors.Is(err, fs.ErrNotExist) {
		return nil // (no file is made only to forget)
	}
	return a.change(func(ts []AgentTarget) ([]AgentTarget, bool) {
		n := len(ts)
		ts = slices.DeleteFunc(ts, func(o AgentTarget) bool { return o.Change == change })
		return ts, len(ts) != n
	})
}

// change writes what fn makes of the targets, under the file's lock (nothing when fn says it
// changed none).
func (a *AgentTargets) change(fn func([]AgentTarget) ([]AgentTarget, bool)) (err error) {
	defer func() { err = hidePath(err) }()
	k := &Key{path: a.path, inside: a.inside, uid: a.uid}
	if err := k.checkPlace(); err != nil {
		return i18n.Errorf(tTargetsInRepo, shown(a.path))
	}
	dir := filepath.Dir(a.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if err := checkDirAs(tTargetsWhat, dir, fi, a.uid); err != nil {
		return err
	}
	unlock, err := lockFileAs(a.path+".lock", tTargetsBusy)
	if err != nil {
		return err
	}
	defer unlock()
	was, bad := a.read()
	ts, changed := fn(was)
	if !changed && bad == nil { // (one that cannot be read is written anew, forgetting too)
		return nil
	}
	return a.write(ts)
}

// maxTargetsAgain is how often a file replaced while it was read is read again.
const maxTargetsAgain = 100

var (
	errTargetsSwapped = errors.New("approvalkey: the file of the chosen screens was replaced")
	errTargetsLarge   = errors.New("approvalkey: the file of the chosen screens is too large")
)

// bytes is what the file holds, once looked at: errTargetsSwapped when it was replaced
// meanwhile.
func (a *AgentTargets) bytes() ([]byte, error) {
	dir := filepath.Dir(a.path)
	fi, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if err := checkDirAs(tTargetsWhat, dir, fi, a.uid); err != nil {
		return nil, err
	}
	if fi, err = os.Lstat(a.path); err != nil {
		return nil, err
	}
	if err := checkFileAs(tTargetsWhat, a.path, fi, a.uid); err != nil {
		return nil, err
	}
	return readChecked(tTargetsWhat, a.path, fi, a.uid, maxAgentTargetsDoc, errTargetsSwapped, errTargetsLarge)
}

// read is the file's targets, those not of their form left out, one for each change; none
// when the file is not there. An error when it is inside a repository, a link, not the
// user's, writable by others, too large or not of its form.
func (a *AgentTargets) read() ([]AgentTarget, error) {
	if (&Key{path: a.path, inside: a.inside, uid: a.uid}).checkPlace() != nil {
		return nil, i18n.Errorf(tTargetsInRepo, shown(a.path))
	}
	b, err := a.bytes()
	// A write puts another file in its place: read as none, the user's choice would give way
	// to the nearest agent.
	for n := 0; errors.Is(err, errTargetsSwapped) && n < maxTargetsAgain; n++ {
		b, err = a.bytes()
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case errors.Is(err, errTargetsLarge):
		return nil, i18n.Errorf(tTargetsBroken)
	case err != nil:
		return nil, err
	}
	var d targetsDoc
	if json.Unmarshal(b, &d) != nil || d.V != 1 {
		return nil, i18n.Errorf(tTargetsBroken)
	}
	var out []AgentTarget
	for _, l := range d.Targets {
		t, ok := l.target()
		if !ok || slices.ContainsFunc(out, func(o AgentTarget) bool { return o.Change == t.Change }) {
			continue
		}
		out = append(out, t)
		if len(out) == MaxAgentTargets {
			break
		}
	}
	return out, nil
}

// write writes ts, the MaxAgentTargets newest (fewer when they would pass the file's bound),
// to a new file next to the targets' and renames it over it: a link put in its place is
// replaced, never followed.
func (a *AgentTargets) write(ts []AgentTarget) error {
	slices.SortStableFunc(ts, func(x, y AgentTarget) int { return y.At.Compare(x.At) })
	ts = ts[:min(len(ts), MaxAgentTargets)]
	var b []byte
	for {
		d := targetsDoc{V: 1, Targets: make([]targetLine, 0, len(ts))}
		for _, t := range ts {
			d.Targets = append(d.Targets, targetLine{Change: t.Change, Kind: t.Kind, Socket: t.Socket, Terminal: t.Terminal,
				Pane: t.Pane, Agent: t.Agent, Folder: t.Folder, Group: t.Group, At: t.At.UTC().Format(time.RFC3339Nano)})
		}
		var err error
		if b, err = json.Marshal(d); err != nil {
			return err
		}
		if len(b) <= maxAgentTargetsDoc || len(ts) == 0 {
			break
		}
		ts = ts[:len(ts)-1]
	}
	f, err := os.CreateTemp(filepath.Dir(a.path), ".agent-targets-*") // (0600)
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, a.path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}
