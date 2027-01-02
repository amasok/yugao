package tui

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/settings"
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
	// inSay is what the user says to the agent (i on the agent tab and the diff's side pane,
	// agent.go): kept in the conversation, never sent to GitHub.
	inSay
	// inAcceptEdit is an agent's proposal edited by the user (e on the agent tab): saving
	// accepts it, written as the user's.
	inAcceptEdit
	// inPREdit is the proposal of rewriting a published pull request's title and body (e on
	// the screen of a rewrite, edit.go): written as the user's, sent only once approved.
	inPREdit
	// inQuestion is a new question only thread on lines of another person's pull request (i
	// on the diff, openspec/changes/archive/2026-12-25-tui-ask-thread design.md 3 章): a talk with the agent
	// from its first word, never sent to GitHub.
	inQuestion
	// inArtifact is the body of the proposal of an artifact to put on one's own pull request
	// (c and e on the artifacts' list, artifacts.go): written as the user's, sent only once
	// approved.
	inArtifact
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
	change  string   // inDescription, inPREdit, inArtifact: the change
	artName string   // inArtifact: the proposal's name
	artSeen string   // inArtifact: the version of the proposal opened ("": a new one)
	edit    editBase // inPREdit: what saving compares with
	base    string   // inDescription: the branches it was opened on
	head    string
	header  string // where it is written ("" for a comment)
	// under: the input is drawn under its line of the diff, this its head line (the name of
	// what is written, design-send.md 1.3); "" draws it at the bottom.
	under   string
	memo    bool         // inLineDraft: a local memo of one's own pull request (not sent, decision 7)
	say     app.SayInput // inSay: the change and the line it is said on
	version int          // inAcceptEdit: the proposal's version read
	plan    bool         // inAcceptEdit: the proposal is the thread's plan
	// rewrite: inAcceptEdit of a rewrite of the title and body, as it was shown (#253).
	rewrite *review.RewriteSeen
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
func (in *inputState) describes() bool {
	return in.kind == inDescription || in.kind == inPREdit || in.rewrite != nil
}

// changed reports whether something was written since the input opened.
func (in *inputState) changed() bool { return in.body() != in.initial }

func (in *inputState) resize(w, h int) {
	in.ta.SetWidth(max(panelInner(max(w, 20)), 10)) // inside the input's panel (#209)
	in.ta.SetHeight(max(h/2-4, 3))
}

func (in *inputState) update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	in.ta, cmd = in.ta.Update(msg)
	return cmd
}

// openInput opens the textarea for in.
func (m *Model) openInput(in inputState) tea.Cmd {
	in.ta = newTextarea()
	in.setText(in.initial)
	in.resize(m.width, m.height)
	if d := m.dview; d != nil && d.sides != nil {
		// The diff is in one column while it is written: a range left begun (C does not take it)
		// ends here, not told of as of a diff that changed (diffState.build).
		d.anchor = -1
	}
	m.input = &in
	m.status = ""
	return in.ta.Focus()
}

// openLineComment opens the textarea for the line or range under the cursor.
func (m *Model) openLineComment() tea.Cmd {
	// One's own published pull request's new line too: a talk with the agent (design-local.md
	// 3 章, Q13).
	if m.ov == nil || !(m.ov.State == "open" || m.ov.State == "published" && !isTheirs(m.ov.BoardItem)) {
		m.setStatus(tPrevNotOpen.In(m.lang))
		return nil
	}
	sd := m.shown()
	if sd == nil || sd.HeadOID != m.ov.HeadOID || (m.inRange() && (m.diff == nil || m.diff.HeadOID != m.ov.HeadOID)) {
		m.setStatus(tPrevWait.In(m.lang))
		return nil
	}
	path, side, start, line, bad := m.lineTarget()
	if bad != "" {
		m.setStatus(bad)
		return nil
	}
	_, same := m.dview.inputNotes(m, side)
	m.dview.anchor = -1
	return m.openInput(inputState{kind: inLine, title: same(m.linePlace(path, side, start, line, true)),
		// The use case refuses it if the head moves before it is saved.
		target: app.CommentInput{Change: m.ov.ID, Path: path, Side: side, StartLine: start, Line: line, HeadOID: sd.HeadOID}})
}

// openBodyThread opens the textarea for a new thread on the title, or on lines start..line of
// the body (#253, body-threads design-screens.md 2 章), as they are read now: written on an
// older text, it is refused when it is saved and stays open.
func (m *Model) openBodyThread(part review.BodyPart, start, line int) tea.Cmd {
	if !m.canBodyThread() {
		m.setStatus(tPrevNotOpen.In(m.lang))
		return nil
	}
	title := tBodyPutTitle.In(m.lang)
	switch {
	case part == review.PartTitle:
		start, line = 0, 0
	case start != line:
		title = tBodyPutLines.F(m.lang, start, line)
	default:
		title = tBodyPutLine.F(m.lang, line)
	}
	return m.openInput(inputState{kind: inLine, title: title, under: title,
		target: app.CommentInput{Change: m.ov.ID, About: part, StartLine: start, Line: line, Base: m.ov.TextBase}})
}

// canBodyThread reports whether c may start a thread on the title and the body: on one's own
// change, open or published with its pull request not closed.
func (m *Model) canBodyThread() bool {
	return m.ov != nil && !isTheirs(m.ov.BoardItem) && m.localWritable()
}

// canWholeComment reports whether C (a comment on the whole change) may be written: an open
// change, or one's own published pull request not closed, where it is a talk with the agent
// as any local thread of one's own change (openspec/changes/archive/2026-12-22-review-layout design-local.md
// 2・3 章).
func (m *Model) canWholeComment() bool {
	if m.ov == nil {
		return false
	}
	return m.ov.State == "open" || (!isTheirs(m.ov.BoardItem) && m.localWritable())
}

// openWholeComment opens the textarea for a comment on the whole change.
func (m *Model) openWholeComment() tea.Cmd {
	if !m.canWholeComment() {
		m.setStatus(tPrevNotOpen.In(m.lang))
		return nil
	}
	return m.openInput(inputState{kind: inWhole, title: tThWhole.In(m.lang), target: app.CommentInput{Change: m.ov.ID}})
}

// linePlace is the title of an input on lines start..line of path on side: "a.go の 3 行
// (RIGHT) に付けます" (put: with "に付けます").
func (m *Model) linePlace(path, side string, start, line int, put bool) string {
	switch {
	case start != line && put:
		return tInputPutLines.F(m.lang, path, start, line, side)
	case start != line:
		return tInputAtLines.F(m.lang, path, start, line, side)
	case put:
		return tInputPutLine.F(m.lang, path, line, side)
	}
	return tInputAtLine.F(m.lang, path, line, side)
}

// openLineDraft opens the textarea, under the line (or range) the cursor is on, for a line
// comment of a pull request (c, openspec/changes/archive/2026-12-17-tui-redesign design-send.md 1.2・1.3): on
// another person's a draft of the review, which GitHub gets only when the user approves it
// (S); on one's own a local memo, which this change cannot send (decision 7 A). A local
// thread with the draft is made when it is saved.
func (m *Model) openLineDraft() tea.Cmd {
	if m.ov == nil {
		return nil
	}
	theirs := isTheirs(m.ov.BoardItem)
	if !theirs {
		// One's own, before or after the pull request: a thread of talk with the agent
		// (openspec/changes/archive/2026-12-22-review-layout design-local.md 3 章; the memos of before stay).
		return m.openLineComment()
	}
	if theirs && m.ov.State != "open" {
		m.setStatus(tInputNotOpen.In(m.lang))
		return nil
	}
	sd := m.shown()
	if sd == nil || sd.HeadOID != m.ov.HeadOID || (m.inRange() && (m.diff == nil || m.diff.HeadOID != m.ov.HeadOID)) {
		m.setStatus(tPrevWait.In(m.lang))
		return nil
	}
	if m.inRange() && m.dview.rng.mode != app.RangeTrunk {
		m.setStatus(tInputDraftWhole.In(m.lang))
		return nil
	}
	path, side, start, line, bad := m.lineTarget()
	if bad != "" {
		m.setStatus(bad)
		return nil
	}
	base, same := m.dview.inputNotes(m, side)
	m.dview.anchor = -1
	place := path + ":" + itoa(line)
	if start != line {
		place = path + ":" + itoa(start) + "-" + itoa(line)
	}
	place = base(place)
	head, header := same(tInputDraft.F(m.lang, tKindLine.In(m.lang), place)), tInputDraftHead.In(m.lang)
	if !theirs {
		head, header = tInputMemo.F(m.lang, place), tInputMemoHead.In(m.lang)
	}
	return m.openInput(inputState{kind: inLineDraft, title: m.linePlace(path, side, start, line, false), under: head,
		header: header, memo: !theirs,
		target: app.CommentInput{Change: m.ov.ID, Path: path, Side: side, StartLine: start, Line: line, HeadOID: sd.HeadOID}})
}

// asksOnLines reports whether i off the threads of the diff asks on its lines: the open
// change is another person's pull request (openspec/changes/archive/2026-12-25-tui-ask-thread design.md 3.1;
// one's own keeps c for a thread on a line).
func (m *Model) asksOnLines() bool {
	return m.ov != nil && isTheirs(m.ov.BoardItem)
}

// canAskOnLine reports whether i may ask on a line now: another person's pull request that
// is open (the keys' line; what else refuses it is told when it is pressed).
func (m *Model) canAskOnLine() bool {
	return m.asksOnLines() && m.ov.State == "open"
}

// openLineQuestion opens the textarea, under the line (or range) the cursor is on, for a
// question only thread of another person's pull request (i, openspec/changes/archive/2026-12-25-tui-ask-thread
// design.md 3 章): a talk with the agent that GitHub never gets. With one not resolved on
// the same lines, what is written goes on with the newest of them. The lines are checked as
// a comment's on one's own change (openLineComment); a narrowed range takes them when the
// pull request's whole diff has them too.
func (m *Model) openLineQuestion() tea.Cmd {
	if !m.asksOnLines() {
		return nil
	}
	in, th, bad := m.questionLine()
	if bad != "" {
		m.setStatus(bad)
		return nil
	}
	d := m.dview
	base, same := d.inputNotes(m, in.Side)
	d.anchor = -1
	if th != nil {
		// As i on that thread: under its frames, opened if it was folded.
		if !d.threadOpen(m, *th) {
			d.setOpen(m, th.ID, true)
		}
		return m.underThread(th.ID, m.writeOn(*th, true))
	}
	return m.openInput(inputState{kind: inQuestion, title: m.linePlace(in.Path, in.Side, in.StartLine, in.Line, true),
		under:  same(tInputQuestion.F(m.lang, tQuestionOnly.In(m.lang), base(linesPlace(in)))),
		target: in})
}

// linesPlace is the lines of in with their file: "a.go:3", "a.go:3-5".
func linesPlace(in app.CommentInput) string {
	if in.StartLine != in.Line {
		return in.Path + ":" + itoa(in.StartLine) + "-" + itoa(in.Line)
	}
	return in.Path + ":" + itoa(in.Line)
}

// questionLine is the line (or range) the cursor is on, of another person's pull request,
// for a question only thread, and the one not resolved already there (nil: none); bad is why
// it takes none ("": it does).
func (m *Model) questionLine() (in app.CommentInput, th *readmodel.Thread, bad string) {
	if m.ov.State != "open" {
		return in, nil, tInputNotOpen.In(m.lang)
	}
	d := m.dview
	if m.diffFile() == nil || d.cursor >= len(d.rows) || d.rows[d.cursor].kind != rowLine {
		return in, nil, tDiffIOnLine.In(m.lang)
	}
	sd := m.shown()
	if sd == nil || sd.HeadOID != m.ov.HeadOID || (m.inRange() && (m.diff == nil || m.diff.HeadOID != m.ov.HeadOID)) {
		return in, nil, tPrevWait.In(m.lang)
	}
	path, side, start, line, bad := m.lineTarget()
	if bad != "" {
		return in, nil, bad
	}
	// The use case refuses it if the head moves before it is said.
	in = app.CommentInput{Change: m.ov.ID, Path: path, Side: side, StartLine: start, Line: line, HeadOID: sd.HeadOID}
	return in, m.questionOn(path, side, start, line), ""
}

// questionOn is the newest question only thread not resolved that is now on lines
// start..line of path's side (nil for none): the same side, line and range, so that a
// range's question is not gone on with from a line's.
func (m *Model) questionOn(path, side string, start, line int) *readmodel.Thread {
	var at *readmodel.Thread
	for i := range m.ov.Threads {
		th := &m.ov.Threads[i]
		a := th.Anchor
		if !th.Question || th.Talk == nil || th.Talk.State == string(review.TalkResolved) || a == nil || a.Outdated || a.Current == nil {
			continue
		}
		p, s := a.Current, a.Side
		if s == "" {
			s = "RIGHT"
		}
		from := p.StartLine
		if from == 0 {
			from = p.Line
		}
		if p.Path.String() != path || s != side || from != start || p.Line != line {
			continue
		}
		if at == nil || !saidAt(*th).Before(saidAt(*at)) {
			at = th
		}
	}
	return at
}

// saidAt is when a thread's talk began (zero when its first word is not read).
func saidAt(th readmodel.Thread) time.Time {
	if th.Talk == nil || th.Talk.First == nil {
		return time.Time{}
	}
	return th.Talk.First.CreatedAt
}

// saysNow reports whether what an input of kind saves is the agent's to read at once, not a
// draft: a word said, and a new thread on one's own change, a talk with the agent from its
// first word (openspec/changes/archive/2026-12-22-review-layout design-local.md 3 章; on another
// person's pull request it is a comment, a draft until handed over).
func (m *Model) saysNow(kind inputKind) bool {
	switch kind {
	case inSay, inQuestion:
		return true
	case inLine, inWhole:
		return m.ov != nil && !isTheirs(m.ov.BoardItem)
	}
	return false
}

// saveAccepts reports whether saving in accepts an agent's proposal as edited: e on one, and
// the reply to send (r) written over one waiting.
func (m *Model) saveAccepts(in *inputState) bool {
	switch in.kind {
	case inAcceptEdit:
		return true
	case inGHReply:
		if th := m.findThread(in.thread); th != nil {
			_, ok := waitingReply(*th)
			return ok
		}
	}
	return false
}

// inputKeys is the input's line of keys, with the keys that work ([keys], input_keys.go).
func (m *Model) inputKeys() string {
	return m.inputKeysLine(m.input != nil && m.input.preview)
}

func (m *Model) renderInput() string {
	in := m.input
	w := max(m.width, 20)
	// The screen under the textarea stays: the diff, the preview or the thread being answered.
	var under, after []string
	room := max(m.height-in.ta.Height()-9, 1) // (the input's panel takes 2 lines, #209)
	if v, ok := topAs[rowsView](m); in.under != "" && ok {
		// Under the line it is written on (design-send.md 1.3): the rows to the cursor
		// above, the rest below.
		under, after = v.underAt(m, w, room)
	} else if u, ok := m.top().(underView); ok {
		under = u.under(m, w, room)
	}
	// The textarea (or its Markdown drawn) in a panel titled with what is written (#209).
	title := in.title
	if in.under != "" {
		title = in.under
	}
	var text []string
	if in.preview {
		text = mdLinesWhole(m, in.body(), " ", panelInner(w), false)
		if len(text) > in.ta.Height() {
			text = append(text[:in.ta.Height()-1], own(" …"))
		}
	} else {
		text = splitLines(taView(&in.ta))
	}
	body := append(under, panel(title, text, w, in.ta.Height()+2, true)...)
	if len(after) > 0 {
		body = append(body, after...) // (under the panel's bottom line)
	}
	header, where := tInputHeader.In(m.lang), tInputWhere.In(m.lang)
	switch {
	case in.header != "":
		header, where = in.header, in.header
	case m.saysNow(in.kind):
		header, where = tConvSayHead.In(m.lang), tConvSayHead.In(m.lang)
	case in.kind != inDescription && m.ov != nil && m.ov.State == "published":
		header, where = tInputLocal.In(m.lang), tInputLocal.In(m.lang)
	}
	if in.preview {
		header = where + own(m.previewHead())
	}
	keys := m.inputKeys()
	switch {
	case in.asking && in.quit:
		keys = tInputAskQuit.In(m.lang)
	case in.asking:
		keys = tInputAskDrop.In(m.lang)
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
			m.setStatus(tCancelled.In(m.lang))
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
	}
	// The keys [keys] set, or the defaults (input_keys.go): the first action that has it.
	switch m.inputAction(s) {
	case settings.InputSave:
		return m.save()
	case settings.InputEditor:
		in.preview = false
		return m.openEditor()
	case settings.InputPreview:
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
	if in.kind == inPREdit {
		return m.savePREdit(body)
	}
	if in.kind == inArtifact {
		return m.saveArtifact(body)
	}
	if in.rewrite != nil {
		return m.saveRewrite(body)
	}
	validate := review.ValidateCommentBody
	if in.kind == inGHReply || in.kind == inLineDraft || in.kind == inAcceptEdit {
		validate = review.ValidateReplyBody
	}
	if err := validate(body); err != nil {
		m.setErr(err)
		return nil
	}
	in.saving = true
	rv, lane := m.opt.Review, m.opt.Lane
	kind, target, thread, comment, memo, say, version, plan := in.kind, in.target, in.thread, in.comment, in.memo, in.say, in.version, in.plan
	lang := m.lang
	target.Body = body
	talk := m.saysNow(kind)
	if talk {
		target.Lane = lane
	}
	return func() tea.Msg {
		ctx := m.ctx
		var err error
		status := tInputSaved.In(lang)
		made := ""
		switch kind {
		case inQuestion:
			made, err = question{on: target}.send(ctx, rv, body, lane)
			status = tConvSaid.In(lang)
		case inLine, inWhole:
			if talk {
				_, _, err = rv.StartThread(ctx, me, target)
				status = tConvSaid.In(lang)
				break
			}
			_, err = rv.AddComment(ctx, me, target)
		case inReply:
			_, err = rv.Reply(ctx, me, thread, body)
		case inEdit:
			_, err = rv.EditDraft(ctx, me, comment, body)
			status = tInputEdited.In(lang)
		case inGHReply:
			_, err = rv.DraftReply(ctx, me, thread, body)
			status = tInputReplySaved.In(lang)
		case inLineDraft:
			_, _, err = rv.DraftReplyAt(ctx, me, app.DraftAtInput{Change: target.Change, Path: target.Path, Side: target.Side,
				StartLine: target.StartLine, Line: target.Line, Body: body, HeadOID: target.HeadOID})
			status = tLineDraftSave.In(lang)
			if memo {
				status = tLineMemoSave.In(lang)
			}
		case inSay:
			_, err = question{say: say}.send(ctx, rv, body, lane)
			status = tConvSaid.In(lang)
		case inAcceptEdit:
			if plan {
				_, err = rv.EditPlan(ctx, me, lane, thread, version, body)
			} else {
				_, err = rv.EditAccept(ctx, me, thread, body, version)
			}
			status = tConvEditOK.In(lang)
		}
		done := doneMsg{status: status, err: err, after: func(m *Model) {
			m.input = nil
			if made != "" && m.changeID == target.Change {
				// The thread made is in no row yet: the cursor goes on its heading once the
				// change is read again (diffView.placeMade).
				m.dview.made = made
			}
			if v, ok := topAs[rowsView](m); ok && kind == inSay && say.Thread != "" {
				// The cursor stays on the thread's heading (design-diff.md 4 章).
				d := v.list()
				if i := d.find(rowID{kind: rowThread, thread: say.Thread}); i >= 0 {
					d.cursor = i
				}
			}
		}, saved: true}
		if kind == inGHReply {
			// Written from the screen to send: the screen is read again with the new body.
			done.then = func(m *Model) tea.Cmd {
				if v, ok := m.top().(draftView); ok {
					return v.drafted(m)
				}
				return nil
			}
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
		m.setStatus(tInputNoEditor.In(m.lang))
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

// apply reads back what the editor wrote, through termsafe, and removes the file.
func (msg editorDoneMsg) apply(m *Model) tea.Cmd {
	defer os.RemoveAll(msg.dir)
	in := m.input
	if in == nil {
		return nil
	}
	in.editing = false
	if msg.err != nil {
		why := tInputEditorFailed.F(m.lang, i18n.Message(m.lang, msg.err))
		if m.opt.EditorRefused != "" {
			// Both: the editor run was not [ui] editor, and why (issue #83).
			why = tInputEditorRefused.F(m.lang, m.opt.EditorRefused, why)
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
