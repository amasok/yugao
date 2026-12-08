package tui

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

type inputKind int

const (
	inLine        inputKind = iota // a new thread on lines of the diff
	inWhole                        // a new thread on the whole change
	inReply                        // a reply to a thread
	inEdit                         // a draft's new body
	inDescription                  // the change's title and description (the confirmation screen's e)
	inGHReply                      // the reply to a GitHub thread, sent only once the user approves it
	// inLineDraft is a line comment of the review of another person's pull request, drafted
	// on lines of the diff (W, openspec/changes/archive/2026-12-06-review-others design-review.md 1 章): sent only
	// once the user approves the review.
	inLineDraft
	// inAsk is a question to the agent of [agent] (A, openspec/changes/archive/2026-12-06-ask-agent design.md
	// 6 章): ctrl+s asks it (agentask.go), nothing is saved.
	inAsk
)

// inputState is the comment being written: a textarea on the lower half of the screen
// (design.md 3.4).
type inputState struct {
	kind    inputKind
	title   string
	initial string
	comment string // inEdit: the draft
	thread  string // inReply: the thread
	target  app.CommentInput
	change  string        // inDescription: the change
	header  string        // where it is written ("" for a comment)
	ask     app.AskTarget // inAsk: what is asked about (title says it)
	// fromAsk is the question whose answer the reply was opened with (d on scrAsk; 0: none):
	// once saved, the answer's screen closes.
	fromAsk int
	ta      textarea.Model
	asking  bool // "書きかけを捨てますか" is shown
	quit    bool // asking before quitting the TUI
	saving  bool
	editing bool // the editor is open
	preview bool // the body is shown drawn (ctrl+p), not the textarea
	// raw is the text last put in the textarea and shown what the textarea made of it
	// (the textarea turns tabs into spaces): while it is unchanged, raw is the body, so
	// that tabs written in the editor or in a draft stay.
	raw, shown string
}

// setText puts s in the textarea.
func (in *inputState) setText(s string) {
	in.ta.SetValue(s)
	in.raw, in.shown = s, in.ta.Value()
}

// body is what is written.
func (in *inputState) body() string {
	if v := in.ta.Value(); v != in.shown {
		return v
	}
	return in.raw
}

// changed reports whether something was written since the input opened.
func (in *inputState) changed() bool { return in.body() != in.initial }

func (in *inputState) resize(w, h int) {
	in.ta.SetWidth(max(w-2, 10))
	in.ta.SetHeight(max(h/2-4, 3))
}

func (in *inputState) update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	in.ta, cmd = in.ta.Update(msg)
	return cmd
}

// openInput opens the textarea for in.
func (m *Model) openInput(in inputState) tea.Cmd {
	in.ta = textarea.New()
	in.ta.ShowLineNumbers = false
	in.ta.Prompt = "┃ "
	in.ta.MaxHeight = 0
	in.ta.MaxWidth = 0
	in.ta.CharLimit = 0
	in.setText(in.initial)
	in.resize(m.width, m.height)
	m.input = &in
	m.status = ""
	return in.ta.Focus()
}

// openLineComment opens the textarea for the line or range under the cursor.
func (m *Model) openLineComment() tea.Cmd {
	if m.ov == nil || m.ov.State != "open" {
		m.setStatus("この変更は開いていないので、コメントできません")
		return nil
	}
	sd := m.shown()
	if sd == nil || sd.HeadOID != m.ov.HeadOID || (m.inRange() && (m.diff == nil || m.diff.HeadOID != m.ov.HeadOID)) {
		m.setStatus("差分を読み直しています。少し待ってから、もう一度押してください")
		return nil
	}
	path, side, start, line, bad := m.lineTarget()
	if bad != "" {
		m.setStatus(bad)
		return nil
	}
	where := itoa(line) + " 行"
	if start != line {
		where = itoa(start) + "〜" + itoa(line) + " 行"
	}
	m.diffv.anchor = -1
	return m.openInput(inputState{kind: inLine, title: path + " の " + where + " (" + side + ") に付けます",
		// The use case refuses it if the head moves before it is saved.
		target: app.CommentInput{Change: m.ov.ID, Path: path, Side: side, StartLine: start, Line: line, HeadOID: sd.HeadOID}})
}

// openWholeComment opens the textarea for a comment on the whole change.
func (m *Model) openWholeComment() tea.Cmd {
	if m.ov == nil || m.ov.State != "open" {
		m.setStatus("この変更は開いていないので、コメントできません")
		return nil
	}
	return m.openInput(inputState{kind: inWhole, title: "全体のコメント", target: app.CommentInput{Change: m.ov.ID}})
}

// openLineDraft opens the textarea for a line comment of the review of another person's
// pull request on the line (or range) the cursor is on (W): a local thread with the draft is
// made when it is saved; GitHub gets it only when the user approves the review (S).
func (m *Model) openLineDraft() tea.Cmd {
	if m.ov == nil || !isTheirs(m.ov.BoardItem) {
		m.setStatus("GitHub に送る行の下書きは、ほかの人の PR で書きます (自分の変更は c)")
		return nil
	}
	if m.ov.State != "open" {
		m.setStatus("この変更は開いていないので、書けません")
		return nil
	}
	sd := m.shown()
	if sd == nil || sd.HeadOID != m.ov.HeadOID || (m.inRange() && (m.diff == nil || m.diff.HeadOID != m.ov.HeadOID)) {
		m.setStatus("差分を読み直しています。少し待ってから、もう一度押してください")
		return nil
	}
	if m.inRange() {
		m.setStatus("GitHub に送る行の下書きは、PR の全体の差分で書きます")
		return nil
	}
	path, side, start, line, bad := m.lineTarget()
	if bad != "" {
		m.setStatus(bad)
		return nil
	}
	where := itoa(line) + " 行"
	if start != line {
		where = itoa(start) + "〜" + itoa(line) + " 行"
	}
	m.diffv.anchor = -1
	return m.openInput(inputState{kind: inLineDraft, title: path + " の " + where + " (" + side + ")",
		header: "GitHub に送る行のコメントの下書き (S で承認するまで送りません)",
		target: app.CommentInput{Change: m.ov.ID, Path: path, Side: side, StartLine: start, Line: line, HeadOID: sd.HeadOID}})
}

func (m *Model) inputKeys() string {
	if m.input != nil && m.input.kind == inAsk {
		return "ctrl+s 送る  esc やめる   (コマンド: " + m.askerName() + ")"
	}
	if m.input != nil && m.input.preview {
		return "ctrl+p 入力に戻る  ctrl+s 下書きとして保存  esc やめる"
	}
	keys := "ctrl+s 下書きとして保存  ctrl+p 整形の確認  esc やめる"
	if m.opt.RunEditor != nil {
		keys = "ctrl+s 下書きとして保存  ctrl+e $EDITOR  ctrl+p 整形の確認  esc やめる"
	}
	return keys
}

func (m *Model) renderInput() string {
	in := m.input
	w := max(m.width, 20)
	// The screen under the textarea stays: the diff or the thread being answered.
	var under []string
	switch m.cur() {
	case scrDiff:
		if f := m.diffFile(); f != nil {
			d := &m.diffv
			d.build(m)
			room := max(m.height-in.ta.Height()-8, 1)
			off := scrollTo(d.off, d.cursor, room, len(d.rows))
			for i := off; i < len(d.rows) && i < off+room; i++ {
				under = append(under, renderRow(d.rows[i], i == d.cursor, false, w))
			}
		}
	case scrThread:
		if th := m.findThread(m.threadID); th != nil {
			under = m.threadLines(*th, w)
			if room := max(m.height-in.ta.Height()-8, 1); len(under) > room {
				under = under[len(under)-room:]
			}
		}
	case scrPreview:
		if p := m.prev; p != nil && p.doc != nil {
			under = m.previewBody(max(m.height-in.ta.Height()-8, 1))
		}
	case scrResponse:
		if th := m.findThread(m.resp.id); th != nil {
			under = m.respLines(*th, w)
			if room := max(m.height-in.ta.Height()-8, 1); len(under) > room {
				start := min(m.resp.starts[m.resp.sec], len(under)-room)
				under = under[start : start+room]
			}
		}
	}
	body := append(under, rule(in.title, w))
	if in.preview {
		lines := m.mdLines(in.body(), "  ", w-1, false)
		if len(lines) > in.ta.Height() {
			lines = append(lines[:in.ta.Height()-1], "  …")
		}
		body = append(body, lines...)
	} else {
		body = append(body, splitLines(in.ta.View())...)
	}
	header, where := "コメントを書く (Markdown のまま保存します)", "コメントを書く"
	switch {
	case in.header != "":
		header, where = in.header, in.header
	case in.kind != inDescription && m.ov != nil && m.ov.State == "published":
		header, where = "ローカルのやりとり (GitHub には送りません)", "ローカルのやりとり (GitHub には送りません)"
	}
	if in.preview {
		header = where + " ─ 整形の確認 (ctrl+p で入力に戻る)"
	}
	keys := m.inputKeys()
	switch {
	case in.asking && in.quit:
		keys = "書きかけを捨てて終わりますか (y/N)"
	case in.asking:
		keys = "書きかけを捨てますか (y/N)"
	}
	return m.frame(header, body, keys)
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

func (m *Model) inputKey(k tea.KeyPressMsg) tea.Cmd {
	in := m.input
	s := k.String()
	if in.editing || in.saving {
		return nil
	}
	if in.asking {
		in.asking = false
		if s == "y" || s == "Y" {
			m.input = nil
			if in.quit {
				return tea.Quit
			}
			m.setStatus("やめました")
		}
		in.quit = false
		return nil
	}
	switch s {
	case "esc", "ctrl+c":
		if !in.changed() {
			m.input = nil
			if s == "ctrl+c" {
				return tea.Quit
			}
			return nil
		}
		in.asking, in.quit = true, s == "ctrl+c"
		return nil
	case "ctrl+s":
		return m.save()
	case "ctrl+e":
		in.preview = false
		return m.openEditor()
	case "ctrl+p":
		in.preview = !in.preview
		return nil
	}
	if in.preview {
		return nil // the textarea is not on the screen: nothing is written blind
	}
	return in.update(k)
}

// save writes the input through the use case, as a draft of the user's.
func (m *Model) save() tea.Cmd {
	in := m.input
	body := in.body()
	if in.kind == inDescription {
		return m.saveDescription(body)
	}
	if in.kind == inAsk {
		cmd, ok := m.startAsk(in.ask, in.title, body)
		if ok {
			m.input = nil
		}
		return cmd
	}
	validate := review.ValidateCommentBody
	if in.kind == inGHReply || in.kind == inLineDraft {
		validate = review.ValidateReplyBody
	}
	if err := validate(body); err != nil {
		m.setErr(err)
		return nil
	}
	in.saving = true
	rv := m.opt.Review
	kind, target, thread, comment, fromAsk := in.kind, in.target, in.thread, in.comment, in.fromAsk
	target.Body = body
	return func() tea.Msg {
		ctx := m.ctx
		var err error
		status := "下書きを保存しました (s でエージェントに渡すまで、エージェントには見えません)"
		switch kind {
		case inLine, inWhole:
			_, err = rv.AddComment(ctx, me, target)
		case inReply:
			_, err = rv.Reply(ctx, me, thread, body)
		case inEdit:
			_, err = rv.EditDraft(ctx, me, comment, body)
			status = "下書きを直しました"
		case inGHReply:
			_, err = rv.DraftReply(ctx, me, thread, body)
			status = "返信の下書きを保存しました (GitHub に送るのは、確かめて承認したときだけです)"
		case inLineDraft:
			_, _, err = rv.DraftReplyAt(ctx, me, app.DraftAtInput{Change: target.Change, Path: target.Path, Side: target.Side,
				StartLine: target.StartLine, Line: target.Line, Body: body, HeadOID: target.HeadOID})
			status = "行の下書きを保存しました (GitHub に送るのは、S で確かめて承認したときだけです)"
		}
		done := doneMsg{status: status, err: err, after: func(m *Model) { m.input = nil }, saved: true}
		if kind == inGHReply {
			// Written from the screen to send: the screen is read again with the new body.
			done.then = func(m *Model) tea.Cmd {
				switch {
				case m.cur() == scrSend && m.snd != nil:
					return m.prepareRespond(m.snd.pv.Reapprove, "")
				case m.cur() == scrReviewSend && m.rsnd != nil:
					return m.prepareReview(m.rsnd.pv.Reapprove, "")
				}
				return nil
			}
		}
		if fromAsk != 0 {
			// Opened with an agent's answer (d): its screen closes, the thread shows.
			done.then = func(m *Model) tea.Cmd { return m.askDrafted(fromAsk, thread) }
		}
		return done
	}
}

// editorDoneMsg is the end of the editor: the file to read back.
type editorDoneMsg struct {
	dir  string
	path string
	err  error
}

// maxEditorBytes is how much of the editor's file is read back: one byte over the
// body's limit, so that a longer one is refused on saving and not cut quietly.
const maxEditorBytes = review.MaxCommentBytes + 1

// maxDescriptionEditorBytes is the same for the title (256 characters of up to 4 bytes),
// the blank line and the description.
const maxDescriptionEditorBytes = 4*review.MaxTitleRunes + 2 + review.MaxDescriptionBytes + 1

// openEditor writes the input to a file only the user can read, in a directory only the
// user can open, and opens it in $EDITOR.
func (m *Model) openEditor() tea.Cmd {
	in := m.input
	if m.opt.RunEditor == nil {
		m.setStatus("エディターが設定されていません")
		return nil
	}
	dir, err := os.MkdirTemp(m.opt.TempDir, "yugao-edit-")
	if err != nil {
		m.setErr(err)
		return nil
	}
	path := filepath.Join(dir, "comment.md")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err == nil {
		_, err = f.WriteString(in.body())
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		os.RemoveAll(dir)
		m.setErr(err)
		return nil
	}
	in.editing = true
	if m.opt.EditorRefused != "" {
		m.setStatus(m.opt.EditorRefused) // seen once the editor ($VISUAL, $EDITOR) is closed
	}
	return m.opt.RunEditor(path, func(err error) tea.Msg { return editorDoneMsg{dir: dir, path: path, err: err} })
}

// editorDone reads back what the editor wrote, through termsafe, and removes the file.
func (m *Model) editorDone(msg editorDoneMsg) tea.Cmd {
	defer os.RemoveAll(msg.dir)
	in := m.input
	if in == nil {
		return nil
	}
	in.editing = false
	if msg.err != nil {
		why := "エディターが失敗しました: " + msg.err.Error()
		if m.opt.EditorRefused != "" {
			// Both: the editor run was not [ui] editor, and why (issue #83).
			why = m.opt.EditorRefused + "。" + why
		}
		m.setErr(errors.New(why))
		return nil
	}
	f, err := os.Open(msg.path)
	if err != nil {
		m.setErr(err)
		return nil
	}
	defer f.Close()
	limit := maxEditorBytes
	if in.kind == inDescription {
		limit = maxDescriptionEditorBytes
	}
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)))
	if err != nil {
		m.setErr(err)
		return nil
	}
	if len(b) >= limit {
		// Too long: keep what was there, rather than a cut text that might then fit.
		if in.kind == inDescription {
			m.setErr(review.ErrDescription)
		} else {
			m.setErr(review.ValidateCommentBody(string(b)))
		}
		return in.ta.Focus()
	}
	in.setText(termsafe.String(string(b)))
	return in.ta.Focus()
}
