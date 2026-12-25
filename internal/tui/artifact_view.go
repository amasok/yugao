package tui

// One artifact's body (openspec/changes/pr-artifacts design-tui.md 4.3・4.4). Markdown is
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

// isMD reports whether the artifact shown is Markdown.
func (v *artifactView) isMD() bool { return v.art != nil && v.art.Type == review.ArtifactMarkdown }

func (v *artifactView) showsMD(m *Model) bool { return v.isMD() && !m.raw }

func (v *artifactView) hidesMD(*Model) bool { return v.isMD() }

func (v *artifactView) title(m *Model) string {
	name := ""
	if v.art != nil {
		name = oneLine(v.art.Name)
	}
	return strings.TrimSpace(tArtOneTitle.F(m.lang, v.number, name)) + " " + gl().Rule + " " + m.prWords()
}

func (v *artifactView) lines(m *Model, w, room int) []string {
	switch {
	case v.gone:
		return []string{tArtGone.In(m.lang)}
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
	switch s {
	case "q", "esc":
		m.pop()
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
		if v.art != nil {
			return m.handArtifact(*v.art)
		}
	case "o":
		return m.openArtifactPage()
	}
	return nil
}
