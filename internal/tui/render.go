package tui

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
)

// Styles. The text they wrap is terminal-safe already; they only add colors.
var (
	stHeader = lipgloss.NewStyle().Bold(true)
	stDim    = lipgloss.NewStyle().Faint(true)
	stAdd    = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	stDel    = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	stHunk   = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	stThread = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	stCursor = lipgloss.NewStyle().Reverse(true)
	stSelect = lipgloss.NewStyle().Background(lipgloss.Color("8"))
	// stSendMark is the ground of the comments the screen to send had selected (R6-2).
	stSendMark = lipgloss.NewStyle().Background(lipgloss.Color("4"))
	stWarn     = lipgloss.NewStyle().Foreground(lipgloss.Color("3")).Bold(true)
	stErr      = lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true)
	stBanner   = lipgloss.NewStyle().Foreground(lipgloss.Color("0")).Background(lipgloss.Color("3")).Bold(true)
)

func itoa(n int) string { return strconv.Itoa(n) }

// oneLine is s with its line breaks and tabs as spaces (textfit.OneLine): a title or a
// name from GitHub with a newline would make a line of its own on the screen, and a tab is
// wider than ansi.StringWidth counts.
//
// The helpers that draw a piece of text (oneLine, fit, cut, spread, expandTabs, wrap) take
// a termsafe.Text as it is (#155): what comes from outside reaches the screen as a Text of
// readmodel, never passed through termsafe here again; the app's own words are strings.
func oneLine[S ~string](s S) string { return textfit.OneLine(string(s)) }

// shown is s as it is drawn: a termsafe.Text as it is (it went through termsafe in
// readmodel, #155), any other string (typed, an agent's answer, a value of a readmodel type
// not made a Text yet) through termsafe.String.
func shown[S ~string](s S) string {
	if t, ok := any(s).(termsafe.Text); ok {
		return t.String()
	}
	return termsafe.String(string(s))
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
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	if pad := w - ansi.StringWidth(s); pad > 0 {
		s += strings.Repeat(" ", pad)
	}
	return s
}

// cursorLine is line as the cursor's row of w cells: its first cell replaced by ▶, in the
// cursor's style. The line's own styles are taken off first: cutting the first byte of a
// styled line would leave the rest of its escape sequence ("[2m") as text.
func cursorLine(line string, w int) string {
	plain := ansi.Strip(line)
	_, size := utf8.DecodeRuneInString(plain)
	return stCursor.Render(fit("▶"+plain[size:], w))
}

// cut is s cut to w cells (not padded), on one line (oneLine).
func cut[S ~string](t S, w int) string {
	if w <= 0 {
		return ""
	}
	s := oneLine(t)
	if ansi.StringWidth(s) > w {
		return ansi.Truncate(s, w, "…")
	}
	return s
}

// spread is l and r on one line of w cells, r flush right.
func spread[L, R ~string](l L, r R, w int) string {
	left, right := oneLine(l), oneLine(r)
	lw, rw := ansi.StringWidth(left), ansi.StringWidth(right)
	if lw+rw+1 > w {
		return cut(left+" "+right, w)
	}
	return left + strings.Repeat(" ", w-lw-rw) + right
}

// rule is a line across w cells, with a title when given.
func rule(title string, w int) string {
	if title == "" {
		return stDim.Render(strings.Repeat("─", max(w, 0)))
	}
	head := "─ " + title + " "
	return stDim.Render(head + strings.Repeat("─", max(w-ansi.StringWidth(head), 0)))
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
	inner := max(w-ansi.StringWidth(indent), 10)
	for _, line := range strings.Split(string(text), "\n") {
		line = expandTabs(line)
		wrapped := ansi.Hardwrap(ansi.Wrap(line, inner, ""), inner, true)
		for _, l := range strings.Split(wrapped, "\n") {
			out = append(out, indent+l)
		}
	}
	return out
}

// ago is how long ago t was, in words.
func ago(now, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "たった今"
	case d < time.Hour:
		return itoa(int(d/time.Minute)) + " 分前"
	case d < 24*time.Hour:
		return itoa(int(d/time.Hour)) + " 時間前"
	case d < 48*time.Hour:
		return "昨日"
	}
	return itoa(int(d/(24*time.Hour))) + " 日前"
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
func who(c readmodel.Comment) string {
	if c.Draft {
		return "✎ あなた (下書き)"
	}
	switch c.AuthorKind {
	case "user":
		return "● あなた"
	case "agent":
		return "◆ " + oneLine(c.Author)
	case "github":
		return "○ " + oneLine(c.Author)
	}
	return "? " + oneLine(c.Author)
}

// whoMade is who started a change.
func whoMade(it readmodel.BoardItem) string {
	switch it.CreatedByKind {
	case "user":
		return "● あなたが始めた"
	case "agent":
		return "◆ " + oneLine(it.CreatedBy) + " が始めた"
	}
	return "? " + oneLine(it.CreatedBy) + " が始めた"
}

// commentHead is a comment's heading: who, the round and the time.
func commentHead(c readmodel.Comment) string {
	s := who(c)
	if c.Round != nil {
		s += " ・ ラウンド " + itoa(*c.Round)
	}
	if t, err := time.Parse(time.RFC3339, c.CreatedAt); err == nil {
		s += " ・ " + t.Local().Format("01/02 15:04")
	}
	return s
}

// stateWord is a thread's state in words.
func stateWord(th readmodel.Thread) string {
	if onlyGHDraft(th) && th.Lost() != nil {
		return "(届いていません)"
	}
	if onlyDrafts(th) || onlyGHDraft(th) {
		return "(下書き)"
	}
	switch th.State {
	case "open":
		return "未対応"
	case "addressed":
		return "対応済み"
	case "resolved":
		return "解決"
	}
	return th.State
}

// isOutdated reports whether a line thread has no place on the head.
func isOutdated(th readmodel.Thread) bool {
	return th.Anchor != nil && (th.Anchor.Outdated || th.Anchor.Current == nil)
}

// threadState is a thread's state in words, marked when it is outdated.
func threadState(th readmodel.Thread) string {
	if isOutdated(th) {
		return "outdated ・ " + stateWord(th)
	}
	return stateWord(th)
}

// fixLine is a fix commit in words.
func fixLine(fc readmodel.FixCommit) string {
	s := "修正コミット: " + shortOID(fc.OID)
	if fc.Subject != "" {
		s += " " + oneLine(fc.Subject)
	}
	if fc.Lost {
		s += " (見つからない)"
	}
	return s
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
	return "●"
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
// old side is told, #42), "全体".
func where(th readmodel.Thread) string {
	a := th.Anchor
	if a == nil {
		return "全体"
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

// onlyGHDraft reports whether th is a local thread with no comment and only its draft to
// GitHub (a line draft of the review of another person's pull request).
func onlyGHDraft(th readmodel.Thread) bool {
	return len(th.Comments) == 0 && !th.IsGitHub() && ghDraft(th) != nil
}

// ghDraftHead is the heading of th's draft to GitHub, marked as not sent, with who wrote
// it (from the store's column, never from the body); "" when there is none (#81).
func ghDraftHead(th readmodel.Thread) string {
	what := "返信の下書き"
	if !th.IsGitHub() {
		what = "行のコメントの下書き"
	}
	if r := th.Draft(); r != nil {
		mark := "● あなた"
		if r.AuthorKind == "agent" {
			mark = "◆ " + oneLine(r.WrittenBy)
		}
		s := "✎ " + mark + " ─ " + what + " (未送信)"
		if r.Picked {
			s += " ・ 送るに入れた"
		}
		return s
	}
	// The words that matter first: the right of the row (id and state) may cut the rest.
	if th.Stacked() != nil {
		return "✎ " + what + " (未提出。GitHub の下書きのレビューに積んだ)"
	}
	if th.Lost() != nil {
		return "! " + what + " (届いていません。GitHub の下書きのレビューから消えました)"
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

// frame lays out a screen: the header, a rule, the body cut to fit, a rule, the status
// or the question, and the keys.
func (m *Model) frame(header string, body []string, keys string) string {
	w, h := max(m.width, 20), max(m.height, 6)
	if c := m.opt.Crumb; c != "" {
		// The crumb takes the room of the spaces between the heading's two sides.
		cw := ansi.StringWidth(c) + 1
		if i := strings.Index(header, strings.Repeat(" ", cw+1)); i >= 0 {
			header = header[:i] + header[i+cw:]
		}
		header = c + " " + header
	}
	var top []string
	top = append(top, stHeader.Render(cut(header, w)), rule("", w))
	if m.banner != "" {
		top = append(top, stBanner.Render(fit(" "+m.banner, w)))
	}
	var bottom []string
	bottom = append(bottom, rule("", w))
	// The right side says where H and L go (design.md 3.1), apart from a question.
	hint := ""
	if m.confirm == nil {
		hint = m.navHint(w)
	}
	hw := ansi.StringWidth(hint)
	if hw > 0 && hw+2 > w {
		hint, hw = "", 0
	}
	lw := w
	if hw > 0 {
		lw = w - hw - 1
	}
	var left string
	switch {
	case m.confirm != nil:
		left = stWarn.Render(cut(" "+m.confirm.text, w))
	case m.motionLine() != "":
		left = stWarn.Render(cut(" "+m.motionLine(), lw))
	case m.status != "" && m.isErr:
		left = stErr.Render(cut(" "+m.status, lw))
	case m.status != "":
		left = cut(" "+m.status, lw)
	}
	if hw > 0 {
		left += strings.Repeat(" ", max(w-ansi.StringWidth(left)-hw, 1)) + stDim.Render(hint)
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

// topLines is how many lines frame puts above the body.
func (m *Model) topLines() int {
	if m.banner != "" {
		return 3
	}
	return 2
}

// keyLines are the keys wrapped to the width, as many as leave the body a line on a
// small terminal.
func (m *Model) keyLines(keys string) []string {
	h := max(m.height, 6)
	lines := wrap(keys, " ", max(m.width, 20))
	if n := max(h-m.topLines()-3, 1); len(lines) > n {
		lines = lines[:n]
	}
	return lines
}

// room is how many body lines frame has room for with keys.
func (m *Model) room(keys string) int {
	return max(max(m.height, 6)-m.topLines()-2-len(m.keyLines(keys)), 1)
}

// scrollTo is the first line to show of n lines so that line cur shows in room lines,
// starting from off.
func scrollTo(off, cur, room, n int) int {
	if cur < off {
		off = cur
	}
	if cur >= off+room {
		off = cur - room + 1
	}
	return max(min(off, n-room), 0)
}

func (m *Model) render() string {
	if m.wk != nil {
		header, body, keys, st, bad := m.wk.view()
		status, isErr, confirm := m.status, m.isErr, m.confirm
		m.status, m.isErr, m.confirm = st, bad, nil
		defer func() { m.status, m.isErr, m.confirm = status, isErr, confirm }()
		return m.frame(header, body, keys)
	}
	if m.help {
		return m.frame(tHelpTitle.In(m.lang), helpLines(m, m.top(), m.askKey()), tDashHelpBack.In(m.lang))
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
	anywhere := append(texts(m.lang, tHelpAnywhere, tHelpHistory), tHelpInput.In(m.lang))
	vim := texts(m.lang, tHelpVimMove, tHelpVimJump, tHelpVimDiff)
	screen := v.help(m)
	if _, ok := v.(agentView); ok {
		screen = append(screen, tHelpAsk.F(m.lang, ask))
	}
	return helpSections(m.lang, anywhere, vim, screen)
}
