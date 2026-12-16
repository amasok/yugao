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
	// inPREdit is the proposal of rewriting a published pull request's title and body (e on
	// the screen of a rewrite, edit.go): written as the user's, sent only once approved.
	inPREdit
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
	change  string   // inDescription, inPREdit: the change
	edit    editBase // inPREdit: what saving compares with
	header  string   // where it is written ("" for a comment)
	// under: the input is drawn under its line of the diff, this its head line (the name of
	// what is written, design-send.md 1.3); "" draws it at the bottom.
	under string
	memo  bool          // inLineDraft: a local memo of one's own pull request (not sent, decision 7)
	ask   app.AskTarget // inAsk: what is asked about (title says it)
	// fromAsk is the question whose answer the reply was opened with (d on the answer's screen; 0: none):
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

// describes reports whether the input is a title and a body (the first line, a blank line,
// the body).
func (in *inputState) describes() bool { return in.kind == inDescription || in.kind == inPREdit }

// canAsk reports whether ctrl+g asks the agent about what the input is written on.
func (in *inputState) canAsk() bool { return in.kind != inAsk && !in.describes() }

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
	m.dview.anchor = -1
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

// openLineDraft opens the textarea, under the line (or range) the cursor is on, for a line
// comment of a pull request (c, openspec/changes/tui-redesign design-send.md 1.2・1.3): on
// another person's a draft of the review, which GitHub gets only when the user approves it
// (S); on one's own a local memo, which this change cannot send (decision 7 A). A local
// thread with the draft is made when it is saved.
func (m *Model) openLineDraft() tea.Cmd {
	if m.ov == nil {
		return nil
	}
	theirs := isTheirs(m.ov.BoardItem)
	if !theirs && m.ov.State != "published" {
		return m.openLineComment()
	}
	if theirs && m.ov.State != "open" {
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
	m.dview.anchor = -1
	place := path + ":" + itoa(line)
	if start != line {
		place = path + ":" + itoa(start) + "-" + itoa(line)
	}
	head, header := tInputDraft.F(m.lang, tKindLine.In(m.lang), place), "GitHub に送る行のコメントの下書き (S で承認するまで送りません)"
	if !theirs {
		head, header = tInputMemo.F(m.lang, place), tInputMemoHead.In(m.lang)
	}
	return m.openInput(inputState{kind: inLineDraft, title: path + " の " + where + " (" + side + ")", under: head,
		header: header, memo: !theirs,
		target: app.CommentInput{Change: m.ov.ID, Path: path, Side: side, StartLine: start, Line: line, HeadOID: sd.HeadOID}})
}

// askFromInput asks the agent about what the input is written on (ctrl+g, design-send.md
// 1.3): its lines or its thread. The input is kept (Model.held) as written and comes back
// once the question and its answer's screen are closed.
func (m *Model) askFromInput() tea.Cmd {
	in := m.input
	if !in.canAsk() || m.ov == nil {
		return nil
	}
	if _, err := m.asker(); err != nil {
		m.setErr(err)
		return nil
	}
	target := app.AskTarget{Change: m.ov.ID}
	switch {
	case in.thread != "":
		target.Thread = in.thread
	case in.target.Path != "":
		r := &app.AskRange{Path: in.target.Path, Side: in.target.Side, Line: in.target.Line, HeadOID: in.target.HeadOID,
			Mode: app.RangeAll}
		if in.target.StartLine != in.target.Line {
			r.StartLine = in.target.StartLine
		}
		target.Range = r
	}
	held := in
	m.input = nil
	cmd := m.openAsk(target, in.title)
	if m.input == nil {
		m.input = held // it could not open: the input stays
		return nil
	}
	m.held = held
	m.setStatus(tInputAskKeep.In(m.lang))
	return cmd
}

// unhold puts back the input ctrl+g kept, once the question's input and its screen are
// closed.
func (m *Model) unhold() tea.Cmd {
	if m.held == nil || m.input != nil || viewOf[*askView](m) != nil {
		return nil
	}
	m.input, m.held = m.held, nil
	return m.input.ta.Focus()
}

func (m *Model) inputKeys() string {
	if m.input != nil && m.input.kind == inAsk {
		return "ctrl+s 送る  esc やめる   (コマンド: " + m.askerName() + ")"
	}
	if m.input != nil && m.input.preview {
		return "ctrl+p 入力に戻る  ctrl+s 下書きとして保存  esc やめる"
	}
	if m.input != nil && m.input.canAsk() && m.opt.Asker != nil {
		if m.opt.RunEditor != nil {
			return tInputKeysEd.In(m.lang)
		}
		return tInputKeys.In(m.lang)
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
	// The screen under the textarea stays: the diff, the preview or the thread being answered.
	var under, after []string
	room := max(m.height-in.ta.Height()-8, 1)
	if d := viewOf[*diffView](m); in.under != "" && d != nil && onTop[*diffView](m) {
		// Under the line it is written on (design-send.md 1.3): the diff's rows to the
		// cursor above, the rest below.
		under, after = d.underAt(m, w, room)
	} else if u, ok := m.top().(underView); ok {
		under = u.under(m, w, room)
	}
	head := rule(in.title, w)
	if in.under != "" {
		head = rule(in.under, w)
	}
	body := append(under, head)
	if in.preview {
		lines := mdLines(m, in.body(), "  ", w-1, false)
		if len(lines) > in.ta.Height() {
			lines = append(lines[:in.ta.Height()-1], "  …")
		}
		body = append(body, lines...)
	} else {
		body = append(body, splitLines(in.ta.View())...)
	}
	if len(after) > 0 {
		body = append(append(body, rule("", w)), after...)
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
	case "ctrl+g":
		return m.askFromInput()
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
	if in.kind == inPREdit {
		return m.savePREdit(body)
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
	kind, target, thread, comment, fromAsk, memo := in.kind, in.target, in.thread, in.comment, in.fromAsk, in.memo
	lang := m.lang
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
			status = tLineDraftSave.In(lang)
			if memo {
				status = tLineMemoSave.In(lang)
			}
		}
		done := doneMsg{status: status, err: err, after: func(m *Model) { m.input = nil }, saved: true}
		if kind == inGHReply {
			// Written from the screen to send: the screen is read again with the new body.
			done.then = func(m *Model) tea.Cmd {
				if v, ok := m.top().(draftView); ok {
					return v.drafted(m)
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
	if in.describes() {
		limit = maxDescriptionEditorBytes
	}
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)))
	if err != nil {
		m.setErr(err)
		return nil
	}
	if len(b) >= limit {
		// Too long: keep what was there, rather than a cut text that might then fit.
		if in.describes() {
			m.setErr(review.ErrDescription)
		} else {
			m.setErr(review.ValidateCommentBody(string(b)))
		}
		return in.ta.Focus()
	}
	in.setText(termsafe.String(string(b)))
	return in.ta.Focus()
}
