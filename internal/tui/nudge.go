package tui

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// Telling an agent that waits no more, in its terminal (#433, openspec/changes/archive/2026-12-26-agent-nudge
// design.md 6 章): what was handed over or asked is given to app.NudgeDesk, which decides all,
// and what became of it is said on the line below. gn's window is nudge_view.go. With no
// setting ([agent] notify = "wait") there is no Nudge, and nothing here is seen.

const (
	nudgeEvery     = time.Second     // how often the desk looks at what is under way
	nudgeTakenLook = 5 * time.Second // how often a line put is looked at for being taken
)

// Nudge is the desk of one TUI: every screen (each repository's, those made again after
// ErrMove) is given the same one, so that what was handed over in a repository left since
// goes on, and is told of wherever the user is.
type Nudge struct {
	desk *app.NudgeDesk
	home string
	now  func() time.Time

	mu      sync.Mutex
	pending []app.NudgeNews // not told yet
	last    map[review.ChangeID]nudgeLast
}

// nudgeLast is the last news of a change.
type nudgeLast struct {
	news   app.NudgeNews
	at     time.Time
	taken  bool // the line put was taken
	looked time.Time
	// fresh: it is of the last thing handed over or asked, not of one before.
	fresh bool
}

// NewNudge is the TUI's side of desk (nil for a nil one). home is shown as ~ in folders.
func NewNudge(desk *app.NudgeDesk, home string) *Nudge {
	if desk == nil {
		return nil
	}
	return &Nudge{desk: desk, home: home, now: time.Now, last: map[review.ChangeID]nudgeLast{}}
}

// NudgeRepo is what the screens of one repository read for the desk. See is called after
// they are closed too.
type NudgeRepo struct {
	Repo     string // app.NudgeAsk.Repo
	HandOff  func(ctx context.Context, change string) (app.NudgeAsk, error)
	Request  func(ctx context.Context, id string) (app.NudgeAsk, error)
	Latest   func(ctx context.Context, change string) (app.NudgeAsk, bool, error)
	See      app.NudgeSee
	Worktree func(ctx context.Context, branch string) string
}

// fill puts in ask which folders are the change's: none of its own for another person's.
func (r *NudgeRepo) fill(ctx context.Context, ask *app.NudgeAsk, theirs bool) {
	ask.Repo = r.Repo
	if r.Worktree != nil && !theirs {
		ask.Worktree = r.Worktree(ctx, ask.Branch)
	}
}

// nudgeTickMsg says that the desk was looked at: the news are in Nudge.take.
type nudgeTickMsg struct{}

// tick looks at the desk once nudgeEvery has passed, off the UI's goroutine (nil for none).
// The news stay in n till a screen takes them: those of a view just closed are told by the
// next.
func (n *Nudge) tick(ctx context.Context) tea.Cmd {
	if n == nil {
		return nil
	}
	return tea.Tick(nudgeEvery, func(time.Time) tea.Msg {
		n.poll(ctx)
		return nudgeTickMsg{}
	})
}

// poll looks at the desk now.
func (n *Nudge) poll(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	n.put(n.desk.Tick(ctx)...)
	now := n.now()
	var look []app.NudgeAsk
	n.mu.Lock()
	for id, x := range n.last {
		if x.put() && !x.taken && now.Sub(x.looked) >= nudgeTakenLook {
			x.looked = now
			n.last[id] = x
			look = append(look, x.news.Ask)
		}
	}
	n.mu.Unlock()
	for _, a := range look {
		if n.desk.Untaken(ctx, a.Change, a.Kind) {
			continue
		}
		n.mu.Lock()
		if x := n.last[a.Change]; x.news.Ask == a {
			x.taken = true
			n.last[a.Change] = x
		}
		n.mu.Unlock()
	}
}

// put reports whether the last news is of a line put.
func (x nudgeLast) put() bool {
	return slices.Contains([]app.NudgeWhy{app.NudgePasted, app.NudgeSent, app.NudgeMaybe}, x.news.Why)
}

// put keeps news to be told.
func (n *Nudge) put(news ...app.NudgeNews) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, x := range news {
		n.keep(x)
	}
	n.pending = append(n.pending, news...)
}

// keep keeps x as its change's last (mu is held).
func (n *Nudge) keep(x app.NudgeNews) {
	was := n.last[x.Ask.Change]
	same := was.news.Ask.Kind == x.Ask.Kind
	if x.Why == app.NudgeReceived && was.put() {
		// (of the other kind, it says nothing of the line put)
		if same {
			was.taken = true
			n.last[x.Ask.Change] = was
		}
		return
	}
	at := n.now()
	if x.Why == app.NudgeUnanswered && was.put() && same {
		return // (what is on the screen is still the line before)
	}
	n.last[x.Ask.Change] = nudgeLast{news: x, at: at, looked: at, fresh: true}
}

// take gives the news not told yet.
func (n *Nudge) take() []app.NudgeNews {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := n.pending
	n.pending = nil
	return out
}

// of is the last news of the change.
func (n *Nudge) of(change string) (nudgeLast, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for id, x := range n.last {
		if string(id) == change {
			return x, true
		}
	}
	return nudgeLast{}, false
}

// begin gives ask to the desk.
func (n *Nudge) begin(ask app.NudgeAsk, see app.NudgeSee) {
	n.mu.Lock()
	if x, ok := n.last[ask.Change]; ok {
		x.fresh = false
		n.last[ask.Change] = x
	}
	n.mu.Unlock()
	n.desk.Start(ask, see)
}

// nudgeStarter gives what was just written of the open change to the desk: it is called off
// the UI's goroutine once the write went well, with the request's id, "" for a hand-off.
// That it fails does not undo the write; it is told as news.
func (m *Model) nudgeStarter() func(ctx context.Context, request string) {
	n, r := m.opt.Nudge, m.opt.NudgeRepo
	if n == nil || r == nil {
		return func(context.Context, string) {}
	}
	change := m.changeID
	return func(ctx context.Context, request string) {
		kind := app.NudgeHandOff
		var ask app.NudgeAsk
		var err error
		if request == "" {
			ask, err = r.HandOff(ctx, change)
		} else {
			kind = app.NudgeRequest
			ask, err = r.Request(ctx, request)
		}
		switch {
		case errors.Is(err, review.ErrNoOpenRound):
			return // (an agent gave it back already)
		case err != nil:
			id, bad := review.ParseChangeID(change)
			if bad != nil {
				return
			}
			n.put(app.NudgeNews{Ask: app.NudgeAsk{Kind: kind, Change: id}, Why: app.NudgeFailed,
				Err: termsafe.TextOf(termsafe.Clip(i18n.Message(i18n.Default(), err), 200)), Done: true})
			return
		}
		// (its work tree only orders the screens to choose from: gn reads it, not the write)
		ask.Repo = r.Repo
		n.begin(ask, r.See)
	}
}

// nudgeAgain says once more what is known of the change's hand-off or request, when it came
// before the words of the write itself.
func (m *Model) nudgeAgain(change string) {
	if n := m.opt.Nudge; n != nil {
		if x, ok := n.of(change); ok && x.fresh {
			m.sayNudge(x.news)
		}
	}
}

// nudgeSaid is a line of the desk's news: heads are its beginnings, the longest first; tail
// is what the user can do, kept however narrow the screen is.
type nudgeSaid struct {
	heads      []string
	body, tail string
	warn       bool
	// named: the heads name another change, and the last is kept however narrow the screen
	// is, or the line would read as news of the change on it.
	named bool
}

// whole is the line with all its parts.
func (s nudgeSaid) whole() string {
	if len(s.heads) > 0 {
		return s.heads[0] + s.body + s.tail
	}
	return s.body + s.tail
}

// fit is the line in w cells: a shorter head, then none (but named), then the middle cut.
func (s nudgeSaid) fit(w int) string {
	heads := slices.Clone(s.heads)
	if !s.named {
		heads = append(heads, "")
	}
	for _, h := range heads {
		if line := h + s.body + s.tail; cellWidth(line) <= w {
			return line
		}
	}
	if s.named {
		return cut(heads[len(heads)-1]+s.body, w)
	}
	if room := w - cellWidth(s.tail); room >= 12 {
		return cut(s.body, room) + s.tail
	}
	return cut(s.body, w)
}

// paneID is a screen's id as it is shown: a long one (rex's) by its end, which rex takes too.
func paneID(id termsafe.Text) string {
	if s := oneLine(id); cellWidth(s) > 16 {
		return cutFront(s, 13)
	}
	return oneLine(id)
}

// nudgeWho is a screen in a line: "claude (w3:p1)".
func nudgeWho(p app.NudgePane) string {
	id := paneID(p.ID)
	if p.Agent == "" {
		return id
	}
	return cut(p.Agent, 24) + " (" + id + ")"
}

// words are nudgeWords as the setting has them: with "submit" nothing is put by itself, so
// what is waited for ends with the user being told, and gn sends.
func (n *Nudge) words(l i18n.Lang, x app.NudgeNews) (body string, tail i18n.Text, warn bool) {
	body, tail, warn = nudgeWords(l, x, n.kind())
	if !n.desk.Submits() {
		return body, tail, warn
	}
	who := nudgeWho(x.Pane)
	switch x.Why {
	case app.NudgeSoon:
		body = tNudgeSoonTell.F(l, watchFor(l, app.WatchReplying))
	case app.NudgeByHand:
		body = tNudgeCanSend.F(l, who)
	case app.NudgeWorking:
		body = tNudgeWorkingTell.F(l, who)
	case app.NudgeQueued:
		body = tNudgeQueuedTell.F(l, who)
	case app.NudgeBlocked:
		if !x.Done {
			body = tNudgeBlockedOnTell.F(l, who)
		}
	}
	if tail == tNudgeDoPaste {
		tail = n.doPut()
	}
	return body, tail, warn
}

// doPut is what gn does with the line.
func (n *Nudge) doPut() i18n.Text {
	if n.desk.Submits() {
		return tNudgeDoSend
	}
	return tNudgeDoPaste
}

// nudgeWords are the body and the tail of why (design.md 6.1 の表, design-agents.md 2.1), as
// they are with "paste" (Nudge.words); terminal is the program's name.
func nudgeWords(l i18n.Lang, n app.NudgeNews, terminal string) (body string, tail i18n.Text, warn bool) {
	var none i18n.Text
	who := nudgeWho(n.Pane)
	if terminal == "" {
		terminal = "herdr"
	}
	switch n.Why {
	case app.NudgeHeld:
		if n.Who == "" {
			return tNudgeHeldNoName.In(l), none, false
		}
		return tNudgeHeld.F(l, cut(oneLine(n.Who), 40)), none, false
	case app.NudgeSoon:
		return tNudgeSoon.F(l, watchFor(l, app.WatchReplying)), tNudgeDoNow, false
	case app.NudgePasted:
		return tNudgePasted.F(l, who), none, false
	case app.NudgeSent:
		return tNudgeSent.F(l, who), none, false
	case app.NudgeMaybe:
		return tNudgeMaybe.F(l, who), none, true
	case app.NudgeByHand:
		return tNudgeByHand.F(l, who), tNudgeDoPaste, false
	case app.NudgeReceived:
		return tNudgeReceived.In(l), none, false
	case app.NudgeWorking:
		return tNudgeWorking.F(l, who), tNudgeDoNowEnd, false
	case app.NudgeQueued:
		return tNudgeQueued.F(l, who), tNudgeDoNowEnd, false
	case app.NudgeBlocked:
		if !n.Done {
			return tNudgeBlockedOn.F(l, who), tNudgeDoNow, true
		}
		return tNudgeBlocked.F(l, who), tNudgeAnswer, true
	case app.NudgeUnknown:
		return tNudgeUnknown.F(l, who), tNudgeLook, true
	case app.NudgeShell:
		return tNudgeShell.F(l, who), tNudgeDo, true
	case app.NudgeFocused:
		return tNudgeFocused.F(l, who), tNudgeDoPaste, true
	case app.NudgeFolderOut:
		return tNudgeFolderOut.F(l, who), tNudgeDoCheck, true
	case app.NudgeGone:
		if !n.Pane.Picked && n.Pane.ID != "" {
			return tNudgeGoneNear.F(l, who), tNudgeDoRepick, true
		}
		return tNudgeGone.In(l), tNudgeDoRepick, true
	case app.NudgeMany:
		many := tNudgeManyTab
		if n.Near != app.NudgeSameTab {
			many = tNudgeManyWs
		}
		return many.F(l, n.Many), tNudgeDoPick, true
	case app.NudgeNobody:
		return tNudgeNobody.In(l), tNudgeDoPick, true
	case app.NudgeUnread:
		return tNudgeUnread.In(l), tNudgeDoPick, true
	case app.NudgeNotWhole:
		return tNudgeNotWhole.In(l), tNudgeDoPick, true
	case app.NudgeNoPlace:
		return tNudgeNoPlace.F(l, terminal), tNudgeDoPick, true
	case app.NudgeUnpicked:
		return tNudgeUnpicked.F(l, terminal), tNudgeDo, true
	case app.NudgeChanged:
		return tNudgeChanged.In(l), tNudgeDo, true
	case app.NudgeUnanswered:
		return tNudgeUnanswered.In(l), tNudgeDoAgain, true
	case app.NudgeTimedOut:
		return tNudgeTimedOut.F(l, 30), tNudgeDo, true
	case app.NudgeFull:
		return tNudgeFull.F(l, who), tNudgeAfter, true
	case app.NudgeNoTerminal:
		return tNudgeNoTerminal.In(l), tNudgeCopy, true
	case app.NudgeTwo:
		return tNudgeTwo.In(l), tNudgeCopy, true
	case app.NudgeNoProgram:
		return tNudgeNoProgram.F(l, terminal), tNudgeDoRetry, true
	case app.NudgeNoServer:
		return tNudgeNoServer.F(l, terminal), tNudgeDoRetry, true
	}
	if n.Err != "" {
		return tNudgeFailed.F(l, oneLine(n.Err)), tNudgeDoRetry, true
	}
	return tNudgeFailedBare.In(l), tNudgeDoRetry, true
}

// nudgeLine is the line of the news x: of the change open, with its hand-off or its request
// said first and what the user can do last; of another, with its name alone.
func (n *Nudge) line(l i18n.Lang, x app.NudgeNews, open, onOverview bool) nudgeSaid {
	body, tail, warn := n.words(l, x)
	out := nudgeSaid{body: body, warn: warn}
	if !open {
		name := nudgeName(x.Ask)
		out.heads, out.named = []string{tNudgeOther.F(l, name), tNudgeOther.F(l, cut(name, 12))}, true
		return out
	}
	sep := tSep.In(l)
	if x.Ask.Kind == app.NudgeRequest {
		out.heads = []string{tNudgeAsked.In(l) + sep}
	} else {
		out.heads = []string{tNudgeHanded.In(l) + sep, tNudgeHandedShort.In(l) + sep}
	}
	if !n.desk.Usable() && tail != (i18n.Text{}) {
		tail = tNudgeCopy
		if !onOverview {
			tail = tNudgeCopyOv
		}
	}
	if s := tail.In(l); s != "" {
		out.tail = sep + s
	}
	return out
}

// nudgeName is the change of ask by its branch, else its id.
func nudgeName(ask app.NudgeAsk) string {
	name := ask.Branch
	if name == "" {
		name = string(ask.Change)
	}
	return cut(oneLine(termsafe.Visible(name)), 30)
}

// nudgeNow is the desk's line on the line below: status is Model.status as it was put, the
// line is drawn (in the room there is) as long as it is still that.
type nudgeNow struct {
	said   nudgeSaid
	status string
	change string
	kind   app.NudgeKind
}

// drawn is status in w cells in the news' style (ok false: it is no news).
func (s nudgeNow) drawn(status string, isErr bool, w int) (string, bool) {
	if isErr || s.status == "" || status != s.status {
		return "", false
	}
	line := s.said.fit(w)
	if s.said.warn {
		line = stWarn.Render(line)
	}
	return line, true
}

// put is said as the status of the change's kind.
func (s *nudgeNow) put(said nudgeSaid, ask app.NudgeAsk) string {
	*s = nudgeNow{said: said, status: said.whole(), change: string(ask.Change), kind: ask.Kind}
	return s.status
}

// sayNudge says the news x on the line below: an error there stays. News that an agent has
// it only take the line's own words of it back.
func (m *Model) sayNudge(x app.NudgeNews) {
	m.nudgePaste(x)
	change := string(x.Ask.Change)
	open := m.changeID == change
	if x.Why == app.NudgeReceived {
		if m.isErr || m.nudge.status == "" || m.status != m.nudge.status || m.nudge.change != change || m.nudge.kind != x.Ask.Kind {
			return
		}
		m.status = ""
		if open {
			m.setStatus(tNudgeAsked.In(m.lang))
			if x.Ask.Kind == app.NudgeHandOff {
				m.setStatus(tHandedOff.In(m.lang))
				m.handedOff = m.status
			}
		}
		return
	}
	if m.isErr && m.status != "" {
		return
	}
	m.setStatus(m.nudge.put(m.opt.Nudge.line(m.lang, x, open, m.onOverview()), x.Ask))
	if open && x.Ask.Kind == app.NudgeHandOff {
		m.handedOff = m.status
	}
}

// onOverview reports whether the overview is on show, where c copies the line to paste.
func (m *Model) onOverview() bool {
	at, ok := m.here()
	return ok && at.kind == navOverview
}

// nudgePaste keeps the line to paste of x when there is no terminal to put it in: c on the
// overview copies it.
func (m *Model) nudgePaste(x app.NudgeNews) {
	if x.Why != app.NudgeNoTerminal && x.Why != app.NudgeTwo {
		return
	}
	id, asked := string(x.Ask.Change), x.Ask.Kind == app.NudgeRequest
	if !asked && m.paste[id] != "" && !m.pasteAsk[id] {
		return // (askHandOff's)
	}
	line, err := app.NudgeText(m.lang, x.Ask, false)
	if err != nil {
		return
	}
	if m.paste == nil {
		m.paste = map[string]string{}
	}
	if m.pasteAsk == nil {
		m.pasteAsk = map[string]bool{}
	}
	m.paste[id], m.pasteAsk[id] = strings.TrimSpace(line), asked
}

// pasteOver drops the open change's line to paste of a request when no request is left to
// take (the conversation was read anew); a hand-off's goes when the turn comes back
// (gotBoard).
func (m *Model) pasteOver() {
	if m.pasteAsk[m.changeID] && !m.requestQueued() {
		delete(m.paste, m.changeID)
		delete(m.pasteAsk, m.changeID)
	}
}

// sayNudge says the news x on the view's line below.
func (c *CrossModel) sayNudge(x app.NudgeNews) {
	if x.Why == app.NudgeReceived {
		if !c.isErr && c.nudge.status != "" && c.status == c.nudge.status && c.nudge.change == string(x.Ask.Change) && c.nudge.kind == x.Ask.Kind {
			c.status = ""
		}
		return
	}
	if c.isErr && c.status != "" {
		return
	}
	c.setStatus(c.nudge.put(c.opt.Nudge.line(c.lang, x, false, false), x.Ask))
}

// gotNudge tells the news where the user is, and looks at the desk again later.
func (c *CrossModel) gotNudge() tea.Cmd {
	for _, x := range c.opt.Nudge.take() {
		if c.here != nil && c.here != c.inner {
			c.here.nudgePaste(x) // (its screen is behind the view)
		}
		if c.inner != nil {
			c.inner.sayNudge(x)
		} else {
			c.sayNudge(x)
		}
	}
	return c.opt.Nudge.tick(c.ctx)
}

// apply is CrossModel.gotNudge for a repository's screen run alone (Run).
func (nudgeTickMsg) apply(m *Model) tea.Cmd {
	if !m.opt.NudgeAlone || m.opt.Nudge == nil {
		return nil
	}
	for _, x := range m.opt.Nudge.take() {
		m.sayNudge(x)
	}
	return m.opt.Nudge.tick(m.ctx)
}

// nudgeKeyHere reports whether gn opens its window here: a screen of a change is on show and
// there is a terminal to paste into.
func (m *Model) nudgeKeyHere() bool {
	if m.opt.Nudge == nil || m.opt.NudgeRepo == nil || !m.opt.Nudge.desk.Usable() || m.peeking || m.changeID == "" || len(m.stack) == 0 {
		return false
	}
	switch m.top().(type) {
	case *tabsView, *overviewView, *diffView, *filesView, *threadView, *responseView, *bodyView:
		return true
	}
	return false
}

// nudgeKeyWord is gn (or c, when the line is to be copied) on a keys' line of the open
// change, for what an agent has not taken yet; ok false for none.
func (m *Model) nudgeKeyWord() (i18n.Text, bool) {
	if m.opt.Nudge == nil || m.ov == nil {
		return i18n.Text{}, false
	}
	if !m.opt.Nudge.desk.Usable() {
		return tKeyCopyShort, m.paste[m.ov.ID] != ""
	}
	if !m.nudgeKeyHere() {
		return i18n.Text{}, false
	}
	if m.width < 100 {
		return tKeyNudgeShort, true
	}
	return tKeyNudge, true
}

// withNudge is items of the agent's turn with gn after the first (T), one of the others
// left out at the end when there is no room.
func (m *Model) withNudge(items []i18n.Text) []i18n.Text {
	word, ok := m.nudgeKeyWord()
	if !ok {
		return items
	}
	return withKey(items, word)
}

// withKey is items with word after the first.
func withKey(items []i18n.Text, word i18n.Text) []i18n.Text {
	items = slices.Insert(slices.Clone(items), min(1, len(items)), word)
	return items[:min(len(items), hintMax-1)]
}

// nudgeFolder is a screen's folder in w cells: ~ for the home folder, then its last part.
func (n *Nudge) folder(p app.NudgePane, w int) string {
	s := p.Folder.String()
	if n.home != "" {
		if s == n.home {
			s = "~"
		} else if rest, ok := strings.CutPrefix(s, n.home+string(filepath.Separator)); ok {
			s = "~/" + rest
		}
	}
	if cellWidth(s) <= w {
		return s
	}
	if i := strings.LastIndexByte(s, '/'); i > 0 {
		s = gl().Ellipsis + s[i:]
	}
	return cut(s, w)
}

// nudgeRow is the agent tab's line of where the change's line goes, and what became of the
// last ("" for nothing known). Why nothing was put is said while it still waits for an agent,
// alone when there is no room for both or no screen was decided.
func (m *Model) nudgeRow(w int) string {
	n := m.opt.Nudge
	if n == nil {
		return ""
	}
	x, ok := n.of(m.changeID)
	if !ok {
		return ""
	}
	l, p, not := m.lang, x.news.Pane, ""
	if x.news.Done && !x.put() && x.news.Why != app.NudgeReceived && m.agentHasTo() {
		not, _, _ = n.words(l, x.news)
	}
	if p.ID == "" {
		return cut(not, w)
	}
	var rest []string
	switch {
	case p.Picked:
		rest = append(rest, tNudgeChosen.In(l))
	case p.Near == app.NudgeSameTab:
		rest = append(rest, tNudgeInTab.In(l))
	case p.Near == app.NudgeSameWorkspace:
		rest = append(rest, tNudgeInWs.In(l))
	}
	now := m.opt.Now()
	if _, until, ok := n.desk.Waiting(x.news.Ask.Change, x.news.Ask.Kind); ok && !until.IsZero() {
		wait := tNudgeRowWait
		if n.desk.Submits() {
			wait = tNudgeRowTell
		}
		rest = append(rest, wait.F(l, watchFor(l, until.Sub(now))))
	} else if x.put() {
		s := tNudgeRowPasted
		if x.news.Why == app.NudgeSent {
			s = tNudgeRowSent
		}
		said := s.F(l, ago(l, now, x.at))
		if !x.taken {
			said += tNudgeRowOpen.In(l)
		}
		rest = append(rest, said)
	} else if not != "" {
		rest = append(rest, not)
	}
	sep := tSep.In(l)
	name := oneLine(p.Agent)
	if name == "" {
		name = tNudgeNoAgentS.In(l)
	}
	name = cut(name, 24)
	tail := " (" + paneID(p.ID) + ")"
	if len(rest) > 0 {
		tail += sep + strings.Join(rest, sep)
	}
	room := w - cellWidth(tNudgeRow.F(l, name+sep+tail))
	row := tNudgeRow.F(l, name+sep+n.folder(p, max(room, 12))+tail)
	if not != "" && cellWidth(row) > w {
		row = not
	}
	return cut(row, w)
}
