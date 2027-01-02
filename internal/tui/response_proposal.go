package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// The proposals on the response screen (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 3 章):
// the reply proposal in the reply's section and the plan in its own, the diff of a
// version against the one before it (V), and the keys a, e and x on the section's proposal
// (D is the user's own draft's, openspec/changes/archive/2026-12-23-review-parity design.md 1 章).

// kindReply is ProposalVersion.Kind of a reply proposal (kindPlan of a plan).
const kindReply = string(review.ProposalReply)

// verKey is a version's diff as it is kept: the kind and the version with its text and the
// text it is compared to, so that one written again is read again.
type verKey struct {
	kind         string
	version      int
	body, before termsafe.Text
}

// verDiff is a version's diff read, or why it was not.
type verDiff struct {
	d   readmodel.VersionDiff
	err string
}

type (
	verDiffMsg struct {
		key verKey // which of the diffs being read
		late.Reply[verTicket, verDiffRead]
	}
	// verTicket is the thread whose version's diff was asked for, and which.
	verTicket struct {
		thread string
		key    verKey
	}
	verDiffRead struct {
		d   readmodel.VersionDiff
		err error
	}
)

// diffSlot takes the diff of k, while it is being read.
func (rv *responseView) diffSlot(k verKey) late.Slot[verTicket] {
	return late.At(verTicket{rv.thread, k}).If(rv.diffBusy[k])
}

// propVersions are the versions of th's proposal of kind with a version before them, the
// latest first, each as its diff is kept: the one of now, then those kept (Model.versions).
func (m *Model) propVersions(th readmodel.Thread, kind string) []verKey {
	var all []verKey
	switch p, r := th.Plan, th.Draft(); {
	case kind == kindPlan && p != nil:
		all = append(all, verKey{kind: kind, version: max(p.Version, 1), body: p.Body})
	case kind == kindReply && r != nil:
		all = append(all, verKey{kind: kind, version: max(r.Version, 1), body: r.Body})
	default:
		return nil // (none now: what was thrown away is in the conversation)
	}
	now := all[0].version
	for _, v := range m.versions[th.ID] {
		if v.Kind == kind && v.Version < now {
			all = append(all, verKey{kind: kind, version: v.Version, body: v.Body})
		}
	}
	slices.SortStableFunc(all, func(a, b verKey) int { return b.version - a.version })
	for i := range all[:len(all)-1] {
		all[i].before = all[i+1].body
	}
	return all[:len(all)-1]
}

// loadVerDiff reads the diff of k when it is not read yet, or its reading failed.
func (rv *responseView) loadVerDiff(m *Model, k verKey) tea.Cmd {
	if v, ok := rv.diffs[k]; ok && v.err == "" || rv.diffBusy[k] || m.opt.Query == nil {
		return nil
	}
	if rv.diffBusy == nil {
		rv.diffBusy = map[verKey]bool{}
	}
	rv.diffBusy[k] = true
	q, ctx, id := m.opt.Query, m.ctx, rv.thread
	return func() tea.Msg {
		d, err := q.VersionDiff(ctx, me, id, review.ProposalKind(k.kind), k.version)
		return verDiffMsg{key: k, Reply: late.Of(verTicket{id, k}, verDiffRead{d: d, err: err})}
	}
}

// versionDiffs reads, once thread id's versions are, the diffs its response screens tell of:
// how many lines the proposals of now changed.
func (m *Model) versionDiffs(id string) tea.Cmd {
	th := m.findThread(id)
	if th == nil {
		return nil
	}
	var cmds []tea.Cmd
	for _, rv := range m.responseViews() {
		if rv.thread != id {
			continue
		}
		for _, kind := range []string{kindReply, kindPlan} {
			if vs := m.propVersions(*th, kind); len(vs) > 0 {
				cmds = append(cmds, rv.loadVerDiff(m, vs[0]))
			}
		}
	}
	return tea.Batch(cmds...)
}

// apply keeps a diff on the response screens that asked for it.
func (msg verDiffMsg) apply(m *Model) tea.Cmd {
	for _, rv := range m.responseViews() {
		read, ok := msg.Take(rv.diffSlot(msg.key))
		if !ok {
			continue
		}
		delete(rv.diffBusy, msg.key)
		if rv.diffs == nil {
			rv.diffs = map[verKey]verDiff{}
		}
		v := verDiff{d: read.d}
		if read.err != nil {
			v.err = termsafe.ErrorText(read.err).String()
		}
		rv.diffs[msg.key] = v
	}
	return nil
}

// changedWords are how many lines the proposal of now of kind changed from the version
// before it (" ・ v1 から 2 行", "" when it has none or it is not read).
func (rv *responseView) changedWords(m *Model, th readmodel.Thread, kind string) string {
	vs := m.propVersions(th, kind)
	if len(vs) == 0 {
		return ""
	}
	v, ok := rv.diffs[vs[0]]
	if !ok || v.err != "" || v.d.TooBig {
		return ""
	}
	return tSep.In(m.lang) + tRespChanged.N(m.lang, v.d.Changed, v.d.From, v.d.Changed)
}

// shownDiff is the version of kind whose diff V shows (false: none, or it is gone).
func (rv *responseView) shownDiff(m *Model, th readmodel.Thread, kind string) (verKey, bool) {
	if rv.diffKind != kind {
		return verKey{}, false
	}
	for _, k := range m.propVersions(th, kind) {
		if k.version == rv.diffVer {
			return k, true
		}
	}
	return verKey{}, false
}

// stepDiff is V: the diff of the section's proposal against the version before it, each
// press the version before that, closed after the oldest.
func (rv *responseView) stepDiff(m *Model, th readmodel.Thread) tea.Cmd {
	kind := ""
	switch rv.sec {
	case secReply:
		kind = kindReply
	case secPlan:
		kind = kindPlan
	default:
		m.setStatus(tRespVerWhere.In(m.lang))
		return nil
	}
	vs := m.propVersions(th, kind)
	if len(vs) == 0 {
		rv.diffKind = ""
		m.setStatus(i18n.Message(m.lang, app.ErrNoVersionBefore))
		return nil
	}
	next := 0
	if k, ok := rv.shownDiff(m, th, kind); ok {
		next = slices.Index(vs, k) + 1
	}
	if next >= len(vs) {
		rv.diffKind = ""
		return nil
	}
	rv.diffKind, rv.diffVer, rv.toDiff = kind, vs[next].version, true
	return rv.loadVerDiff(m, vs[next])
}

// diffRows are the lines of the diff V shows of kind in w cells, under its proposal (none
// when it shows none); they go after n lines of the side.
func (rv *responseView) diffRows(m *Model, th readmodel.Thread, kind string, w, n int) []string {
	k, ok := rv.shownDiff(m, th, kind)
	if !ok {
		return nil
	}
	rv.diffAt = n
	l := m.lang
	title := tRespVerReply
	if kind == kindPlan {
		title = tRespVerPlan
	}
	v, read := rv.diffs[k]
	from := v.d.From
	if from == 0 {
		vs := m.propVersions(th, kind)
		from = k.version - 1
		if i := slices.Index(vs, k); i+1 < len(vs) {
			from = vs[i+1].version
		}
	}
	head := title.F(l, k.version, from)
	switch {
	case !read:
		return []string{rule(head, w-1), stDim.Render(tRespReading.In(l))}
	case v.err != "":
		return []string{rule(head, w-1), stErr.Render(cut("   "+v.err, w-1))}
	case v.d.TooBig:
		return []string{rule(head, w-1), stWarn.Render(cut(tRespVerBig.In(l), w-1))}
	}
	head += " " + gl().Rule + " " + tRespVerLines.N(l, v.d.Changed, v.d.Changed)
	return append([]string{rule(head, w-1)}, editDiffLines(v.d.Lines, w)...)
}

// planOfThread is th's plan as a, e and x act on it (false: none).
func planOfThread(th readmodel.Thread) (readmodel.DraftItem, bool) {
	for _, p := range threadProposals(th) {
		if isPlan(p) {
			return p, true
		}
	}
	return readmodel.DraftItem{}, false
}

// waitingReply is th's reply proposal waiting for the user (false: none, or the draft is
// accepted or the user's own).
func waitingReply(th readmodel.Thread) (readmodel.DraftItem, bool) {
	for _, p := range threadProposals(th) {
		if !isPlan(p) && p.Proposal == "waiting" {
			return p, true
		}
	}
	return readmodel.DraftItem{}, false
}

// replyFrame is th's reply draft r in its frame: the agent's proposal waiting (heavy), one
// accepted, or the user's own.
func (rv *responseView) replyFrame(m *Model, th readmodel.Thread, r *readmodel.ReplyDraft) flowItem {
	l := m.lang
	v := max(r.Version, 1)
	head, tone := tGhYourDraft.F(l, gl().New), toneYou
	switch {
	case r.Proposal == "waiting":
		head = tRespReplyProp.F(l, v) + tSep.In(l) + tCardPlanWaiting.In(l) + rv.changedWords(m, th, kindReply)
		tone = toneAgent
	case r.AuthorKind == "agent":
		head = tCardRecAccepted.In(l) + " v" + itoa(v) + rv.changedWords(m, th, kindReply)
		if r.Proposal == "" {
			head = tGhAgentDraft.F(l, gl().Agent)
		}
		tone = toneAgent
	}
	body := r.Body
	return flowItem{id: "draft", proposal: r.Proposal == "waiting", block: commentBlock{head: head, tone: tone, src: body, keep: true, mdWhole: true,
		body: func(indent string, width int) []string { return mdLinesWhole(m, body, indent, width, m.raw) }}}
}

// planRows are the plan's section under its heading, in w cells: its frame, the fixes
// linked after it, the versions kept each folded to a line (enter opens them), and the diff V
// shows. n is how many lines of the side go before them.
func (rv *responseView) planRows(m *Model, th readmodel.Thread, w, n int) []string {
	it := m.planItem(th)
	changed := rv.changedWords(m, th, kindPlan)
	if p := th.Plan; p.State == "waiting" {
		// What matters first: a narrow frame cuts who wrote it.
		sep := tSep.In(m.lang)
		it.block.head = tCardPlan.In(m.lang) + " v" + itoa(max(p.Version, 1)) + sep + tCardPlanWaiting.In(m.lang) + changed +
			sep + gl().Agent + " " + oneLine(p.WrittenBy)
	} else {
		it.block.head += changed
	}
	var out []string
	end := 0
	for _, cl := range cardLines(m, th, append([]flowItem{it}, rv.planVersions(m, th)...), cardOpt{width: w - 1, fixKey: true}) {
		out = append(out, cl.text)
		if cl.block == it.id {
			end = len(out)
		}
	}
	rv.placeProp(kindPlan, n+end, out[:end:end])
	return append(out, rv.diffRows(m, th, kindPlan, w, n+len(out))...)
}

// planVersions are the versions kept of th's plan, the latest first.
func (*responseView) planVersions(m *Model, th readmodel.Thread) []flowItem {
	var out []flowItem
	for _, it := range slices.Backward(m.versionItems(th)) {
		if strings.HasPrefix(it.id, "v:"+kindPlan+":") {
			out = append(out, it)
		}
	}
	return out
}

// stepVersions is enter on the plan's section: the next version kept opened, the latest
// first, all folded again once they are open. false when the plan has none.
func (rv *responseView) stepVersions(m *Model, th readmodel.Thread) bool {
	if th.Plan == nil {
		return false
	}
	vs := rv.planVersions(m, th)
	if len(vs) == 0 {
		return false
	}
	if m.verOpen == nil {
		m.verOpen = map[string]bool{}
	}
	for _, it := range vs {
		if it.line { // (folded)
			m.verOpen[th.ID+"\x00"+it.id] = true
			return true
		}
	}
	for _, it := range vs {
		delete(m.verOpen, th.ID+"\x00"+it.id)
	}
	return true
}

// dropProposal is x on proposal p: thrown away as the version it was asked on, on the
// user's yes. Always asked here, one waiting too: x was "resolve too" on this screen
// (openspec/changes/archive/2026-12-23-review-parity design.md 2.1).
func (m *Model) dropProposal(p readmodel.DraftItem) {
	text := tRespDropReplyAsk
	switch {
	case isPlan(p) && p.Proposal == "accepted":
		text = tRespDropAcceptedAsk
	case isPlan(p):
		text = tRespDropPlanAsk
	}
	m.ask(text.F(m.lang, max(p.Version, 1)), func() tea.Cmd { return m.discardProposal(p) })
}

// dropKey is x: on the plan's section its plan, on the others the reply proposal waiting.
// With none to throw away it says the keys of what x may have been pressed for.
func (rv *responseView) dropKey(m *Model, th readmodel.Thread) tea.Cmd {
	if rv.sec == secPlan {
		return rv.planKey(m, th, "x")
	}
	if p, ok := waitingReply(th); ok {
		m.dropProposal(p)
		return nil
	}
	none := tRespNoProposal
	if th.Plan != nil {
		none = tRespNoReplyProp
	}
	m.setStatus(none.In(m.lang))
	return nil
}

// planKey is a, e, x or D on the plan's section. Its plan gone since (an agent or another
// screen of the user's took it away), nothing is done to the reply in its place.
func (rv *responseView) planKey(m *Model, th readmodel.Thread, s string) tea.Cmd {
	p, ok := planOfThread(th)
	switch {
	case !ok:
		rv.sec = secReply
		m.setStatus(tRespPlanGone.In(m.lang))
		return nil
	case s == "x":
		m.dropProposal(p)
		return nil
	case s == "D":
		m.setStatus(tRespMovedDrop.In(m.lang))
		return nil
	case s == "a" && rv.readFirst(m, th, p):
		return nil
	}
	return m.actOnProposal(s, p)
}

// footer is the keys' line of the section chosen (design-respond.md 3.4).
func (rv *responseView) footer(m *Model, th *readmodel.Thread) string {
	if th == nil {
		return ""
	}
	_, waits := waitingReply(*th)
	canReply := th.GitHub == nil || th.GitHub.CanReply
	kind := ""
	var items []i18n.Text
	switch {
	case rv.sec == secPlan && th.Plan != nil:
		kind = kindPlan
		if th.Plan.State == "waiting" {
			items = append(items, tKeyAccept, tKeyEditIt)
		}
		items = append(items, tRespKeyDrop, tKeyAsk)
	case (rv.sec == secReply || rv.sec == secReview) && waits && canReply:
		kind = kindReply
		items = append(items, tKeyAccept, tKeyEditIt, tRespKeyDrop, tKeyAsk)
	case rv.sec == secLocal && myDraft(*th) != nil:
		// (e and D are the local draft's here)
		items = append(items, tThKeyEditDraft, tThKeyDelDraft, tKeyAsk)
	case rv.sec == secLocal && waits && canReply:
		// (a and x act on the reply proposal from here too; e is the local draft's)
		items = append(items, tKeyAccept, tRespKeyDrop, tKeyAsk)
	case rv.sec == secFix && waits && canReply:
		items = append(items, tKeyAccept, tKeyEditIt, tRespKeyDrop, tKeyAsk)
	default:
		return m.respKeys(th)
	}
	switch {
	case kind != "" && len(m.propVersions(*th, kind)) > 0:
		items = append(items, tRespKeyVersions)
	case th.Anchor != nil:
		items = append(items, tKeyToDiff)
	}
	return hintJoin(m.lang, items...)
}
