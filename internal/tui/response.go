package tui

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// The response screen (openspec/changes/archive/2026-12-04-review-response design.md 5.3): one GitHub thread
// with its review, the local exchange with the agent, the reply to send and the fix, one
// above the other.

// The response screen's sections, in the order tab goes through them.
const (
	secReview = iota // 指摘 (GitHub)
	secLocal         // ローカルのやりとり
	secReply         // 返信の下書き
	secPlan          // 対応案 (skipped on a thread without one)
	secFix           // 修正
	secCount
)

// maxFixLines is how much of the fix commits' diff the screen shows (F shows all of it).
const maxFixLines = 200

// maxSinceBytes is how much of the diff since a thread of another person's pull request the
// screen shows (openspec/changes/archive/2026-12-06-review-others design-review.md 4.2; F shows all of it).
const maxSinceBytes = 64 << 10

// theirsThread reports whether th is a review thread of another person's pull request.
func theirsThread(th readmodel.Thread) bool {
	return th.GitHub != nil && th.GitHub.Theirs && th.GitHub.Subject != string(review.SubjectConversation)
}

// responseView is the response screen (a view, an mdView, an underView and an agentView, view.go):
// the thread, the section, the scroll and what is read for the thread.
type responseView struct {
	thread  string // the thread
	sec     int    // the section e and D act on
	off     int    // the scroll
	starts  [secCount]int
	fix     *readmodel.Diff // the fix commits' diff, read for fixKey
	fixKey  string
	fixBusy string
	fixErr  string
	origin  *readmodel.OriginCode // the code the thread was made on (nil while it is read)
	// waitOv: gone back to (nav.go) before its change's overview was read; the reads above
	// start once it is (Model.responseReads).
	waitOv bool
	// The fix's side (openspec/changes/archive/2026-12-17-tui-redesign design-review.md 5 章): since shows
	// what changed since the comment (v), else the commit that changed the lines
	// (touched, read for touchedKey); roff is its scroll beside the thread.
	since       bool
	touched     *readmodel.TouchedDiff
	touchedKey  string
	touchedBusy string
	touchedErr  string
	roff        int
	// The versions' diffs (response_proposal.go): those read and being read, the version of
	// the proposal of kind diffKind V shows ("": none), the line it was drawn at, and that
	// the side is to scroll to it (V was pressed).
	diffs    map[verKey]verDiff
	diffBusy map[verKey]bool
	diffKind string
	diffVer  int
	diffAt   int
	toDiff   bool
	// Where each kind's proposal waiting is on its side, as last laid out (response_read.go),
	// and those a showed to be read (propKey): the next a accepts them.
	propAt map[string]lineSpan
	read   map[string]bool
}

// respWide is the width from which the fix is put beside the thread (under it below).
const respWide = 120

// newResponse is the response screen of thread id: the fix's side on the commit that
// changed its lines when there is one, else on what changed since the comment.
func (m *Model) newResponse(id string) *responseView {
	rv := &responseView{thread: id, sec: secReply, since: true}
	if th := m.findThread(id); th != nil && th.Touched != "" {
		rv.since = false
	}
	return rv
}

type (
	touchedMsg  = late.Reply[keyTicket, touchedRead]
	touchedRead struct {
		d   readmodel.TouchedDiff
		err error
	}
)

// touchedKeyOf is what the commit that changed th's lines is read for ("" none).
func (m *Model) touchedKeyOf(th readmodel.Thread) string {
	if th.Touched == "" || m.ov == nil {
		return ""
	}
	return th.ID + "|" + th.Touched + "|" + m.ov.HeadOID
}

// loadTouched reads the commit that changed the open thread's lines, when it has one not
// read yet (Query.TouchedDiff).
func (rv *responseView) loadTouched(m *Model) tea.Cmd {
	th := m.findThread(rv.thread)
	if th == nil || m.opt.Query == nil {
		return nil
	}
	key := m.touchedKeyOf(*th)
	if key == "" || key == rv.touchedKey || key == rv.touchedBusy {
		return nil
	}
	rv.touchedBusy = key
	id, q := th.ID, m.opt.Query
	return func() tea.Msg {
		d, err := q.TouchedDiff(m.ctx, me, id)
		return late.Of(keyTicket(key), touchedRead{d: d, err: err})
	}
}

// gotTouched keeps what was read on the response screens that asked for it.
func (m *Model) gotTouched(msg touchedMsg) tea.Cmd {
	for _, rv := range m.responseViews() {
		read, ok := msg.Take(keySlot(rv.touchedBusy))
		if !ok {
			continue
		}
		rv.touchedBusy, rv.touchedKey = "", rv.touchedBusy
		if read.err != nil {
			rv.touched, rv.touchedErr = nil, termsafe.ErrorText(read.err).String()
			continue
		}
		rv.touched, rv.touchedErr = &read.d, ""
	}
	return nil
}

// reads are what the response screen reads for its thread, and the mark that it was seen.
func (rv *responseView) reads(m *Model) tea.Cmd {
	return tea.Batch(m.markSeen(rv.thread), rv.loadFix(m), rv.loadOrigin(m), rv.loadTouched(m), m.readVersions(rv.thread))
}

func (*responseView) asksAgent() {}

func (*responseView) showsMD(*Model) bool { return true }

func (*responseView) hidesMD(*Model) bool { return true }

func (rv *responseView) keys(m *Model) string { return rv.footer(m, m.findThread(rv.thread)) }

func (*responseView) help(m *Model) []string { return helpOf(m, tResponseHelp) }

func (rv *responseView) title(m *Model) string {
	th := m.findThread(rv.thread)
	if th == nil {
		return short(rv.thread)
	}
	return m.respHeader(*th)
}

func (rv *responseView) lines(m *Model, w, room int) []string {
	th := m.findThread(rv.thread)
	if th == nil {
		return []string{tRespGone.In(m.lang)}
	}
	// The conversation has no fix: it takes the whole width.
	if w < respWide || conversation(*th) {
		all := rv.respLines(m, *th, w)
		rv.scrollToDiff(&rv.off)
		return scrolled(all, &rv.off, room)
	}
	// Wide: the thread on the left, the plan and the fix on the right, each scrolled on its
	// own.
	rw := (w - 3) * 2 / 5
	if th.Plan != nil {
		rw = (w - 3) / 2 // (a text to read, not the fix alone)
	}
	lw := w - 3 - rw
	leftAll := rv.threadSide(m, *th, lw+1)
	if th.Plan == nil {
		rv.scrollToDiff(&rv.off)
		title, pane := rv.fixPane(m, *th, rw+1)
		right := append([]string{rv.secHead(nil, secFix, title, rw+1)[0]}, scrolled(pane, &rv.roff, max(room-1, 1))...)
		return sideBySide(scrolled(leftAll, &rv.off, room), right, lw, rw, room)
	}
	rightAll := rv.fixSide(m, *th, rw+1, rv.planSide(m, *th, rw+1, nil))
	if rv.diffKind == kindPlan {
		rv.scrollToDiff(&rv.roff)
	} else {
		rv.scrollToDiff(&rv.off)
	}
	return sideBySide(scrolled(leftAll, &rv.off, room), scrolled(rightAll, &rv.roff, room), lw, rw, room)
}

// scrollToDiff puts the scroll off on the diff V just showed.
func (rv *responseView) scrollToDiff(off *int) {
	if rv.toDiff && rv.diffKind != "" {
		*off = rv.diffAt
	}
	rv.toDiff = false
}

// conversation reports whether th is a pull request's conversation, which has no fix.
func conversation(th readmodel.Thread) bool {
	return th.GitHub != nil && th.GitHub.Subject == string(review.SubjectConversation)
}

// under are the lines of the section e and D act on, shown above the input of e or r.
func (rv *responseView) under(m *Model, w, room int) []string {
	th := m.findThread(rv.thread)
	if th == nil {
		return nil
	}
	out := rv.respLines(m, *th, w)
	if len(out) > room {
		start := min(rv.starts[rv.sec], len(out)-room)
		out = out[start : start+room]
	}
	return out
}

type (
	fixDiffMsg  = late.Reply[keyTicket, fixDiffRead]
	fixDiffRead struct {
		diff readmodel.Diff
		err  error
	}
)

// openResponse opens the response screen of the GitHub thread id, marking its comments
// seen.
func (m *Model) openResponse(id string) tea.Cmd {
	rv := m.newResponse(id)
	m.pushView(rv)
	return rv.reads(m)
}

type (
	originMsg  = late.Reply[keyTicket, originRead] // (of the thread)
	originRead struct {
		code readmodel.OriginCode
		err  error
	}
)

// loadOrigin reads the code the open thread was made on, at the commit it was made on
// (design.md 5.3).
func (rv *responseView) loadOrigin(m *Model) tea.Cmd {
	th := m.findThread(rv.thread)
	if th == nil || th.Anchor == nil || m.opt.Query == nil {
		return nil
	}
	id, q := th.ID, m.opt.Query
	return func() tea.Msg {
		code, err := q.OriginCode(m.ctx, me, id)
		return late.Of(keyTicket(id), originRead{code: code, err: err})
	}
}

// responseViews are the response screens on the stack, the topmost first.
func (m *Model) responseViews() []*responseView {
	var out []*responseView
	for i := len(m.stack) - 1; i >= 0; i-- {
		if rv, ok := m.stack[i].(*responseView); ok {
			out = append(out, rv)
		}
	}
	return out
}

// gotOrigin keeps the code read on the response screens of its thread, wherever they are on
// the stack (none: it is dropped).
func (m *Model) gotOrigin(msg originMsg) tea.Cmd {
	for _, rv := range m.responseViews() {
		read, ok := msg.Take(keySlot(rv.thread))
		if !ok {
			continue
		}
		if read.err != nil {
			rv.origin = &readmodel.OriginCode{Missing: tRespOriginErr.F(m.lang, termsafe.ErrorText(read.err).String())}
			continue
		}
		rv.origin = &read.code
	}
	return nil
}

// originLines are the code above the review: the lines at the commit the thread was made
// on (path there), each a fix here changed marked (design.md 5.3).
func (rv *responseView) originLines(m *Model, path termsafe.Text, w int) []string {
	o, lang := rv.origin, m.lang
	if o == nil {
		return []string{stDim.Render(tRespOriginReading.In(lang))}
	}
	if o.Missing != "" {
		return []string{stDim.Render(cut("   ("+o.Missing+")", w-1))}
	}
	// The mark keeps its place on a narrow screen: the code is cut, not the mark.
	changed := tRespChangedLine.In(lang)
	cw := cellWidth(changed)
	var out []string
	look, spans := m.look(), m.linesCode(path, o.Lines)
	for i, l := range o.Lines {
		mark := "  "
		if l.Target {
			mark = gl().Bar + " "
		}
		if look != nil {
			tail, room := "", w-2-cellWidth(mark)
			if l.Changed {
				tail, room = "  "+stWarn.Render(changed), room-cw-2
			}
			if room > 0 {
				out = append(out, " "+mark+look.origin(l, " ", spans.at(0, i), room)+tail)
				continue
			}
		}
		text := mark + fmtNum(l.N) + " " + expandTabs(l.Text)
		if l.Changed {
			text = cut(text, w-cw-4)
			text = text + strings.Repeat(" ", max(w-2-cw-cellWidth(text), 1)) + stWarn.Render(changed)
		} else {
			text = cut(text, w-2)
		}
		out = append(out, " "+text)
	}
	return out
}

// markSeen records that the user opened thread id (design-review.md 3.3): its seen_at and
// its GitHub comments (Seen); without Seen, a GitHub thread's new comments through Sync.
func (m *Model) markSeen(id string) tea.Cmd {
	th := m.findThread(id)
	if th == nil {
		return nil
	}
	if sn := m.opt.Seen; sn != nil {
		return m.write("", func(ctx context.Context) error { return sn.MarkSeen(ctx, me, id) }, nil)
	}
	if !ghNew(*th) || m.opt.Sync == nil {
		return nil
	}
	sy := m.opt.Sync
	return m.write("", func(ctx context.Context) error { return sy.MarkSeen(ctx, me, id) }, nil)
}

// fixKey is what the fix commits' diff is read for: the thread, its fix commits and the head.
func (m *Model) fixKey(th readmodel.Thread) string {
	if theirsThread(th) {
		// Another person's pull request: what changed in the thread's file since it was made
		// (openspec/changes/archive/2026-12-06-review-others design-review.md 4.2).
		if th.Anchor == nil || th.Anchor.CommitOID == "" || m.ov == nil {
			return ""
		}
		return th.ID + "|" + th.Anchor.CommitOID + "|" + m.ov.HeadOID
	}
	var oids []string
	for _, f := range th.FixCommits {
		if !f.Lost {
			oids = append(oids, f.OID)
		}
	}
	if len(oids) == 0 || m.ov == nil {
		return ""
	}
	return th.ID + "|" + strings.Join(oids, ",") + "|" + m.ov.HeadOID
}

// loadFix reads the open thread's fix commits' diff when it is not read yet.
func (rv *responseView) loadFix(m *Model) tea.Cmd {
	th := m.findThread(rv.thread)
	if th == nil {
		return nil
	}
	key := m.fixKey(*th)
	if key == "" || key == rv.fixKey || key == rv.fixBusy {
		return nil
	}
	rv.fixBusy = key
	in := app.DiffInput{Change: m.changeID, Range: app.RangeThread, Thread: th.ID}
	q := m.opt.Query
	return func() tea.Msg {
		d, err := q.DiffRange(m.ctx, me, in)
		return late.Of(keyTicket(key), fixDiffRead{diff: d, err: err})
	}
}

// gotFixDiff keeps the diff read on the response screens that asked for it (fixBusy),
// wherever they are on the stack; a screen moved to another thread (]) or closed meanwhile
// does not take it.
func (m *Model) gotFixDiff(msg fixDiffMsg) tea.Cmd {
	for _, rv := range m.responseViews() {
		read, ok := msg.Take(keySlot(rv.fixBusy))
		if !ok {
			continue
		}
		rv.fixBusy, rv.fixKey = "", rv.fixBusy
		if read.err != nil {
			rv.fix, rv.fixErr = nil, termsafe.ErrorText(read.err).String()
			continue
		}
		rv.fix, rv.fixErr = &read.diff, ""
	}
	return nil
}

// ghComments and localComments split a GitHub thread's comments: GitHub's (the review) and
// the local exchange.
func ghComments(th readmodel.Thread) (gh, local []readmodel.Comment) {
	for _, c := range th.Comments {
		if c.GitHub != nil || c.AuthorKind == "github" {
			gh = append(gh, c)
		} else {
			local = append(local, c)
		}
	}
	return gh, local
}

// writerKind is a GitHub comment's writer's kind in words, from its columns.
func writerKind(lang i18n.Lang, c readmodel.Comment) string {
	g := c.GitHub
	switch {
	case g == nil:
		return ""
	case g.AuthorType == "Bot":
		return "bot"
	case g.Mine:
		// The viewer's own comment (sent by yugao, say): not an outsider's (#42).
		return tWriterYou.In(lang)
	case g.Insider:
		return tWriterInsider.In(lang)
	}
	return tWriterOutsider.In(lang)
}

// commentKind is a GitHub comment's kind in words: a review's state, or a comment.
func commentKind(lang i18n.Lang, c readmodel.Comment) string {
	g := c.GitHub
	if g == nil {
		return ""
	}
	if g.Kind == review.KindReviewBody && g.ReviewState != nil {
		return reviewWord(lang, *g.ReviewState)
	}
	return tCommentWord.In(lang)
}

// suggestions puts a heading on each ```suggestion block (shown as code, never applied).
// The body with headings put in is a Text again by TextOf: only whole lines of body and the
// app's own words are in it, so String finds nothing to drop.
func suggestions(lang i18n.Lang, body termsafe.Text) termsafe.Text {
	if !strings.Contains(body.String(), "```suggestion") {
		return body
	}
	lines := strings.Split(body.String(), "\n")
	out := make([]string, 0, len(lines)+4)
	for _, l := range lines {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "```suggestion") {
			out = append(out, tSuggestion.In(lang), "", strings.Replace(l, "```suggestion", "```", 1))
			continue
		}
		out = append(out, l)
	}
	return termsafe.TextOf(strings.Join(out, "\n"))
}

// hiddenHTML reports whether s has an HTML comment, which GitHub does not show.
func hiddenHTML[S ~string](s S) bool { return strings.Contains(string(s), "<!--") }

// hiddenPartsWarn is the mark of a reply with parts GitHub does not show, or images it
// fetches from elsewhere (design.md 5.4).
func hiddenPartsWarn(lang i18n.Lang, parts []string) string {
	return tHiddenParts.F(lang, strings.Join(parts, tHiddenPartsSep.In(lang)))
}

// respHeader is the response screen's heading on one's own pull request
// (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 3.2): the place, whose thread it
// is, where it is among GitHub's, its state and the talk's. Without room for all, whose
// thread and then where it is among them go, and the place is cut last.
func (m *Model) respHeader(th readmodel.Thread) string {
	if m.ov != nil && isTheirs(m.ov.BoardItem) {
		return m.respHeaderTheirs(th)
	}
	l := m.lang
	head := tRespAt.F(l, ghWhere(l, th))
	if m.ov != nil && m.ov.PRNumber != 0 {
		head = "#" + itoa(m.ov.PRNumber) + " › " + head
	}
	state := respState(l, th)
	switch r := th.Draft(); {
	case th.State == string(review.ThreadResolved) || th.GitHub != nil && th.GitHub.Gone:
	case r != nil && r.Picked || th.GitHub != nil && th.GitHub.ResolveOnSend:
		state = tRespToSend.In(l)
	case ghUserKind(th) == ghOpen && hasMark(th, review.StatusUnreplied):
		state = turnStyle(th).Render(tStateOpen.In(l)) // (a draft of the user's not put in to send)
	}
	if !th.AskedAt.IsZero() {
		// The talk's state beside GitHub's (3.6): its seconds go on with each poll.
		state += tSep.In(l) + tRespAwaiting.F(l, gl().Waiting, watchFor(l, m.opt.Now().Sub(th.AskedAt)))
	}
	nth := ""
	gh := m.ghThreads()
	for i := range gh {
		if gh[i].ID == th.ID {
			nth = tRespNth.F(l, i+1, len(gh))
		}
	}
	of := ""
	if first, _ := ghComments(th); len(first) > 0 && !conversation(th) { // (the conversation is nobody's)
		of = tRespOf.F(l, paint(writerStyle(first[0]), ghLogin(first[0])))
		if first[0].GitHub != nil && first[0].GitHub.Mine {
			of = stYou.Render(tRespOfYou.In(l))
		}
	}
	w := max(m.width, 20) - 1
	if c := m.opt.Crumb; c != "" {
		w -= cellWidth(c) + 1
	}
	const gap = "   "
	rest := ""
	for _, parts := range [][]string{{of, nth, state}, {nth, state}, {state}} {
		parts = slices.DeleteFunc(parts, func(s string) bool { return s == "" })
		rest = strings.Join(parts, tSep.In(l))
		if cellWidth(head+gap+rest) <= w {
			break
		}
	}
	return cut(cut(head, max(w-cellWidth(gap+rest), 1))+gap+rest, w)
}

// respState is a GitHub thread's state in the heading, one that waits for its answer in the
// color of the user's turn (#363).
func respState(l i18n.Lang, th readmodel.Thread) string {
	k := ghUserKind(th)
	if k == ghNeedsAgent {
		return turnStyle(th).Render(ghUserWord(l, k))
	}
	return ghUserWord(l, k)
}

// respHeaderTheirs is the heading on another person's pull request: the pull request, the
// first writer, the place, where the thread is among GitHub's and its state.
func (m *Model) respHeaderTheirs(th readmodel.Thread) string {
	s := ""
	if m.ov != nil && m.ov.PRNumber != 0 {
		s = "PR #" + itoa(m.ov.PRNumber) + " "
	}
	if gh, _ := ghComments(th); len(gh) > 0 {
		s += writerStyle(gh[0]).Render(who(m.lang, gh[0])) + tSep.In(m.lang)
	}
	if th.GitHub != nil && th.GitHub.Subject == string(review.SubjectConversation) {
		s += tGhConversation.In(m.lang)
	} else if a := th.Anchor; a != nil {
		s += oneLine(a.Path) + ":" + itoa(a.StartLine)
		if a.Line != a.StartLine {
			s += "-" + itoa(a.Line)
		}
		s += " (" + a.Side + ")"
	} else if th.GitHub != nil {
		s += oneLine(th.GitHub.Path)
	}
	pos := ""
	gh := m.ghThreads()
	for i := range gh {
		if gh[i].ID == th.ID {
			pos = itoa(i+1) + "/" + itoa(len(gh)) + "   "
		}
	}
	right := pos + respState(m.lang, th)
	if !th.AskedAt.IsZero() {
		// The talk's state beside GitHub's (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 3.6): its
		// seconds go on with each poll. The place is cut for it, not it.
		right += tSep.In(m.lang) + tRespAwaiting.F(m.lang, gl().Waiting, watchFor(m.lang, m.opt.Now().Sub(th.AskedAt)))
	}
	w := max(m.width, 20) - 1
	return spread(cut(oneLine(s), max(w-cellWidth(right)-1, 12)), right, w)
}

// ghUser is a GitHub thread's state for the user (ghUserKind).
type ghUser int

const (
	ghOpen ghUser = iota
	ghGone
	ghResolved
	ghNeedsAgent
	ghHeld
	ghAddressed
)

// ghUserKind is a GitHub thread's state for the user: whether it waits for the agent, is
// held back, answered or resolved.
func ghUserKind(th readmodel.Thread) ghUser {
	g := th.GitHub
	switch {
	case g != nil && g.Gone:
		return ghGone
	case th.State == "resolved":
		return ghResolved
	case th.NeedsAgent:
		return ghNeedsAgent
	case g != nil && g.Held:
		return ghHeld
	case th.State == "addressed":
		return ghAddressed
	}
	return ghOpen
}

// ghUserWord is the state k in words.
func ghUserWord(l i18n.Lang, k ghUser) string {
	switch k {
	case ghGone:
		return tGhGone.In(l)
	case ghResolved:
		return tStateResolved.In(l)
	case ghNeedsAgent:
		return tStateOpen.In(l)
	case ghHeld:
		return tGhHeld.In(l)
	case ghAddressed:
		return tStateAddressed.In(l)
	}
	return tGhOpen.In(l)
}

// holdWord is the user's choice of handing the thread, in words.
func holdWord(l i18n.Lang, g *readmodel.ThreadGitHub) string {
	switch g.Hold {
	case string(review.HoldHold):
		return tHoldHold.In(l)
	case string(review.HoldGive):
		return tHoldGive.In(l)
	}
	switch g.HoldReason {
	case "bot":
		return tHoldBot.In(l)
	case "outsider":
		return tHoldOutsider.In(l)
	case "own":
		return tHoldOwn.In(l)
	}
	return tHoldAuto.In(l)
}

// box is a choice's box, before what it chooses.
func box(on bool) string {
	if on {
		return "[✓]"
	}
	return "[ ]"
}

// respLines are the response screen's body; it notes where each section starts.
func (rv *responseView) respLines(m *Model, th readmodel.Thread, w int) []string {
	out := rv.threadSide(m, th, w)
	if th.Plan != nil {
		out = rv.planSide(m, th, w, out)
	}
	if conversation(th) {
		rv.starts[secFix] = len(out)
		return out
	}
	return rv.fixSide(m, th, w, out)
}

// secHead puts section sec's heading after out, where the section starts.
func (rv *responseView) secHead(out []string, sec int, title string, w int) []string {
	rv.starts[sec] = len(out)
	mark := gl().Rule
	if rv.sec == sec {
		mark = gl().Here
	}
	// A title wider than the side (the reply's, with who wrote it and the boxes, on the
	// wide screen's left) goes on two lines, so that the boxes are not cut off.
	var rest string
	if cellWidth(title) > w-4 {
		if a, b, ok := strings.Cut(title, " "+gl().Rule+" "); ok {
			title, rest = a, b
		}
	}
	st := stDim
	if rv.sec == sec {
		st = stHeader
	}
	out = append(out, st.Render(mark+strings.TrimPrefix(ansi.Strip(rule(title, w-1)), gl().Rule)))
	if rest != "" {
		out = append(out, cut("   "+rest, w-1))
	}
	return out
}

// planSide puts the plan's section after out (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 3.1).
func (rv *responseView) planSide(m *Model, th readmodel.Thread, w int, out []string) []string {
	out = rv.secHead(out, secPlan, tRespSecPlan.In(m.lang), w)
	return append(out, rv.planRows(m, th, w, len(out))...)
}

// fixSide puts the fix's section after out.
func (rv *responseView) fixSide(m *Model, th readmodel.Thread, w int, out []string) []string {
	title, pane := rv.fixPane(m, th, w)
	return append(rv.secHead(out, secFix, title, w), pane...)
}

// threadSide is the thread's side of the response screen: the review, the local exchange,
// the reply.
func (rv *responseView) threadSide(m *Model, th readmodel.Thread, w int) []string {
	var out []string
	raw := m.raw
	head := func(sec int, title string) { out = rv.secHead(out, sec, title, w) }
	conv := conversation(th)
	gh, local := ghComments(th)

	l := m.lang
	head(secReview, tRespSecReview.In(l))
	if !conv && th.Anchor != nil {
		out = append(out, rv.originLines(m, th.Anchor.Path, w)...)
	}
	// Each comment in a frame as on the comments' tab and the thread screen (#204, #206):
	// its heading (who, their kind, the comment's kind, how long ago, new) in the top border.
	for _, c := range gh {
		h := who(l, c)
		if c.New {
			h = tRespNewMark.In(l) + tSep.In(l) + h // first, so that a narrow frame does not cut it off
		}
		if k := writerKind(l, c); k != "" {
			h += " (" + k + ")"
		}
		if k := commentKind(l, c); k != "" {
			h += tSep.In(l) + k
		}
		if t, err := time.Parse(time.RFC3339, c.CreatedAt); err == nil {
			h += tSep.In(l) + ago(l, m.opt.Now(), t)
		}
		out = append(out, m.blockLines(commentBlock{head: h, tone: m.boxTone(c), body: func(indent string, width int) []string {
			var b []string
			if (c.GitHub != nil && c.GitHub.HiddenHTML) || hiddenHTML(c.Body) {
				b = append(b, stWarn.Render(cut(indent+tHiddenWarn.In(l), width)))
			}
			b = append(b, commentLines(m, suggestions(l, c.Body), indent, width)...)
			if c.GitHub != nil && c.GitHub.Truncated {
				b = append(b, stDim.Render(cut(indent+tRespTruncated.In(l), width)))
			}
			return append(b, stDim.Render(cut(indent+tRespExternal.In(l), width)))
		}}, w-1, false)...)
	}
	if len(gh) == 0 {
		out = append(out, stDim.Render(tRespNoGitHub.In(l)))
	}

	head(secLocal, tRespSecLocal.In(l))
	// The local exchange: the local comments of before and the words said on the thread with
	// the agent (i, the question not sent), in the order written (openspec/changes/archive/2026-12-22-review-layout
	// design-thread.md 2.5). GitHub's comments are the review's above, the reply below.
	isLocal := make(map[string]bool, len(local))
	for _, c := range local {
		isLocal["c:"+c.ID] = true
	}
	var talk []flowItem
	for _, it := range flowOf(m, th, false) {
		if isLocal[it.id] || strings.HasPrefix(it.id, "m:") {
			talk = append(talk, it)
		}
	}
	// (its plan has its own section, planSide)
	for _, cl := range cardLines(m, th, talk, cardOpt{width: w - 1}) {
		out = append(out, cl.text)
	}
	if len(talk) == 0 {
		out = append(out, stDim.Render(tRespNoLocal.In(l)))
	}

	title := tRespSecReply.In(l)
	r := th.Draft()
	stacked := th.Stacked()
	if r != nil {
		mark := tRespYou.F(l, gl().New)
		if r.AuthorKind == "agent" {
			mark = gl().Agent + " " + oneLine(r.WrittenBy)
		}
		dash := " " + gl().Rule + " "
		title += dash + mark + dash + tRespPicked.F(l, box(r.Picked))
	}
	if th.GitHub != nil && th.GitHub.CanResolve && th.GitHub.Mine && !conv {
		title += " " + tRespResolveToo.F(l, box(th.GitHub.ResolveOnSend))
	}
	head(secReply, title)
	if r != nil {
		from := len(out)
		if parts := review.HiddenParts(r.Body.String()); len(parts) > 0 {
			out = append(out, stWarn.Render(cut("   "+hiddenPartsWarn(l, parts), w-1)))
		}
		out = append(out, m.cardBlockLines(rv.replyFrame(m, th, r), w-1, 0, false)...)
		rv.placeProp(kindReply, len(out), slices.Clone(out[from:]))
		out = append(out, rv.diffRows(m, th, kindReply, w, len(out))...)
		for _, f := range th.FixCommits {
			if !f.Lost {
				// The heading the approval puts in, in the language it is approved in
				// (outbox.ReplyBody: "修正:" / "Fixed in").
				out = append(out, stDim.Render(cut(tRespFixedIn.F(l, shortOID(f.OID)), w-1)))
			}
		}
	} else if stacked != nil {
		// Stacked on the pending review (openspec/changes/archive/2026-12-06-review-others design-pending.md 5 章).
		out = append(out, stDim.Render(cut(tRespStacked.In(l), w-1)))
		out = append(out, mdLinesWhole(m, stacked.Body, "   ", w-1, raw)...)
	} else if lost := th.Lost(); lost != nil {
		// The pending review it was stacked on is gone: it never reached (design-pending.md 5 章).
		out = append(out, stWarn.Render(cut(tRespLost.In(l), w-1)))
		out = append(out, mdLinesWhole(m, lost.Body, "   ", w-1, raw)...)
	} else {
		out = append(out, stDim.Render(tRespNoReply.In(l)))
	}
	if th.GitHub != nil {
		out = append(out, stDim.Render(cut(tRespHand.F(l, holdWord(l, th.GitHub)), w-1)))
	}
	return out
}

// fixPane is the fix's side (design-review.md 5 章): its heading and lines. The commit that
// changed the thread's lines (touched_oid), or with v what changed since the comment (on
// another person's pull request the thread's file from its commit to the head; on one's
// own the fix commits).
func (rv *responseView) fixPane(m *Model, th readmodel.Thread, w int) (string, []string) {
	if !rv.since {
		return tFixPaneTouched.In(m.lang), rv.touchedLines(m, th, w)
	}
	if theirsThread(th) {
		title := tFixPaneSince.In(m.lang)
		var out []string
		if th.Anchor != nil && th.Anchor.CommitOID != "" && m.ov != nil {
			out = append(out, stDim.Render(cut(tRespSince.F(m.lang, shortOID(th.Anchor.CommitOID), shortOID(m.ov.HeadOID)), w-1)))
		}
		return title, append(out, rv.sinceLines(m, th, w)...)
	}
	var out []string
	for _, f := range th.FixCommits {
		s := shortOID(f.OID)
		if f.Subject != "" {
			s += " " + oneLine(f.Subject)
		}
		if f.Lost {
			s = tRespFixLost.F(m.lang, s)
		}
		out = append(out, stDim.Render(cut(tRespFixLine.F(m.lang, s, f.Source), w-1)))
	}
	return tFixPaneSince.In(m.lang), append(out, rv.fixLines(m, th, w)...)
}

// touchedLines are the diff of the commit that changed the thread's lines, up to
// maxSinceBytes, or why there is none.
func (rv *responseView) touchedLines(m *Model, th readmodel.Thread, w int) []string {
	key := m.touchedKeyOf(th)
	switch {
	case key == "":
		return []string{stDim.Render(cut(tFixNoTouched.In(m.lang), w-1))}
	case rv.touchedKey != key || (rv.touched == nil && rv.touchedErr == ""):
		return []string{stDim.Render(tFixLoading.In(m.lang))}
	case rv.touchedErr != "":
		return []string{stErr.Render(cut("   "+rv.touchedErr, w-1))}
	}
	t := rv.touched
	var out []string
	if t.OID != "" {
		out = append(out, cut("   "+shortOID(t.OID)+" "+oneLine(t.Subject), w-1))
	}
	if t.After > 0 {
		out = append(out, stDim.Render(cut(tFixTouchedAfter.N(m.lang, t.After, t.After), w-1)))
	}
	if n := t.Diff.Note; n != "" {
		out = append(out, stDim.Render(cut("   ("+n.String()+")", w-1)))
	}
	body, more := diffLines(t.Diff.Files, w, 0, maxSinceBytes, m.look(), m.codeFiles("touched|"+key, t.Diff.Files, 0, maxSinceBytes))
	out = append(out, body...)
	if more {
		out = append(out, stDim.Render(tFixMore.In(m.lang)))
	}
	return out
}

// sinceLines are the diff of a thread of another person's pull request since it was made,
// up to maxSinceBytes, or why there is none (design-review.md 4.2).
func (rv *responseView) sinceLines(m *Model, th readmodel.Thread, w int) []string {
	key := m.fixKey(th)
	switch {
	case key == "":
		return []string{stDim.Render(tRespNoCommit.In(m.lang))}
	case rv.fixKey != key || (rv.fix == nil && rv.fixErr == ""):
		return []string{stDim.Render(tRespReading.In(m.lang))}
	case rv.fixErr != "":
		return []string{stErr.Render(cut("   "+rv.fixErr, w-1))}
	}
	var out []string
	if n := rv.fix.Note; n != "" {
		out = append(out, stDim.Render(cut("   ("+n.String()+")", w-1)))
	}
	body, more := diffLines(rv.fix.Files, w, 0, maxSinceBytes, m.look(), m.codeFiles("fix|"+key, rv.fix.Files, 0, maxSinceBytes))
	out = append(out, body...)
	if more {
		out = append(out, stDim.Render(tRespCut64.In(m.lang)))
	}
	return out
}

// fixLines are the fix commits' diff, up to maxFixLines.
func (rv *responseView) fixLines(m *Model, th readmodel.Thread, w int) []string {
	key := m.fixKey(th)
	switch {
	case key == "":
		return []string{stDim.Render(tRespNoFix.In(m.lang))}
	case rv.fixKey != key || (rv.fix == nil && rv.fixErr == ""):
		return []string{stDim.Render(tRespReading.In(m.lang))}
	case rv.fixErr != "":
		return []string{stErr.Render(cut("   "+rv.fixErr, w-1))}
	}
	out, more := diffLines(rv.fix.Files, w, maxFixLines, 0, m.look(), m.codeFiles("fix|"+key, rv.fix.Files, maxFixLines, 0))
	if more {
		out = append(out, stDim.Render(tRespCutLines.F(m.lang, maxFixLines)))
	}
	if len(out) == 0 {
		out = append(out, stDim.Render(tRespNoDiff.In(m.lang)))
	}
	return out
}

// diffLines are files' diff as the response screen shows it, up to maxLines lines and
// maxBytes bytes of their text (0: no bound); more: some were left out. look (nil: none)
// draws the code, code(i) its colours in files[i].
func diffLines(files []readmodel.DiffFile, w, maxLines, maxBytes int, look *codeLook, code func(i int) codeSpans) ([]string, bool) {
	var out []string
	more, size := false, 0
	full := func(text termsafe.Text) bool {
		size += len(text)
		return (maxLines > 0 && len(out) >= maxLines) || (maxBytes > 0 && size > maxBytes)
	}
	for fi, f := range files {
		if full(f.Path) {
			more = true
			break
		}
		out = append(out, stHeader.Render(cut("  "+oneLine(f.Path), w-1)))
		var spans codeSpans
		if look != nil {
			spans = code(fi)
		}
		for hi, h := range f.Hunks {
			for li, l := range h.Lines {
				if full(l.Text) {
					more = true
					break
				}
				sign, num := " ", "      "+fmtNum(l.New)
				switch l.Kind {
				case "add":
					sign = "+"
				case "del":
					sign, num = "-", fmtNum(l.Old)+"      "
				}
				if look != nil {
					out = append(out, look.line(l.Kind, "  "+num+" ", sign+" ", l.Text, spans.at(hi, li), w-1))
					continue
				}
				text := cut("  "+num+" "+sign+" "+expandTabs(l.Text), w-1)
				switch l.Kind {
				case "add":
					text = stAdd.Render(text)
				case "del":
					text = stDel.Render(text)
				}
				out = append(out, text)
			}
			if more {
				break
			}
		}
		if more {
			break
		}
	}
	return out, more
}

func (m *Model) respKeys(th *readmodel.Thread) string {
	l := m.lang
	if th == nil {
		return "" // (gone: q goes back, in ?)
	}
	// design-screens.md 1.6: with one's draft, putting it in to send comes first.
	reply := th.GitHub == nil || th.GitHub.CanReply
	var items []i18n.Text
	if th.Draft() != nil {
		if reply {
			items = append(items, tRespKeysPick, tKeyEditIt)
		}
		// t is refused on another's thread and where GitHub would not resolve it, unless it
		// takes off a choice already made (the t key).
		if g := th.GitHub; g != nil && g.Subject != string(review.SubjectConversation) && (g.ResolveChosen || (g.Mine && g.CanResolve)) {
			items = append(items, tRespKeyResolve)
		}
		if reply {
			items = append(items, tKeyReplyIt)
		}
	} else {
		if reply {
			items = append(items, tRespKeyWrite, tKeyReplyIt)
		}
		items = append(items, tKeyAsk, tRespKeyHand)
	}
	if th.Anchor != nil {
		items = append(items, tKeyToDiff)
	}
	return hintJoin(l, items...)
}

// step moves to the next (d 1) or the previous (d -1) GitHub thread, in place.
func (rv *responseView) step(m *Model, d int) tea.Cmd {
	gh := m.ghThreads()
	for i := range gh {
		if gh[i].ID != rv.thread {
			continue
		}
		j := i + d
		if j < 0 || j >= len(gh) {
			m.setStatus(tRespEdge.In(m.lang))
			return nil
		}
		sec := rv.sec
		*rv = *m.newResponse(gh[j].ID)
		if sec != secPlan || gh[j].Plan != nil {
			rv.sec = sec
		}
		return rv.reads(m)
	}
	return nil
}

func (rv *responseView) key(m *Model, s string) tea.Cmd {
	th := m.findThread(rv.thread)
	if cmd, ok := m.sendKey(s, sendThreadKey+rv.thread); ok {
		return cmd
	}
	page := m.frameRoom(rv.footer(m, th))
	half := max(page/2, 1)
	// Side by side, the right side (the plan, the fix) scrolls on its own when one of its
	// sections is chosen.
	wide := max(m.width, 20) >= respWide && (th == nil || !conversation(*th))
	onRight := func() bool { return wide && (rv.sec == secFix || rv.sec == secPlan) }
	off := &rv.off
	if onRight() {
		off = &rv.roff
	}
	switch s {
	case "q", "esc":
		m.pop()
		return nil
	case "@":
		return m.openAskOn("", spotOn(th))
	case "j", "down":
		*off++
		return nil
	case "k", "up":
		*off = max(*off-1, 0)
		return nil
	case "ctrl+d":
		*off += half
		return nil
	case "ctrl+u":
		*off = max(*off-half, 0)
		return nil
	case "ctrl+f":
		*off += page
		return nil
	case "ctrl+b":
		*off = max(*off-page, 0)
		return nil
	case "home":
		*off = 0
		return nil
	case "G":
		*off = 1 << 30
		return nil
	case "v":
		// The fix's side: the commit that changed the lines ↔ what changed since the
		// comment (design-review.md 5 章).
		rv.since, rv.roff = !rv.since, 0
		if wide && th != nil && th.Plan != nil {
			rv.roff = rv.starts[secFix] // (under the plan)
		}
		return tea.Batch(rv.loadTouched(m), rv.loadFix(m))
	case "m":
		toggleRaw(m)
		return nil
	// ]u・]r: the next GitHub thread, as ] was (the new replies and the ones awaiting the
	// user come with the comments' tab, tasks.md 2.5).
	case "]u", "]r":
		return rv.step(m, 1)
	case "[u", "[r":
		return rv.step(m, -1)
	}
	if th == nil {
		return nil
	}
	id, l := th.ID, m.lang
	conv := conversation(*th)
	switch s {
	case "V":
		return rv.stepDiff(m, *th)
	case "A":
		return m.askThread(id)
	case "tab", "shift+tab":
		d := 1
		if s == "shift+tab" {
			d = secCount - 1
		}
		for {
			rv.sec = (rv.sec + d) % secCount
			if !(conv && rv.sec == secFix) && !(th.Plan == nil && rv.sec == secPlan) {
				break
			}
		}
		switch {
		case !onRight():
			rv.off = rv.starts[rv.sec]
		case th.Plan != nil:
			rv.roff = rv.starts[rv.sec]
		}
		return nil
	case "enter":
		if rv.sec == secPlan && rv.stepVersions(m, *th) {
			return nil
		}
		// The diff's tab on the thread's line.
		return m.diffAtThread(*th)
	case "d":
		// The same from any section, the plan's too (where enter opens its versions).
		return m.diffAtThread(*th)
	case "X":
		return m.resolveThread(*th)
	case "a":
		if rv.sec == secPlan {
			return rv.planKey(m, *th, s)
		}
		r := th.Draft()
		if r == nil {
			if th.Plan != nil && th.Plan.State == "waiting" {
				m.setStatus(tRespPlanThere.In(l))
				return nil
			}
			m.setStatus(tRespNoDraft.In(l))
			return nil
		}
		if th.GitHub != nil && !th.GitHub.CanReply {
			m.setErr(review.ErrCannotReply)
			return nil
		}
		if p, ok := waitingReply(*th); ok {
			if rv.readFirst(m, *th, p) {
				return nil
			}
			return m.actOnProposal(s, p) // (accepted as it was read, and so put in to send)
		}
		return m.pickDraft(id, *r)
	case "x":
		return rv.dropKey(m, *th)
	case "t":
		if conv {
			m.setStatus(tRespNoResolveConv.In(l))
			return nil
		}
		// The store's choice decides the way: one left on another's thread (written into
		// the store) is taken off.
		on := th.GitHub == nil || !th.GitHub.ResolveChosen
		if on && th.GitHub != nil && !th.GitHub.Mine {
			m.setStatus(i18n.Message(l, review.ErrNotStarter))
			return nil
		}
		if on && th.GitHub != nil && !th.GitHub.CanResolve {
			m.setErr(review.ErrCannotResolve)
			return nil
		}
		status := tRespResolveOn.In(l)
		if !on {
			status = tRespResolveOff.In(l)
		}
		return m.write(status, func(ctx context.Context) error {
			_, err := m.opt.Review.SetResolveOnSend(ctx, me, id, on)
			return err
		}, nil)
	case "n":
		if th.GitHub == nil {
			return nil
		}
		next := review.Hold(th.GitHub.Hold).Next()
		return m.write(tGhHandWhether.F(l, holdWord(l, &readmodel.ThreadGitHub{Hold: string(next)})), func(ctx context.Context) error {
			_, err := m.opt.Review.SetHold(ctx, me, id, next)
			return err
		}, nil)
	case "r":
		// The reply to send (design-review.md 5 章); the question to the agent is i.
		rv.sec = secReply
		return m.replyTo(*th)
	case "i":
		// The question to the agent on this thread, never sent (design-thread.md 2.5: the same
		// way as the diff's i).
		return m.writeOn(*th, true)
	case "Q":
		m.keyMoved(tRespMovedAsk, "i") // (what i is, before)
		return nil
	case "e":
		if rv.sec == secPlan {
			return rv.planKey(m, *th, s)
		}
		if rv.sec == secLocal {
			d := myDraft(*th)
			if d == nil {
				m.setStatus(tRespNoLocalDraft.In(l))
				return nil
			}
			return m.openInput(inputState{kind: inEdit, comment: d.ID, title: tRespEditTitle.F(l, short(id)), initial: d.Body.String(),
				header: tRespAskHeader.In(l)})
		}
		if th.GitHub != nil && !th.GitHub.CanReply {
			m.setErr(review.ErrCannotReply)
			return nil
		}
		if p, ok := waitingReply(*th); ok {
			return m.actOnProposal(s, p)
		}
		initial := ""
		if d := th.Draft(); d != nil {
			initial = d.Body.String()
		}
		return m.openInput(inputState{kind: inGHReply, thread: id, title: tRespReplyTitle.F(l, short(id)), initial: initial,
			header: tRespReplyHeader.In(l)})
	case "D":
		if rv.sec == secPlan {
			return rv.planKey(m, *th, s)
		}
		if rv.sec == secLocal {
			d := myDraft(*th)
			if d == nil {
				m.setStatus(tRespNoLocalDel.In(l))
				return nil
			}
			cm := d.ID
			m.ask(tRespDelLocalAsk.In(l), func() tea.Cmd {
				return m.write(tRespDelLocalDone.In(l), func(ctx context.Context) error {
					_, err := m.opt.Review.DeleteDraft(ctx, me, cm)
					return err
				}, nil)
			})
			return nil
		}
		if th.Draft() == nil {
			m.setStatus(tRespNoReplyDel.In(l))
			return nil
		}
		if _, ok := waitingReply(*th); ok {
			m.setStatus(tRespMovedDrop.In(l)) // D is for the user's own draft only
			return nil
		}
		// The draft on show as it is asked: another in its place by the yes is refused (#274).
		seen, seenVersion := th.Draft().Body.String(), th.Draft().Version
		m.ask(tRespDelReplyAsk.In(l), func() tea.Cmd {
			// Read again while it was asked: an agent's proposal in the draft's place is not
			// what the user said yes to.
			if now := m.findThread(id); now != nil {
				if _, ok := waitingReply(*now); ok {
					m.setStatus(tRespMovedDrop.In(l))
					return nil
				}
			}
			return m.write(tRespDelReplyDone.In(l), func(ctx context.Context) error {
				return m.opt.Review.DeleteReply(ctx, me, id, seen, seenVersion)
			}, nil)
		})
		return nil
	case "s":
		return m.askHandOff()
	case "F":
		return m.showFixes(id, true)
	case "o":
		// Only a URL yugao makes again from the checked parts of the stored one: the store
		// may have been written by a sandbox (design.md 2.3, 5.6).
		owner, name, ok := strings.Cut(m.ov.Repo.String(), "/")
		for _, c := range th.Comments {
			if c.GitHub == nil || c.GitHub.URL == "" {
				continue
			}
			u := ""
			if ok {
				u = review.CheckCommentURL(c.GitHub.URL.String(), owner, name, m.ov.PRNumber)
			}
			if u == "" {
				m.setErr(i18n.Errorf(tRespBadURL, oneLine(c.GitHub.URL)))
				return nil
			}
			open, opened := m.opt.OpenURL, tOpenedBrowser.In(l)
			return func() tea.Msg {
				if err := open(u); err != nil {
					return doneMsg{err: err}
				}
				return doneMsg{status: opened}
			}
		}
		m.setStatus(tRespNoURL.In(l))
	}
	return nil
}
