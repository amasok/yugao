package tui

// One artifact's body (openspec/changes/archive/2026-12-25-pr-artifacts design-tui.md 4.3・4.4). Markdown is
// drawn as another person's comment is: through termsafe, then mdrender, its links as
// text ⟨URL⟩, its images not fetched, its HTML comments hidden and counted, m for the raw
// text. HTML and a type yugao does not know are never drawn: their source's characters,
// through termsafe, with the lines' numbers. yugao reads nothing a body names (a script, a
// link, an image) and writes no body to a file to open it.

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// artifactView is the screen (a view and an mdView, view.go). It is opened by its number,
// and shows the copy read for it.
type artifactView struct {
	number int
	art    *readmodel.Artifact // nil: not read yet, or gone
	gone   bool                // it is no longer among the copies
	off    int
	// draft is the name of the proposal shown in place of an artifact ("": an artifact), dr
	// it as read (design-write.md 3.3): text written here, drawn as Markdown of one's own.
	draft string
	dr    *readmodel.ArtifactDraft
	// src are the source's lines of an artifact that is not Markdown, made for srcW cells.
	src  []string
	srcW int
}

// set takes the copy read: the place stays when it is the same text.
func (v *artifactView) set(a *readmodel.Artifact) {
	if v.art == nil || v.art.Mark != a.Mark {
		v.off = 0
	}
	v.art, v.gone, v.src, v.srcW = a, false, nil, 0
}

// setDraft takes the proposal read: the place stays when it is the same text.
func (v *artifactView) setDraft(d *readmodel.ArtifactDraft) {
	if v.dr == nil || v.dr.Body != d.Body {
		v.off = 0
	}
	v.dr, v.gone = d, false
}

// isMD reports whether what is shown is Markdown: an artifact of that type, or a proposal.
func (v *artifactView) isMD() bool {
	return v.dr != nil || v.art != nil && v.art.Type == review.ArtifactMarkdown
}

func (v *artifactView) showsMD(m *Model) bool { return v.isMD() && !m.raw }

// hidesMD: another person's Markdown has its HTML comments left out and counted; a
// proposal, which is to be sent, is shown whole.
func (v *artifactView) hidesMD(*Model) bool { return v.isMD() && v.dr == nil }

func (v *artifactView) title(m *Model) string {
	if v.draft != "" {
		return tArtDraftTitle.F(m.lang, oneLine(v.draft)) + " " + gl().Rule + " " + m.prWords()
	}
	name := ""
	if v.art != nil {
		name = oneLine(v.art.Name)
	}
	return strings.TrimSpace(tArtOneTitle.F(m.lang, v.number, name)) + " " + gl().Rule + " " + m.prWords()
}

func (v *artifactView) lines(m *Model, w, room int) []string {
	switch {
	case v.gone && v.draft != "":
		return []string{tArtDraftGone.In(m.lang)}
	case v.gone:
		return []string{tArtGone.In(m.lang)}
	case v.dr != nil:
		return v.draftLines(m, w, room)
	case v.art == nil:
		return []string{tListLoading.In(m.lang)}
	}
	head, body := v.head(m, w), v.body(m, w)
	if len(head)+3 > room {
		// Too low for the head to stay: it scrolls away with the body.
		return scrolled(append(head, body...), &v.off, room)
	}
	return append(head, scrolled(body, &v.off, room-len(head))...)
}

// draftLines are a proposal's lines: who wrote it and what sending it would do, that it is
// not on GitHub, and its body, drawn as Markdown (m: its raw text, which is what is sent).
func (v *artifactView) draftLines(m *Model, w, room int) []string {
	d, l, sep := *v.dr, m.lang, tSep.In(m.lang)
	first := append(draftMeta(m, d)[:1:1], artType(l, d.Type), artBytes(d.BodyBytes), draftMeta(m, d)[1])
	head := wrap(strings.Join(first, sep), " ", w)
	head = append(head, wrap(tArtDraftNotSent.In(l), " ", w)...)
	head = append(head, rule("", w))
	body := mdLinesWhole(m, d.Body, " ", w, m.raw)
	if len(head)+3 > room {
		return scrolled(append(head, body...), &v.off, room)
	}
	return append(head, scrolled(body, &v.off, room-len(head))...)
}

// head are the lines above the body: who wrote it and what it is, its commit and whether
// the agents see it, and what is to be known of a body that is not drawn or not whole.
func (v *artifactView) head(m *Model, w int) []string {
	a, l, sep := *v.art, m.lang, tSep.In(m.lang)
	first := []string{artWriter(l, a), tArtExternal.In(l), artType(l, a.Type), artBytes(a.BodyBytes)}
	if at := artTime(a.UpdatedAt); at != "" {
		first = append(first, tArtUpdated.F(l, at))
	}
	if !a.Mine && a.Updater != "" && a.Creator != "" && a.Updater != a.Creator {
		first = append(first, tArtUpdatedBy.F(l, oneLine(a.Creator)))
	}
	commit := tArtUnbound.In(l)
	switch head := ""; {
	case a.CommitOID == "":
	case a.OnHead:
		commit = tArtCommitHead.F(l, shortOID(a.CommitOID))
	default:
		if m.ov != nil && m.ov.PR != nil {
			head = m.ov.PR.GitHubHeadOID
		}
		commit = tArtCommitOther.F(l, shortOID(a.CommitOID))
		if head != "" {
			commit = tArtCommitOld.F(l, shortOID(a.CommitOID), shortOID(head))
		}
	}
	out := wrap(strings.Join(first, sep), " ", w)
	handed, warn := tArtNotHanded.In(l), false
	switch {
	case a.Mine:
		handed = tArtMineSeen.In(l)
	case a.HandedStale:
		handed, warn = tArtStaleLong.In(l), true
	case a.Handed:
		handed = tArtHandedNoAt.In(l)
		if at := artTime(a.HandedAt); at != "" {
			handed = tArtHandedAt.F(l, at)
		}
	}
	if warn {
		out = append(out, wrap(commit, " ", w)...)
		for _, s := range wrap(handed, " ", w) {
			out = append(out, stWarn.Render(s))
		}
	} else {
		out = append(out, wrap(commit+sep+handed, " ", w)...)
	}
	if !v.isMD() {
		note := tArtHTMLNote
		if a.Type != review.ArtifactHTML {
			note = tArtOtherNote
		}
		out = append(out, wrap(note.In(l), " ", w)...)
		out = append(out, wrap(tArtSeeOnGitHub.In(l), " ", w)...)
	}
	if a.BodyTruncated {
		for _, s := range wrap(tArtCut.In(l), " ", w) {
			out = append(out, stWarn.Render(s))
		}
	}
	return append(out, rule("", w))
}

// body are the body's lines in w cells.
func (v *artifactView) body(m *Model, w int) []string {
	a := *v.art
	if a.Body == "" {
		return []string{stDim.Render(tArtEmptyBody.In(m.lang))}
	}
	if v.isMD() {
		return mdLines(m, a.Body, " ", w, m.raw)
	}
	if v.src == nil || v.srcW != w {
		v.src, v.srcW = sourceLines(a.Body.String(), w), w
	}
	return v.src
}

// sourceLines are text's lines with their numbers, in w cells: a line too long goes on
// under its number. text went through termsafe: it holds no escape of its own.
func sourceLines(text string, w int) []string {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	nw := max(len(strconv.Itoa(len(lines))), 3)
	inner := max(w-nw-2, 10)
	blank := strings.Repeat(" ", nw+2)
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		num := stDim.Render(" " + strings.Repeat(" ", nw-len(strconv.Itoa(i+1))) + strconv.Itoa(i+1) + " ")
		for j, part := range strings.Split(wrapCells(expandTabs(line), inner), "\n") {
			if j == 0 {
				out = append(out, num+part)
				continue
			}
			out = append(out, blank+part)
		}
	}
	return out
}

func (v *artifactView) key(m *Model, s string) tea.Cmd {
	row := ""
	if v.draft != "" {
		row = sendArtifactKey + v.draft
	}
	if cmd, ok := m.sendKey(s, row); ok {
		return cmd
	}
	switch s {
	case "q", "esc":
		m.pop()
	case "@":
		return m.openAskOn("", askSpot{})
	case "j", "down":
		v.off++
	case "k", "up":
		v.off = max(v.off-1, 0)
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b":
		v.off = max(v.off+pageStep(m.room(v.keys(m)), s), 0)
	case "home":
		v.off = 0
	case "G", "end":
		v.off = 1 << 30
	case "m":
		if !v.isMD() {
			m.setStatus(tArtNoHTMLRaw.In(m.lang))
			return nil
		}
		toggleRaw(m)
	case "n":
		if v.draft != "" {
			m.setStatus(tArtNoHandDraft.In(m.lang))
			return nil
		}
		if v.art != nil {
			return m.handArtifact(*v.art)
		}
	case "e":
		if v.dr != nil {
			return m.editArtifactDraft(v.draft)
		}
	case "x":
		if v.dr != nil {
			m.dropArtifactDraft(v.draft, v.dr.Mark, v.dr.Op != nil, nil)
		}
	case "o":
		return m.openArtifactPage()
	}
	return nil
}
