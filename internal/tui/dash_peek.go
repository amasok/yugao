package tui

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// The dashboard's preview reads the change of the row picked (openspec/changes/archive/2026-12-17-tui-redesign
// design-dashboard.md 5 章, tasks.md 9b): a screen of the row's repository (a Model, never
// shown whole) opened by CrossOptions.Peek — its store only when it is there and of this
// version, never made nor migrated, with Review and Query only — and kept while rows of
// the same repository are picked. The change is read once the cursor rests on a row
// (peekWait), the row picked only. Its tabs are drawn as the review screen's are, narrow;
// the agent tab's a, e and x answer the proposals with the review screen's use cases.

var (
	tPeekLoading = i18n.New("読み込み中…", "reading…")
	tPeekFiles   = i18n.NewN("ほか %d ファイル", "%d more file", "%d more files")
	tPeekNoDiff  = i18n.New("差分がありません", "no diff")
	tPeekAgent   = i18n.New("a 受け入れる ・ e 直して受け入れる ・ x 捨てる ・ ]p/[p 選ぶ", "a accept, e edit and accept, x throw away, ]p/[p pick")
)

// peekWait is how long the cursor rests on a row before its change is read.
const peekWait = 150 * time.Millisecond

// dashPeek is the preview's screen of a repository.
type dashPeek struct {
	gen    int // changes when the screen is closed or another is opened
	key    string
	m      *Model // nil: none open
	cancel context.CancelFunc
	close  func() error // nil for the screen of the repository started in
	// want is the repository and change the cursor is on (key NUL change), seq which
	// wait is the last.
	want string
	seq  int
	// opening is the repository being opened, err why key could not be (errKey).
	opening     string
	err, errKey string
	stamp       string // the store's stamp when the change was read
	rowMark     string // the row's counts then (peekRowMark)
	// whole are the proposals waiting the dashboard last drew whole in the preview, by
	// propKey, with where they are in the preview (renderDash).
	whole map[string]flowWhole
}

type (
	// peekTickMsg ends the wait numbered peekWaitTicket (dashPeek.seq).
	peekTickMsg    = late.Reply[peekWaitTicket, struct{}]
	peekWaitTicket int

	// peekTicket is the time of the preview's screen (dashPeek.gen).
	peekTicket    int
	peekOpenedMsg = late.Reply[peekTicket, peekedRepo]
	peekedRepo    struct {
		key   string
		opt   Options
		close func() error
		err   error
	}
	// prevMsg is a message of the preview's screen of that time.
	prevMsg = late.Reply[peekTicket, tea.Msg]
)

func (p *dashPeek) ticket() peekTicket { return peekTicket(p.gen) }

// peekRow is the row whose change the preview reads: the cursor's, when the preview shows
// a tab other than the overview (or the overview of one's own change before its pull
// request, which shows its peekStat), of a change in a store that can be opened.
func (c *CrossModel) peekRow() (readmodel.DashRow, bool) {
	d := c.dash
	if d == nil || c.page != pageDash || c.inner != nil || c.way.line != "" || d.pick != nil {
		return readmodel.DashRow{}, false
	}
	rows := c.dashRows()
	if len(rows) == 0 {
		return readmodel.DashRow{}, false
	}
	r := rows[d.cursor(rows)]
	// A request's result is read with the preview hidden too: its a, e and x are the
	// preview's screen's (dash_results.go).
	if r.Kind != readmodel.DashResult && (!c.dashPreviewOn() || max(c.width, 20) < 60) {
		return readmodel.DashRow{}, false
	}
	if r.Kind == readmodel.DashLeft || c.dashTabFor(r) == tabOverview && !localChange(r) || !r.Imported() || !c.peekable(r.Key) {
		return readmodel.DashRow{}, false
	}
	return r, true
}

// peekable reports whether the preview may open repository key: the one started in, or
// one whose store was read as of this version (a bare one is gone into by its worktrees).
func (c *CrossModel) peekable(key string) bool {
	if c.isHere(key) {
		return true
	}
	cr, ok := c.repos[key]
	return ok && cr.Status == readmodel.CrossOK && !cr.Bare && c.opt.Peek != nil
}

// peekSync is run after every message (tick: the view's 2-second one): the change of the
// row picked is read once the cursor rested on it, and read again when it changed.
func (c *CrossModel) peekSync(tick bool) tea.Cmd {
	p := &c.peek
	r, ok := c.peekRow()
	if !ok {
		// Read again when the cursor comes back to a row (its wait may have been spent).
		p.want = ""
		return nil
	}
	want := r.Key + "\x00" + r.ChangeID
	if want != p.want {
		if c.peekTyping() {
			return nil // the input being written keeps its screen (peekTick)
		}
		p.want = want
		p.seq++
		at := peekWaitTicket(p.seq)
		return tea.Tick(peekWait, func(time.Time) tea.Msg { return late.Of(at, struct{}{}) })
	}
	pm := c.peekShown(r)
	if pm == nil {
		return nil
	}
	if pm.statOnly && c.dashTabFor(r) != tabOverview {
		// Another tab than section 3's overview: what it shows is read now.
		pm.statOnly = false
		return c.peekWrap(pm.readRest())
	}
	// Read again when the row's counts changed (the repository started in is read by its
	// own screen), or, every 2 seconds, when the store's stamp did (a message counts nothing).
	again := false
	if m := peekRowMark(r); m != p.rowMark {
		p.rowMark, again = m, true
	}
	if tick && c.opt.Stamp != nil && !c.isHere(r.Key) {
		if s := c.opt.Stamp(r.Key); s != p.stamp {
			p.stamp, again = s, true
		}
	}
	if again {
		return c.peekWrap(pm.reload())
	}
	return nil
}

// peekRowMark is what row r counts of its change: read again when it changes.
func peekRowMark(r readmodel.DashRow) string {
	return fmt.Sprint(r.States, r.Drafts, r.Proposals, r.Many, r.Turn, r.Updated.UnixNano())
}

// peekTick reads the row picked when the cursor is still on it. Not under an input being
// written (the row it is of may be gone): its text would go, and an editor about to start
// would not, its folder left (#347). The row is read once the input is closed (peekSync).
func (c *CrossModel) peekTick(msg peekTickMsg) tea.Cmd {
	p := &c.peek
	if _, ok := msg.Take(late.At(peekWaitTicket(p.seq))); !ok {
		return nil
	}
	if c.peekTyping() {
		p.want = ""
		return nil
	}
	r, ok := c.peekRow()
	if !ok || r.Key+"\x00"+r.ChangeID != p.want {
		return nil
	}
	if p.m != nil && p.key == r.Key {
		return c.peekLoad(r.ChangeID)
	}
	if p.opening == r.Key {
		return nil
	}
	closeCmd := c.peekClose()
	p.err, p.errKey = "", ""
	if c.isHere(r.Key) {
		// Its screen's use cases, without what syncs, sends or marks seen.
		o := c.opt.Here.Options
		c.peekStart(r.Key, Options{Lang: o.Lang, Review: o.Review, Query: o.Query, Theme: o.Theme, Markdown: o.Markdown,
			RunEditor: o.RunEditor, EditorRefused: o.EditorRefused, TempDir: o.TempDir, Now: o.Now, InputKeys: o.InputKeys}, nil)
		return tea.Batch(closeCmd, c.peekLoad(r.ChangeID))
	}
	p.opening = r.Key
	at, key, peek, ctx := p.ticket(), r.Key, c.opt.Peek, c.ctx
	return tea.Batch(closeCmd, func() tea.Msg {
		opt, closeFn, err := peek(ctx, key)
		return late.Of(at, peekedRepo{key: key, opt: opt, close: closeFn, err: err})
	})
}

// peekStart makes the preview's screen of repository key.
func (c *CrossModel) peekStart(key string, opt Options, closeFn func() error) {
	p := &c.peek
	ctx, cancel := context.WithCancel(c.ctx)
	// The view's mark of the editor (remote.go) is the outer wrap: its message comes to the
	// view first, then the preview's prevMsg inside it.
	opt = c.watchEditor(opt)
	if run := opt.RunEditor; run != nil {
		// The editor's end (e's input, ctrl+e) comes back to this screen: Bubble Tea gives
		// done's message to the program, not as a message of the preview's screen.
		at := p.ticket()
		opt.RunEditor = func(path string, done func(error) tea.Msg) tea.Cmd {
			return run(path, func(err error) tea.Msg { return late.Of(at, done(err)) })
		}
	}
	if opt.InputKeys == nil {
		opt.InputKeys = c.opt.InputKeys
	}
	opt.StartNotes = nil // (said on the view's line)
	m := New(ctx, opt)
	m.peeking = true
	m.stack = []view{&listView{}, m.newTabs(tabOverview)}
	p.key, p.m, p.cancel, p.close = key, m, cancel, closeFn
}

// peekOpened keeps the screen opened, when it is still wanted.
func (c *CrossModel) peekOpened(got peekOpenedMsg) tea.Cmd {
	p := &c.peek
	var closeCmd tea.Cmd
	msg, ok := got.TakeOr(late.At(p.ticket()).If(p.m == nil), func(o peekedRepo) {
		if o.err == nil && o.close != nil {
			closeCmd = func() tea.Msg { o.close(); return nil }
		}
	})
	if !ok {
		return closeCmd
	}
	p.opening = ""
	if msg.err != nil {
		p.err, p.errKey = termsafe.ErrorText(msg.err).String(), msg.key
		return nil
	}
	c.peekStart(msg.key, msg.opt, msg.close)
	r, ok := c.peekRow()
	if !ok || r.Key != msg.key {
		return nil
	}
	return c.peekLoad(r.ChangeID)
}

// peekLoad reads change id on the preview's screen.
func (c *CrossModel) peekLoad(id string) tea.Cmd {
	p := &c.peek
	if p.m.changeID == id {
		return nil
	}
	if c.opt.Stamp != nil && !c.isHere(p.key) {
		p.stamp = c.opt.Stamp(p.key)
	}
	if r, ok := c.peekRow(); ok && r.Key == p.key && r.ChangeID == id {
		p.rowMark = peekRowMark(r)
		p.m.statOnly = c.dashTabFor(r) == tabOverview
	}
	p.m.status, p.m.isErr = "", false
	if t, ok := p.m.stack[len(p.m.stack)-1].(*tabsView); ok {
		t.agent.sel, t.agent.back = "", 0
	}
	return c.peekWrap(p.m.enter(id))
}

// peekClose closes the preview's screen: what it still brings back is dropped. Its store
// is closed by the command returned (database/sql waits for what runs on it).
func (c *CrossModel) peekClose() tea.Cmd {
	p := &c.peek
	p.gen++
	p.opening = ""
	if p.m == nil {
		return nil
	}
	p.cancel()
	closeFn := p.close
	p.m, p.key, p.cancel, p.close = nil, "", nil, nil
	if closeFn == nil {
		return nil
	}
	return func() tea.Msg { closeFn(); return nil }
}

// peekCloseNow closes the preview's screen at once (going into a repository, the view
// stopping): the row is read again once the dashboard is back.
func (c *CrossModel) peekCloseNow() {
	c.peek.want, c.peek.err, c.peek.errKey = "", "", ""
	if cmd := c.peekClose(); cmd != nil {
		cmd()
	}
}

// peekWrap makes cmd's message one of the preview's screen.
func (c *CrossModel) peekWrap(cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	at := c.peek.ticket()
	return func() tea.Msg { return late.Of(at, cmd()) }
}

// gotPeek hands a message to the preview's screen, as gotInner does.
func (c *CrossModel) gotPeek(got prevMsg) tea.Cmd {
	p := &c.peek
	msg, ok := got.TakeOr(late.At(p.ticket()).If(p.m != nil), func(msg tea.Msg) {
		if d, ok := msg.(editorDoneMsg); ok {
			os.RemoveAll(d.dir) // the editor's folder of a screen closed since
		}
	})
	if !ok || msg == nil {
		return nil
	}
	if in, ok := msg.(prevMsg); ok { // (the editor's end, wrapped by peekStart)
		return c.gotPeek(in)
	}
	if b, ok := msg.(tea.BatchMsg); ok {
		cmds := make([]tea.Cmd, len(b))
		for i, cmd := range b {
			cmds[i] = c.peekWrap(cmd)
		}
		return tea.Batch(cmds...)
	}
	v := reflect.ValueOf(msg)
	if v.Kind() == reflect.Slice && v.Type().Elem() == cmdType {
		cmds := make([]tea.Cmd, v.Len())
		for i := range cmds {
			cmds[i] = c.peekWrap(v.Index(i).Interface().(tea.Cmd))
		}
		return tea.Sequence(cmds...)
	}
	if t := reflect.TypeOf(msg); t.PkgPath() == teaPkg || (t.Kind() == reflect.Pointer && t.Elem().PkgPath() == teaPkg) {
		return func() tea.Msg { return msg }
	}
	return c.peekForward(msg)
}

// peekForward runs msg on the preview's screen; what it says goes to the dashboard's line.
func (c *CrossModel) peekForward(msg tea.Msg) tea.Cmd {
	pm := c.peek.m
	pm.width, pm.height = max(c.width, 20), max(c.height, 5)
	_, cmd := pm.Update(msg)
	if pm.status != "" {
		c.status, c.isErr = pm.status, pm.isErr
		pm.status, pm.isErr = "", false
	}
	c.peekAsk()
	return c.peekWrap(cmd)
}

// peekAsk makes what the preview's screen asks (y/N) the dashboard's own question: the
// preview draws none and is given no key, so a question left on it would take the y typed
// in an input opened later. An input's own question stays the input's (it is drawn whole).
func (c *CrossModel) peekAsk() {
	pm := c.peek.m
	if pm.confirm == nil || pm.input != nil {
		return
	}
	cf := *pm.confirm
	pm.confirm = nil
	yes := cf.yes
	cf.yes = func() tea.Cmd {
		if c.peek.m != pm {
			// The preview was closed under the question: its store is gone.
			c.setStatus(tCancelled.In(c.lang))
			return nil
		}
		return c.peekWrapStatus(yes())
	}
	c.confirm = &cf
}

// peekShown is the preview's screen when it has row r's change open.
func (c *CrossModel) peekShown(r readmodel.DashRow) *Model {
	p := c.peek
	if p.m == nil || p.key != r.Key || p.m.changeID != r.ChangeID || !r.Imported() {
		return nil
	}
	return p.m
}

// peekTyping reports whether the preview's screen has its input open (e): the screen is
// drawn whole and takes the keys till it is closed.
func (c *CrossModel) peekTyping() bool {
	return c.peek.m != nil && c.peek.m.input != nil && c.page == pageDash && c.inner == nil
}

// peekKey takes the agent tab's keys (a, e, x, ]p, [p) on the preview of the row picked.
func (c *CrossModel) peekKey(r readmodel.DashRow, s string) (tea.Cmd, bool) {
	// Only on the agent tab drawn, of a change the preview reads: else the keys are the
	// dashboard's (a registers the repository started in).
	if pr, ok := c.peekRow(); !ok || c.dashTabFor(r) != tabAgent || pr.ID() != r.ID() {
		return nil, false
	}
	pm := c.peekShown(r)
	if pm == nil || !pm.convHere() {
		// Not read yet (or not to be read): the keys do nothing else here.
		c.setStatus(tConvNoneHere.In(c.lang))
		return nil, true
	}
	t, ok := pm.stack[len(pm.stack)-1].(*tabsView)
	if !ok {
		return nil, true
	}
	pm.reqFilter = rowRequest(r)
	if s == "a" {
		if p, _, ok := t.agent.picked(pm); ok && p.Proposal == "waiting" {
			if p.Rewrite != nil || !c.peekWhole(p) {
				return c.dashOpenProposal(r, p), true
			}
			// (shown whole here, by what the preview drew)
			return c.peekWrapStatus(pm.actOnProposal(s, p)), true
		}
	}
	return c.peekWrapStatus(t.agent.key(pm, s)), true
}

// peekWhole reports whether all of proposal p's text is on the screen in the preview.
func (c *CrossModel) peekWhole(p readmodel.DraftItem) bool {
	screen := c.render() // (which notes what the preview shows)
	f, ok := c.peek.whole[propKey(p)]
	return ok && inSight(screen, c.width, c.height, f.rows)
}

// dashOpenProposal is a on proposal p of row r's change, not shown whole on the dashboard
// (the preview is not scrolled): nothing is accepted, its change is opened on the agent
// tab with the whole proposal, where a accepts it.
func (c *CrossModel) dashOpenProposal(r readmodel.DashRow, p readmodel.DraftItem) tea.Cmd {
	under, ok := c.dashRowOf(r)
	if !ok {
		c.setStatus(tDashReqNoRow.In(c.lang))
		return nil
	}
	c.want.then = func(m *Model) tea.Cmd {
		t, ok := topAs[*tabsView](m)
		if !ok {
			return nil
		}
		if m.propPick == nil {
			m.propPick = map[string]string{}
		}
		m.propPick[p.Thread] = "reply"
		if isPlan(p) {
			m.propPick[p.Thread] = kindPlan
		}
		if m.staleProposal(p) {
			t.agent.sel = p.Thread // (its frame tells that it cannot be accepted)
			return nil
		}
		m.openProp(p)
		t.agent.sel, t.agent.toProp = p.Thread, propKey(p)
		m.setStatus(tPropOpened.In(m.lang))
		return nil
	}
	cmd := c.wantKept(c.dashEnterOn(under, tabAgent))
	c.dash.sel[c.dash.sec] = r.ID()
	return cmd
}

// peekWrapStatus is peekWrap, with what the screen said or asked put on the dashboard's line.
func (c *CrossModel) peekWrapStatus(cmd tea.Cmd) tea.Cmd {
	pm := c.peek.m
	if pm.status != "" {
		c.status, c.isErr = pm.status, pm.isErr
		pm.status, pm.isErr = "", false
	}
	c.peekAsk()
	return c.peekWrap(cmd)
}

// peekStats are the numbers of a change that need git (local-canvas design-dash.md 4.2):
// the lines added and removed, the commits, the files of the diff, and the openspec
// changes found (-1: not looked for yet).
type peekStats struct{ add, del, commits, files, specs int }

// peekStat is row r's (localChange), of the preview's screen: ok false till its diff is
// read, and when it cannot be. Nothing is read for it here.
func (c *CrossModel) peekStat(r readmodel.DashRow) (peekStats, bool) {
	if !localChange(r) {
		return peekStats{}, false
	}
	pm := c.peekShown(r)
	if pm == nil || pm.ov == nil || pm.diff == nil || pm.gitErr != "" {
		return peekStats{}, false
	}
	st := peekStats{commits: len(pm.commits), files: len(pm.diff.Files), specs: pm.specFound()}
	for _, s := range pm.stats {
		st.add, st.del = st.add+s[0], st.del+s[1]
	}
	return st, true
}

// peekBody is the body of tab k of row r's preview, w cells wide and room lines high (nil:
// the counts are shown, the store not open).
func (c *CrossModel) peekBody(r readmodel.DashRow, k tabKind, w, room int) []string {
	if k == tabOverview || !r.Imported() {
		return nil
	}
	l := c.lang
	if !c.peekable(r.Key) {
		// Not opened (another version, a bare repository): the counts of the stores' reading.
		return nil
	}
	if c.peek.errKey == r.Key && c.peek.m == nil {
		return []string{" " + stWarn.Render(cut(c.peek.err, w-1))}
	}
	pm := c.peekShown(r)
	if pm == nil || pm.ov == nil {
		return []string{" " + stDim.Render(tPeekLoading.In(l))}
	}
	pm.width, pm.height = w, room
	t, ok := pm.stack[len(pm.stack)-1].(*tabsView)
	if !ok {
		return nil
	}
	t.cur = k
	// A request's row shows that request's results only (design-agent.md 4 章), its
	// result's row that proposal picked.
	pm.reqFilter = rowRequest(r)
	if r.Kind == readmodel.DashResult && r.Result != nil && r.Result.State == "waiting" {
		t.agent.sel = r.Result.Thread
	}
	var out []string
	switch k {
	case tabComments:
		out = t.com.lines(pm, w, room)
	case tabDiff:
		out = pm.peekDiff(w, room)
	case tabSpec:
		out = t.spec.lines(pm, w, room)
	case tabAgent:
		out = t.agent.lines(pm, w, max(room-1, 3))
		// The flow is the last of them (narrow: under the list).
		top := len(out) - t.agent.flow.lines
		c.peek.whole = map[string]flowWhole{}
		for k, p := range t.agent.flow.whole {
			if p.end += top; w < navWide && p.end <= room {
				c.peek.whole[k] = p
			}
		}
		out = append(out, stDim.Render(" "+cut(tPeekAgent.In(l), w-1)))
	}
	if len(out) > room {
		out = out[:room]
	}
	return out
}

// peekDiff is the diff's preview: its files, then the first hunk (design-dashboard.md 5 章).
func (m *Model) peekDiff(w, room int) []string {
	d := m.diff
	switch {
	case d == nil && m.gitErr != "":
		return []string{" " + stWarn.Render(cut(m.gitErr, w-1))}
	case d == nil:
		return []string{" " + stDim.Render(tPeekLoading.In(m.lang))}
	case len(d.Files) == 0:
		return []string{" " + stDim.Render(tPeekNoDiff.In(m.lang))}
	}
	var out []string
	most := max(room/3, 2)
	for i, f := range d.Files {
		if i == most && len(d.Files) > most+1 {
			out = append(out, stDim.Render(cut(" "+tPeekFiles.N(m.lang, len(d.Files)-i, len(d.Files)-i), w-1)))
			break
		}
		add, del := 0, 0
		for _, h := range f.Hunks {
			for _, ln := range h.Lines {
				switch ln.Kind {
				case "add":
					add++
				case "del":
					del++
				}
			}
		}
		out = append(out, spread(" "+cut(oneLine(f.Path), max(w-14, 4)), fmt.Sprintf("+%d −%d", add, del), w-1))
	}
	for i := range d.Files {
		f := &d.Files[i]
		if len(f.Hunks) == 0 {
			continue
		}
		h := f.Hunks[0]
		pointed := m.agentPointed(f.Path)
		out = append(out, rule(oneLine(f.Path), w-1),
			renderRow(row{kind: rowHunk, text: fmt.Sprintf("@@ -%d,%d +%d,%d @@", h.OldStart, h.OldLines, h.NewStart, h.NewLines)}, false, false, w))
		for _, ln := range h.Lines {
			if len(out) >= room {
				break
			}
			s := renderRow(row{kind: rowLine, line: ln}, false, false, w)
			if ln.New > 0 && ln.Kind != "del" && pointed[ln.New] {
				s = stAgentLine.Render(fitStyled(ansi.Strip(s), w))
			}
			out = append(out, s)
		}
		break
	}
	return out
}
