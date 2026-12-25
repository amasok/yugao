package tui

// The artifacts of a pull request (#387, openspec/changes/pr-artifacts design-tui.md): the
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
	}
)

// artifactsView is the list (a view, view.go).
type artifactsView struct {
	list   readmodel.Artifacts
	items  []readmodel.Artifact // the newest number first
	loaded bool
	cur    int
	curID  int64 // GitHub's id of the one under the cursor: it stays there when they are read again
	off    int
	asked  int  // the last reading asked for (Model.artAsked then): only its answer is taken
	synced bool // the sync of a pull request whose artifacts were never read was started
}

// current is the artifact under the cursor.
func (v *artifactsView) current() (readmodel.Artifact, bool) {
	if v.cur < 0 || v.cur >= len(v.items) {
		return readmodel.Artifact{}, false
	}
	return v.items[v.cur], true
}

// move puts the cursor on item i.
func (v *artifactsView) move(i int) {
	v.cur = max(min(i, len(v.items)-1), 0)
	v.curID = 0
	if a, ok := v.current(); ok {
		v.curID = a.GHID
	}
}

// set takes a reading: the cursor stays on its artifact.
func (v *artifactsView) set(list readmodel.Artifacts) {
	v.list, v.loaded = list, true
	v.items = slices.Clone(list.Items)
	slices.SortStableFunc(v.items, func(a, b readmodel.Artifact) int { return b.Number - a.Number })
	if i := slices.IndexFunc(v.items, func(a readmodel.Artifact) bool { return a.GHID == v.curID }); v.curID != 0 && i >= 0 {
		v.cur = i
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
	switch {
	case len(v.items) > 0:
		head = append(head, tArtHead.F(l, len(v.items)))
	case v.list.ReadAt == "" && m.gh.syncing[m.changeID]:
		return append(head, tArtReadingNow.In(l))
	case v.list.ReadAt == "":
		return append(head, tArtNeverRead.In(l))
	case len(head) == 0 || review.ArtifactOutcome(v.list.Outcome) == review.ArtifactsOK:
		return append(head, tArtNone.In(l))
	default:
		return head
	}
	var t itemLines
	for _, row := range v.rows(m, w) {
		t.add(row...)
	}
	if len(head) >= room {
		head = head[len(head)-1:] // (the notes give way to the list)
	}
	return append(head, t.view(&v.off, v.cur, room-len(head), w)...)
}

// rows are the items' lines: one each from artifactsWide cells, else two (the name, type
// and size; under them who wrote it, its commit and whether it is handed).
func (v *artifactsView) rows(m *Model, w int) [][]string {
	l := m.lang
	numW, nameW, typeW, sizeW := 0, 0, 0, 0
	for _, a := range v.items {
		numW = max(numW, len(strconv.Itoa(a.Number))+1)
		nameW = max(nameW, cellWidth(oneLine(a.Name)))
		typeW = max(typeW, cellWidth(artType(l, a.Type)))
		sizeW = max(sizeW, cellWidth(artBytes(a.BodyBytes)))
	}
	wide := w >= artifactsWide
	if wide {
		nameW = min(nameW, max(w/3, 12))
	} else {
		nameW = min(nameW, max(w-numW-typeW-sizeW-7, 8))
	}
	sep := tSep.In(l)
	out := make([][]string, 0, len(v.items))
	for _, a := range v.items {
		size := artBytes(a.BodyBytes)
		first := "  " + fit("#"+strconv.Itoa(a.Number), numW) + " " + fit(a.Name, nameW) + "  " + fit(artType(l, a.Type), typeW) +
			"  " + strings.Repeat(" ", sizeW-cellWidth(size)) + size
		meta := artMeta(l, a)
		if wide {
			out = append(out, []string{cut(first+"  "+strings.Join(meta, sep), w)})
			continue
		}
		out = append(out, []string{cut(first, w), cut(strings.Repeat(" ", numW+3)+strings.Join(meta, sep), w)})
	}
	return out
}

func (v *artifactsView) key(m *Model, s string) tea.Cmd {
	n := len(v.items)
	switch s {
	case "q", "esc":
		m.pop()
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
	case "n":
		if a, ok := v.current(); ok {
			return m.handArtifact(a)
		}
	case "o":
		return m.openArtifactPage()
	}
	return nil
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
	id, q, number := m.changeID, m.opt.Query, 0
	if one := viewOf[*artifactView](m); one != nil {
		number = one.number
	}
	// The count is the model's, not the list's: a list opened again never takes the answer
	// a list since closed asked for.
	m.artAsked++
	v.asked = m.artAsked
	seq := v.asked
	return func() tea.Msg {
		r := artifactsRead{seq: seq, number: number}
		r.list, r.err = q.Artifacts(m.ctx, me, id)
		if r.err == nil && number > 0 {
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
	if one != nil && one.number == read.number {
		switch {
		case read.one != nil:
			one.set(read.one)
		case errors.Is(read.oneErr, app.ErrNoArtifact):
			one.art, one.gone = nil, true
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
// (its mark), or, handed as it is now, taken back. One's own needs no handing.
func (m *Model) handArtifact(a readmodel.Artifact) tea.Cmd {
	l := m.lang
	if a.Mine {
		m.setStatus(i18n.Message(l, app.ErrArtifactMine))
		return nil
	}
	id, r, on := m.changeID, m.opt.Review, !a.Handed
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
	if n.NotHanded > 0 {
		return []string{cut(tArtOvLineNot.F(m.lang, n.Count, n.NotHanded), w)}
	}
	return []string{cut(tArtOvLine.F(m.lang, n.Count), w)}
}

// artifactCounts are the counts of the open change's artifacts (nil: it has none).
func (m *Model) artifactCounts() *readmodel.PRArtifacts {
	if m.ov == nil || m.ov.PR == nil || m.ov.PR.Artifacts == nil || m.ov.PR.Artifacts.Count == 0 {
		return nil
	}
	return m.ov.PR.Artifacts
}
