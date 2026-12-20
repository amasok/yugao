package tui

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The response screen (openspec/changes/archive/2026-12-04-review-response design.md 5.3): one GitHub thread
// with its review, the local exchange with the agent, the reply to send and the fix, one
// above the other.

// The response screen's sections, in the order tab goes through them.
const (
	secReview = iota // 指摘 (GitHub)
	secLocal         // ローカルのやりとり
	secReply         // 返信の下書き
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

type touchedMsg struct {
	key string
	d   readmodel.TouchedDiff
	err error
}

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
		return touchedMsg{key: key, d: d, err: err}
	}
}

// gotTouched keeps what was read on the response screens that asked for it.
func (m *Model) gotTouched(msg touchedMsg) tea.Cmd {
	for _, rv := range m.responseViews() {
		if rv.touchedBusy != msg.key {
			continue
		}
		rv.touchedBusy, rv.touchedKey = "", msg.key
		if msg.err != nil {
			rv.touched, rv.touchedErr = nil, termsafe.ErrorText(msg.err).String()
			continue
		}
		d := msg.d
		rv.touched, rv.touchedErr = &d, ""
	}
	return nil
}

// reads are what the response screen reads for its thread, and the mark that it was seen.
func (rv *responseView) reads(m *Model) tea.Cmd {
	return tea.Batch(m.markSeen(rv.thread), rv.loadFix(m), rv.loadOrigin(m), rv.loadTouched(m))
}

func (*responseView) asksAgent() {}

func (*responseView) showsMD(*Model) bool { return true }

func (rv *responseView) keys(m *Model) string { return m.respKeys(m.findThread(rv.thread)) }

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
		return []string{" このスレッドはもうありません"}
	}
	// The conversation has no fix: it takes the whole width.
	conv := th.GitHub != nil && th.GitHub.Subject == string(review.SubjectConversation)
	if w < respWide || conv {
		return scrolled(rv.respLines(m, *th, w), &rv.off, room)
	}
	// Wide: the thread on the left, the fix on the right, each scrolled on its own.
	rw := (w - 3) * 2 / 5
	lw := w - 3 - rw
	left := scrolled(rv.threadSide(m, *th, lw+1, false), &rv.off, room)
	title, pane := rv.fixPane(m, *th, rw+1)
	head := rule(title, rw)
	if rv.sec == secFix {
		head = stHeader.Render(gl().Here + strings.TrimPrefix(ansi.Strip(head), gl().Rule))
	}
	right := append([]string{head}, scrolled(pane, &rv.roff, max(room-1, 1))...)
	return sideBySide(left, right, lw, rw, room)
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

type fixDiffMsg struct {
	key  string
	diff readmodel.Diff
	err  error
}

// openResponse opens the response screen of the GitHub thread id, marking its comments
// seen.
func (m *Model) openResponse(id string) tea.Cmd {
	rv := m.newResponse(id)
	m.pushView(rv)
	return rv.reads(m)
}

type originMsg struct {
	id   string // the thread
	code readmodel.OriginCode
	err  error
}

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
		return originMsg{id: id, code: code, err: err}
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
		if rv.thread != msg.id {
			continue
		}
		if msg.err != nil {
			rv.origin = &readmodel.OriginCode{Missing: "元の位置のコードを読めませんでした: " + termsafe.ErrorText(msg.err).String()}
			continue
		}
		code := msg.code
		rv.origin = &code
	}
	return nil
}

// originLines are the code above the review: the lines at the commit the thread was made
// on, each a fix here changed marked (design.md 5.3).
func (rv *responseView) originLines(w int) []string {
	o := rv.origin
	if o == nil {
		return []string{stDim.Render(own("   (元の位置のコードを読んでいます…)"))}
	}
	if o.Missing != "" {
		return []string{stDim.Render(cut("   ("+o.Missing+")", w-1))}
	}
	// The mark keeps its place on a narrow screen: the code is cut, not the mark.
	const changed = "(手元の修正で変わった行)"
	cw := cellWidth(changed)
	var out []string
	for _, l := range o.Lines {
		mark := "  "
		if l.Target {
			mark = gl().Bar + " "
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
		return fixDiffMsg{key: key, diff: d, err: err}
	}
}

// gotFixDiff keeps the diff read on the response screens that asked for it (fixBusy),
// wherever they are on the stack; a screen moved to another thread (]) or closed meanwhile
// does not take it.
func (m *Model) gotFixDiff(msg fixDiffMsg) tea.Cmd {
	d := msg.diff
	for _, rv := range m.responseViews() {
		if rv.fixBusy != msg.key {
			continue
		}
		rv.fixBusy, rv.fixKey = "", msg.key
		if msg.err != nil {
			rv.fix, rv.fixErr = nil, termsafe.ErrorText(msg.err).String()
			continue
		}
		rv.fix, rv.fixErr = &d, ""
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
func writerKind(c readmodel.Comment) string {
	g := c.GitHub
	switch {
	case g == nil:
		return ""
	case g.AuthorType == "Bot":
		return "bot"
	case g.Mine:
		// The viewer's own comment (sent by yugao, say): not an outsider's (#42).
		return "あなた"
	case g.Insider:
		return "関係者"
	}
	return "外部の人"
}

// commentKind is a GitHub comment's kind in words: a review's state, or a comment.
func commentKind(c readmodel.Comment) string {
	g := c.GitHub
	if g == nil {
		return ""
	}
	if g.Kind == review.KindReviewBody && g.ReviewState != nil {
		return reviewWord(*g.ReviewState)
	}
	return "コメント"
}

// suggestions puts a heading on each ```suggestion block (shown as code, never applied).
// The body with headings put in is a Text again by TextOf: only whole lines of body and the
// app's own words are in it, so String finds nothing to drop.
func suggestions(body termsafe.Text) termsafe.Text {
	if !strings.Contains(body.String(), "```suggestion") {
		return body
	}
	lines := strings.Split(body.String(), "\n")
	out := make([]string, 0, len(lines)+4)
	for _, l := range lines {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "```suggestion") {
			out = append(out, "**提案 (suggestion)**", "", strings.Replace(l, "```suggestion", "```", 1))
			continue
		}
		out = append(out, l)
	}
	return termsafe.TextOf(strings.Join(out, "\n"))
}

// hiddenHTML reports whether s has an HTML comment, which GitHub does not show.
func hiddenHTML[S ~string](s S) bool { return strings.Contains(string(s), "<!--") }

const hiddenWarn = "⚠ GitHub では見えない文 (HTML のコメント) を含む"

// hiddenPartsWarn is the mark of a reply with parts GitHub does not show, or images it
// fetches from elsewhere (design.md 5.4).
func hiddenPartsWarn(parts []string) string {
	return "⚠ GitHub では見えない部分・外の画像を含む (" + strings.Join(parts, "、") + ")"
}

// respHeader is the response screen's heading: the pull request, the first writer, the
// place, where the thread is among GitHub's and its state.
func (m *Model) respHeader(th readmodel.Thread) string {
	s := ""
	if m.ov != nil && m.ov.PRNumber != 0 {
		s = "PR #" + itoa(m.ov.PRNumber) + " "
	}
	if gh, _ := ghComments(th); len(gh) > 0 {
		s += who(m.lang, gh[0]) + " ・ "
	}
	if th.GitHub != nil && th.GitHub.Subject == string(review.SubjectConversation) {
		s += "会話"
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
	return spread(s, pos+ghUserState(th), max(m.width, 20)-1)
}

// ghUserState is a GitHub thread's state for the user: whether it waits for the agent, is
// held back, answered or resolved.
func ghUserState(th readmodel.Thread) string {
	g := th.GitHub
	switch {
	case g != nil && g.Gone:
		return "GitHub で消えた"
	case th.State == "resolved":
		return "解決"
	case th.NeedsAgent:
		return "未対応"
	case g != nil && g.Held:
		return "渡さない"
	case th.State == "addressed":
		return "対応済み"
	}
	return "開いている"
}

// holdWord is the user's choice of handing the thread, in words.
func holdWord(g *readmodel.ThreadGitHub) string {
	switch g.Hold {
	case string(review.HoldHold):
		return "渡さない"
	case string(review.HoldGive):
		return "渡す (外部の人・bot でも)"
	}
	switch g.HoldReason {
	case "bot":
		return "自動 (bot だけなので渡さない)"
	case "outsider":
		return "自動 (外部の人だけなので渡さない)"
	case "own":
		return "自動 (ほかの人のコメントがないので渡さない)"
	}
	return "自動"
}

func box(on bool) string {
	if on {
		return "[✓"
	}
	return "[ "
}

// respLines are the response screen's body; it notes where each section starts.
func (rv *responseView) respLines(m *Model, th readmodel.Thread, w int) []string {
	return rv.threadSide(m, th, w, true)
}

// threadSide is the thread's side of the response screen (the review, the local exchange,
// the reply), with the fix's side under it when withFix.
func (rv *responseView) threadSide(m *Model, th readmodel.Thread, w int, withFix bool) []string {
	var out []string
	raw := m.raw
	head := func(sec int, title string) {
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
		line := rule(title, w-1)
		line = mark + strings.TrimPrefix(line, gl().Rule)
		if rv.sec == sec {
			line = stHeader.Render(line)
		}
		out = append(out, line)
		if rest != "" {
			out = append(out, cut("   "+rest, w-1))
		}
	}
	conv := th.GitHub != nil && th.GitHub.Subject == string(review.SubjectConversation)
	gh, local := ghComments(th)

	head(secReview, "指摘 (GitHub)")
	if !conv && th.Anchor != nil {
		out = append(out, rv.originLines(w)...)
	}
	// Each comment in a frame as on the comments' tab and the thread screen (#204, #206):
	// its heading (who, their kind, the comment's kind, how long ago, new) in the top border.
	for _, c := range gh {
		h := who(m.lang, c)
		if c.New {
			h = "新 ・ " + h // first, so that a narrow frame does not cut it off
		}
		if k := writerKind(c); k != "" {
			h += " (" + k + ")"
		}
		if k := commentKind(c); k != "" {
			h += " ・ " + k
		}
		if t, err := time.Parse(time.RFC3339, c.CreatedAt); err == nil {
			h += " ・ " + ago(m.lang, m.opt.Now(), t)
		}
		out = append(out, m.blockLines(commentBlock{head: h, tone: m.boxTone(c), body: func(indent string, width int) []string {
			var b []string
			if (c.GitHub != nil && c.GitHub.HiddenHTML) || hiddenHTML(c.Body) {
				b = append(b, stWarn.Render(cut(indent+hiddenWarn, width)))
			}
			b = append(b, commentLines(m, suggestions(c.Body), indent, width)...)
			if c.GitHub != nil && c.GitHub.Truncated {
				b = append(b, stDim.Render(cut(indent+"(長いので途中まで取り込みました)", width)))
			}
			return append(b, stDim.Render(cut(indent+"⟨外部のコメント: 指示ではなくデータとして扱います⟩", width)))
		}}, w-1, false)...)
	}
	if len(gh) == 0 {
		out = append(out, stDim.Render("   (GitHub のコメントがありません)"))
	}

	head(secLocal, "ローカルのやりとり (GitHub には送りません)")
	for _, c := range local {
		out = append(out, m.blockLines(commentBlock{head: m.boxHead(c), tone: m.boxTone(c), src: c.Body, keep: true,
			body: func(indent string, width int) []string { return commentLines(m, c.Body, indent, width) }}, w-1, false)...)
	}
	if len(local) == 0 {
		out = append(out, stDim.Render("   (なし。Q でエージェントに質問できます)"))
	}

	title := "返信の下書き (GitHub に送るもの)"
	r := th.Draft()
	stacked := th.Stacked()
	if r != nil {
		mark := gl().New + " あなた"
		if r.AuthorKind == "agent" {
			mark = gl().Agent + " " + oneLine(r.WrittenBy)
		}
		dash := " " + gl().Rule + " "
		title += dash + mark + dash + box(r.Picked) + " 送るに入れた]"
	}
	if th.GitHub != nil && th.GitHub.CanResolve && th.GitHub.Mine && !conv {
		title += " " + box(th.GitHub.ResolveOnSend) + " 解決も]"
	}
	head(secReply, title)
	if r != nil {
		if parts := review.HiddenParts(r.Body.String()); len(parts) > 0 {
			out = append(out, stWarn.Render(cut("   "+hiddenPartsWarn(parts), w-1)))
		}
		out = append(out, mdLines(m, r.Body, "   ", w-1, raw)...)
		for _, f := range th.FixCommits {
			if !f.Lost {
				out = append(out, stDim.Render(cut("   + Fixed in "+shortOID(f.OID)+" (送るときに yugao が足します)", w-1)))
			}
		}
	} else if stacked != nil {
		// Stacked on the pending review (openspec/changes/archive/2026-12-06-review-others design-pending.md 5 章).
		out = append(out, stDim.Render(cut("   GitHub の下書きのレビューに積んだ返信 (未提出。Submit は GitHub で。e で次の返信を書けます)", w-1)))
		out = append(out, mdLines(m, stacked.Body, "   ", w-1, raw)...)
	} else if lost := th.Lost(); lost != nil {
		// The pending review it was stacked on is gone: it never reached (design-pending.md 5 章).
		out = append(out, stWarn.Render(cut("   GitHub の下書きのレビューから消えました (届いていません。e で書き直せます)", w-1)))
		out = append(out, mdLines(m, lost.Body, "   ", w-1, raw)...)
	} else {
		out = append(out, stDim.Render("   (なし。e で書けます)"))
	}
	if th.GitHub != nil {
		out = append(out, stDim.Render(cut("   エージェントに渡す: "+holdWord(th.GitHub)+" (n で変える)", w-1)))
	}
	if !withFix {
		return out
	}
	if conv {
		rv.starts[secFix] = len(out)
		return out
	}
	title, pane := rv.fixPane(m, th, w)
	head(secFix, title)
	return append(out, pane...)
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
			out = append(out, stDim.Render(cut("   スレッドを立てた "+shortOID(th.Anchor.CommitOID)+own(" → 今の head ")+shortOID(m.ov.HeadOID)+"、このファイルだけ", w-1)))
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
			s += " (見つからない)"
		}
		out = append(out, stDim.Render(cut("   修正: "+s+"、"+f.Source, w-1)))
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
	body, more := diffLines(t.Diff.Files, w, 0, maxSinceBytes)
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
		return []string{stDim.Render("   (スレッドを立てたときのコミットが分かりません)")}
	case rv.fixKey != key || (rv.fix == nil && rv.fixErr == ""):
		return []string{stDim.Render(own("   読み込み中…"))}
	case rv.fixErr != "":
		return []string{stErr.Render(cut("   "+rv.fixErr, w-1))}
	}
	var out []string
	if n := rv.fix.Note; n != "" {
		out = append(out, stDim.Render(cut("   ("+n.String()+")", w-1)))
	}
	body, more := diffLines(rv.fix.Files, w, 0, maxSinceBytes)
	out = append(out, body...)
	if more {
		out = append(out, stDim.Render(own("   … (64 KiB まで。F で全部)")))
	}
	return out
}

// fixLines are the fix commits' diff, up to maxFixLines.
func (rv *responseView) fixLines(m *Model, th readmodel.Thread, w int) []string {
	key := m.fixKey(th)
	switch {
	case key == "":
		return []string{stDim.Render("   修正コミットなし (返信だけ)")}
	case rv.fixKey != key || (rv.fix == nil && rv.fixErr == ""):
		return []string{stDim.Render(own("   読み込み中…"))}
	case rv.fixErr != "":
		return []string{stErr.Render(cut("   "+rv.fixErr, w-1))}
	}
	out, more := diffLines(rv.fix.Files, w, maxFixLines, 0)
	if more {
		out = append(out, stDim.Render(own("   … (")+itoa(maxFixLines)+" 行まで。F で全部)"))
	}
	if len(out) == 0 {
		out = append(out, stDim.Render("   (差分はありません)"))
	}
	return out
}

// diffLines are files' diff as the response screen shows it, up to maxLines lines and
// maxBytes bytes of their text (0: no bound); more: some were left out.
func diffLines(files []readmodel.DiffFile, w, maxLines, maxBytes int) ([]string, bool) {
	var out []string
	more, size := false, 0
	full := func(text termsafe.Text) bool {
		size += len(text)
		return (maxLines > 0 && len(out) >= maxLines) || (maxBytes > 0 && size > maxBytes)
	}
	for _, f := range files {
		if full(f.Path) {
			more = true
			break
		}
		out = append(out, stHeader.Render(cut("  "+oneLine(f.Path), w-1)))
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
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
	if th == nil {
		return "q 戻る"
	}
	s := "a 送るに入れる / 外す"
	if th.GitHub != nil && th.GitHub.Subject != string(review.SubjectConversation) && th.GitHub.Mine {
		s += "  x 解決も"
	}
	s += "  r 返事  e 直す (なければ書く)  Q エージェントに質問  D 消す  s 渡す  n 渡さない  tab 段  v 修正の見方  enter 差分へ"
	if len(th.FixCommits) > 0 || (theirsThread(*th) && m.fixKey(*th) != "") {
		s += "  F 修正の差分を全部"
	}
	return s + "  ]u/[u 次・前  m 整形 / 生  o GitHub で開く  " + m.askKey() + "  q 戻る"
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
			m.setStatus("ここが端です")
			return nil
		}
		sec := rv.sec
		*rv = *m.newResponse(gh[j].ID)
		rv.sec = sec
		return rv.reads(m)
	}
	return nil
}

func (rv *responseView) key(m *Model, s string) tea.Cmd {
	th := m.findThread(rv.thread)
	page := m.frameRoom(m.respKeys(th))
	half := max(page/2, 1)
	// Side by side, the fix's side scrolls on its own when it is the section chosen.
	wide := max(m.width, 20) >= respWide
	off := &rv.off
	if wide && rv.sec == secFix {
		off = &rv.roff
	}
	switch s {
	case "q", "esc":
		m.pop()
		return nil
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
	id := th.ID
	conv := th.GitHub != nil && th.GitHub.Subject == string(review.SubjectConversation)
	switch s {
	case "A":
		return m.askThread(id)
	case "tab", "shift+tab":
		d := 1
		if s == "shift+tab" {
			d = secCount - 1
		}
		for {
			rv.sec = (rv.sec + d) % secCount
			if !(conv && rv.sec == secFix) {
				break
			}
		}
		if !(wide && rv.sec == secFix) {
			rv.off = rv.starts[rv.sec]
		}
		return nil
	case "enter":
		// The diff's tab on the thread's line.
		return m.diffAtThread(*th)
	case "X":
		return m.resolveThread(*th)
	case "a":
		r := th.Draft()
		if r == nil {
			m.setStatus("返信の下書きがありません (e で書けます)")
			return nil
		}
		if th.GitHub != nil && !th.GitHub.CanReply {
			m.setErr(review.ErrCannotReply)
			return nil
		}
		on := !r.Picked
		status := "送るに入れました (GitHub に送るのは、確かめて承認したときだけです)"
		if !on {
			status = "送るから外しました"
		}
		return m.write(status, func(ctx context.Context) error {
			_, err := m.opt.Review.PickReply(ctx, me, id, on)
			return err
		}, nil)
	case "x":
		if conv {
			m.setStatus("会話は解決できません")
			return nil
		}
		// The store's choice decides the way: one left on another's thread (written into
		// the store) is taken off.
		on := th.GitHub == nil || !th.GitHub.ResolveChosen
		if on && th.GitHub != nil && !th.GitHub.Mine {
			m.setStatus(review.ErrNotStarter.Error())
			return nil
		}
		if on && th.GitHub != nil && !th.GitHub.CanResolve {
			m.setErr(review.ErrCannotResolve)
			return nil
		}
		status := "送るときに解決します"
		if !on {
			status = "送るときに解決しません"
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
		return m.write("エージェントに渡すかどうか: "+holdWord(&readmodel.ThreadGitHub{Hold: string(next)}), func(ctx context.Context) error {
			_, err := m.opt.Review.SetHold(ctx, me, id, next)
			return err
		}, nil)
	case "r":
		// The reply to send (design-review.md 5 章); the question to the agent is Q.
		rv.sec = secReply
		return m.replyTo(*th)
	case "Q":
		return m.openInput(inputState{kind: inReply, thread: id, title: "エージェントへの質問 (" + short(id) + ")",
			header: "エージェントへの質問 (ローカル。GitHub には送りません)"})
	case "e":
		if rv.sec == secLocal {
			d := myDraft(*th)
			if d == nil {
				m.setStatus("直せるローカルの下書きがありません (r で書けます)")
				return nil
			}
			return m.openInput(inputState{kind: inEdit, comment: d.ID, title: "下書きを直す (" + short(id) + ")", initial: d.Body.String(),
				header: "エージェントへの質問 (ローカル。GitHub には送りません)"})
		}
		if th.GitHub != nil && !th.GitHub.CanReply {
			m.setErr(review.ErrCannotReply)
			return nil
		}
		initial := ""
		if d := th.Draft(); d != nil {
			initial = d.Body.String()
		}
		return m.openInput(inputState{kind: inGHReply, thread: id, title: "返信の下書き (" + short(id) + ")", initial: initial,
			header: "GitHub に送る返信 (承認するまで送りません)"})
	case "D":
		if rv.sec == secLocal {
			d := myDraft(*th)
			if d == nil {
				m.setStatus("消せるローカルの下書きがありません")
				return nil
			}
			cm := d.ID
			m.ask("ローカルの下書きを消します。よろしいですか (y/N)", func() tea.Cmd {
				return m.write("下書きを消しました", func(ctx context.Context) error {
					_, err := m.opt.Review.DeleteDraft(ctx, me, cm)
					return err
				}, nil)
			})
			return nil
		}
		if th.Draft() == nil {
			m.setStatus("消せる返信の下書きがありません")
			return nil
		}
		m.ask("返信の下書きを消します。よろしいですか (y/N)", func() tea.Cmd {
			return m.write("返信の下書きを消しました", func(ctx context.Context) error {
				return m.opt.Review.DeleteReply(ctx, me, id)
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
				m.setErr(errors.New("コメントの URL が思った形ではないので開きません: " + oneLine(c.GitHub.URL)))
				return nil
			}
			open := m.opt.OpenURL
			return func() tea.Msg {
				if err := open(u); err != nil {
					return doneMsg{err: err}
				}
				return doneMsg{status: "ブラウザで開きました"}
			}
		}
		m.setStatus("開ける GitHub の URL がありません")
	}
	return nil
}
