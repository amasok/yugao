package tui

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// The confirmation screen (design.md 3.7, spec pr-publish): what the approval sends, read
// again when it opens; y approves it and sends it at once. The outbox's progress shows in
// the overview.

// pubView is the confirmation screen (a view and an mdView, view.go): its state goes
// with it when it closes.
type pubView struct {
	confirmBase
	pv       readmodel.PublishPreview
	draft    bool
	taskOff  bool // t: the Asana task's link left out of the body
	pin      int  // the lines kept at the foot as last drawn (what is sent)
	showDiff bool // d: the unreviewed commits' diff in place of the body
	diff     *readmodel.Diff
	diffErr  string
	// The reviewers' section (openspec/changes/archive/2026-12-05-request-reviewers design.md 9.1): revOn
	// while r has the cursor in it, on row revSel (drawn on line revLine); add is the +
	// line.
	revOn   bool
	revSel  int
	revLine int
	add     *nameInput
	addLine int // the line of the + line, kept on the screen with why under it
	// Of several layers (publish_stack.go): st is set on their screen, and layer on each
	// layer's own in it; baseNote is what its base is ("" the remote's branch), and wide
	// whether they were drawn side by side.
	st       *pubStack
	layer    bool
	baseNote string
	wide     bool
}

// goOn takes over the reviewers' section and a name being typed on was: its letters are not
// keys here.
func (ps *pubView) goOn(was *pubView) {
	ps.revOn, ps.revSel, ps.add = was.revOn, min(was.revSel, max(len(ps.pv.Reviewers)-1, 0)), was.add
}

type (
	sendMsg struct {
		res    readmodel.SendResult
		err    error
		follow bool // of waiting for the merges GitHub is at (merge_stack.go), not of a send
	}
	pubDiffMsg struct {
		change string // the screen's it was asked for
		late.Reply[diffOf, diffRead]
	}
)

// diffOf is what the screen's diff (d) is of.
func (ps *pubView) diffOf() diffOf {
	return diffOf{ps.pv.ChangeID, ps.pv.UnreviewedOf, ps.pv.HeadOID}
}

// gotPubDiff is gotRespDiff for the screen to make the pull request.
func (m *Model) gotPubDiff(msg pubDiffMsg) {
	ps := m.pubPart(msg.change)
	if ps == nil {
		return
	}
	got, ok := msg.Take(late.At(ps.diffOf()))
	if !ok {
		return
	}
	if ps.diffErr = ps.diffOf().refused(got.d, got.err); ps.diffErr == "" {
		ps.diff = &got.d
	}
}

// taskLink is the Asana task's link the user leaves in ("" none, or left out).
func (ps *pubView) taskLink() string {
	if ps.taskOff {
		return ""
	}
	return ps.pv.TaskLink
}

// body is the body the approval sends: the description, with the task's link at its end
// when it is left in (openspec/changes/archive/2026-12-05-asana-task-linkdesign.md 4・6 章).
func (ps *pubView) body() termsafe.Text {
	if ps.taskLink() != "" {
		return ps.pv.BodyWithTask
	}
	return ps.pv.Body
}

// taskLines are the screen's Asana line: none without a .asana.json to read.
func (ps *pubView) taskLines(l i18n.Lang, label func(k, v string) string, w int) []string {
	pv := ps.pv
	switch {
	case pv.TaskLink != "" && ps.taskOff:
		return []string{spread(label("Asana", tPubTaskOff.In(l)), tPubTaskBack.In(l), w)}
	case pv.TaskLink != "":
		out := []string{spread(label("Asana", "[x] "+pv.TaskLink), tPubTaskDrop.In(l), w)}
		if pv.TaskFrom != "" {
			out = append(out, stDim.Render("            "+tPubTaskFrom.F(l, pv.TaskFrom)))
		}
		return out
	case pv.TaskNote != "":
		return []string{label("Asana", stDim.Render(pv.TaskNote))}
	}
	return nil
}

// pubKeep are the user's choices on the confirmation screen, kept when it is read again.
// hadLink: the screen had a task's link to leave in or out (only then is taskOff the
// user's choice, over the screen's own).
// picks: the reviewers' rows picked or not, by reviewerPick; typed: the names added with a
// (looked up again only with a: the screen read again offers what it reads).
type pubKeep struct {
	draft, taskOff, hadLink bool
	picks                   map[string]bool
	typed                   []string
	// Of several layers: each one's, by its change, and whether GitHub makes them a stack
	// (when it could: hadStack).
	layers          map[string]*pubKeep
	stack, hadStack bool
}

// reviewerPick is a reviewer row's key in pubKeep.picks.
func reviewerPick(team bool, name string) string {
	if team {
		return "t:" + strings.ToLower(name)
	}
	return "u:" + strings.ToLower(name)
}

// lost reports whether one of the names typed that k keeps is not a row of ps, or of its
// layer.
func (k *pubKeep) lost(ps *pubView) bool {
	if ps.st == nil {
		return ps.lostTyped(k.typed)
	}
	return slices.ContainsFunc(ps.st.layers, func(x *pubView) bool {
		of := k.layers[x.pv.ChangeID]
		return of != nil && x.lostTyped(of.typed)
	})
}

// lostTyped reports whether one of the names typed (reviewerPick) is not a row of ps.
func (ps *pubView) lostTyped(typed []string) bool {
	for _, k := range typed {
		if !slices.ContainsFunc(ps.pv.Reviewers, func(r readmodel.PublishReviewer) bool { return reviewerPick(r.Team, r.Name.String()) == k }) {
			return true
		}
	}
	return false
}

// keepPub is what the open confirmation screen's user chose.
func (m *Model) keepPub() *pubKeep {
	ps := viewOf[*pubView](m)
	if ps == nil {
		return &pubKeep{}
	}
	return ps.choices()
}

// choices is what the user chose on ps.
func (ps *pubView) choices() *pubKeep {
	k := &pubKeep{draft: ps.draft, taskOff: ps.taskOff, hadLink: ps.pv.TaskLink != "", picks: map[string]bool{}}
	for _, r := range ps.pv.Reviewers {
		if r.CanPick() {
			k.picks[reviewerPick(r.Team, r.Name.String())] = r.Selected
		}
		if r.Source == readmodel.SourceTyped {
			k.typed = append(k.typed, reviewerPick(r.Team, r.Name.String()))
		}
	}
	if ps.st != nil {
		k.layers, k.stack, k.hadStack = map[string]*pubKeep{}, ps.st.on, ps.st.pv.CanStack
		for _, x := range ps.st.layers {
			k.layers[x.pv.ChangeID] = x.choices()
		}
	}
	return k
}

// prepare reads the confirmation screen of the open change.
func (m *Model) prepare(again bool, keep *pubKeep, note string) tea.Cmd {
	if m.opt.Publish == nil || m.ov == nil {
		return nil
	}
	q := confirmAsk{again: again, keep: keep, note: note}
	// Not on show and with no choices to keep, it is under the group's screen: the item's is
	// opened anew.
	if ps := viewOf[*pubView](m); ps != nil && (m.top() == view(ps) || keep != nil) {
		q.old = ps
	}
	return m.askConfirm(readmodel.ScreenPublish, q)
}

// pubFlow is how the confirmation screen goes (confirm_flow.go).
func pubFlow() *confirmFlow {
	return &confirmFlow{
		view: reflect.TypeFor[*pubView](), reading: tPubAsking,
		open: openPub,
		same: func(v, old confirmScreen) bool {
			return v.(*pubView).sameAs(old.(*pubView))
		},
		refuse: refusePub,
		failed: func(m *Model, old confirmScreen, err error) tea.Cmd {
			if ps, ok := old.(*pubView); ok {
				ps.reads, ps.unread = max(ps.reads-1, 0), true
				m.dropFailed(ps, err)
				return nil
			}
			m.setErr(err)
			return nil
		},
		ask: func(m *Model, v confirmScreen, yes func() tea.Cmd) tea.Cmd {
			n := 0
			for _, x := range v.(*pubView).parts() {
				n += x.pv.BodyThreads
			}
			return m.askUnresolved(n, v, yes)
		},
		approve: func(m *Model, v confirmScreen) func(context.Context) (readmodel.SyncResult, error) {
			// What is approved is the values the screen showed, as plain strings of the use case.
			in, p := app.ApproveInputOf(v.(*pubView).chosenPreview()), m.opt.Publish
			return func(ctx context.Context) (readmodel.SyncResult, error) {
				_, err := p.Approve(ctx, me, in)
				return readmodel.SyncResult{}, err
			}
		},
		ended: pubEnded,
	}
}

// openPub is the screen of what was read, with the choices kept, and what goes on of old.
func openPub(m *Model, msg confirmReadMsg, got confirmRead, old confirmScreen) (confirmScreen, string, error) {
	if got.err != nil {
		return nil, "", got.err
	}
	pv := got.screen.(readmodel.PublishPreview)
	ps := newPubView(pv)
	was, _ := old.(*pubView)
	keep, note := msg.keep, msg.note
	if keep != nil {
		if msg.reread {
			keep = was.choices() // (with what was chosen while it was read)
		}
		keep.put(ps)
		if keep.lost(ps) {
			lost := tPubLostTyped.In(m.lang)
			if note == "" {
				note = lost
			} else {
				note = tPubNoteJoin.F(m.lang, note, lost)
			}
		}
	}
	switch {
	case was == nil:
	case ps.st == nil && was.st == nil:
		ps.goOn(was)
	case ps.st != nil && was.st != nil:
		ps.st.follow(was.st)
	}
	return ps, note, nil
}

// put puts the choices k on ps, a screen just read.
func (k *pubKeep) put(ps *pubView) {
	if ps.st != nil {
		if k.hadStack && ps.st.pv.CanStack {
			ps.st.on = k.stack
		}
		for _, x := range ps.st.layers {
			if of := k.layers[x.pv.ChangeID]; of != nil {
				of.put(x)
			}
		}
		return
	}
	ps.draft = k.draft
	if k.hadLink {
		ps.taskOff = k.taskOff
	}
	for i := range ps.pv.Reviewers {
		r := &ps.pv.Reviewers[i]
		if on, ok := k.picks[reviewerPick(r.Team, r.Name.String())]; ok && r.CanPick() {
			r.Selected = on
		}
	}
}

// send sends the outbox (on start, ctrl+r, after an approval, r).
func (m *Model) send() tea.Cmd {
	if m.opt.Publish == nil || m.sending {
		return nil
	}
	m.sending = true
	if m.gh.follow.busy {
		// It may be fetching a base, holding the send lock: the send would find it busy,
		// and what was approved would stay. It goes at its end (gotFollowed).
		m.gh.follow.send = true
		return nil
	}
	return m.startSend()
}

// startSend is send's own (m.sending is set).
func (m *Model) startSend() tea.Cmd {
	p := m.opt.Publish
	return func() tea.Msg {
		res, err := p.Send(m.ctx)
		return sendMsg{res: res, err: err}
	}
}

func (m *Model) gotSend(msg sendMsg) tea.Cmd {
	if msg.follow {
		m.following = false
	} else {
		m.sending = false
	}
	var again tea.Cmd
	if m.sendAgain && !msg.follow {
		m.sendAgain = false
		again = m.send() // (its end is what closes the screen of a merge asked)
	}
	waited := len(msg.res.Waiting) > 0
	if again == nil {
		m.mergeWaited(msg)
	}
	left := m.cardOf(msg.res)
	// (One that did not look keeps it; a merge just seen has it looked for.)
	m.branchWaits = msg.res.BranchWaits || len(left) > 0 || m.branchWaits && (msg.follow || msg.res.Busy || msg.err != nil)
	// Whether this send said something: the line before it is kept when it did not, and
	// the revocations not recorded are never joined to it (#237).
	prev, prevErr := m.status, m.isErr
	m.status = ""
	switch {
	case msg.err != nil:
		m.setErr(msg.err)
	case len(msg.res.Published) > 0:
		m.sayPublished(msg.res)
	case msg.res.PRNumber > 0:
		did := tPubMade
		if msg.res.PRFound {
			did = tPubFound
		}
		m.setStatus(did.F(m.lang, msg.res.PRNumber, oneLine(msg.res.PRURL)))
	case len(msg.res.Branches) > 0 && len(msg.res.Merged) == 0 && msg.res.Stopped == "":
		// GitHub's branch of a merge made before, sent again (#258).
		line, bad := readmodel.CleanupResult{Changes: msg.res.Branches}.Line(m.lang)
		m.setStatus(line)
		m.isErr = bad
		m.cleaned = append(m.cleaned, msg.res.Branches...) // (for the card)
	case msg.res.Stopped != "":
		m.setErr(errors.New(msg.res.Stopped))
	case msg.res.Busy:
		m.setStatus(tPubBusy.In(m.lang))
	case len(msg.res.Merged) > 0:
		m.setStatus(mergedLine(m.lang, msg.res, left))
	case len(msg.res.Reviewed) == 1 && msg.res.Review != nil:
		// With what it sent; of more than one review, only that they were sent.
		m.setStatus(reviewSentLine(m.lang, *msg.res.Review))
	case len(msg.res.Reviewed) > 0 && msg.res.Stacked:
		// openspec/changes/archive/2026-12-06-review-others design-review.md 2 章.
		m.setStatus(tPubStacked.In(m.lang))
	case len(msg.res.Reviewed) > 0:
		m.setStatus(tPubReviewed.In(m.lang))
	case len(msg.res.PushOnly) > 0 && len(msg.res.PushOnly) == len(msg.res.Responded):
		m.setStatus(tPubPushed.In(m.lang)) // no reply went (#329)
	case len(msg.res.Responded) > 0 && msg.res.Stacked:
		// openspec/changes/archive/2026-12-06-review-others design-pending.md 4 章.
		m.setStatus(tPubStackedOpen.In(m.lang))
	case len(msg.res.Responded) > 0:
		m.setStatus(tPubResponded.In(m.lang))
	case len(msg.res.Artifacts) == 1:
		a := msg.res.Artifacts[0]
		m.setStatus(tArtPutDone.F(m.lang, oneLine(a.Name), a.Number))
	case len(msg.res.Artifacts) > 1:
		n := len(msg.res.Artifacts)
		m.setStatus(tArtPutDoneMany.N(m.lang, n, n))
	case waited:
		m.setStatus(tMergeWaiting.In(m.lang))
	}
	if m.card != nil && m.isErr && m.status != "" {
		m.card.also = append(m.card.also, m.status)
	}
	if n := msg.res.RevokeFailed; n > 0 {
		m.sayOfRevokes(tPubRevokeFailed.N(m.lang, n, n))
	}
	if msg.res.RevokesNearFull {
		m.sayOfRevokes(tPubRevokesNearFull.In(m.lang))
	}
	if m.status == "" {
		m.status, m.isErr = prev, prevErr
	}
	// What was sent is read back from GitHub at once (design.md 6.4).
	cmds := []tea.Cmd{m.reload(), m.followMerges(msg), again}
	if len(msg.res.Merged) > 0 && m.opt.Cleanup != nil {
		// How GitHub's branch went is said with what is cleaned up here.
		m.branches = append(m.branches, msg.res.Branches...)
		cmds = append(cmds, m.clean())
	}
	if len(msg.res.Merged) > 0 && msg.follow {
		// The branches on GitHub are the next send's: the topmost's once the layer left is
		// read to be on the base (gotSync).
		if m.sending {
			m.sendAgain = true
		} else {
			cmds = append(cmds, m.send())
		}
	}
	for _, x := range left {
		if x.change != "" {
			cmds = append(cmds, m.syncWith(x.change, false, app.SyncOptions{Auto: true, Force: true}))
		}
	}
	sent := append(append([]string{}, msg.res.Responded...), msg.res.Reviewed...)
	for _, a := range msg.res.Artifacts {
		if !slices.Contains(sent, a.ChangeID) {
			sent = append(sent, a.ChangeID)
		}
	}
	for _, id := range sent {
		cmds = append(cmds, m.syncWith(id, false, app.SyncOptions{Auto: true, Force: true}))
	}
	return tea.Batch(cmds...)
}

// sayOfRevokes adds to the send's line (and the merge's card) a note of the list of the
// revoked: the approvals done not recorded in it (SendResult.RevokeFailed, #237), or the
// list near its limit (RevokesNearFull, #239). With nothing else said, it is the line, as
// an error.
func (m *Model) sayOfRevokes(note string) {
	if m.card != nil {
		m.card.also = append(m.card.also, note)
	}
	if m.status == "" {
		m.status, m.isErr = note, true
		return
	}
	m.status = tPubNoteJoin.F(m.lang, m.status, note)
}

func (ps *pubView) keys(m *Model) string {
	l := m.lang
	if ps.st != nil {
		return ps.stackKeys(m)
	}
	if ps.add != nil {
		return tAddNameKeys.In(l)
	}
	if ps.revOn {
		return tPubKeysRev.In(l)
	}
	if ps.showDiff {
		return tPubKeysDiff.In(l)
	}
	// t Asana, a add, m drawn/raw are in ? (design-screens.md 2.6), and D, which its own
	// line tells.
	switch {
	case ps.pv.Unreviewed > 0:
		return tPubKeysUnrev.In(l)
	case m.width < pubKeysWide:
		return tPubKeysNarrow.In(l)
	}
	return tPubKeys.In(l)
}

// pubKeysWide is the width from which tPubKeys fits on the keys' line.
const pubKeysWide = 84

func (*pubView) help(m *Model) []string { return helpOf(m, tPubHelp) }

// showsMD: the body, drawn or raw (m), and not the unreviewed diff in its place.
func (ps *pubView) showsMD(*Model) bool { return !ps.cur().showDiff }

func (ps *pubView) title(m *Model) string {
	if ps.st != nil {
		return ps.stackTitle(m)
	}
	if ps.pv.Reapprove {
		return tPubTitleAgain.In(m.lang) + oneLine(ps.pv.Repo)
	}
	return tPubTitle.In(m.lang) + oneLine(ps.pv.Repo)
}

// pubPinHeight is the least height of the terminal at which what is sent is kept at the foot
// (local-canvas design-publish.md 1.2): under it, it is only the last section.
const pubPinHeight = 12

func (ps *pubView) lines(m *Model, w, room int) []string {
	if ps.st != nil {
		return ps.stackLines(m, w, room)
	}
	lines := ps.all(m, w)
	var pin []string
	if !ps.showDiff && len(lines) > room && m.height >= pubPinHeight {
		// What is sent stays at the foot, the rest scrolls above it.
		if p := ps.sendPin(m.lang, w); len(p) < room {
			pin, room = p, room-len(p)
			lines = lines[:len(lines)-len(ps.sendSection(m.lang, w))]
		}
	}
	ps.pin = len(pin)
	if !ps.showDiff {
		switch {
		case ps.add != nil:
			// The + line and why under it (two lines) are kept on the screen.
			ps.off = showLines(ps.off, ps.addLine, 2, room)
		case ps.revOn:
			ps.off = showLines(ps.off, ps.revLine, 1, room)
		}
	}
	lines = scrolled(lines, &ps.off, room)
	if len(pin) == 0 {
		return lines
	}
	out := append([]string{}, lines[:min(room, len(lines))]...)
	for len(out) < room {
		out = append(out, "")
	}
	return append(out, pin...)
}

// page is how many of the screen's lines scroll by at once.
func (ps *pubView) page(m *Model) int { return max(m.room(ps.keys(m))-ps.pin, 1) }

// all are the screen's lines, unscrolled (they note the lines of the reviewers' cursor and
// of +).
func (ps *pubView) all(m *Model, w int) []string {
	pv, l := ps.pv, m.lang
	label := func(k, v string) string { return " " + fit(k, 10) + " " + v }
	var out []string
	out = append(out, label("GitHub", tPubAs.F(l, oneLine(pv.Viewer))))
	where := tPubNoRemote.In(l)
	if pv.RemoteHas {
		where = tPubRemoteAdvance.F(l, oneLine(pv.Head), shortOID(pv.RemoteOID))
	}
	if to := label(tPubPushTo.In(l), oneLine(pv.PushURL)); cellWidth(to)+2+cellWidth(where) <= w {
		out = append(out, to+"  "+where)
	} else {
		const under = "            " // (what does not fit is not cut: it is approved)
		url := wrap(oneLine(pv.PushURL), under, w)
		url[0] = label(tPubPushTo.In(l), strings.TrimPrefix(url[0], under))
		out = append(append(out, url...), wrap(where, under, w)...)
	}
	from := oneLine(pv.BaseRef)
	if ps.baseNote != "" {
		from = ps.baseNote
	}
	base := oneLine(pv.Base) + " @ " + shortOID(pv.BaseOID) + " (" + from + ")"
	out = append(out, label("base", base))
	for _, wn := range pv.Warnings {
		out = append(out, "            "+stWarn.Render("⚠ "+wn.String()))
	}
	out = append(out, label("head", oneLine(pv.Head)+" @ "+shortOID(pv.HeadOID)))
	box := "[ ]"
	if ps.draft {
		box = "[x]"
	}
	out = append(out, spread(label(tPubKind.In(l), tPubDraftBox.F(l, box)), tPubDraftToggle.In(l), w))
	out = append(out, label(tPubTitleLabel.In(l), oneLine(pv.Title)))
	out = append(out, ps.taskLines(l, label, w)...)
	out = append(out, ps.reviewerLines(l, len(out), w)...)
	if pv.Reapprove && len(pv.Changed) > 0 {
		out = append(out, rule(tPubChangedRule.In(l), w))
		for _, c := range pv.Changed {
			out = append(out, "   "+c.String())
		}
	}
	if ps.showDiff {
		return append(out, unreviewedLines(l, pv.UnreviewedOf, ps.diff, ps.diffErr, w)...)
	}
	out = append(out, rule(tPubCommitsRule.F(l, len(pv.Commits)), w))
	for _, c := range pv.Commits {
		out = append(out, pubCommitLine(l, c, w))
	}
	out = append(out, pushRunLines(l, pv.PushRuns, pv.MorePushRuns, w)...)
	// The notes come before the body, which may be long. The same words approval show prints
	// (readmodel.ApprovalOfLinked).
	if ps.layer { // (the rest is told once for all of them)
		out = append(out, confirmNoteLines(l, readmodel.BodyNotes(pv.BodyThreads), 0, w)...)
	} else {
		out = append(out, confirmNoteLines(l, readmodel.PublishNotes(pv.BodyThreads, pv.Local, pv.Unresolved, pv.Unreviewed), pv.BodyThreads, w)...)
	}
	if body := ps.body(); strings.TrimSpace(body.String()) == "" {
		out = append(out, rule(tPubBodyRule.In(l), w), stDim.Render(tPubNoBody.In(l)))
	} else {
		// Drawn as GitHub will show it, or raw with m: what is approved is the raw text.
		hint := tOvDrawnHint
		if m.pubRaw {
			hint = tOvRawHint
		}
		out = append(out, rule(tPubBodyRule.In(l)+hint.In(l), w))
		// (all of it: what it hides would be approved unseen)
		out = append(out, mdLinesWhole(m, body, "   ", w, m.pubRaw)...)
	}
	if ps.layer {
		return out
	}
	return append(out, ps.sendSection(l, w)...)
}

// pubSubjectLeast is the least a commit's subject is cut to before what is said after it is
// said shorter.
const pubSubjectLeast = 20

// pubCommitLine is a commit the push sends: ⚠ before one not reviewed, the accepted plan it
// was linked after behind its subject (local-canvas design-publish.md 1.1). Without the
// room, the plan's thread goes first, then the subject's end, then the words of ⚠.
func pubCommitLine(l i18n.Lang, c readmodel.PublishCommit, w int) string {
	head := "   "
	if c.Unreviewed {
		head = " ⚠ "
	}
	head += shortOID(c.OID) + "  "
	subject := oneLine(c.Subject)
	plans := []string{""}
	if n := len(c.Plans); n > 0 {
		p := c.Plans[0]
		plans = []string{"  " + tPubAfterPlan.F(l, gl().Agent, p.Version)}
		if n > 1 {
			plans = []string{"  " + tPubAfterPlans.F(l, gl().Agent, p.Version, n-1)}
		} else if p.Thread != "" {
			plans = []string{"  " + tPubAfterPlanIn.F(l, gl().Agent, p.Version, short(oneLine(p.Thread))), plans[0]}
		}
	}
	whys := []string{""}
	if c.Unreviewed {
		whys = []string{tPubUnrevCommit.In(l), ""}
	}
	line := func(why, plan string, room int) string {
		s := cut(head+subject, room)
		if c.Unreviewed {
			s = stWarn.Render(s)
		}
		if why != "" {
			s += stDim.Render(why)
		}
		if plan != "" {
			// Never drawn as a subject is: the agent writes those, and could word one as the mark
			// (faint, so that it shows without colors too).
			s += stProposal.Faint(true).Render(plan)
		}
		return s
	}
	for _, why := range whys {
		// The whole subject first, then one cut.
		for _, least := range []int{cellWidth(subject), min(cellWidth(subject), pubSubjectLeast)} {
			for _, plan := range plans {
				if room := w - cellWidth(why) - cellWidth(plan); cellWidth(head)+least <= room {
					return line(why, plan, room)
				}
			}
		}
	}
	plan := plans[len(plans)-1]
	return cut(line("", plan, max(w-cellWidth(plan), cellWidth(head))), w)
}

// sends are what the approval sends, as the user's choices are now (the operations of
// app.Publish.Approve): the push, the pull request, the reviews asked for.
func (ps *pubView) sends(l i18n.Lang) []string {
	pv := ps.pv
	push := tPubSendPush.N(l, len(pv.Commits), len(pv.Commits))
	if pv.RemoteHas && pv.RemoteOID == pv.HeadOID {
		push = tPubSendNoPush.In(l) // (the branch is there already)
	}
	pr := tPubSendPR
	if ps.draft {
		pr = tPubSendDraft
	}
	out := []string{push, pr.In(l)}
	if n := pickedCount(pv.Reviewers, func(r readmodel.PublishReviewer) bool { return r.Selected }); n > 0 {
		out = append(out, tPubSendAsk.N(l, n, n))
	}
	return out
}

// sendSection is the screen's last section: what is sent.
func (ps *pubView) sendSection(l i18n.Lang, w int) []string {
	out := []string{rule(tPubSends.In(l), w)}
	for _, s := range joinWrapped(ps.sends(l), tSep.In(l), max(w-3, 1)) {
		out = append(out, "   "+s)
	}
	return out
}

// sendPin is sendSection kept at the foot of a screen that scrolls: named on its line, not
// by a rule.
func (ps *pubView) sendPin(l i18n.Lang, w int) []string {
	head := tPubSendsPin.In(l)
	pad := strings.Repeat(" ", cellWidth(head))
	var out []string
	for _, s := range joinWrapped(ps.sends(l), tSep.In(l), max(w-cellWidth(head), 1)) {
		if len(out) == 0 {
			out = append(out, stHeader.Render(head)+s)
			continue
		}
		out = append(out, pad+s)
	}
	return out
}

// reviewerLines are the section of who to ask to review once the pull request is made
// (openspec/changes/archive/2026-12-05-request-reviewers design.md 9.1), starting on line at of the screen.
func (ps *pubView) reviewerLines(l i18n.Lang, at, w int) []string {
	rows := ps.pv.Reviewers
	n := pickedCount(rows, func(r readmodel.PublishReviewer) bool { return r.Selected })
	out := []string{rule(tPubAskRule.F(l, n), w)}
	ps.revSel = max(min(ps.revSel, len(rows)-1), 0)
	for i, r := range rows {
		cur := ps.revOn && i == ps.revSel
		if cur {
			ps.revLine = at + len(out)
		}
		out = append(out, reviewerLine(l, r.Name, r.Source, r.Team, r.Selected, r.CanPick(), r.Why.String(), cur, w))
	}
	if len(rows) == 0 {
		out = append(out, stDim.Render(tPubNoReviewers.In(l)))
	}
	if ps.add != nil {
		ps.addLine = at + len(out)
		out = append(out, ps.add.lines(l, w)...)
	}
	return out
}

// revKey handles a key in the reviewers' section.
func (ps *pubView) revKey(m *Model, s string) tea.Cmd {
	rows := ps.pv.Reviewers
	switch s {
	case "r", "esc":
		ps.revOn = false
	case "j", "down":
		ps.revSel = min(ps.revSel+1, max(len(rows)-1, 0))
	case "k", "up":
		ps.revSel = max(ps.revSel-1, 0)
	case "space", " ":
		if len(rows) == 0 {
			return nil
		}
		r := &rows[ps.revSel]
		if !r.CanPick() {
			m.setStatus(tPubCannotPick.F(m.lang, r.Why.String()))
			return nil
		}
		r.Selected = !r.Selected
	case "a":
		ps.add = &nameInput{}
	case "+":
		m.keyMoved(tPubMovedAdd, "a")
	}
	return nil
}

// nameKey handles a key on the a line of the screen to publish.
func (ps *pubView) nameKey(m *Model, s string) tea.Cmd {
	return m.nameKey(&ps.add, s, ps.pv.ChangeID, false, func(n review.ReviewerName) (bool, string) {
		for i := range ps.pv.Reviewers {
			r := &ps.pv.Reviewers[i]
			if r.Team != n.Team || !strings.EqualFold(r.Name.String(), n.Name) {
				continue
			}
			if !r.CanPick() {
				return true, tPubNameCannot.F(m.lang, r.Why.String())
			}
			r.Selected, ps.revSel = true, i
			return true, ""
		}
		return false, ""
	})
}

// pushRunLines are the hooks and git settings that run on push (design.md 3.7・7.5). The
// repository's are marked, a sandboxed agent can change them, and those that run a command
// say so; the usual ones (every clone's remote url and fetch, the user's includes) are
// dimmed at the end so that the marks are not ones the user learns to skip. Only how they
// are shown: all of them are listed and in the approval.
func pushRunLines(l i18n.Lang, runs []readmodel.PushRun, more, w int) []string {
	out := []string{rule(tPubRunsRule.In(l), w)}
	if len(runs) == 0 {
		return append(out, stDim.Render(tPubNone.In(l)))
	}
	usualShown := false
	for _, r := range runs {
		var line, where string
		if r.Kind == "hook" {
			line = tPubHook.F(l, oneLine(r.Name), oneLine(r.Value))
		} else {
			v := oneLine(r.Value)
			if r.Hidden {
				v = tPubHidden.In(l)
			}
			line = tPubSetting.F(l, oneLine(r.Name), v)
			where = "(" + r.Scope + " " + oneLine(r.Origin) + ")"
		}
		if r.Usual {
			if !usualShown {
				out = append(out, stDim.Render(tPubUsual.In(l)))
				usualShown = true
			}
			out = append(out, stDim.Render(cut(line+"  "+where, w)))
			continue
		}
		if r.InRepo {
			mark := tPubInRepo.In(l)
			if r.Command {
				mark = tPubInRepoCommand.In(l)
			}
			out = append(out, stWarn.Render(cut(line, w)))
			out = append(out, stWarn.Render(cut(mark+" "+where, w)))
			continue
		}
		out = append(out, cut(line, w))
		if where != "" {
			out = append(out, stDim.Render(cut("           "+where, w)))
		}
	}
	if more > 0 {
		out = append(out, stDim.Render(tPubMore.F(l, more)))
	}
	return out
}

// unreviewedLines are the lines of the unreviewed commits' diff d (from from), or of why
// it is not there.
func unreviewedLines(l i18n.Lang, from string, d *readmodel.Diff, derr string, w int) []string {
	return unreviewedLinesIn(l, from, d, derr, w, nil, nil)
}

// unreviewedLinesIn is unreviewedLines with the code drawn by look (nil: none), code(i) its
// colours in the i-th file.
func unreviewedLinesIn(l i18n.Lang, from string, d *readmodel.Diff, derr string, w int, look *codeLook, code func(i int) codeSpans) []string {
	out := []string{rule(tPubUnrevRule.F(l, shortOID(from)), w)}
	switch {
	case derr != "":
		return append(out, stErr.Render(" "+derr))
	case d == nil:
		return append(out, tListLoading.In(l))
	}
	for fi, f := range d.Files {
		p := oneLine(f.Path)
		if f.OldPath != "" {
			p = oneLine(f.OldPath) + own(" → ") + p
		}
		out = append(out, stHeader.Render(" "+statusLetter(f.Status)+" "+p))
		if f.Binary {
			out = append(out, stDim.Render(tPubBinary.In(l)))
		}
		var spans codeSpans
		if look != nil {
			spans = code(fi)
		}
		for hi, h := range f.Hunks {
			out = append(out, stHunk.Render(cut("   @@ -"+itoa(h.OldStart)+","+itoa(h.OldLines)+" +"+itoa(h.NewStart)+","+itoa(h.NewLines)+" @@", w)))
			for li, l := range h.Lines {
				if look != nil {
					_, sign := lineNums(row{line: l})
					out = append(out, look.line(l.Kind, "   ", sign, l.Text, spans.at(hi, li), w))
					continue
				}
				text := expandTabs(l.Text)
				switch l.Kind {
				case "add":
					out = append(out, stAdd.Render(cut("   +"+text, w)))
				case "del":
					out = append(out, stDel.Render(cut("   -"+text, w)))
				default:
					out = append(out, cut("    "+text, w))
				}
			}
		}
	}
	return out
}

// grabbing: a name is being typed on the a line.
func (ps *pubView) grabbing() bool { return ps.cur().add != nil && !ps.busy }

// grab takes the keys while a name is typed on the a line: its letters are not the keys
// that move (H, L, g, motion.go).
func (ps *pubView) grab(m *Model, k tea.KeyPressMsg) (tea.Cmd, bool) {
	if !ps.grabbing() {
		return nil, false
	}
	return ps.key(m, k.String()), true
}

func (ps *pubView) key(m *Model, s string) tea.Cmd {
	if ps.busy {
		return nil // approving: what comes of it closes the screen
	}
	if ps.st != nil {
		return ps.stackKey(m, s)
	}
	return ps.ownKey(m, s)
}

// ownKey is a key of the screen of one pull request, a layer's of several too.
func (ps *pubView) ownKey(m *Model, s string) tea.Cmd {
	if ps.add != nil {
		return ps.nameKey(m, s)
	}
	if m.confirmHeld(s, "y", "D", "t", "r", "a", "space", " ") {
		return nil // opened from outside a moment ago (remote_keys.go)
	}
	if ps.revOn && !ps.showDiff {
		return ps.revKey(m, s)
	}
	switch s {
	case "esc", "q":
		m.drop(ps)
		m.setStatus(tCancelled.In(m.lang))
	case "j", "down":
		ps.off++
	case "k", "up":
		ps.off = max(ps.off-1, 0)
	case "ctrl+d":
		ps.off += ps.page(m) / 2
	case "ctrl+u":
		ps.off = max(ps.off-ps.page(m)/2, 0)
	case "ctrl+f":
		ps.off += ps.page(m)
	case "ctrl+b":
		ps.off = max(ps.off-ps.page(m), 0)
	case "D":
		ps.draft = !ps.draft
	case "t":
		if ps.pv.TaskLink != "" {
			ps.taskOff = !ps.taskOff
		}
	case "m":
		// The confirmation keeps its own choice (design-review.md 8 章), not Model.raw.
		m.pubRaw = !m.pubRaw
		m.setStatus(rawWord(m, m.pubRaw))
	case "d":
		if ps.pv.Unreviewed == 0 && !ps.showDiff {
			m.setStatus(tPubNoUnreviewed.In(m.lang))
			return nil
		}
		ps.showDiff, ps.off = !ps.showDiff, 0
		if ps.showDiff && ps.diff == nil {
			of, p := ps.diffOf(), m.opt.Publish
			return func() tea.Msg {
				d, err := p.UnreviewedDiff(m.ctx, of.change, of.base)
				return pubDiffMsg{change: of.change, Reply: late.Of(of, diffRead{d: d, err: err})}
			}
		}
	case "r":
		if !ps.showDiff {
			ps.revOn = true
		}
	case "a":
		if !ps.showDiff {
			ps.add = &nameInput{}
		}
	case "+":
		// (what a is, before: + on the screen to send puts everything in)
		if !ps.showDiff {
			m.keyMoved(tPubMovedAdd, "a")
		}
	case "s":
		if !ps.layer {
			m.setStatus(tPubStackNotHere.In(m.lang))
		}
	case "e", "c":
		if ps.rereading() {
			// e would open on the texts before what was accepted on c's screen, and c's screen
			// would be under this one read again.
			m.setStatus(tBodyReading.In(m.lang))
			return nil
		}
		if s == "e" {
			return ps.openDescription(m)
		}
		ps.stale = true
		m.openBody("")
	case "y":
		return m.confirmYes(ps)
	}
	return nil
}

// pubEnded closes the screen of the change approved (or reads it again).
func pubEnded(m *Model, v confirmScreen, msg confirmDoneMsg) tea.Cmd {
	ps, _ := v.(*pubView)
	if ps != nil && ps == viewOf[*pubView](m) && msg.id == m.changeID && shownAgain(msg.err) {
		return m.prepare(ps.pv.Reapprove, m.keepPub(), againNote(m.lang, msg.err))
	}
	if ps != nil {
		m.drop(ps)
	}
	if msg.err != nil {
		m.setErr(msg.err)
		return m.reload()
	}
	m.setStatus(tApprovedSending.In(m.lang))
	return tea.Batch(m.reload(), m.send())
}

// shownAgain reports whether an approval refused with err opens its screen again with
// what is there now, err said (#43): what changed after the screen was confirmed (the
// drafts, git's settings and hooks, the names offered), not a state that stops it.
func shownAgain(err error) bool {
	return errors.Is(err, app.ErrChanged) || errors.Is(err, app.ErrTooManyPushRuns) || errors.Is(err, app.ErrPickedUnknown)
}

// againNote is what the screen opened again says of err.
func againNote(l i18n.Lang, err error) string {
	return tAgainNote.F(l, termsafe.String(i18n.Message(l, err)))
}

// openDescription opens the title and the description in the input ("題\n\n本文"): saving
// writes them through the use case and reads the screen again.
func (ps *pubView) openDescription(m *Model) tea.Cmd {
	pv := ps.pv
	return m.openInput(inputState{kind: inDescription, title: tPubEditTitle.In(m.lang),
		initial: pv.Title.String() + "\n\n" + pv.Body.String(), change: pv.ChangeID, base: pv.Base.String(), head: pv.Head.String()})
}

// splitDescription reads "題\n\n本文" back.
func splitDescription(s string) (title, body string) {
	title, body, _ = strings.Cut(s, "\n")
	body = strings.TrimPrefix(body, "\r")
	body = strings.TrimPrefix(strings.TrimPrefix(body, "\n"), "\r\n")
	return strings.TrimRight(title, "\r"), body
}

// saveDescription writes the description the input holds.
func (m *Model) saveDescription(text string) tea.Cmd {
	title, body := splitDescription(text)
	if err := review.ValidateTitle(title); err != nil {
		m.setErr(err)
		return nil
	}
	if err := review.ValidateDescription(body); err != nil {
		m.setErr(err)
		return nil
	}
	m.input.saving = true
	id, rv, lane := m.input.change, m.opt.Review, m.opt.Lane
	shown := app.TextsShown{Base: m.input.base, Head: m.input.head}
	keep := m.keepPub()
	ps := viewOf[*pubView](m)
	again := ps != nil && ps.pv.Reapprove
	done, at := tPubEdited.In(m.lang), m.askedHere()
	return func() tea.Msg {
		_, err := rv.SaveDescription(m.ctx, me, lane, id, &title, &body, shown)
		return doneMsg{status: done, err: err, saved: true,
			after: func(m *Model) { m.input = nil },
			then: func(m *Model) tea.Cmd {
				return m.askedFrom(at, func(m *Model) tea.Cmd {
					if v := viewOf[*sendView](m); v != nil && v.change == id {
						return v.drafted(m)
					}
					return m.prepare(again, keep, "")
				})
			}}
	}
}

// nbsp is a space wrap does not break a line at.
const nbsp = "\u00a0"

// keepWords is s with its spaces such that wrap and reflow break it only after a sep
// (" ・ "): overviewLines turns nbsp back into spaces once the lines are folded.
func keepWords(s, sep string) string {
	keep := func(s string) string { return strings.ReplaceAll(s, " ", nbsp) }
	return strings.ReplaceAll(keep(s), keep(sep), keep(strings.TrimSuffix(sep, " "))+" ")
}

// overviewOutbox are the overview's lines of the latest approval: the progress, and what
// the user can do with a held or failed operation. An answer all sent is told by the GitHub
// part (sentLines).
func (m *Model) overviewOutbox(w int) []string {
	ov, l := m.ov, m.lang
	if len(ov.Outbox) == 0 || m.respondSent() {
		return nil
	}
	var parts []string
	var notes []string
	of, nth := map[string]int{}, map[string]int{}
	for _, o := range ov.Outbox {
		of[o.Kind]++
	}
	for _, o := range ov.Outbox {
		nth[o.Kind]++
		name := opName(l, o, nth[o.Kind], of[o.Kind])
		mark, said := "", ""
		switch o.State {
		case "done":
			mark = " ✓"
			if o.PRNumber > 0 {
				mark += " #" + itoa(o.PRNumber) + " " + oneLine(o.PRURL)
			}
		case "pending":
			mark = own(" …")
			if o.Verify {
				said = tOutboxVerify.In(l)
				mark = tOutboxVerifyM.In(l)
			}
		case "sending":
			mark = tOutboxSending.In(l)
		case "waiting":
			mark = tOutboxWaiting.In(l)
		case "held":
			mark = tOutboxHeld.In(l)
		case "failed":
			mark = tOutboxFailed.In(l)
		case "discarded":
			mark = tOutboxDropped.In(l)
		}
		if sep := tSep.In(l); o.Kind == "submit_review" && strings.Contains(name, sep) {
			// The mark's sign stays with the counts; the words of a long mark may fold.
			name, mark = keepWords(name, sep), strings.Replace(mark, " ", nbsp, 2)
		}
		parts = append(parts, name+mark)
		// What the progress line says already, or a note said once, is not said again.
		if msg := o.Message.String(); msg != "" && o.State != "done" && msg != said && !slices.Contains(notes, msg) {
			notes = append(notes, msg)
		}
		if warn := "⚠ " + o.Warning.String(); o.Warning != "" && !slices.Contains(notes, warn) {
			notes = append(notes, warn)
		}
	}
	title, again := tOutboxPublish.In(l), "P"
	layers := ov.State == "published" && ov.Outbox[0].Approval == string(outbox.ApprovalPublishStack)
	switch {
	case m.responding():
		title, again = tOutboxRespond.In(l), "S"
	case m.reviewing():
		title, again = tOutboxReview.In(l), "S"
	case m.merging():
		title, again = "merge", "M"
	case m.editing():
		title, again = tOutboxEdit.F(l, ov.PRNumber), "E"
	}
	parts[len(parts)-1] += m.approvalMark()
	out := []string{rule(title, w)}
	for i, s := range joinWrapped(parts, own(" → "), max(w-3, 1)) {
		ls := wrap(s, "   ", w)
		if i == 0 {
			ls[0] = strings.TrimPrefix(ls[0], "  ")
		}
		out = append(out, ls...)
	}
	for _, n := range notes {
		out = append(out, wrap(n, "   ", w)...)
	}
	if m.publishSent() {
		out = append(out, wrap(tOutboxRecorded.In(l), "   ", w)...)
	}
	switch {
	case m.stuck() && m.merging() && ov.State == "closed":
		out = append(out, stWarn.Render(cut(tOutboxStuckMerged.In(l), w)))
	case m.stuck() && layers:
		out = append(out, stWarn.Render(cut(tOutboxStuckLayers.In(l), w)))
	case m.stuck() && m.sendLeft() && !m.fromGroup:
		out = append(out, stWarn.Render(cut(tOutboxLeft.In(l), w)))
	case m.stuck():
		out = append(out, stWarn.Render(cut(tOutboxStuck.F(l, again), w)))
	}
	return out
}

// stuck reports whether the latest approval has a held or failed operation.
func (m *Model) stuck() bool {
	if m.ov == nil {
		return false
	}
	for _, o := range m.ov.Outbox {
		if o.State == "held" || o.State == "failed" {
			return true
		}
	}
	return false
}

func (m *Model) failed() bool {
	if m.ov == nil {
		return false
	}
	for _, o := range m.ov.Outbox {
		if o.State == "failed" {
			return true
		}
	}
	return false
}

// sendLeft reports whether an approval of what one's own pull request sends has something
// held or failed: it is approved again, or given up, on the list of it (send.go).
func (m *Model) sendLeft() bool {
	ov := m.ov
	if ov.State != "published" || isTheirs(ov.BoardItem) {
		return false
	}
	return ov.ToSend.Held+ov.ToSend.Failed > 0 && !(m.stuck() && m.merging()) || m.stuck() && (m.responding() || m.editing())
}

// publishKey opens the confirmation of making the open change's pull request (P).
func (m *Model) publishKey() tea.Cmd {
	switch {
	case m.ov == nil:
		return nil
	case m.linkProposed():
		m.setStatus(tPubLinkWait.In(m.lang))
		return nil
	case m.ov.Turn != "agent":
		return m.prepare(m.stuck(), nil, "")
	case m.unfinishedOutbox() && !m.stuck():
		m.setStatus(tSendingWait.In(m.lang))
		return nil
	}
	return m.askTakeBack(tTakeBackPublish, tTakeBackPublishNoTime, app.ErrAgentTurnPublish,
		func(m *Model) tea.Cmd { return m.prepare(m.stuck(), nil, "") })
}

// publishOverviewKey handles the overview's keys of making the pull request: P, r, x, o.
func (m *Model) publishOverviewKey(s string) (tea.Cmd, bool) {
	ov, l := m.ov, m.lang
	switch s {
	case "P":
		if m.opt.Publish == nil {
			return nil, true
		}
		if ov.State == "published" {
			return m.openToSend("", tToSendPRMade.In(l)), true
		}
		if ov.State != "open" {
			m.setStatus(tPubNotOpen.In(l))
			return nil, true
		}
		if !m.fromGroup {
			return m.openBefore(sendPublishKey), true
		}
		// A head that has a pull request is linked to it, or said to have one, first
		// (auto_link.go).
		return m.autoFirst((*Model).publishKey), true
	case "S":
		if !m.fromGroup {
			return m.sendKey(s, "")
		}
		if m.opt.Publish == nil || ov.State != "published" {
			return nil, false
		}
		if n, _ := m.artifactsStuck(); m.unfinishedOutbox() && !m.stuck() || n > 0 {
			m.setStatus(tSendingWait.In(l))
			return nil, true
		}
		if ov.Turn == "agent" {
			if m.prClosed() {
				m.setErr(app.ErrPRNotOpen)
				return nil, true
			}
			if m.stuckFor(true) {
				// The screen would be refused after the turn was taken back.
				m.setErr(app.ErrEditUnfinished)
				return nil, true
			}
			return m.askTakeBack(tTakeBackSend, tTakeBackSendNoTime, app.ErrAgentTurnRespond,
				func(m *Model) tea.Cmd { return m.prepareRespond(m.stuckFor(false), "") }), true
		}
		return m.prepareRespond(m.stuckFor(false), ""), true
	case "M":
		return m.sendKey(s, "")
	case "E":
		// The rewrite of the pull request's title and body (openspec/changes/archive/2026-12-15-pr-edit
		// design-ui.md 1.1): one's own published change only.
		if m.opt.Publish == nil {
			return nil, true
		}
		if ov.State != "published" || isTheirs(ov.BoardItem) {
			m.setStatus(tPubEditOnly.In(l))
			return nil, true
		}
		if !m.fromGroup {
			if ov.PREdit == nil && !m.sendLeft() && !m.unfinishedOutbox() {
				return m.firstPREdit(), true
			}
			return m.askToSend(sendEditKey, ""), true // (whoever's turn it is)
		}
		if m.unfinishedOutbox() && !m.stuck() {
			m.setStatus(tSendingWait.In(l))
			return nil, true
		}
		return m.prepareEdit(""), true
	case "r":
		if m.opt.Publish == nil {
			return nil, true
		}
		if m.sendLeft() {
			return m.askToSend("", ""), true
		}
		if !m.failed() {
			m.setStatus(tSending.In(l))
			return m.send(), true
		}
		id, p := ov.ID, m.opt.Publish
		again := tSendAgain.In(l)
		return m.track(func() tea.Msg {
			if err := p.Retry(m.ctx, me, id); err != nil {
				return doneMsg{err: err}
			}
			return doneMsg{status: again, then: func(m *Model) tea.Cmd { return m.send() }}
		}), true
	case "x":
		if m.sendLeft() {
			return m.askToSend("", ""), true
		}
		if !m.stuck() {
			return nil, false
		}
		id, p := ov.ID, m.opt.Publish
		m.ask(tDiscardAsk.In(l), func() tea.Cmd {
			return m.write(tDiscarded.In(l), func(ctx context.Context) error { return p.Discard(ctx, me, id) }, nil)
		})
		return nil, true
	case "o":
		if ov.PRNumber == 0 || ov.PRURL == "" {
			m.setStatus(tNoPRYet.In(l))
			return nil, true
		}
		u := ov.PRURL.String() // checked before it is opened
		if !validPRURL(u, ov.Repo.String(), ov.PRNumber) {
			m.setErr(i18n.Errorf(tBadPRURL, u))
			return nil, true
		}
		open, opened := m.opt.OpenURL, tOpenedBrowser.In(l)
		return func() tea.Msg {
			if err := open(u); err != nil {
				return doneMsg{err: err}
			}
			return doneMsg{status: opened}
		}, true
	}
	return nil, false
}

// validPRURL reports whether u is exactly https://github.com/<owner>/<name>/pull/<number>
// of the repository repo ("owner/name"): taken apart, each part checked, and compared with
// the URL made again from the repository's names (openspec/changes/archive/2026-12-04-review-response
// design.md 2.3; the names compared without case).
func validPRURL(u, repo string, number int) bool {
	owner, name, ok := strings.Cut(repo, "/")
	return ok && u != "" && review.CheckPullURL(u, owner, name, number) != ""
}
