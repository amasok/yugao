package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// findThread is the open change's thread id (nil when it is gone).
func (m *Model) findThread(id string) *readmodel.Thread {
	if m.ov == nil {
		return nil
	}
	for i := range m.ov.Threads {
		if m.ov.Threads[i].ID == id {
			return &m.ov.Threads[i]
		}
	}
	return nil
}

// openThread opens a thread: a GitHub thread's response screen, or a local thread's screen.
func (m *Model) openThread(id string) tea.Cmd {
	if th := m.findThread(id); th != nil && th.IsGitHub() {
		return m.openResponse(id)
	}
	m.pushView(&threadView{thread: id})
	return m.markSeen(id)
}

// The list of the threads is the comments' tab of the review screen (comments.go,
// tasks.md 4.4).

// Thread.

// threadView is a local thread's screen (a view, an mdView, an underView and an agentView, view.go):
// the thread and the scroll.
type threadView struct {
	thread string
	off    int
	// sel is the comment selected (n/p), spans where each comment's lines were last drawn.
	sel   int
	spans [][2]int
}

func (*threadView) asksAgent() {}

func (*threadView) showsMD(*Model) bool { return true }

func (tv *threadView) keys(m *Model) string { return m.threadKeys(m.findThread(tv.thread)) }

func (*threadView) help(m *Model) []string { return helpOf(m, tThreadHelp) }

func (tv *threadView) title(m *Model) string {
	th := m.findThread(tv.thread)
	if th == nil {
		return short(tv.thread)
	}
	return m.threadHeader(*th)
}

func (tv *threadView) lines(m *Model, w, room int) []string {
	th := m.findThread(tv.thread)
	if th == nil {
		return []string{tThreadGone.In(m.lang)}
	}
	tv.sel = max(min(tv.sel, commentCount(*th)-1), 0)
	out, spans := m.threadBody(*th, w, tv.sel)
	tv.spans = spans
	return scrolled(out, &tv.off, room)
}

// stepComment selects the next (d 1) or previous (d -1) comment and scrolls to its top.
func (tv *threadView) stepComment(m *Model, d int) {
	i := tv.sel + d
	if i < 0 || i >= len(tv.spans) {
		m.setStatus(tComNoNext.In(m.lang))
		return
	}
	tv.sel, tv.off = i, tv.spans[i][0]
}

// under are the thread's last lines, shown above the input of r or e.
func (tv *threadView) under(m *Model, w, room int) []string {
	th := m.findThread(tv.thread)
	if th == nil {
		return nil
	}
	out := m.threadLines(*th, w)
	if len(out) > room {
		out = out[len(out)-room:]
	}
	return out
}

func (m *Model) threadKeys(th *readmodel.Thread) string {
	l := m.lang
	if th == nil {
		return "" // (gone: q goes back, in ?)
	}
	// design-screens.md 1.7: a thread of drafts only takes neither r nor x.
	if onlyDrafts(*th) {
		return hintJoin(l, tThKeyEditDraft, tThKeyDelDraft, tKeyRaw)
	}
	items := []i18n.Text{tThKeyReply}
	if hasDraft(*th) {
		items = append(items, tThKeyEditDraft, tThKeyDelDraft)
	}
	if th.State == "resolved" {
		items = append(items, tThKeyReopen)
	} else {
		items = append(items, tThKeyResolve)
	}
	if len(th.FixCommits) > 0 {
		items = append(items, tKeyFixCommits)
	}
	// Five keys and "? all keys" fill the line (design.md 2 章): m waits in ?.
	if len(items) < hintMax-1 {
		items = append(items, tKeyRaw)
	}
	return hintJoin(l, items...)
}

// codeLines are the lines of the diff a thread points at, with two lines before them.
func (m *Model) codeLines(th readmodel.Thread, w int) []string {
	a := th.Anchor
	if a == nil || a.Current == nil || m.diff == nil {
		return nil
	}
	path := threadPath(th)
	var out []string
	for _, f := range m.diff.Files {
		if f.Path != path {
			continue
		}
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				n := l.New
				if a.Side == "LEFT" {
					if l.Kind == "add" {
						continue
					}
					n = l.Old
				} else if l.Kind == "del" {
					continue
				}
				if n < a.Current.StartLine-2 || n > a.Current.Line {
					continue
				}
				mark := "  "
				if n >= a.Current.StartLine {
					mark = gl().Bar + " "
				}
				sign := " "
				switch l.Kind {
				case "add":
					sign = "+"
				case "del":
					sign = "-"
				}
				text := cut(mark+fmtNum(n)+" "+sign+" "+expandTabs(l.Text), w-1)
				switch l.Kind {
				case "add":
					text = stAdd.Render(text)
				case "del":
					text = stDel.Render(text)
				}
				out = append(out, " "+text)
			}
		}
	}
	return out
}

func fmtNum(n int) string {
	s := itoa(n)
	for len(s) < 5 {
		s = " " + s
	}
	return s
}

// threadLines are the thread screen's body: the code, then every comment whole in a frame
// headed by its writer's mark from the author column (spec: 書き手の印は記録から描く) and
// its time, none selected.
func (m *Model) threadLines(th readmodel.Thread, w int) []string {
	out, _ := m.threadBody(th, w, -1)
	return out
}

// threadBody is threadLines with the sel-th comment framed as selected (-1: none), and
// where each comment's lines are (#204: every comment whole, in a frame).
func (m *Model) threadBody(th readmodel.Thread, w, sel int) (out []string, spans [][2]int) {
	if code := m.codeLines(th, w); len(code) > 0 {
		out = append(out, code...)
		out = append(out, rule("", w))
	}
	boxes, spans := m.boxLines(th, w-2, sel)
	for i := range spans {
		spans[i][0] += len(out)
		spans[i][1] += len(out)
	}
	for _, l := range boxes {
		out = append(out, " "+l)
	}
	for _, fc := range th.FixCommits {
		out = append(out, cut(" "+fixLine(m.lang, fc)+" ("+fc.Source+")", w-1))
	}
	return out, spans
}

func (m *Model) threadHeader(th readmodel.Thread) string {
	s := short(th.ID) + "  "
	if a := th.Anchor; a != nil {
		s += oneLine(a.Path) + ":" + itoa(a.StartLine)
		if a.Line != a.StartLine {
			s += "-" + itoa(a.Line)
		}
		s += " (" + a.Side + ")  " + tThFrom.F(m.lang, shortOID(a.CommitOID))
		switch {
		case a.Outdated || a.Current == nil:
			s += "  " + tThNowOutdated.In(m.lang)
		default:
			at := ""
			if m.ov != nil {
				at = shortOID(m.ov.HeadOID)
			}
			p := ""
			if a.Current.Path != a.Path {
				p = oneLine(a.Current.Path) + " "
			}
			if at != "" {
				s += "  " + tThNowAt.F(m.lang, at, p, a.Current.Line)
			} else {
				s += "  " + tThNow.F(m.lang, p, a.Current.Line)
			}
		}
	} else {
		s += tThWhole.In(m.lang)
	}
	return spread(s, threadState(m.lang, th), max(m.width, 20)-1)
}

// myDraft is the user's last draft in th.
func myDraft(th readmodel.Thread) *readmodel.Comment {
	for i := len(th.Comments) - 1; i >= 0; i-- {
		if th.Comments[i].Draft {
			return &th.Comments[i]
		}
	}
	return nil
}

func (tv *threadView) key(m *Model, s string) tea.Cmd {
	th := m.findThread(tv.thread)
	switch s {
	case "q", "esc":
		m.pop()
		return nil
	case "j", "down":
		tv.off++
		return nil
	case "k", "up":
		tv.off = max(tv.off-1, 0)
		return nil
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b":
		tv.off = max(tv.off+pageStep(m.frameRoom(tv.keys(m)), s), 0)
		return nil
	case "home":
		tv.off = 0
		return nil
	case "G", "end":
		tv.off = 1 << 30
		return nil
	case "n":
		tv.stepComment(m, 1)
		return nil
	case "p":
		tv.stepComment(m, -1)
		return nil
	case "m":
		toggleRaw(m)
		return nil
	}
	if th == nil {
		return nil
	}
	id := th.ID
	switch s {
	case "A":
		return m.askThread(id)
	case "F":
		return m.showFixes(id, true)
	case "r":
		return m.openInput(inputState{kind: inReply, thread: id, title: tThReplyTitle.F(m.lang, short(id))})
	case "e":
		d := myDraft(*th)
		if d == nil {
			m.setStatus(tThNoDraftEdit.In(m.lang))
			return nil
		}
		return m.openInput(inputState{kind: inEdit, comment: d.ID, title: tThEditTitle.F(m.lang, short(id)), initial: d.Body.String()})
	case "D":
		d := myDraft(*th)
		if d == nil {
			m.setStatus(tThNoDraftDelete.In(m.lang))
			return nil
		}
		cm := d.ID
		m.ask(tThAskDelete.In(m.lang), func() tea.Cmd {
			var gone bool
			return m.write(tThDeleted.In(m.lang), func(ctx context.Context) error {
				var err error
				gone, err = m.opt.Review.DeleteDraft(ctx, me, cm)
				return err
			}, func(m *Model) {
				if t, ok := m.top().(*threadView); gone && ok && t.thread == id {
					m.pop()
				}
			})
		})
	case "x":
		if onlyDrafts(*th) {
			m.setStatus(tComNoDraftHere.In(m.lang))
			return nil
		}
		if th.State == "resolved" {
			return m.write(tThReopened.In(m.lang), func(ctx context.Context) error {
				_, err := m.opt.Review.Reopen(ctx, me, id)
				return err
			}, nil)
		}
		return m.write(tThResolved.In(m.lang), func(ctx context.Context) error {
			_, err := m.opt.Review.Resolve(ctx, me, id)
			return err
		}, nil)
	}
	return nil
}
