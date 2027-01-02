package tui

import (
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/settings"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
)

// Styles. The text they wrap is terminal-safe already; they only add colors. Those with a
// colour are made from the theme's table (theme.go, #209): the dark one here, the one the
// TUI starts with by setStyles.
var (
	stHeader = lipgloss.NewStyle().Bold(true)
	stDim    = lipgloss.NewStyle().Faint(true)
	// stTitle is the overview's title (#313), stAuthor what another person wrote.
	stTitle  = lipgloss.NewStyle().Foreground(darkPalette.Accent).Bold(true)
	stAuthor = lipgloss.NewStyle().Foreground(darkPalette.Author)
	stAdd    = lipgloss.NewStyle().Foreground(darkPalette.Add)
	stDel    = lipgloss.NewStyle().Foreground(darkPalette.Del)
	stHunk   = lipgloss.NewStyle().Foreground(darkPalette.Hunk)
	stThread = lipgloss.NewStyle().Foreground(darkPalette.Warn)
	// The colours of the marks, the counts and the names (theme.go, #363): stNew is
	// something new, stYou what the user wrote; the user's turn is stThread, an agent's
	// words stProposal, another person's stAuthor.
	stNew = lipgloss.NewStyle().Foreground(darkPalette.Mark)
	stYou = stAdd
	// stCursor marks a single mark or label, not a list's item: the tab shown, the diff's
	// cursor mark, the preview's line. A list's item under the cursor is marked by selLine
	// (rowlist.go, #206).
	stCursor = lipgloss.NewStyle().Reverse(true)
	stSelect = lipgloss.NewStyle().Background(darkPalette.Select)
	// stFound is a match of the diff's search, stFoundOn the one gone to: told apart with no
	// colour too, by the line under it and by the letters reversed (diff_search.go).
	stFound, stFoundOn = foundStyles(darkPalette)
	// stSendMark is the ground of the comments the screen to send had selected (R6-2).
	stSendMark = lipgloss.NewStyle().Background(darkPalette.Sent)
	stWarn     = lipgloss.NewStyle().Foreground(darkPalette.Warn).Bold(true)
	stErr      = lipgloss.NewStyle().Foreground(darkPalette.Del).Bold(true)
	stBanner   = lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color("3")).Bold(true)
)

func itoa(n int) string { return strconv.Itoa(n) }

// oneLine is s with its line breaks and tabs as spaces (textfit.OneLine): a title or a
// name from GitHub with a newline would make a line of its own on the screen, and a tab is
// wider than cellWidth counts.
//
// The helpers that draw a piece of text (oneLine, fit, cut, spread, expandTabs, wrap) take
// a termsafe.Text as it is (#155): what comes from outside reaches the screen as a Text of
// readmodel, never passed through termsafe here again; the app's own words are strings.
func oneLine[S ~string](s S) string { return textfit.OneLine(string(s)) }

// shown is s as it is drawn: a termsafe.Text as it is (it went through termsafe in
// readmodel, #155), any other string (typed, an agent's answer, a line made of a Text and
// the app's own words) through termsafe.String.
func shown[S ~string](s S) string {
	if t, ok := any(s).(termsafe.Text); ok {
		return t.String()
	}
	return termsafe.String(string(s))
}

// textStrings is ts as strings (never nil), for the lines made of them and of the app's own
// words.
func textStrings(ts []termsafe.Text) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.String()
	}
	return out
}

// shownVisible is shown for a name or a branch: a string other than a termsafe.Text
// through termsafe.Visible.
func shownVisible[S ~string](s S) string {
	if t, ok := any(s).(termsafe.Text); ok {
		return t.String()
	}
	return termsafe.Visible(string(s))
}

// fit is s cut or padded with spaces to w cells, on one line (oneLine).
func fit[S ~string](t S, w int) string {
	if w <= 0 {
		return ""
	}
	s := oneLine(t)
	if cellWidth(s) > w {
		s = truncCells(s, w, gl().Ellipsis)
	}
	if pad := w - cellWidth(s); pad > 0 {
		s += strings.Repeat(" ", pad)
	}
	return s
}

// cut is s cut to w cells (not padded), on one line (oneLine).
func cut[S ~string](t S, w int) string {
	if w <= 0 {
		return ""
	}
	s := oneLine(t)
	if cellWidth(s) > w {
		return truncCells(s, w, gl().Ellipsis)
	}
	return s
}

// spread is l and r on one line of w cells, r flush right.
func spread[L, R ~string](l L, r R, w int) string {
	left, right := oneLine(l), oneLine(r)
	lw, rw := cellWidth(left), cellWidth(right)
	if lw+rw+1 > w {
		return cut(left+" "+right, w)
	}
	return left + strings.Repeat(" ", w-lw-rw) + right
}

// rule is a line across w cells, with a title when given.
func rule(title string, w int) string {
	if title == "" {
		return stDim.Render(strings.Repeat(gl().Rule, max(w, 0)))
	}
	head := gl().Rule + " " + title + " "
	return stDim.Render(head + strings.Repeat(gl().Rule, max(w-cellWidth(head), 0)))
}

// expandTabs makes the tabs of code 4 spaces wide, so that the columns stay put.
func expandTabs[S ~string](t S) string {
	s := string(t)
	if !strings.Contains(s, "\t") {
		return s
	}
	var b strings.Builder
	col := 0
	for _, r := range s {
		if r == '\t' {
			n := 4 - col%4
			b.WriteString(strings.Repeat(" ", n))
			col += n
			continue
		}
		b.WriteRune(r)
		col++
	}
	return b.String()
}

// wrap is text broken into lines of at most w cells, every line indented by indent.
func wrap[S ~string](text S, indent string, w int) []string {
	var out []string
	inner := max(w-cellWidth(indent), 10)
	for _, line := range strings.Split(string(text), "\n") {
		line = expandTabs(line)
		wrapped := wrapCells(line, inner)
		for _, l := range hardwrapWidest(keepStyle(strings.Split(wrapped, "\n")), inner) {
			out = append(out, indent+l)
		}
	}
	return out
}

// ago is how long ago t was, in words.
func ago(l i18n.Lang, now, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return tAgoNow.In(l)
	case d < time.Hour:
		return tAgoMinutes.F(l, int(d/time.Minute))
	case d < 24*time.Hour:
		return tAgoHours.F(l, int(d/time.Hour))
	case d < 48*time.Hour:
		return tAgoYesterday.In(l)
	}
	return tAgoDays.F(l, int(d/(24*time.Hour)))
}

// short is an id as the screens show it: the prefix and the last 6 characters, which the
// use cases also take.
func short(id string) string {
	if i := strings.IndexByte(id, '_'); i >= 0 && len(id) > i+7 {
		return id[:i+1] + id[len(id)-6:]
	}
	return id
}

// shortOID is the first 7 characters of an oid.
func shortOID(oid string) string {
	if len(oid) > 7 {
		return oid[:7]
	}
	return oid
}

// who is the mark and name of a comment's writer, drawn from its author column and
// never from its body (ADR 0101): "● あなた", "◆ agent:mcp:claude-code".
func who(l i18n.Lang, c readmodel.Comment) string {
	if c.Draft {
		return "✎ " + tWhoYouDraft.In(l)
	}
	switch c.AuthorKind {
	case "user":
		return gl().New + " " + tWhoYou.In(l)
	case "agent":
		return gl().Agent + " " + oneLine(c.Author)
	case "github":
		return gl().Other + " " + oneLine(c.Author)
	}
	return "? " + oneLine(c.Author)
}

// whoMade is who started a change.
func whoMade(l i18n.Lang, it readmodel.BoardItem) string {
	switch it.CreatedByKind {
	case "user":
		return gl().New + " " + tYouStarted.In(l)
	case "agent":
		return gl().Agent + " " + tStartedBy.F(l, oneLine(it.CreatedBy))
	}
	return "? " + tStartedBy.F(l, oneLine(it.CreatedBy))
}

// whoStyle is the color of whoMade on the overview.
func whoStyle(it readmodel.BoardItem) lipgloss.Style { return kindStyle(it.CreatedByKind) }

// kindStyle is the color of what a writer of the kind (an author column's) wrote: the
// user, an agent, or another person; none for what yugao asked by itself.
func kindStyle(kind string) lipgloss.Style {
	switch kind {
	case "user":
		return stYou
	case "agent":
		return stProposal
	case kindAuto:
		return lipgloss.NewStyle()
	}
	return stAuthor
}

// writerStyle is the color of the name of c's writer, as its frame's (boxTone): a bot's has
// none.
func writerStyle(c readmodel.Comment) lipgloss.Style {
	switch g := c.GitHub; {
	case c.Draft || g != nil && g.Mine:
		return stYou
	case c.AuthorKind == "github" && g != nil && g.AuthorType == "Bot":
		return lipgloss.NewStyle()
	}
	return kindStyle(c.AuthorKind)
}

// draftStyle is the color of the draft to GitHub r: its writer's, an agent's or the user's.
func draftStyle(r *readmodel.ReplyDraft) lipgloss.Style {
	if r.AuthorKind == "agent" {
		return stProposal
	}
	return stYou
}

// threadStyle is the color of a thread's mark and state in a list: whose the draft is of a
// thread of drafts alone, a proposal to accept, not resolved (the user's turn); none when
// nothing is asked of the user now.
func threadStyle(th readmodel.Thread) lipgloss.Style {
	switch {
	case onlyGHDraft(th) && th.Lost() != nil:
		return stThread
	case onlyGHDraft(th):
		return draftStyle(ghDraft(th))
	case onlyDrafts(th):
		return stYou
	case th.Talk != nil:
		// (stateWord's order: a thread the agent marked addressed is the user's to look at)
		switch th.Talk.State {
		case "plan_waiting":
			return stProposal
		case "awaiting_agent", "resolved":
			return lipgloss.NewStyle()
		}
		return stThread
	case th.State != "open" || th.Sent:
		return lipgloss.NewStyle()
	}
	return stThread
}

// stateWord is a thread's state in words.
func stateWord(l i18n.Lang, th readmodel.Thread) string {
	if onlyGHDraft(th) && th.Lost() != nil {
		return tStateLost.In(l)
	}
	if onlyDrafts(th) || onlyGHDraft(th) {
		return tStateDraft.In(l)
	}
	if th.Talk != nil {
		// A local thread of one's own change: one of four, never the turn (design-local.md 6.1).
		switch th.Talk.State {
		case "resolved":
			return tStateResolved.In(l)
		case "awaiting_agent":
			return tTalkAwaiting.In(l)
		case "plan_waiting":
			return tTalkPlan.In(l)
		}
		return tTalkOpen.In(l)
	}
	if th.Sent {
		return tStateSent.In(l) // (sending resolved it, not a person)
	}
	switch th.State {
	case "open":
		return tStateOpen.In(l)
	case "addressed":
		return tStateAddressed.In(l)
	case "resolved":
		return tStateResolved.In(l)
	}
	return th.State
}

// isOutdated reports whether a line thread has no place on the head.
func isOutdated(th readmodel.Thread) bool {
	return th.Anchor != nil && (th.Anchor.Outdated || th.Anchor.Current == nil)
}

// threadState is a thread's state in words, marked when it is outdated.
func threadState(l i18n.Lang, th readmodel.Thread) string {
	if isOutdated(th) {
		return tStateOutdated.F(l, stateWord(l, th))
	}
	return stateWord(l, th)
}

// fixLine is a fix commit in words.
func fixLine(l i18n.Lang, fc readmodel.FixCommit) string {
	s := shortOID(fc.OID)
	if fc.Subject != "" {
		s += " " + oneLine(fc.Subject)
	}
	if fc.Lost {
		return tFixLineLost.F(l, s)
	}
	return tFixLine.F(l, s)
}

// threadMark is the mark of a thread in a list.
func threadMark(th readmodel.Thread) string {
	switch {
	case onlyGHDraft(th) && th.Lost() != nil:
		return "!"
	case onlyDrafts(th) || onlyGHDraft(th):
		return "✎"
	case th.State == "resolved":
		return "✓"
	}
	return gl().New
}

func onlyDrafts(th readmodel.Thread) bool {
	for _, c := range th.Comments {
		if !c.Draft {
			return false
		}
	}
	return len(th.Comments) > 0
}

func hasDraft(th readmodel.Thread) bool {
	for _, c := range th.Comments {
		if c.Draft {
			return true
		}
	}
	return false
}

// where is a thread's place in words: "map.go:42", "map.go:40-42", "map.go:7 (LEFT)" (the
// old side is told, #42), "本文 3 行目" (aboutWhere), "全体".
func where(l i18n.Lang, th readmodel.Thread) string {
	if th.About != nil {
		return aboutWhere(l, th.About)
	}
	a := th.Anchor
	if a == nil {
		return tWhereWhole.In(l)
	}
	p, start, line := oneLine(a.Path), a.StartLine, a.Line
	if a.Current != nil {
		p, start, line = oneLine(a.Current.Path), a.Current.StartLine, a.Current.Line
	}
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		p = p[i+1:]
	}
	side := ""
	if a.Side == "LEFT" {
		side = " (LEFT)"
	}
	if start != line {
		return p + ":" + itoa(start) + "-" + itoa(line) + side
	}
	return p + ":" + itoa(line) + side
}

// firstLine is the first line of a thread's first comment.
func firstLine(th readmodel.Thread) string {
	var body termsafe.Text
	switch {
	case len(th.Comments) > 0:
		body = th.Comments[0].Body
	case !th.IsGitHub() && ghDraft(th) != nil:
		// A local thread made by a line draft of the review of another person's pull
		// request has no comment: its draft is what it says (#81).
		body = ghDraft(th).Body
	case lineSent(th) != nil:
		body = lineSent(th).Body
	case th.Talk != nil && th.Talk.First != nil:
		// A thread made by a say (design-local.md 6.1): the user's first say.
		body = th.Talk.First.Body
	}
	s, _, _ := strings.Cut(body.String(), "\n")
	return s
}

// ghDraft is th's draft to GitHub not sent yet: a reply draft (or, on a local thread of
// another person's pull request, its line comment of the review), stacked on the pending
// review and not submitted, or gone with it. nil: none, or sent.
func ghDraft(th readmodel.Thread) *readmodel.ReplyDraft {
	if r := th.Draft(); r != nil {
		return r
	}
	if r := th.Stacked(); r != nil {
		return r
	}
	return th.Lost()
}

// lineSent is the line comment that was sent from th, a line draft's thread shown until
// GitHub's copy of it is here (Thread.Sent; nil: another thread).
func lineSent(th readmodel.Thread) *readmodel.ReplyDraft {
	if !th.Sent {
		return nil
	}
	return th.ReplyDraft
}

// onlyGHDraft reports whether th is a local thread with no comment and only its draft to
// GitHub (a line draft of the review of another person's pull request).
func onlyGHDraft(th readmodel.Thread) bool {
	return len(th.Comments) == 0 && !th.IsGitHub() && ghDraft(th) != nil
}

// ghDraftHead is the heading of th's draft to GitHub, marked as not sent, with who wrote
// it (from the store's column, never from the body); "" when there is none (#81).
func ghDraftHead(l i18n.Lang, th readmodel.Thread) string {
	what := tDraftReply.In(l)
	if !th.IsGitHub() {
		what = tDraftLine.In(l)
	}
	if r := th.Draft(); r != nil {
		mark := gl().New + " " + tWhoYou.In(l)
		if r.AuthorKind == "agent" {
			mark = gl().Agent + " " + oneLine(r.WrittenBy)
		}
		if r.Proposal != "" && r.Version > 0 {
			mark += " v" + itoa(r.Version) // the proposal's version (design-thread.md 3 章)
		}
		if restoredDraft(r) {
			mark += tSep.In(l) + tWdRestored.In(l)
		}
		if r.Picked {
			return "✎ " + mark + " " + gl().Rule + " " + tDraftUnsentPicked.F(l, what)
		}
		return "✎ " + mark + " " + gl().Rule + " " + tDraftUnsent.F(l, what)
	}
	// The words that matter first: the right of the row (id and state) may cut the rest.
	if th.Stacked() != nil {
		return "✎ " + tDraftStacked.F(l, what)
	}
	if th.Lost() != nil {
		return "! " + tDraftGone.F(l, what)
	}
	return ""
}

// statusLetter is a file's status as one letter.
func statusLetter(s string) string {
	switch s {
	case "added":
		return "A"
	case "deleted":
		return "D"
	case "modified":
		return "M"
	case "renamed":
		return "R"
	case "copied":
		return "C"
	case "type_changed":
		return "T"
	}
	return "?"
}

// frame is framed with the crumb before the header.
func (m *Model) frame(header string, body []string, keys string) string {
	if c := m.opt.Crumb; c != "" {
		// The crumb takes the room of the spaces between the heading's two sides.
		cw := cellWidth(c) + 1
		if i := strings.Index(header, strings.Repeat(" ", cw+1)); i >= 0 {
			header = header[:i] + header[i+cw:]
		}
		header = c + " " + header
	}
	return m.framed(header, body, keys)
}

// framed lays out a screen: the header, a rule, the body cut to fit, a rule, the status
// or the question, and the keys.
func (m *Model) framed(header string, body []string, keys string) string {
	w, h := max(m.width, 20), max(m.height, 6)
	var top []string
	top = append(top, redrawn(cut(header, w), stHeader, stHeader), rule("", w))
	if b := m.topBand(); b != "" {
		top = append(top, stBanner.Render(fit(" "+b, w)))
	}
	var bottom []string
	bottom = append(bottom, rule("", w))
	hint, hintSt, lw := m.rightHint(w)
	hw := cellWidth(hint)
	var left string
	asked := m.questionLines()
	switch {
	case m.remote.ask != "":
		left = stWarn.Render(cut(" "+m.remote.ask, lw))
	case len(asked) > 0:
		// The answers (y/N) end the question: the last line, beside the mark.
		last := len(asked) - 1
		for _, l := range asked[:last] {
			bottom = append(bottom, stWarn.Render(l))
		}
		left = stWarn.Render(asked[last])
	case m.mo.slash:
		left = stWarn.Render(cut(" "+m.typedLine(lw-1), lw))
	case m.motionLine() != "":
		left = stWarn.Render(cut(" "+m.motionLine(), lw))
	case m.status != "" && m.isErr:
		left = stErr.Render(cut(" "+m.status, lw))
	case m.searchLine(lw-1) != "":
		says := ""
		if m.status != "" {
			says = cut(tSep.In(m.lang)+m.status, lw*2/3) // (a long word gives way to it)
		}
		left = stWarn.Render(cut(" "+m.searchLine(lw-1-cellWidth(says)), lw))
		left += cut(says, lw-cellWidth(left))
	case m.status != "":
		left = cut(" "+m.status, lw)
		if line, ok := m.nudge.drawn(m.status, m.isErr, lw-1); ok {
			left = " " + line // (its end, what the user can do, is kept)
		}
	}
	if hw > 0 {
		left += strings.Repeat(" ", max(w-cellWidth(left)-hw, 1)) + hintSt.Render(hint)
	}
	bottom = append(bottom, left)
	bottom = append(bottom, m.keyLines(keys)...)
	room := max(h-len(top)-len(bottom), 0)
	if len(body) > room {
		body = body[:room]
	}
	out := top
	for _, l := range body {
		out = append(out, cut(l, w))
	}
	for i := len(body); i < room; i++ {
		out = append(out, "")
	}
	out = append(out, bottom...)
	if len(out) > h {
		out = out[:h]
	}
	return strings.Join(out, "\n")
}

// rightHint is the right side of the status's line, its style and how wide the left side is.
// It says where H and L go (design.md 3.1), apart from a question; a place given through the
// socket puts its mark there instead (tui-open design-tui.md 6 章).
func (m *Model) rightHint(w int) (hint string, st lipgloss.Style, left int) {
	st = stDim
	if m.confirm == nil {
		hint = m.navHint(w)
	}
	if mk := m.remote.mark; mk != "" {
		hint, st = markFit(mk, w), stWarn
	}
	hw := cellWidth(hint)
	if hw == 0 || hw+2 > w {
		return "", st, w
	}
	return hint, st, w - hw - 1
}

// questionLines is the question asked as frame shows it (none: nil): one line, or as many as
// it takes, for its end says how to answer. A screen too low for them all keeps the end.
func (m *Model) questionLines() []string {
	if m.confirm == nil || m.remote.ask != "" {
		return nil
	}
	text := m.confirm.text
	if m.confirmNote != "" {
		text = m.confirmNote + "  " + text
	}
	text = oneLine(text)
	_, _, lw := m.rightHint(max(m.width, 20))
	most := max(m.height, 6) - m.topLines() - 3 // (the rule, the keys and one line of the body)
	if cellWidth(text) < lw || most < 2 {
		return []string{cut(" "+text, lw)}
	}
	lines := wrap(text, " ", lw)
	if n := len(lines); n > most {
		end := lines[n-1]
		lines = append(lines[:most-1:most-1], end)
		lines[most-2] = cut(lines[most-2], lw-1) + gl().Ellipsis
	}
	return lines
}

// topLines is how many lines frame puts above the body.
func (m *Model) topLines() int {
	if m.topBand() != "" {
		return 3
	}
	return 2
}

// keyLines is the keys' one line (fitKeys, openspec key-hints): at most six items, "?
// all keys" last where ? opens the key list.
func (m *Model) keyLines(keys string) []string {
	return []string{" " + keyStyled(fitKeys(keys, max(m.width, 20), m.helpReachable(), m.lang))}
}

// helpReachable reports whether ? opens the key list now (key, tui.go): no dialog, entry
// or picker is open and the screen on top is not taking the keys (K7).
func (m *Model) helpReachable() bool { return !m.stopped(stopsHelp) }

// frameRoom is how many body lines frame has room for with keys.
func (m *Model) frameRoom(keys string) int {
	status := max(len(m.questionLines()), 1)
	return max(max(m.height, 6)-m.topLines()-1-status-len(m.keyLines(keys)), 1)
}

// room is how many lines a screen's lines have with keys: those inside the panel the body
// is put in (#209, renderView). The screens that are not in one (the diff, the comments'
// list, a thread, a response) take frameRoom.
func (m *Model) room(keys string) int {
	return panelRoom(max(m.width, 20), m.frameRoom(keys))
}

func (m *Model) render() string {
	if m.wk != nil {
		header, body, keys, st, bad := m.wk.view(max(m.width, 20), m.frameRoom)
		status, isErr, confirm := m.status, m.isErr, m.confirm
		m.status, m.isErr, m.confirm = st, bad, nil
		defer func() { m.status, m.isErr, m.confirm = status, isErr, confirm }()
		return m.frame(header, body, keys)
	}
	if m.help {
		return m.renderHelp()
	}
	if m.input != nil {
		return m.renderInput()
	}
	if m.gh.pick != nil {
		return m.renderPick()
	}
	if m.others != nil {
		return m.renderOthers()
	}
	return m.renderView(m.top())
}

// helpLines are the keys of a screen (design.md 3.8); ask is A's ("A 相談 (claude)").
func helpLines(m *Model, v view, ask string) []string {
	// R7: the keys that work anywhere, the vim motions, then the screen's keys and marks.
	anywhere := append(texts(m.lang, tHelpAnywhere, tHelpHistory), tHelpInput.F(m.lang,
		m.keyOrDash(settings.InputSave), m.keyOrDash(settings.InputEditor), m.keyOrDash(settings.InputPreview)))
	vim := texts(m.lang, tHelpVimMove, tHelpVimJump, tHelpVimDiff)
	screen := v.help(m)
	if _, ok := v.(agentView); ok {
		screen = append(screen, tHelpAsk.F(m.lang, ask))
	}
	switch v.(type) {
	case *tabsView, *overviewView, *diffView, *threadView, *responseView, *bodyView, *artifactsView, *artifactView:
		screen = append(screen, tHelpSend.In(m.lang))
	}
	switch v.(type) {
	case *overviewView: // (its own lines tell of @)
		screen = append(screen, tHelpWaits.In(m.lang))
	case *tabsView, *commentsTab, *openspecTab, *agentTab, *diffView, *threadView, *responseView, *bodyView,
		*artifactsView, *artifactView, *previewView, *filesView:
		screen = append(screen, tHelpAt.In(m.lang), tHelpWaits.In(m.lang))
	case *listView:
		screen = append(screen, tHelpWaits.In(m.lang))
	}
	if m.nudgeKeyHere() {
		screen = append(screen, tHelpNudge.In(m.lang))
	}
	return helpSections(m.lang, anywhere, vim, screen)
}
