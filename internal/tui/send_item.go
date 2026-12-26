package tui

// The contents of a row of what to send (openspec/changes/archive/2026-12-26-send-all design.md 2.3・3 章): on
// the right of the list, or over the screen (enter). A text not read yet goes in only by a
// space pressed once its end was on show for a moment, so that nothing is sent unread; what
// is recorded is the digest of what was shown.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// sendItemView is the contents of the list's row under the cursor over the whole screen (a
// view, a busyView, an mdView and a draftView). What it shows is the list's (s).
type sendItemView struct{ s *sendView }

func (*sendItemView) asksAgent()                  {}
func (iv *sendItemView) approving() bool          { return iv.s.busy }
func (iv *sendItemView) showsMD(m *Model) bool    { return iv.s.showsMD(m) }
func (iv *sendItemView) drafted(m *Model) tea.Cmd { return iv.s.drafted(m) }
func (iv *sendItemView) lines(m *Model, w, room int) []string {
	r := iv.s.row()
	if r == nil {
		return nil
	}
	return iv.s.contents(m, r, w, room, true)
}

// rowText is what there is to read of a row.
type rowText struct {
	lines []string
	// counts: shown to the end, it was read. Drawn (m) or shown another way than what
	// changes (d), it does not count.
	counts bool
	runs   int   // the line after what a push runs (0: only the usual)
	files  []int // the line each file of a push begins at
}

// pushOf is the push whose diff is read: from GitHub's head (before the pull request, from
// the base) to what is sent.
type pushOf struct{ from, to string }

// pushRead is the diff a push sends, and that of its commits not reviewed.
type pushRead struct {
	of         pushOf
	busy       bool
	diff       *readmodel.Diff
	err        string
	unrev      *readmodel.Diff
	unrevErr   string
	unrevAsked bool
}

// pushMade keeps the lines of a push's diff: they may be thousands, and are drawn at every
// key.
type pushMade struct {
	diff   *readmodel.Diff
	w      int
	code   codeStamp // the colours of its code (code_piece.go)
	lines  []string
	starts []int // each file's first of lines
	files  []int // each file's first line of the contents on show
}

func (v *sendView) pushOf() pushOf {
	if p := v.pushed(); p != nil {
		return p.pushOf
	}
	return pushOf{}
}

// endKey is what of r is shown to its end: another text of the row is another.
func (p *sendPart) endKey(r readmodel.SendRow) string {
	link := ""
	if pv := p.list.Link; pv != nil && r.Kind == readmodel.SendRowLink {
		link = strings.Join([]string{itoa(pv.Number), pv.Title.String(), pv.Head.String(), pv.Base.String(), pv.HeadOID}, "\x00")
	}
	return strings.Join([]string{p.change, r.Key, r.Digest, r.RunsDigest, r.Verdict, link}, "\x00")
}

// done reports whether r was shown to the end, so that space puts it in.
func (v *sendView) done(_ *Model, r *readmodel.SendRow) bool {
	_, ok := v.ends[v.endKey(*r)]
	return ok || r.AllSeen() && v.end && r.Kind != readmodel.SendRowLink
}

// shownEnd notes that the end of r is on show from now.
func (v *sendView) shownEnd(m *Model, r readmodel.SendRow) {
	if v.ends == nil {
		v.ends = map[string]time.Time{}
	}
	if _, ok := v.ends[v.endKey(r)]; !ok {
		v.ends[v.endKey(r)] = m.opt.Now()
	}
}

// openItem shows the contents of the cursor's row over the screen.
func (v *sendView) openItem(m *Model) tea.Cmd {
	if v.item == nil {
		v.item = &sendItemView{s: v}
		m.pushView(v.item)
	}
	return v.enterRow(m)
}

// enterRow begins the contents of the cursor's row, a push's diff read for them.
func (v *sendView) enterRow(m *Model) tea.Cmd {
	v.toff, v.end, v.drawn, v.whole = 0, false, false, false
	r := v.row()
	if r == nil {
		return nil
	}
	delete(v.ends, v.endKey(*r)) // (its end is on show anew: a space held does not pass it)
	if r.Kind != readmodel.SendRowPush {
		return nil
	}
	if v.push.diff != nil {
		return v.readPush(m)
	}
	of, p := v.pushOf(), m.opt.Publish
	if v.push.busy || p == nil {
		return nil
	}
	v.push = pushRead{of: of, busy: true}
	part := v.sendPart
	return func() tea.Msg {
		d, err := p.PushDiff(m.ctx, me, part.change, of.from, of.to)
		return late.Of(v, func(m *Model) tea.Cmd {
			if part.push.of != of {
				return nil
			}
			part.push.busy = false
			switch {
			case errors.Is(err, app.ErrChanged):
				part.push.err = termsafe.String(i18n.Message(m.lang, err))
				return v.again(m, "", false)
			case err != nil:
				part.push.err = termsafe.String(i18n.Message(m.lang, err))
				return nil
			}
			part.push.diff = &d
			if v.sendPart != part {
				return nil // (the user went on to another pull request's row)
			}
			return v.readPush(m)
		})
	}
}

// readPush records the push as seen once its diff is on show (design.md 3.1). What runs on
// it is recorded by space alone.
func (v *sendView) readPush(m *Model) tea.Cmd {
	r := v.row()
	if r == nil || r.Kind != readmodel.SendRowPush || r.Seen || v.item == nil || v.push.diff == nil || v.marking {
		return nil
	}
	return v.mark(m, *r, []seenThing{{r.Item, r.Digest}}, r.RunsDigest == "" || r.RunsSeen, nil)
}

// seenThing is a thing seen, and the digest of what was shown of it.
type seenThing struct {
	item   review.SendItemName
	digest string
}

// read is space on r, not read yet and shown to its end: recorded as seen, it goes in; then
// follows. Pressed too soon after the end came on show, or held down, it only waits longer.
func (v *sendView) read(m *Model, r *readmodel.SendRow, then func(*Model) tea.Cmd) tea.Cmd {
	if v.marking {
		return nil
	}
	if v.rereading() {
		m.setStatus(tReadingAgain.In(m.lang))
		return nil
	}
	k := v.endKey(*r)
	if at, ok := v.ends[k]; ok && m.opt.Now().Before(at.Add(remoteWaitY)) {
		v.ends[k] = m.opt.Now()
		m.setStatus(tToSendWait.In(m.lang))
		return nil
	}
	var things []seenThing
	if r.Item != "" && !r.Seen {
		if r.Kind == readmodel.SendRowPush && v.push.diff == nil {
			m.setStatus(tToSendPushDiffWait.In(m.lang))
			return nil
		}
		things = append(things, seenThing{r.Item, r.Digest})
	}
	if r.RunsDigest != "" && !r.RunsSeen {
		things = append(things, seenThing{review.SendPushRuns, r.RunsDigest})
	}
	if r.Verdict != "" && !r.VerdictSeen {
		things = append(things, seenThing{review.SendVerdict, r.Verdict})
	}
	return v.mark(m, *r, things, true, then)
}

// mark records things of the row r as seen as they were shown. pick: it goes in then.
func (v *sendView) mark(m *Model, r readmodel.SendRow, things []seenThing, pick bool, then func(*Model) tea.Cmd) tea.Cmd {
	sn := m.opt.Seen
	if sn == nil {
		return nil
	}
	v.marking = true
	p := v.sendPart
	return func() tea.Msg {
		var err error
		for _, x := range things {
			if err = sn.MarkSendSeen(m.ctx, me, p.change, x.item, x.digest); err != nil {
				break
			}
		}
		return late.Of(v, func(m *Model) tea.Cmd {
			v.marking = false
			if err != nil {
				note := tToSendMarkFail.F(m.lang, termsafe.String(i18n.Message(m.lang, err)))
				if errors.Is(err, app.ErrChanged) {
					note = tToSendChangedRead.In(m.lang)
				}
				return v.again(m, note, true)
			}
			pv := v.as(p)
			for i := range p.list.Rows {
				x := &p.list.Rows[i]
				if x.Key != r.Key || x.Digest != r.Digest || x.RunsDigest != r.RunsDigest {
					continue
				}
				for _, t := range things {
					x.Seen = x.Seen || t.item == x.Item
					x.RunsSeen = x.RunsSeen || t.item == review.SendPushRuns
					if t.item == review.SendVerdict && t.digest == p.list.Verdict {
						p.list.VerdictSeen = true
						x.VerdictSeen = x.Verdict == t.digest
					}
				}
				if pick {
					pv.pick(m, x, true)
					m.setStatus(tToSendIn.In(m.lang))
					if !x.Picked && x.AllSeen() {
						m.setStatus(pv.outWhy(m, *x))
					}
				}
			}
			p.adopt, p.gen = true, m.ovGen // (the change moved by this alone)
			var next tea.Cmd
			if then != nil && v.item != nil && v.sendPart == p && v.sel == r.Key { // (else the user went on meanwhile)
				next = then(m)
			}
			return tea.Batch(m.reload(), next)
		})
	}
}

// next goes on to the next row not read, or back to the list when none is left.
func (iv *sendItemView) next(m *Model) tea.Cmd {
	v := iv.s
	i := v.nextUnread(v.at)
	rows := v.rows()
	if i < 0 || rows[i].p == v.sendPart && rows[i].r.Key == v.sel {
		iv.close(m)
		return nil
	}
	v.putOn(rows, i)
	return v.enterRow(m)
}

func (iv *sendItemView) close(m *Model) {
	iv.s.item, iv.s.toff = nil, 0
	m.drop(iv)
}

// space shows more of the text, or puts it in and goes on once its end was on show.
func (iv *sendItemView) space(m *Model, r *readmodel.SendRow) tea.Cmd {
	v := iv.s
	if !v.done(m, r) {
		if r.Kind == readmodel.SendRowPush && v.push.diff == nil && v.end {
			if v.push.err != "" {
				m.status, m.isErr = v.push.err, true
			} else {
				m.setStatus(tToSendPushDiffWait.In(m.lang))
			}
			return nil
		}
		if v.end {
			// All of it was shown, but drawn, or not as what changes.
			v.drawn, v.whole, v.toff, v.end = false, false, 0, false
			m.setStatus(tToSendPlainFirst.In(m.lang))
			return nil
		}
		v.toff += max(v.page-1, 1)
		if r.Kind == readmodel.SendRowPush {
			m.setStatus(tToSendRunsFirst.In(m.lang))
		}
		return nil
	}
	switch {
	case r.Why != nil:
		m.setErr(r.Why)
		return nil
	case !r.AllSeen():
		return v.read(m, r, iv.next)
	}
	if why := v.cannot(m, *r); why != "" {
		m.setStatus(why)
		return nil
	}
	if !r.Picked {
		v.pick(m, r, true)
		if !r.Picked {
			m.setStatus(v.outWhy(m, *r))
		}
	}
	return iv.next(m)
}

func (iv *sendItemView) key(m *Model, s string) tea.Cmd {
	v := iv.s
	r := v.row()
	if v.busy {
		return nil
	}
	switch s {
	case "esc", "q":
		iv.close(m)
		return nil
	case "j", "down":
		v.toff++
		return nil
	case "k", "up":
		v.toff = max(v.toff-1, 0)
		return nil
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b":
		v.toff = max(v.toff+pageStep(max(v.page, 2), s), 0)
		return nil
	case "home":
		v.toff = 0
		return nil
	case "G", "end":
		v.toff = 1 << 30
		return nil
	case "ctrl+r":
		m.setStatus(tToSendReading.In(m.lang))
		return v.again(m, "", false)
	}
	if r == nil || m.confirmHeld(s, "space", " ", "x", "e") {
		return nil
	}
	switch s {
	case "space", " ":
		return iv.space(m, r)
	case "enter":
		return v.jump(m, r)
	case "c":
		if r.Kind == readmodel.SendRowPush {
			return v.jump(m, r)
		}
		return v.threads(m, r)
	case "n":
		if r.Kind == readmodel.SendRowPush {
			v.nextFile(m)
			return nil
		}
		return iv.next(m)
	case "e":
		return v.edit(m, r)
	case "x":
		return v.discard(m, r)
	case "m":
		v.look(m, r, s)
	case "d":
		if r.Kind == readmodel.SendRowPush {
			return v.unreviewed(m)
		}
		v.look(m, r, s)
	}
	return nil
}

// nextFile goes to the next file of the push's diff.
func (v *sendView) nextFile(m *Model) {
	for _, at := range v.made.files {
		if at > v.toff && v.toff < v.made.last() {
			v.toff = at
			return
		}
	}
	m.setStatus(tDiffNoMoreFiles.In(m.lang))
}

func (p pushMade) last() int {
	if len(p.files) == 0 {
		return 0
	}
	return p.files[len(p.files)-1]
}

// unreviewed is d on the push: only what was not reviewed, or all that is sent.
func (v *sendView) unreviewed(m *Model) tea.Cmd {
	pv, p := v.pushed(), m.opt.Publish
	if pv == nil || pv.unreviewed == 0 || pv.fix != nil {
		m.setStatus(tPubNoUnreviewed.In(m.lang))
		return nil
	}
	v.whole, v.toff = !v.whole, 0
	if !v.whole || v.push.unrevAsked {
		return nil
	}
	v.push.unrevAsked = true
	part, of, from := v.sendPart, v.push.of, pv.unreviewedOf
	return func() tea.Msg {
		d, err := p.UnreviewedDiff(m.ctx, part.change, from)
		return late.Of(v, func(m *Model) tea.Cmd {
			if part.push.of != of {
				return nil
			}
			if err != nil {
				part.push.unrevErr = termsafe.String(i18n.Message(m.lang, err))
				return nil
			}
			part.push.unrev = &d
			return nil
		})
	}
}

// jump goes to r's line on the diff's tab: the screen is kept, and S, H and esc come back to
// it as it was.
func (v *sendView) jump(m *Model, r *readmodel.SendRow) tea.Cmd {
	path, line := "", 1
	if r.Kind == readmodel.SendRowPush {
		path, line = v.pushPlace()
	} else if th := v.thread(m, r.Thread); th != nil && th.Anchor != nil {
		path, line = threadPath(*th).String(), th.Anchor.Line
		if th.Anchor.Current != nil {
			line = th.Anchor.Current.Line
		}
	}
	if path == "" {
		m.setStatus(tToSendNoJump.In(m.lang))
		return nil
	}
	sending := map[string]bool{}
	nth := 1
	for i, x := range v.shown() {
		if x.Picked && x.Thread != "" {
			sending[x.Thread] = true
		}
		if x.Key == r.Key {
			nth = i + 1
		}
	}
	v.jumped = true
	m.toSendKept = v
	m.syncNav() // the screen as it is now is the place H comes back to
	cmd := m.restore(navPlace{kind: navDiff, change: v.change, file: termsafe.PathText(path), line: max(line, 1)})
	m.dview.fromSend = &sendJump{threads: sending, thread: r.Thread, nth: nth, of: len(v.shown())}
	return cmd
}

// pushPlace is the file of the push's diff on show, and its first line changed.
func (v *sendView) pushPlace() (string, int) {
	d := v.push.diff
	if d == nil || len(d.Files) == 0 {
		return "", 0
	}
	at := 0
	if !v.whole {
		for i, l := range v.made.files {
			if i < len(d.Files) && l <= v.toff {
				at = i
			}
		}
	}
	f, line := d.Files[at], 1
	if len(f.Hunks) > 0 {
		line = f.Hunks[0].NewStart
		for _, l := range f.Hunks[0].Lines {
			if l.Kind == "add" {
				line = l.New
				break
			}
		}
	}
	return f.Path.String(), line
}

// discard is x on the contents: the proposal or the draft itself is thrown away, once the
// user says so.
func (v *sendView) discard(m *Model, r *readmodel.SendRow) tea.Cmd {
	l, rv, id := m.lang, m.opt.Review, v.change
	if v.rereading() {
		m.setStatus(tReadingAgain.In(l))
		return nil
	}
	into, ok := v.into(m)
	if !ok {
		return nil
	}
	gone := func(m *Model) {
		v.stale = true
		if v.item != nil {
			v.item.close(m)
		}
	}
	switch {
	case r.Kind == readmodel.SendRowArtifact:
		m.dropArtifactDraft(r.Name.String(), v.artMark(*r), r.Op != nil, gone)
	case rv == nil:
	case v.draft(*r) != nil:
		th := v.thread(m, r.Thread)
		var d *readmodel.ReplyDraft
		if th != nil {
			d = th.Draft()
		}
		if d == nil || d.ID != v.draft(*r).ReplyID {
			m.setStatus(tReadingAgain.In(l))
			return tea.Batch(into, v.again(m, "", false))
		}
		thread, reply, version := r.Thread, d.ID, d.Version
		ask := tToSendDropAsk
		if !rowReply(*r) {
			ask = tToSendDropDraft
		}
		m.ask(ask.In(l), func() tea.Cmd {
			return m.write(tToSendDropped.In(l), func(ctx context.Context) error {
				return rv.DeleteReply(ctx, me, thread, reply, version)
			}, gone)
		})
	case r.Kind == readmodel.SendRowEdit:
		m.ask(tEditDiscardAsk.In(l), func() tea.Cmd {
			return m.write(tEditDiscarded.In(l), func(ctx context.Context) error { return rv.DiscardEdit(ctx, me, id) }, gone)
		})
	default:
		m.setStatus(tToSendNoDrop.In(l))
	}
	return into
}

// artMark is the version of the artifact's proposal shown on r.
func (v *sendView) artMark(r readmodel.SendRow) string {
	var eb *app.ArtifactBlockedError
	switch {
	case r.At >= 0 && v.list.Artifacts[r.At].Confirm != nil:
		return v.list.Artifacts[r.At].Confirm.DraftMark
	case errors.As(r.Why, &eb):
		return eb.DraftMark
	}
	return ""
}

// hasDiff reports whether r is shown as what it changes, which d shows whole.
func (v *sendView) hasDiff(r readmodel.SendRow) bool {
	switch r.Kind {
	case readmodel.SendRowEdit:
		return v.list.Edit != nil && v.list.Edit.SetBody
	case readmodel.SendRowArtifact:
		pv := v.artifact(r)
		return pv != nil && pv.Confirm != nil && pv.Confirm.Before != nil
	}
	return false
}

// artifact is the artifact of r, also of one that cannot go now (nil: its body is not here).
func (v *sendView) artifact(r readmodel.SendRow) *readmodel.ArtifactPreview {
	var eb *app.ArtifactBlockedError
	switch {
	case r.Kind != readmodel.SendRowArtifact:
	case r.At >= 0:
		return &v.list.Artifacts[r.At]
	case errors.As(r.Why, &eb):
		return &eb.Preview
	}
	return nil
}

// contents are the lines of r's contents in room lines: who wrote it and whether it was read
// stay on top, then as much of the text as fits, then how much is below. full: over the
// whole screen.
func (v *sendView) contents(m *Model, r *readmodel.SendRow, w, room int, full bool) []string {
	l := m.lang
	head := v.itemHead(m, *r, w, full)
	b := v.body(m, *r, w, full)
	// The reason they were asked for together, whole: on the list's right, or over the screen
	// where there is none.
	why := v.reasonLines(m, w)
	if full && max(m.width, 20) >= navWide {
		why = nil
	}
	long := len(why) > 0 && len(why)+len(head) > room/2
	head = slices.Concat(why, head)
	h := room - len(head) - 1
	if long || h < min(3, len(b.lines)) {
		// Too low for both: the head goes with the text, and is read with it.
		b.lines = slices.Concat(head, b.lines)
		if b.runs > 0 {
			b.runs += len(head)
		}
		for i := range b.files {
			b.files[i] += len(head)
		}
		head, h = nil, max(room-1, 1)
	}
	v.made.files = b.files
	v.page = h
	v.toff = max(min(v.toff, len(b.lines)-h), 0)
	end := min(v.toff+h, len(b.lines))
	v.end = end >= len(b.lines)
	fits := len(head)+h <= room
	ended := v.end
	if r.Kind == readmodel.SendRowPush {
		// Its diff in sight, and all of what runs on it (design.md 3.1).
		ended = full && v.push.diff != nil && end >= b.runs
	}
	if fits && b.counts && ended {
		v.shownEnd(m, *r)
	}
	out := append(head, b.lines[v.toff:end]...)
	for len(out) < room-1 {
		out = append(out, "")
	}
	n := len(b.lines)
	switch {
	case n == 0:
	case !v.end:
		out = append(out, stWarn.Render(cut(" "+tToSendBelow.N(l, n-end, n-end)+"  "+tToSendRange.F(l, v.toff+1, end, n), w)))
	default:
		s := tToSendAllShown.F(l, n)
		if v.toff > 0 {
			s = tToSendRange.F(l, v.toff+1, end, n)
		}
		if v.hasText(*r) {
			s += tSep.In(l) + tToSendEditable.In(l)
		}
		if full && b.counts && !r.AllSeen() && r.Why == nil && r.Kind != readmodel.SendRowPush {
			s = tToSendAllShownPut.F(l, n)
		}
		out = append(out, stDim.Render(cut(" "+s, w)))
	}
	return out
}

// itemHead are what is said above r's text: what it is (on the list's right), who wrote it,
// whether it was read, and why it does not go.
func (v *sendView) itemHead(m *Model, r readmodel.SendRow, w int, full bool) []string {
	l := m.lang
	var out []string
	if !full {
		of := tSep.In(l)
		if len(v.parts) > 1 {
			of += v.partName() + " "
		}
		what := v.what(m, r)
		if r.Kind == readmodel.SendRowStack {
			what = v.stackHead(l, r)
		}
		out = append(out, stHeader.Render(cut(" "+sendKindWord(r.Kind).In(l)+of+what, w)))
	}
	if by := v.wrote(m, r); by != "" {
		out = append(out, cut(" "+by, w))
	}
	switch {
	case r.AllSeen():
	case full:
		out = append(out, stWarn.Render(cut(" "+tToSendReadHow.In(l), w)))
	case r.Kind == readmodel.SendRowPush:
		out = append(out, stWarn.Render(cut(" "+tToSendReadPush.In(l), w)))
	default:
		out = append(out, stWarn.Render(cut(" "+tToSendReadList.In(l), w)))
	}
	if r.Why != nil && (r.Op == nil || !errors.Is(r.Why, app.ErrOnlyLeft)) {
		why := readmodel.MessageText(l, r.Why)
		if r.Advice.Why != "" && r.Advice.Why == why {
			why = termsafe.TextOf(stackAsked(l, r.Advice)) // (one reason, once)
		}
		out = append(out, warnLines(hang(" "+why.String(), w))...)
	}
	out = append(out, stackAskedLines(l, r, w)...)
	if r.Op != nil && r.Kind != readmodel.SendRowStack { // (stackBody has it whole)
		out = append(out, opWhyLines(l, *r.Op, w)...)
	}
	return out
}

// wrote is who wrote the text of r and when ("": nobody did).
func (v *sendView) wrote(m *Model, r readmodel.SendRow) string {
	if r.By == "" {
		return ""
	}
	l, who := m.lang, gl().New+" "+tToSendByYou.In(m.lang)
	if r.Agent {
		who = gl().Agent + " " + oneLine(r.By)
	}
	if at := ago(l, m.opt.Now(), r.Wrote); at != "" {
		return tToSendWroteAt.F(l, who, at)
	}
	return tToSendWrote.F(l, who)
}

// body is what there is to read of r.
func (v *sendView) body(m *Model, r readmodel.SendRow, w int, full bool) rowText {
	l := m.lang
	b := rowText{counts: !v.drawn}
	add := func(ls ...string) { b.lines = append(b.lines, ls...) }
	warn := func(s string) { add(warnLines(hang(" ⚠ "+s, w))...) }
	switch {
	case r.Kind == readmodel.SendRowPush && v.pushed() != nil:
		return v.pushBody(m, r, w, full)
	case r.Kind == readmodel.SendRowPublish && v.list.Publish != nil:
		return v.publishBody(m, r, w)
	case r.Kind == readmodel.SendRowLink && v.list.Link != nil:
		return v.linkBody(m, r, w)
	case r.Kind == readmodel.SendRowStack:
		return v.stackBody(r, l, w)
	case r.Kind == readmodel.SendRowReview && v.list.Review != nil:
		return v.reviewBody(m, r, w)
	case r.Kind == readmodel.SendRowLine && v.list.Review != nil:
		return v.lineBody(m, r, w, full)
	case v.reply(r) != nil:
		x := v.reply(r)
		if len(x.Hidden) > 0 {
			add(warnLines(hang(" "+hiddenPartsWarn(l, textStrings(x.Hidden)), w))...)
		}
		if r.NeedsPush {
			warn(tToSendNeedsPush.In(l))
		}
		if v.stacks() && r.Kind == readmodel.SendRowReply {
			add(wrap(tToSendInPending.In(l), " ", w)...)
		}
		if x.Resolve {
			add(wrap(tGHReplyDone.In(l), " ", w)...)
		}
		if full {
			add(v.threadContext(m, r, w)...)
		}
		word := tToSendTextRule
		if v.drawn {
			word = tToSendDrawnRule
		}
		add(rule(word.In(l), w))
		add(mdLinesWhole(m, x.Body, " ", w, !v.drawn)...)
	case r.Kind == readmodel.SendRowEdit && v.list.Edit != nil:
		pv := v.list.Edit
		for _, s := range pv.Warnings {
			warn(oneLine(s))
		}
		if pv.SetBody && pv.Markers > 0 {
			add(hang(tEditMarkers.N(l, pv.Markers, pv.Markers), w)...)
		}
		if pv.SetBody && pv.CRLF {
			add(hang(tEditCRLF.In(l), w)...)
		}
		if pv.SetTitle {
			add(hangStyled(stDel.Render, " "+tToSendTitleWas.F(l, oneLine(pv.BeforeTitle)), w)...)
			add(hangStyled(stAdd.Render, " "+tToSendTitleIs.F(l, oneLine(pv.AfterTitle)), w)...)
		} else {
			add(stDim.Render(cut(" "+tToSendTitleKept.F(l, oneLine(pv.AfterTitle)), w)))
		}
		switch {
		case !pv.SetBody:
		case v.whole:
			b.counts = false
			add(rule(tToSendWholeRule.In(l), w))
			add(mdLinesWhole(m, pv.AfterBody, " ", w, !v.drawn)...)
		default:
			b.counts = true // (the difference is raw whatever m says)
			add(rule(tToSendDiffRule.In(l), w))
			add(editDiffLines(pv.BodyDiff, w)...)
		}
	case v.artifact(r) != nil:
		pv := v.artifact(r)
		if cf := pv.Confirm; cf != nil {
			for _, x := range cf.Earlier {
				warn(oneLine(x))
			}
			s := tToSendArtNewWord.In(l)
			if cf.Before != nil {
				s = tToSendArtOverWord.F(l, cf.Before.Number)
			}
			bind := tToSendArtBindNow.F(l, shortOID(cf.CommitOID))
			if v.list.Respond != nil && v.list.Respond.Push && v.pushPicked() {
				bind = tToSendArtBind.F(l, shortOID(v.list.Respond.LocalOID))
			}
			add(hang(" "+s+tSep.In(l)+bind+tSep.In(l)+artType(l, pv.Type), w)...)
			if cf.Before != nil && !cf.Before.Mine {
				warn(tToSendArtOthers.F(l, oneLine(cf.Before.By)))
			}
			add(hang(tArtConfPublic.In(l), w)...)
		}
		if v.hasDiff(r) && !v.whole {
			b.counts = true
			add(rule(tToSendDiffRule.In(l), w))
			add(editDiffLines(pv.Confirm.Diff, w)...)
			break
		}
		b.counts = b.counts && !v.hasDiff(r)
		word := tToSendTextRule
		if v.drawn {
			word = tToSendDrawnRule
		}
		add(rule(word.In(l), w))
		add(mdLinesWhole(m, pv.Body, " ", w, !v.drawn)...)
	case r.Kind == readmodel.SendRowResolve:
		add(wrap(tToSendResolveWhat.In(l), " ", w)...)
		add(v.threadContext(m, r, w)...)
	case r.Kind == readmodel.SendRowRequest:
		add(wrap(tToSendRequestWhat.In(l), " ", w)...)
		if v.list.Publish != nil {
			add(wrap(tToSendRequestLater.In(l), " ", w)...)
		}
	default:
		add(wrap(tToSendLeftWhat.In(l), " ", w)...)
	}
	return b
}

func (v *sendView) pushPicked() bool {
	return slices.ContainsFunc(v.list.Rows, func(r readmodel.SendRow) bool { return r.Kind == readmodel.SendRowPush && r.Picked })
}

// hangStyled is hang, each line drawn with st.
func hangStyled(st func(...string) string, s string, w int) []string {
	lines := hang(s, w)
	for i := range lines {
		lines[i] = st(lines[i])
	}
	return lines
}

// threadContext is the thread r answers: its lines of the diff, and what was said on it.
func (v *sendView) threadContext(m *Model, r readmodel.SendRow, w int) []string {
	th := v.thread(m, r.Thread)
	if th == nil {
		return nil
	}
	l := m.lang
	var out []string
	if m.changeID == v.change { // (the diff read is of the change open)
		if code := m.codeLines(*th, w); len(code) > 0 {
			out = append(append(out, rule(tToSendCodeRule.In(l), w)), code...)
		}
	}
	out = append(out, rule(tToSendThreadRule.In(l), w))
	for _, c := range th.Comments {
		if c.Draft {
			continue
		}
		out = append(out, stDim.Render(cut(" "+who(l, c), w)))
		out = append(out, mdLinesWhole(m, c.Body, "   ", w, true)...)
	}
	return out
}

// pushBody is a push: what runs on it when that is not the usual, its commits and, over the
// whole screen, the diff it sends.
func (v *sendView) pushBody(m *Model, r readmodel.SendRow, w int, full bool) rowText {
	l, pv := m.lang, v.pushed()
	b := rowText{counts: true}
	add := func(ls ...string) { b.lines = append(b.lines, ls...) }
	if r.RunsDigest != "" {
		add(pushRunLines(l, pv.runs, pv.moreRuns, w)...)
		b.runs = len(b.lines)
	}
	add(m.fixLines(pv.fix, w)...)
	add(rule(tToSendCommitRule.In(l), w))
	for _, c := range pv.commits {
		add(pubCommitLine(l, c, w))
	}
	if r.RunsDigest == "" {
		add(stDim.Render(cut(" "+tToSendRunsUsual.In(l), w)))
	}
	add(cut(" "+tToSendPushFinal.In(l), w))
	if !full {
		return b
	}
	d, derr, title := v.push.diff, v.push.err, tToSendPushDiff
	if v.whole {
		d, derr, title = v.push.unrev, v.push.unrevErr, tToSendPushUnrev
	}
	add(rule(title.In(l), w))
	switch {
	case derr != "":
		add(stErr.Render(cut(" "+derr, w)))
		return b
	case d == nil:
		add(stDim.Render(cut(" "+tToSendPushDiffWait.In(l), w)))
		return b
	}
	if v.made.diff != d || v.made.w != w || v.made.code != m.codeStamp() {
		v.made = pushMade{diff: d, w: w, code: m.codeStamp()}
		code := m.pushCode(d)
		for i, f := range d.Files {
			v.made.starts = append(v.made.starts, len(v.made.lines))
			one := readmodel.Diff{BaseOID: d.BaseOID, HeadOID: d.HeadOID, Files: []readmodel.DiffFile{f}}
			v.made.lines = append(v.made.lines, unreviewedLinesIn(l, d.BaseOID, &one, "", w, m.look(), func(int) codeSpans { return code(i) })[1:]...)
		}
	}
	n := len(b.lines)
	for _, at := range v.made.starts {
		b.files = append(b.files, n+at)
	}
	add(v.made.lines...)
	return b
}

func (iv *sendItemView) title(m *Model) string {
	v, l := iv.s, m.lang
	r := v.row()
	if r == nil {
		return tToSendTitle.In(l)
	}
	what := sendKindWord(r.Kind).In(l)
	switch {
	case r.Kind == readmodel.SendRowPush && v.pushed() != nil:
		pv := v.pushed()
		what = tToSendPushHead.N(l, len(pv.commits), len(pv.commits))
		if d := v.push.diff; d != nil {
			add, del := 0, 0
			for _, f := range d.Files {
				a, b := fileStats(f)
				add, del = add+a, del+b
			}
			what += "   " + tToSendPushFiles.F(l, shortOID(pv.from), shortOID(pv.to), len(d.Files), add, del)
		}
	case r.Kind == readmodel.SendRowStack:
		what += " " + v.stackWhat(l, *r)
	case r.Kind != readmodel.SendRowEdit:
		what += " " + oneLine(r.Name)
	}
	rows := v.rows()
	nth := slices.Index(rows, sendAt{v.sendPart, r}) + 1
	pr := v.prName(m)
	head := tToSendItemHead.F(l, tToSendTitle.In(l), what, nth, len(rows)) + tSep.In(l) + pr
	return strings.TrimRight(head, " ")
}

var (
	_ busyView  = (*sendItemView)(nil)
	_ mdView    = (*sendItemView)(nil)
	_ draftView = (*sendItemView)(nil)
)
