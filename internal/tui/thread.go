package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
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
	return nil
}

// Thread list.

// threadsView is the open change's thread list (a view, view.go). cur is the thread
// under the cursor.
type threadsView struct {
	cur int
}

func (*threadsView) title(m *Model) string {
	if m.ov == nil {
		return "スレッド"
	}
	return oneLine(m.ov.Head) + " → " + oneLine(m.ov.Base) + "  スレッド (" + itoa(len(m.ov.Threads)) + ")"
}

func (*threadsView) keys(*Model) string {
	return "j/k 動く  enter 開く  C 全体のコメント  q 戻る"
}

func (*threadsView) help(*Model) []string {
	return []string{" スレッド   j/k 動く  enter 開く"}
}

func (tv *threadsView) lines(m *Model, w, room int) []string {
	if m.ov == nil {
		return []string{" 読み込み中…"}
	}
	ths := m.ov.Threads
	off := scrollTo(0, tv.cur, room, len(ths))
	var body []string
	if len(ths) == 0 {
		body = append(body, " スレッドはありません (差分の行で c、全体には C でコメントできます)")
	}
	for i := off; i < len(ths) && i < off+room; i++ {
		th := ths[i]
		state := threadState(th)
		if g := th.GitHub; g != nil && g.Theirs && g.Awaiting && !g.Resolved && !g.Gone {
			// Someone answered the viewer's thread, as the overview tells it (#42).
			state = "返事あり ・ " + state
		}
		line := spread("  "+threadMark(th)+" "+short(th.ID)+"  "+fit(where(th), 24)+" "+firstLine(th), state, w-1)
		if i == tv.cur {
			line = cursorLine(line, w-1)
		}
		body = append(body, line)
	}
	return body
}

func (tv *threadsView) key(m *Model, s string) tea.Cmd {
	n := 0
	if m.ov != nil {
		n = len(m.ov.Threads)
	}
	switch s {
	case "q", "esc":
		m.pop()
	case "j", "down":
		tv.cur = min(tv.cur+1, max(n-1, 0))
	case "k", "up":
		tv.cur = max(tv.cur-1, 0)
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b":
		tv.cur = pageMove(tv.cur, n, m.room(tv.keys(m)), s)
	case "home":
		tv.cur = 0
	case "G":
		tv.cur = max(n-1, 0)
	case "C":
		return m.openWholeComment()
	case "enter":
		if tv.cur < n {
			return m.openThread(m.ov.Threads[tv.cur].ID)
		}
	}
	return nil
}

// Thread.

// threadView is a local thread's screen (a view, an mdView, an underView and an agentView, view.go):
// the thread and the scroll.
type threadView struct {
	thread string
	off    int
}

func (*threadView) asksAgent() {}

func (*threadView) showsMD(*Model) bool { return true }

func (tv *threadView) keys(m *Model) string { return m.threadKeys(m.findThread(tv.thread)) }

func (*threadView) help(*Model) []string {
	return []string{" スレッド   r 返信  e 下書きを直す  D 下書きを消す  x 解決 / 開き直す  F 修正コミットの差分  m 整形 / 生  j/k スクロール"}
}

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
		return []string{" このスレッドはもうありません"}
	}
	return scrolled(m.threadLines(*th, w), &tv.off, room)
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
	if th == nil {
		return "q 戻る"
	}
	s := "r 返信"
	if hasDraft(*th) {
		s += "  e 下書きを直す  D 下書きを消す"
	}
	switch {
	case onlyDrafts(*th):
	case th.State == "resolved":
		s += "  x 開き直す"
	default:
		s += "  x 解決"
	}
	if len(th.FixCommits) > 0 {
		s += "  F 修正コミットの差分"
	}
	return s + "  m 整形 / 生  j/k スクロール  " + m.askKey() + "  q 戻る"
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
					mark = "▌ "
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

// threadLines are the thread screen's body: the code, then every comment with its
// writer's mark from the author column on a line of its own and the body indented below
// it (spec: 書き手の印は記録から描く).
func (m *Model) threadLines(th readmodel.Thread, w int) []string {
	var out []string
	if code := m.codeLines(th, w); len(code) > 0 {
		out = append(out, code...)
		out = append(out, rule("", w))
	}
	for _, c := range th.Comments {
		out = append(out, " "+cut(commentHead(c), w-2))
		out = append(out, mdLines(m, c.Body, "   ", w-1, rawMD[*threadView](m))...)
	}
	// The draft to GitHub (a line draft of the review of another person's pull request,
	// written by the agent or the user): shown as not sent (#81). S sends it.
	if head := ghDraftHead(th); head != "" {
		r := ghDraft(th)
		out = append(out, " "+cut(head, w-2))
		if parts := review.HiddenParts(r.Body.String()); len(parts) > 0 {
			out = append(out, stWarn.Render(cut("   "+hiddenPartsWarn(parts), w-1)))
		}
		out = append(out, mdLines(m, r.Body, "   ", w-1, rawMD[*threadView](m))...)
		if th.Draft() != nil {
			out = append(out, stDim.Render(cut("   (S のレビューの確認の画面で、送るに入れて送ります)", w-1)))
		}
	}
	for _, fc := range th.FixCommits {
		out = append(out, cut(" "+fixLine(fc)+" ("+fc.Source+")", w-1))
	}
	return out
}

func (m *Model) threadHeader(th readmodel.Thread) string {
	s := short(th.ID) + "  "
	if a := th.Anchor; a != nil {
		s += oneLine(a.Path) + ":" + itoa(a.StartLine)
		if a.Line != a.StartLine {
			s += "-" + itoa(a.Line)
		}
		s += " (" + a.Side + ")  元: " + shortOID(a.CommitOID)
		switch {
		case a.Outdated || a.Current == nil:
			s += "  今: outdated"
		default:
			s += "  今: "
			if m.ov != nil {
				s += shortOID(m.ov.HeadOID) + " の "
			}
			if a.Current.Path != a.Path {
				s += oneLine(a.Current.Path) + " "
			}
			s += itoa(a.Current.Line) + " 行"
		}
	} else {
		s += "全体のコメント"
	}
	return spread(s, threadState(th), max(m.width, 20)-1)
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
		tv.off = max(tv.off+pageStep(m.room(tv.keys(m)), s), 0)
		return nil
	case "home":
		tv.off = 0
		return nil
	case "G", "end":
		tv.off = 1 << 30
		return nil
	case "m":
		toggleRaw[*threadView](m)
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
		return m.openInput(inputState{kind: inReply, thread: id, title: "返信 (" + short(id) + ")"})
	case "e":
		d := myDraft(*th)
		if d == nil {
			m.setStatus("直せる下書きがありません")
			return nil
		}
		return m.openInput(inputState{kind: inEdit, comment: d.ID, title: "下書きを直す (" + short(id) + ")", initial: d.Body.String()})
	case "D":
		d := myDraft(*th)
		if d == nil {
			m.setStatus("消せる下書きがありません")
			return nil
		}
		cm := d.ID
		m.ask("下書きを消します。よろしいですか (y/N)", func() tea.Cmd {
			var gone bool
			return m.write("下書きを消しました", func(ctx context.Context) error {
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
			m.setStatus("下書きだけのスレッドは、渡してから解決できます")
			return nil
		}
		if th.State == "resolved" {
			return m.write("開き直しました", func(ctx context.Context) error {
				_, err := m.opt.Review.Reopen(ctx, me, id)
				return err
			}, nil)
		}
		return m.write("解決にしました", func(ctx context.Context) error {
			_, err := m.opt.Review.Resolve(ctx, me, id)
			return err
		}, nil)
	}
	return nil
}
