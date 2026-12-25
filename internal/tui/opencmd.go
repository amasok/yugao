package tui

import (
	"context"
	"slices"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// The overview's O: the user's own command of [open] command is handed the pull request
// (#395, openspec/changes/archive/2026-12-25-open-command design.md 3・4・7 章). It is run behind the screen,
// with no terminal, and never stopped: the result is said on the line below whatever
// screen is then on show. Nothing is written to the store or to GitHub.

var (
	tKeyOpenCmd = i18n.New("O コマンド", "O command")
	// The line of ? (only when the setting is used): after the overview's own keys.
	tOverviewOpenHelp = i18n.New("            O 設定したコマンドに PR を渡す ([open] command)", "            O hand the PR to your command ([open] command)")

	tOpenRunning    = i18n.New("%[1]s を動かしています… (%[2]s)", "running %[1]s… (%[2]s)")
	tOpenBusy       = i18n.New("まだ動いています: %s", "still running: %s")
	tOpenNoRepo     = i18n.New("PR のリポジトリ (owner/name) が分からないので動かせません", "the pull request's repository (owner/name) is not known: nothing was run")
	tOpenNoHome     = i18n.New("ホームフォルダが分からないので動かせません (HOME を絶対パスにしてください)", "the home folder is not known: nothing was run (set HOME to an absolute path)")
	tOpenFailed     = i18n.New("%[1]s が失敗しました (終了コード %[2]d, %[3]s)", "%[1]s failed (exit %[2]d, %[3]s)")
	tOpenFailedLine = i18n.New("%[1]s が失敗しました (終了コード %[2]d, %[3]s): %[4]s", "%[1]s failed (exit %[2]d, %[3]s): %[4]s")
	tOpenSignaled   = i18n.New("%[1]s がシグナルで止まりました (%[2]s)", "%[1]s was stopped by a signal (%[2]s)")
	tOpenNotFound   = i18n.New("%s が見つかりません (PATH を確かめてください)", "%s was not found (check PATH)")
	tOpenNotStarted = i18n.New("%[1]s を動かせませんでした (%[2]s): %[3]s", "%[1]s could not be run (%[2]s): %[3]s")
	tOpenWaiting    = i18n.New("%[1]s はまだ動いています。待つのをやめました (%[2]s)", "%[1]s is still running; no longer waiting for it (%[2]s)")
)

// OpenKind is how a run of the user's command ended.
type OpenKind int

const (
	OpenDone       OpenKind = iota // ended with 0
	OpenFailed                     // ended with Code, not 0
	OpenSignaled                   // ended by a signal
	OpenNotFound                   // no such program
	OpenNotStarted                 // it could not be started (Err)
	OpenWaiting                    // not ended after the wait: left running, no longer waited for
	OpenNoHome                     // the home folder is not known: nothing was run
	OpenBadTarget                  // the pull request's name is not of the form: nothing was run
)

// OpenResult is how a run of the user's command ended.
type OpenResult struct {
	Kind OpenKind
	Code int // OpenFailed
	// Stderr is the first line of its standard error (OpenFailed; "" none), Err why it was
	// not started (OpenNotStarted).
	Stderr, Err termsafe.Text
}

// openNameShown is how much of the program's name is shown.
const openNameShown = 40

// OpenCommand is the user's command of one TUI: every screen (the dashboard, each
// repository's, those made again after ErrMove) is given the same one, so that one command
// at most is waited for and its result reaches the screen then on show.
type OpenCommand struct {
	name    string // the program's name to show
	refused string // why the setting is not used (a whole line; "" it is)
	noHome  bool
	run     func(scope string, number int) OpenResult

	mu   sync.Mutex
	busy bool
	// done holds the result not taken yet (one: of a screen being made again).
	done chan openDoneMsg
}

// NewOpenCommand is the command whose program (the first of [open] command) is shown by
// its name. run hands it the pull request number of the repository scope (owner/name) and
// returns once it ended or is no longer waited for; it is called on a goroutine of its own,
// one at a time. homeKnown is whether there is a home folder to run it in.
func NewOpenCommand(program string, homeKnown bool, run func(scope string, number int) OpenResult) *OpenCommand {
	name := program
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	return &OpenCommand{name: termsafe.Clip(name, openNameShown), noHome: !homeKnown, run: run, done: make(chan openDoneMsg, 1)}
}

// RefusedOpenCommand is the command of a setting that is not used: O says why (a whole
// line), and nothing is run.
func RefusedOpenCommand(why string) *OpenCommand {
	return &OpenCommand{refused: termsafe.Clip(why, 300), done: make(chan openDoneMsg, 1)}
}

// used reports whether there is a command to run.
func (o *OpenCommand) used() bool { return o != nil && o.refused == "" && o.run != nil }

// openDoneMsg is the end of a run: target is the pull request's name as it was handed,
// running the line said when it started (taken away when the run ended well).
type openDoneMsg struct {
	target, running string
	res             OpenResult
}

// start runs the command for the pull request, unless one is still waited for (false).
// It uses no screen's context: leaving the screen neither stops the command nor waits.
func (o *OpenCommand) start(scope string, number int, target, running string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.busy {
		return false
	}
	o.busy = true
	go func() {
		res := o.run(scope, number)
		o.mu.Lock()
		defer o.mu.Unlock()
		o.busy = false
		select { // (a result no screen took is replaced)
		case <-o.done:
		default:
		}
		o.done <- openDoneMsg{target: target, running: running, res: res}
	}()
	return true
}

// next waits for the end of a run (nil without a command).
func (o *OpenCommand) next(ctx context.Context) tea.Cmd {
	if !o.used() {
		return nil
	}
	return func() tea.Msg {
		select {
		case m := <-o.done:
			if ctx.Err() != nil {
				// The view has closed (another is made, ErrMove): kept for that one,
				// unless a newer result is there. (With mu, as every put: the run's own
				// put then never waits.)
				o.mu.Lock()
				defer o.mu.Unlock()
				select {
				case o.done <- m:
				default:
				}
				return nil
			}
			return m
		case <-ctx.Done():
			return nil
		}
	}
}

// openTarget is owner/name#number for the user's command: prRef's (what y copies), the
// number a pull request's.
func openTarget(scope string, number int) (string, bool) {
	if !review.ValidPRNumber(number) {
		return "", false
	}
	return prRef(scope, number)
}

// openOffered reports whether the overview's line of keys may offer O: the setting is used
// and the change has a pull request.
func (m *Model) openOffered() bool {
	return m.opt.OpenCommand.used() && m.ov != nil && m.ov.PRNumber > 0
}

// withOpenHint is the overview's items with "O command" (design.md 3.2): before "? all
// keys" when there is room; when there is none, in the place of "t comments" on another
// person's pull request only (t is 2 too, and in ?).
func (m *Model) withOpenHint(items []i18n.Text) []i18n.Text {
	if !m.openOffered() {
		return items
	}
	if len(items) < hintMax-1 {
		return append(slices.Clone(items), tKeyOpenCmd)
	}
	if i := slices.Index(items, tKeyCommentsOnly); i >= 0 && isTheirs(m.ov.BoardItem) {
		out := slices.Clone(items)
		out[i] = tKeyOpenCmd
		return out
	}
	return items
}

// withOpenHelp is the overview's lines of ? with O's, when the setting is used: after the
// overview's own keys, before the next group's.
func (m *Model) withOpenHelp(lines []string) []string {
	if !m.opt.OpenCommand.used() {
		return lines
	}
	at := len(lines)
	for i, s := range lines {
		if i > 0 && !strings.HasPrefix(s, "  ") {
			at = i
			break
		}
	}
	return slices.Insert(slices.Clone(lines), at, tOverviewOpenHelp.In(m.lang))
}

// openKey is the overview's O (design.md 3.1).
func (m *Model) openKey() {
	oc, ov, l := m.opt.OpenCommand, m.ov, m.lang
	fail := func(s string) { m.status, m.isErr = s, true }
	switch {
	case oc == nil || ov == nil:
		return
	case oc.refused != "":
		fail(oc.refused)
		return
	case oc.run == nil:
		return
	case ov.PRNumber == 0:
		m.setStatus(tNoPRYet.In(l))
		return
	}
	target, ok := openTarget(m.opt.Scope, ov.PRNumber)
	switch {
	case !ok:
		fail(tOpenNoRepo.In(l))
		return
	case oc.noHome:
		fail(tOpenNoHome.In(l))
		return
	}
	running := tOpenRunning.F(l, oc.name, target)
	if !oc.start(m.opt.Scope, ov.PRNumber, target, running) {
		m.setStatus(tOpenBusy.F(l, oc.name))
		return
	}
	m.setStatus(running)
}

// openDoneText is the line of a run's end, and whether it is an error ("" for one that
// ended well: nothing is said).
func (o *OpenCommand) doneText(l i18n.Lang, msg openDoneMsg) string {
	r := msg.res
	switch r.Kind {
	case OpenDone:
		return ""
	case OpenFailed:
		if r.Stderr != "" {
			return tOpenFailedLine.F(l, o.name, r.Code, msg.target, r.Stderr)
		}
		return tOpenFailed.F(l, o.name, r.Code, msg.target)
	case OpenSignaled:
		return tOpenSignaled.F(l, o.name, msg.target)
	case OpenNotFound:
		return tOpenNotFound.F(l, o.name)
	case OpenWaiting:
		return tOpenWaiting.F(l, o.name, msg.target)
	case OpenNoHome:
		return tOpenNoHome.In(l)
	case OpenBadTarget:
		return tOpenNoRepo.In(l)
	}
	return tOpenNotStarted.F(l, o.name, msg.target, r.Err)
}

// openWait waits for the end of the user's command (nil without one).
func (c *CrossModel) openWait() tea.Cmd {
	return c.opt.OpenCommand.next(c.ctx)
}

// gotOpenDone says the end of the user's command on the line below the screen on show,
// whichever it is (the run is of no screen: the pull request is named in the line). One
// that ended well says nothing: its "running…" is taken away where it still shows.
func (c *CrossModel) gotOpenDone(msg openDoneMsg) {
	status, isErr := &c.status, &c.isErr
	if c.inner != nil {
		status, isErr = &c.inner.status, &c.inner.isErr
	}
	text := c.opt.OpenCommand.doneText(c.lang, msg)
	switch {
	case text != "":
		*status, *isErr = text, true
	case *status == msg.running:
		*status, *isErr = "", false
	}
	// The screen of the repository started in stays behind the view: its "running…" is not
	// left there for when it is shown again.
	if h := c.here; h != nil && h != c.inner && h.status == msg.running {
		h.status, h.isErr = "", false
	}
}
