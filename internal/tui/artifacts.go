package tui

// The artifacts of a pull request (#387, openspec/changes/archive/2026-12-25-pr-artifacts design-tui.md): the
// overview's a opens their list, enter one's body (artifact_view.go). They are the copies
// the sync made; the screens read GitHub for nothing. Every text of them came from GitHub
// through readmodel (termsafe.Text): the writer's mark is drawn from the store's columns,
// never from a name or a body. n hands another person's artifact to the agents, which see
// no other (design.md 5 章).

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/textfit"
	"github.com/amasok/yugao/internal/tui/late"
)

// artifactsWide is the width from which an artifact's row is one line: under it, who wrote
// it and its state go on a second line.
const artifactsWide = 90

type (
	// artifactsMsg is the artifacts read for the list (and the one open) of a change.
	artifactsMsg  = late.Reply[changeTicket, artifactsRead]
	artifactsRead struct {
		seq  int // the list's reading it answers (artifactsView.asked)
		list readmodel.Artifacts
		err  error
		// number is the artifact open when it was asked for (0: none), one its copy with the
		// body, oneErr why there is none.
		number int
		one    *readmodel.Artifact
		oneErr error
		// draftName is the proposal open when it was asked for ("": none), draft it with its
		// body (oneErr why there is none).
		draftName string
		draft     *readmodel.ArtifactDraft
	}
)

// artifactsView is the list (a view, view.go): the proposals to put (artifact_drafts.go),
// then GitHub's. The cursor goes over both, the proposals first.
type artifactsView struct {
	list    readmodel.Artifacts
	drafts  []readmodel.ArtifactDraft // in the order of their names, then the approvals left (leftOnly)
	items   []readmodel.Artifact      // the newest number first
	loaded  bool
	cur     int    // over the proposals, then the artifacts
	curID   int64  // GitHub's id of the one under the cursor: it stays there when they are read again
	curName string // the name of the proposal under the cursor, likewise
	off     int
	asked   int  // the last reading asked for (Model.artAsked then): only its answer is taken
	synced  bool // the sync of a pull request whose artifacts were never read was started
	// naming: the name of a new proposal is being typed (c), name what was typed.
	// from is the user's own artifact the name started as (c on it; Number 0: none).
	naming bool
	name   string
	from   readmodel.Artifact
}

// count is how many rows the cursor goes over.
func (v *artifactsView) count() int { return len(v.drafts) + len(v.items) }

// current is the artifact under the cursor (false on a proposal).
func (v *artifactsView) current() (readmodel.Artifact, bool) {
	i := v.cur - len(v.drafts)
	if i < 0 || i >= len(v.items) {
		return readmodel.Artifact{}, false
	}
	return v.items[i], true
}

// draft is the proposal under the cursor (false on an artifact).
func (v *artifactsView) draft() (readmodel.ArtifactDraft, bool) {
	if v.cur < 0 || v.cur >= len(v.drafts) {
		return readmodel.ArtifactDraft{}, false
	}
	return v.drafts[v.cur], true
}

// leftOnly reports whether d is no proposal but the approval of one gone, left unfinished.
func leftOnly(d readmodel.ArtifactDraft) bool { return d.Mark == "" && d.Op != nil }

// move puts the cursor on row i.
func (v *artifactsView) move(i int) {
	v.cur = max(min(i, v.count()-1), 0)
	v.curID, v.curName = 0, ""
	if a, ok := v.current(); ok {
		v.curID = a.GHID
	} else if d, ok := v.draft(); ok {
		v.curName = d.Name.String()
	}
}

// set takes a reading: the cursor stays on its artifact or its proposal.
func (v *artifactsView) set(list readmodel.Artifacts) {
	v.list, v.loaded = list, true
	v.drafts = append(slices.Clone(list.Drafts), list.Left...)
	v.items = slices.Clone(list.Items)
	slices.SortStableFunc(v.items, func(a, b readmodel.Artifact) int { return b.Number - a.Number })
	if i := slices.IndexFunc(v.drafts, func(d readmodel.ArtifactDraft) bool { return d.Name.String() == v.curName }); v.curName != "" && i >= 0 {
		v.cur = i
	} else if i := slices.IndexFunc(v.items, func(a readmodel.Artifact) bool { return a.GHID == v.curID }); v.curID != 0 && i >= 0 {
		v.cur = len(v.drafts) + i
	} else if v.curID != 0 && v.curName == "" {
		// Its artifact is gone: the cursor stays among the artifacts.
		v.cur = max(v.cur, len(v.drafts))
	}
	v.move(v.cur)
}

// prWords is the pull request the artifacts are of, for a heading: "acme/api #42".
func (m *Model) prWords() string {
	if m.ov == nil {
		return ""
	}
	s := "#" + strconv.Itoa(m.ov.PRNumber)
	if m.ov.Repo != "" {
		s = oneLine(m.ov.Repo) + " " + s
	}
	return s
}

// artTime is t, a time of readmodel (RFC 3339), as the screens say it ("" when it does not
// read).
func artTime(t string) string {
	at, err := time.Parse(time.RFC3339, t)
	if err != nil {
		return ""
	}
	return at.Local().Format("01-02 15:04")
}

// artBytes is a size in words: "812 B", "4.0 KiB", "38 KiB".
func artBytes(n int) string {
	switch {
	case n < 1024:
		return strconv.Itoa(n) + " B"
	case n < 10*1024:
		return fmt.Sprintf("%.1f KiB", float64(n)/1024)
	case n < 1024*1024:
		return strconv.Itoa(n/1024) + " KiB"
	}
	return fmt.Sprintf("%.1f MiB", float64(n)/(1024*1024))
}

// artType is an artifact's type in words.
func artType(l i18n.Lang, t string) string {
	switch t {
	case review.ArtifactMarkdown:
		return tArtMarkdown.In(l)
	case review.ArtifactHTML:
		return tArtHTML.In(l)
	}
	return tArtOtherType.In(l)
}

// artWriter is who wrote a as it is now, from the store's columns: "● you" for the viewer's
// own, else the login of who changed it last (who made it, when nobody did since).
func artWriter(l i18n.Lang, a readmodel.Artifact) string {
	if a.Mine {
		return gl().New + " " + tRoleYou.In(l)
	}
	who := a.Updater
	if who == "" {
		who = a.Creator
	}
	return gl().Other + " github:" + oneLine(who)
}

// artCommit is the commit a is bound to, in the list's short words.
func artCommit(l i18n.Lang, a readmodel.Artifact) string {
	switch {
	case a.CommitOID == "":
		return tArtUnbound.In(l)
	case a.OnHead:
		return tArtOnHead.In(l)
	}
	return tArtOldCommit.F(l, shortOID(a.CommitOID))
}

// artMeta are the parts after a's name, type and size in the list.
func artMeta(l i18n.Lang, a readmodel.Artifact) []string {
	parts := []string{artWriter(l, a), artCommit(l, a)}
	switch {
	case a.HandedStale:
		parts = append(parts, tArtStale.In(l))
	case a.Handed:
		parts = append(parts, tArtHanded.In(l))
	}
	return parts
}

func (v *artifactsView) title(m *Model) string {
	s := tArtTitle.In(m.lang) + " " + gl().Rule + " " + m.prWords()
	if v.loaded {
		if at := artTime(v.list.OKAt); at != "" {
			s += tSep.In(m.lang) + tArtReadAt.F(m.lang, at)
		}
	}
	return s
}

// notes are the lines above the list: how the last reading ended, when it did not read them
// all (design.md 6 章).
func (v *artifactsView) notes(m *Model, w int) []string {
	l, list := m.lang, v.list
	var warn []string
	switch review.ArtifactOutcome(list.Outcome) {
	case review.ArtifactsRefused:
		warn = append(warn, tArtRefused.F(l, list.HTTP))
	case review.ArtifactsChanged:
		warn = append(warn, tArtChanged.In(l))
	case review.ArtifactsFailed:
		warn = append(warn, tArtFailed.F(l, oneLine(list.Reason)))
	}
	if len(warn) > 0 && len(v.items) > 0 {
		if at := artTime(list.OKAt); at != "" {
			warn = append(warn, tArtCopiesOf.F(l, at))
		}
	}
	if list.Skipped > 0 {
		warn = append(warn, tArtSkipped.N(l, list.Skipped, list.Skipped))
	}
	if list.More {
		warn = append(warn, tArtMore.In(l))
	}
	var out []string
	for _, s := range warn {
		for _, line := range wrap(s, " ", w) {
			out = append(out, stWarn.Render(line))
		}
	}
	return out
}

func (v *artifactsView) lines(m *Model, w, room int) []string {
	l := m.lang
	if !v.loaded {
		return []string{tListLoading.In(l)}
	}
	head := v.notes(m, w)
	if v.naming {
		// The name being typed stays in sight, above everything.
		head = append(v.nameLines(m, w), head...)
	}
	var tail []string // what stands in the place of GitHub's list when it has none
	switch {
	case len(v.items) > 0:
	case v.list.ReadAt == "" && m.gh.syncing[m.changeID]:
		tail = []string{tArtReadingNow.In(l)}
	case v.list.ReadAt == "":
		tail = []string{tArtNeverRead.In(l)}
	case len(v.notes(m, w)) == 0 || review.ArtifactOutcome(v.list.Outcome) == review.ArtifactsOK:
		tail = []string{tArtNone.In(l)}
	}
	drafts, items := v.rows(m, w)
	if len(drafts) == 0 {
		// GitHub's alone, as before there were proposals: their heading stays above the list.
		if len(v.items) == 0 {
			return append(head, tail...)
		}
		head = append(head, tArtHead.F(l, len(v.items)))
		var t itemLines
		for _, row := range items {
			t.add(row...)
		}
		if len(head) >= room {
			head = head[len(head)-1:] // (the notes give way to the list)
		}
		return append(head, t.view(&v.off, v.cur, room-len(head), w)...)
	}
	// Both: one list, whose headings are rows the cursor never stands on.
	var t itemLines
	at := make([]int, 0, v.count()) // the row of t each row of the cursor is
	t.addHead(tArtDraftsHead.In(l))
	for _, row := range drafts {
		at = append(at, len(t.starts))
		t.add(row...)
	}
	if len(v.items) > 0 {
		t.addHead("", tArtHead.F(l, len(v.items)))
	} else if len(tail) > 0 {
		t.addHead(append([]string{""}, tail...)...)
	}
	for _, row := range items {
		at = append(at, len(t.starts))
		t.add(row...)
	}
	if len(head) >= room {
		head = head[len(head)-1:]
	}
	room -= len(head)
	cur := at[min(max(v.cur, 0), len(at)-1)]
	// The heading above the row under the cursor stays in sight when both fit.
	if s, _ := t.span(cur - 1); v.off > s {
		if _, e := t.span(cur); e-s <= room && !slices.Contains(at, cur-1) {
			v.off = s
		}
	}
	return append(head, t.view(&v.off, cur, room, w)...)
}

// nameLines is the line the name of a new proposal is typed on, and what a name may be.
func (v *artifactsView) nameLines(m *Model, w int) []string {
	l := m.lang
	// The end of a long name stays in sight, with the terminal's cursor after it.
	room := max(w-cellWidth(tArtNamePrompt.F(l, ""))-2, 1)
	return []string{tArtNamePrompt.F(l, cutFront(oneLine(v.name), room)) + caretBar(), stDim.Render(cut(tArtNameRule.In(l), w)), ""}
}

// draftTime is when a proposal was written, in the list's short words: the time alone
// when it was today.
func draftTime(m *Model, t string) string {
	at, err := time.Parse(time.RFC3339, t)
	if err != nil {
		return ""
	}
	at = at.Local()
	if now := m.opt.Now().Local(); now.Year() == at.Year() && now.YearDay() == at.YearDay() {
		return at.Format("15:04")
	}
	return at.Format("01-02 15:04")
}

// draftMeta are the parts after a proposal's name, type and size in the list: who wrote
// it and when, and what sending it would do (as the copies have it: a hint).
func draftMeta(m *Model, d readmodel.ArtifactDraft) []string {
	l := m.lang
	if leftOnly(d) {
		return []string{tArtLeftMeta.In(l)}
	}
	by := tArtDraftBy.F(l, oneLine(d.ProposedBy))
	if at := draftTime(m, d.UpdatedAt); at != "" {
		by += " " + at
	}
	if d.Replaces > 0 {
		return []string{by, tArtDraftReplaces.F(l, d.Replaces)}
	}
	return []string{by, tArtDraftNew.In(l)}
}

// draftType is a proposal's type (an approval left says none: only Markdown is put).
func draftType(d readmodel.ArtifactDraft) string {
	if d.Type == "" {
		return review.ArtifactMarkdown
	}
	return d.Type
}

// opLines are the lines under a proposal of how its approval stands while it is not
// finished, with why it did not go on (none: nothing to say).
func opLines(l i18n.Lang, op *readmodel.ArtifactOp, indent string, w int) []string {
	if op == nil {
		return nil
	}
	s, warn := "", true
	switch op.State {
	case "held":
		s = tArtOpHeld.F(l, oneLine(op.Reason))
	case "failed":
		s = tArtOpFailed.F(l, oneLine(op.Reason))
	case "sending":
		s, warn = tArtOpSending.In(l), false
	default:
		s, warn = tArtOpWaiting.In(l), false
		// A send that did not end says why: GitHub asked to wait, or it is not known whether
		// it arrived (so "not sent yet" would not be true).
		if op.Reason != "" {
			s = tArtOpWaitingWhy.F(l, oneLine(op.Reason))
		}
	}
	out := wrap(s, "", max(w-cellWidth(indent), 10))
	for i := range out {
		out[i] = indent + strings.TrimLeft(out[i], " ")
	}
	if warn {
		return warnLines(out)
	}
	return out
}

// rows are the lines of the proposals and of the artifacts: one each from artifactsWide
// cells, else two (the name, type and size; under them who wrote it and the rest). Both
// are set in the same columns.
func (v *artifactsView) rows(m *Model, w int) (drafts, items [][]string) {
	l := m.lang
	numW, nameW, typeW, sizeW := 0, 0, 0, 0
	for _, a := range v.items {
		numW = max(numW, len(strconv.Itoa(a.Number))+1)
		nameW = max(nameW, cellWidth(oneLine(a.Name)))
		typeW = max(typeW, cellWidth(artType(l, a.Type)))
		sizeW = max(sizeW, cellWidth(artBytes(a.BodyBytes)))
	}
	for _, d := range v.drafts {
		numW = max(numW, cellWidth(gl().Draft))
		nameW = max(nameW, cellWidth(oneLine(d.Name)))
		typeW = max(typeW, cellWidth(artType(l, draftType(d))))
		sizeW = max(sizeW, cellWidth(artBytes(d.BodyBytes)))
	}
	wide := w >= artifactsWide
	if wide {
		nameW = min(nameW, max(w/3, 12))
	} else {
		nameW = min(nameW, max(w-numW-typeW-sizeW-7, 8))
	}
	sep := tSep.In(l)
	row := func(mark string, name termsafe.Text, typ string, bytes int, meta []string) []string {
		size := artBytes(bytes)
		first := "  " + fit(mark, numW) + " " + fit(name, nameW) + "  " + fit(artType(l, typ), typeW) +
			"  " + strings.Repeat(" ", sizeW-cellWidth(size)) + size
		if wide {
			return []string{cut(first+"  "+strings.Join(meta, sep), w)}
		}
		return []string{cut(first, w), cut(strings.Repeat(" ", numW+3)+strings.Join(meta, sep), w)}
	}
	for _, d := range v.drafts {
		lines := row(gl().Draft, d.Name, draftType(d), d.BodyBytes, draftMeta(m, d))
		drafts = append(drafts, append(lines, opLines(l, d.Op, strings.Repeat(" ", numW+3), w)...))
	}
	for _, a := range v.items {
		items = append(items, row("#"+strconv.Itoa(a.Number), a.Name, a.Type, a.BodyBytes, artMeta(l, a)))
	}
	return drafts, items
}

// grabbing: the name of a new proposal is being typed.
func (v *artifactsView) grabbing() bool { return v.naming }

// grab takes the keys while the name is typed: its letters are not the keys of the list,
// nor those of every screen (?).
func (v *artifactsView) grab(m *Model, k tea.KeyPressMsg) (tea.Cmd, bool) {
	if !v.naming {
		return nil, false
	}
	switch k.String() {
	case "esc", "ctrl+c":
		v.naming, v.name = false, ""
		m.setStatus(tCancelled.In(m.lang))
	case "enter":
		return v.named(m), true
	default:
		artNameEntry.key(&v.name, k)
	}
	return nil, true
}

// named is enter on the name typed: a name that may be one opens the input of its body (of
// the proposal of that name, when there is one: it is edited).
func (v *artifactsView) named(m *Model) tea.Cmd {
	name := v.name
	if name == "" {
		v.naming = false
		return nil
	}
	if err := review.ValidArtifactDraftName(name, termsafe.Safe, textfit.Fold); err != nil {
		m.setErr(err)
		return nil
	}
	// What the use case would refuse once the body is written is said now (it checks again).
	switch {
	case slices.ContainsFunc(v.list.Drafts, func(d readmodel.ArtifactDraft) bool { return d.Name.String() == name }):
		v.naming, v.name = false, ""
		return m.editArtifactDraft(name)
	case slices.ContainsFunc(v.list.Drafts, func(d readmodel.ArtifactDraft) bool { return textfit.Fold(d.Name.String()) == textfit.Fold(name) }):
		m.setErr(review.ErrArtifactDraftClash)
		return nil
	case len(v.list.Drafts) >= review.MaxArtifactDrafts:
		m.setErr(review.ErrArtifactDraftMany)
		return nil
	}
	from := v.from
	v.naming, v.name, v.from = false, "", readmodel.Artifact{}
	if from.Number > 0 && from.Name.String() == name {
		return m.redraftArtifact(from)
	}
	return m.openArtifactInput(name, "", "")
}

func (v *artifactsView) key(m *Model, s string) tea.Cmd {
	row := ""
	if d, ok := v.draft(); ok {
		row = sendArtifactKey + d.Name.String()
	}
	if cmd, ok := m.sendKey(s, row); ok {
		return cmd
	}
	n := v.count()
	switch s {
	case "q", "esc":
		m.pop()
	case "@":
		return m.openAskOn("", askSpot{})
	case "j", "down":
		v.move(v.cur + 1)
	case "k", "up":
		v.move(v.cur - 1)
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b":
		v.move(pageMove(v.cur, n, m.room(v.keys(m)), s))
	case "home":
		v.move(0)
	case "G", "end":
		v.move(n - 1)
	case "enter":
		if a, ok := v.current(); ok {
			m.pushView(&artifactView{number: a.Number})
			return m.loadArtifacts()
		}
		if d, ok := v.draft(); ok {
			switch {
			case leftOnly(d):
				m.setStatus(tArtLeftOnlyX.In(m.lang))
				return nil
			case m.opt.Publish != nil && v.list.CanPropose:
				return m.askToSend(sendArtifactKey+d.Name.String(), "")
			}
			// Nothing can be put from here (the pull request is closed, say): its text alone.
			m.pushView(&artifactView{draft: d.Name.String()})
			return m.loadArtifacts()
		}
	case "n":
		if a, ok := v.current(); ok {
			return m.handArtifact(a)
		}
		if _, ok := v.draft(); ok {
			m.setStatus(tArtNoHandDraft.In(m.lang))
		}
	case "r":
		if d, ok := v.draft(); ok {
			return m.retryArtifact(d)
		}
		m.setStatus(tArtRetryNone.In(m.lang))
	case "o":
		return m.openArtifactPage()
	case "c":
		return v.write(m)
	case "e":
		if d, ok := v.draft(); ok {
			if leftOnly(d) {
				m.setStatus(tArtLeftOnlyX.In(m.lang))
				return nil
			}
			return m.editArtifactDraft(d.Name.String())
		}
		m.setStatus(tArtEditOnDraft.In(m.lang))
	case "x":
		if d, ok := v.draft(); ok {
			m.dropArtifactDraft(d.Name.String(), d.Mark, d.Op != nil, nil)
			return nil
		}
		m.setStatus(tArtDropOnDraft.In(m.lang))
	}
	return nil
}

// write is c: a new proposal. On the user's own artifact it starts from that one's name
// and body (written again after a push); elsewhere a name is asked for first.
func (v *artifactsView) write(m *Model) tea.Cmd {
	if !v.loaded {
		return nil
	}
	if !v.list.CanPropose {
		m.setStatus(tArtCannotPropose.In(m.lang))
		return nil
	}
	v.naming, v.name, v.from = true, "", readmodel.Artifact{}
	m.status = ""
	// On one's own artifact the name starts as that one's: kept, enter writes it again from
	// its body; changed, a new proposal of the name typed is written. A name that cannot be
	// a proposal's, and a copy that is not the whole body, start nothing.
	a, ok := v.current()
	if !ok || !a.Mine {
		return nil
	}
	switch {
	case a.Type != review.ArtifactMarkdown, review.ValidArtifactDraftName(a.Name.String(), termsafe.Safe, textfit.Fold) != nil:
	case !a.BodyExact || a.BodyTruncated:
		m.setErr(review.ErrArtifactRedraftInexact)
	default:
		v.name, v.from = a.Name.String(), a
	}
	return nil
}

// artifactEditMsg is the name and the body the input of a proposal opens with: those of
// the proposal edited (e), or of the user's own artifact written again (c on it).
type (
	artifactEditMsg = late.Reply[changeTicket, artifactEdit]
	artifactEdit    struct {
		name, body string
		mark       string // the version of the proposal read ("": there was none)
		err        error
	}
)

// editArtifactDraft is e on the proposal named name: its body is read, then edited.
func (m *Model) editArtifactDraft(name string) tea.Cmd {
	id, q := m.changeID, m.opt.Query
	return func() tea.Msg {
		d, err := q.ArtifactDraft(m.ctx, me, id, name)
		return late.Of(changeTicket(id), artifactEdit{name: name, body: d.Body.String(), mark: d.Mark, err: err})
	}
}

// redraftArtifact is c on the user's own artifact a: a proposal of its name starts from
// its body, when the copy is the whole of it (design-write.md 3.3 の「付け直し」). The
// proposal of that name there already is the one edited.
func (m *Model) redraftArtifact(a readmodel.Artifact) tea.Cmd {
	if v := viewOf[*artifactsView](m); v != nil &&
		slices.ContainsFunc(v.list.Drafts, func(d readmodel.ArtifactDraft) bool { return d.Name == a.Name }) {
		return m.editArtifactDraft(a.Name.String())
	}
	id, q, number := m.changeID, m.opt.Query, a.Number
	return func() tea.Msg {
		name, body, err := q.ArtifactRedraft(m.ctx, me, id, number)
		return late.Of(changeTicket(id), artifactEdit{name: name, body: body, err: err})
	}
}

// gotArtifactEdit opens the input with what was read, on the change it was read for and
// while the artifacts' screens are still on show with nothing else being written.
func (m *Model) gotArtifactEdit(msg artifactEditMsg) tea.Cmd {
	e, ok := msg.Take(m.changeSlot())
	v := viewOf[*artifactsView](m)
	// (From the list of what to send, which may have been opened with no list of artifacts.)
	send := onTop[*sendView](m) || onTop[*sendItemView](m)
	if !ok || m.input != nil || m.confirm != nil || !send && (v == nil || v.naming) {
		return nil
	}
	switch {
	case e.err != nil:
		m.setErr(e.err)
		return m.loadArtifacts()
	case !send && !v.list.CanPropose:
		// What saving would refuse (the pull request closed since) is said before any typing.
		m.setStatus(tArtCannotPropose.In(m.lang))
		return nil
	case strings.Count(e.body, "\n") >= artInputLines:
		// The textarea keeps no more lines than that: opened, a save would drop the rest.
		m.setStatus(tArtTooManyLines.In(m.lang))
		return nil
	}
	return m.openArtifactInput(e.name, e.body, e.mark)
}

// artInputLines is how many lines the textarea keeps (bubbles' textarea drops what comes
// after its 10,000th line without a word).
const artInputLines = 10000

// openArtifactInput opens the textarea for the body of the proposal named name, with body
// in it. seen is the version of the proposal body is of ("": there was none): saving writes
// over no other.
func (m *Model) openArtifactInput(name, body, seen string) tea.Cmd {
	l := m.lang
	return m.openInput(inputState{kind: inArtifact, change: m.changeID, artName: name, artSeen: seen, initial: body,
		title: tArtInputTitle.F(l, oneLine(name)), header: tArtInputHeader.In(l)})
}

// saveArtifact writes the input as the user's proposal of an artifact: the store alone is
// written, and nothing is sent.
func (m *Model) saveArtifact(text string) tea.Cmd {
	in := m.input
	body, err := review.CheckArtifactDraftBody(text, termsafe.Safe)
	if err != nil {
		m.setErr(err)
		return nil
	}
	in.saving = true
	id, name, seen, rv := in.change, in.artName, in.artSeen, m.opt.Review
	status := tArtDraftSaved.F(m.lang, oneLine(name))
	return func() tea.Msg {
		_, err := rv.ProposeArtifact(m.ctx, me, app.ArtifactInput{Change: id, Name: name, Body: body, Seen: &seen})
		if errors.Is(err, review.ErrArtifactDraftMoved) {
			err = i18n.Errorf(tArtEditMoved, err)
		}
		return doneMsg{status: status, err: err, saved: true, after: func(m *Model) {
			m.input = nil
			if v := viewOf[*artifactsView](m); v != nil && m.changeID == id {
				v.curID, v.curName = 0, name // the cursor goes on what was written
			}
		}, then: func(m *Model) tea.Cmd {
			// Edited from the list of what to send, that is read again: what it shows is gone.
			if v := viewOf[*sendView](m); v != nil && v.has(id) {
				return v.again(m, "", false)
			}
			return nil
		}}
	}
}

// openArtifacts opens the list of the open change's artifacts (the overview's a). A change
// with no pull request has none.
func (m *Model) openArtifacts() tea.Cmd {
	if m.ov == nil {
		return nil
	}
	if m.ov.PRNumber == 0 || beforePR(m.ov) {
		m.setStatus(tArtNeedPR.In(m.lang))
		return nil
	}
	m.pushView(&artifactsView{})
	return m.loadArtifacts()
}

// loadArtifacts reads the artifacts for the list on the stack (none there: nothing), and
// the one open with its body.
func (m *Model) loadArtifacts() tea.Cmd {
	v := viewOf[*artifactsView](m)
	if v == nil || m.changeID == "" {
		return nil
	}
	id, q, number, draft := m.changeID, m.opt.Query, 0, ""
	if one := viewOf[*artifactView](m); one != nil {
		number, draft = one.number, one.draft
	}
	// The count is the model's, not the list's: a list opened again never takes the answer
	// a list since closed asked for.
	m.artAsked++
	v.asked = m.artAsked
	seq := v.asked
	return func() tea.Msg {
		r := artifactsRead{seq: seq, number: number, draftName: draft}
		r.list, r.err = q.Artifacts(m.ctx, me, id)
		switch {
		case r.err != nil:
		case draft != "":
			d, err := q.ArtifactDraft(m.ctx, me, id, draft)
			if err == nil {
				r.draft = &d
			}
			r.oneErr = err
		case number > 0:
			one, err := q.Artifact(m.ctx, me, id, number)
			if err == nil {
				r.one = &one
			}
			r.oneErr = err
		}
		return late.Of(changeTicket(id), r)
	}
}

// gotArtifacts takes a reading for the list on the stack, when it is the last one asked
// for on the change open.
func (m *Model) gotArtifacts(msg artifactsMsg) tea.Cmd {
	read, ok := msg.Take(m.changeSlot())
	v := viewOf[*artifactsView](m)
	if !ok || v == nil || read.seq != v.asked {
		return nil
	}
	one := viewOf[*artifactView](m)
	if read.err != nil {
		// Nothing to show (the settings turn the artifacts off, the change is gone): the
		// screens close.
		if one != nil {
			m.drop(one)
		}
		m.drop(v)
		m.setErr(read.err)
		return nil
	}
	v.set(read.list)
	if one != nil && one.number == read.number && one.draft == read.draftName {
		switch {
		case read.draft != nil:
			one.setDraft(read.draft)
		case read.one != nil:
			one.set(read.one)
		case errors.Is(read.oneErr, app.ErrNoArtifact), errors.Is(read.oneErr, review.ErrNoArtifactDraft):
			one.art, one.dr, one.gone = nil, nil, true
		default:
			m.setErr(read.oneErr)
		}
	}
	// A pull request whose artifacts were never read (it was synced from the list, which
	// reads none) is synced once, now that they are asked for.
	if !v.synced && read.list.ReadAt == "" && m.ov != nil && m.ov.ID == m.changeID && syncable(m.ov.BoardItem) && !m.opt.Now().Before(m.gh.paused) {
		cmd := m.syncWith(m.changeID, false, app.SyncOptions{Auto: true, Force: true})
		v.synced = cmd != nil
		return cmd
	}
	return nil
}

// handArtifact is n on a: another person's artifact is handed to the agents as it was shown
// (its mark), or, handed before, taken back. One's own needs no handing. One that changed
// since it was handed is taken back too, its mark alone: the new text is handed only by
// another n, once the user has looked at it (it is never handed on the way to taking it
// back).
func (m *Model) handArtifact(a readmodel.Artifact) tea.Cmd {
	l := m.lang
	if a.Mine {
		m.setStatus(i18n.Message(l, app.ErrArtifactMine))
		return nil
	}
	id, r, on := m.changeID, m.opt.Review, !a.Handed && !a.HandedStale
	status := tArtTakenBack.F(l, a.Number, oneLine(a.Name))
	if on {
		status = tArtHandedDone.F(l, a.Number, oneLine(a.Name))
	}
	return m.write(status, func(ctx context.Context) error {
		return r.HandArtifact(ctx, me, id, a.GHID, a.Mark, on)
	}, nil)
}

// openArtifactPage is o: the pull request's page on GitHub. The form of an artifact's own
// page is not known (design-check.md 10), so no URL of one is made up; the URL opened is
// the one yugao made from the checked owner, name and number (the overview's o).
func (m *Model) openArtifactPage() tea.Cmd {
	if m.ov == nil {
		return nil
	}
	cmd, _ := m.publishOverviewKey("o")
	return cmd
}

// artifactsLine is the overview's line of the pull request's artifacts (design-tui.md 4.1):
// none when it has none.
func (m *Model) artifactsLine(w int) []string {
	n := m.artifactCounts()
	if n == nil {
		return nil
	}
	out := m.artifactsCountLine(n, w)
	switch {
	case n.Failed+n.Held > 0:
		out = append(out, warnLines(hang(tArtOvStuck.F(m.lang, n.Failed, n.Held, n.Waiting), w))...)
	case n.Waiting > 0:
		out = append(out, cut(tArtOvWaiting.F(m.lang, n.Waiting), w))
	}
	return out
}

// artifactsCountLine is the line of the counts alone.
func (m *Model) artifactsCountLine(n *readmodel.PRArtifacts, w int) []string {
	switch {
	case n.Drafts > 0 && n.NotHanded > 0:
		return []string{cut(tArtOvLineNotDrafts.F(m.lang, n.Count, n.NotHanded, n.Drafts), w)}
	case n.Drafts > 0:
		return []string{cut(tArtOvLineDrafts.F(m.lang, n.Count, n.Drafts), w)}
	case n.NotHanded > 0:
		return []string{cut(tArtOvLineNot.F(m.lang, n.Count, n.NotHanded), w)}
	}
	return []string{cut(tArtOvLine.F(m.lang, n.Count), w)}
}

// artifactCounts are the counts of the open change's artifacts (nil: it has none).
func (m *Model) artifactCounts() *readmodel.PRArtifacts {
	if m.ov == nil || m.ov.PR == nil {
		return nil
	}
	n := m.ov.PR.Artifacts
	if n == nil || n.Count+n.Drafts+n.Failed+n.Held+n.Waiting == 0 {
		return nil
	}
	return n
}
