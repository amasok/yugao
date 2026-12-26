package tui

import (
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The marks of the reviews of other people's pull requests on the dashboard
// (openspec/changes/archive/2026-12-23-approval-marks): the kind an agent proposed, how many drafts wait to be
// accepted and are ready, and an old proposal, on the second line of section 4's rows, and
// the kind on section 1's; the words proposal: and is:reviewed that
// narrow by them. The marks only show: the kind sent is what the user approves on the confirmation
// screen.

var (
	tDashMarksLegend = i18n.New("案: agent が置いた種類の案。送る種類は、送るものの画面で確かめます",
		"proposed: the kind an agent put; check the kind to send on S")
	tDashMarksOnly = i18n.New("proposal: と is:reviewed は 1 レビュー待ちと 4 承認待ちで使えます",
		"proposal: and is:reviewed work in sections 1 and 4 only")
	tDashProposalBad = i18n.New("proposal: は approve・comment・changes・none (, で並べられます)",
		"proposal: takes approve, comment, changes or none (joined with ,)")
	tDashReviewsFailed = i18n.New("レビューの承認待ちを読めませんでした", "the reviews waiting for approval could not be read")
	tDashReviewsMore   = i18n.New("レビューの承認待ちは一部だけ出しています", "only some of the reviews waiting for approval are shown")
)

// dashReviewed is the value of is: for what an agent reviewed (sections 1 and 4 only).
const dashReviewed = "reviewed"

// dashProposals are the values of proposal: and the kinds they are ("" for no proposal).
var dashProposals = map[string]string{"approve": review.EventApprove, "comment": review.EventComment,
	"changes": review.EventRequestChanges, "none": ""}

// marksSection reports whether proposal: and is:reviewed narrow section s.
func marksSection(s readmodel.DashSection) bool {
	return s == readmodel.DashReview || s == readmodel.DashApprovals
}

// byMarks reports whether condition f narrows by the reviews' marks.
func (f dashFilter) byMarks() bool { return len(f.proposals) > 0 || f.has(dashReviewed) }

// marksMatch reports whether row r passes f's proposal: and is:reviewed (design.md 3 章): a
// review whose marks were read.
func marksMatch(f dashFilter, r readmodel.DashRow) bool {
	if !f.byMarks() {
		return true
	}
	m := r.Review
	if m == nil || (f.has(dashReviewed) && !m.Reviewed()) {
		return false
	}
	return len(f.proposals) == 0 ||
		slices.ContainsFunc(f.proposals, func(v string) bool { return dashProposals[v] == m.Event })
}

// proposedMark is the kind of m in words, its kind in its color; plain is the style of the
// words around it.
func proposedMark(l i18n.Lang, m *readmodel.ReviewMark, plain lipgloss.Style) string {
	s := readmodel.ProposedText(l, m.Event)
	st := stDim
	switch m.Event {
	case review.EventApprove:
		st = stAdd
	case review.EventComment:
		st = stHunk
	case review.EventRequestChanges:
		st = stDel
	}
	if head, kind, ok := strings.Cut(s, ": "); ok {
		return plain.Render(head+": ") + st.Render(kind)
	}
	return st.Render(s)
}

// reviewMarksLine is the second line of a review waiting for approval, on w cells after
// indent (design.md 2.4): what there is to send (sends), whose pull request it is (whose),
// then the marks. With no room, how many are ready goes first, then how many wait, whose it
// is and what there is to send; the kind and an old proposal's mark stay. How long ago the
// kind was proposed goes right after it and how long ago a draft was last changed after the
// counts, both dim, as of now (openspec/changes/archive/2026-12-25-approval-times design.md
// 4.2); they go before the counts do, the drafts' first.
func (c *CrossModel) reviewMarksLine(m *readmodel.ReviewMark, sends, whose, indent string, w int, now time.Time) string {
	l := c.lang
	waiting := readmodel.TextToAccept.F(l, m.Waiting)
	if m.Waiting > 0 {
		waiting = stThread.Render(waiting)
	}
	kind := proposedMark(l, m, lipgloss.NewStyle())
	// The last try each part is on: tried is how many of them went for want of room.
	const (
		lastDraftsAt = iota
		lastProposedAt
		lastReady
		lastWaiting
		lastWhose
		lastSends
		lastTry
	)
	var proposedAt, draftsAt string
	if a := ago(l, now, m.ProposedAt); a != "" && m.Event != "" {
		proposedAt = stDim.Render(readmodel.TextProposedAt.F(l, a))
	}
	if a := ago(l, now, m.DraftsAt); a != "" {
		draftsAt = stDim.Render(readmodel.TextDraftsAt.F(l, a))
	}
	for tried := 0; ; tried++ {
		var parts []string
		if tried <= lastSends && sends != "" {
			parts = append(parts, sends)
		}
		if tried <= lastWhose && whose != "" {
			parts = append(parts, whose)
		}
		if tried <= lastProposedAt {
			parts = append(parts, kind+proposedAt)
		} else {
			parts = append(parts, kind)
		}
		if tried <= lastWaiting {
			parts = append(parts, waiting)
		}
		if tried <= lastReady {
			parts = append(parts, readmodel.TextReady.F(l, m.Accepted))
		}
		if tried <= lastDraftsAt && draftsAt != "" {
			parts = append(parts, draftsAt)
		}
		if m.Old {
			parts = append(parts, stWarn.Render(readmodel.TextProposalOld.In(l)))
		}
		s := indent + strings.Join(parts, stDim.Render(readmodel.TextMarkSep.In(l)))
		if cellWidth(s) <= w || tried == lastTry {
			return fitStyled(s, w)
		}
	}
}

// proposedHead is what goes before the second line of a row of section 1 (design.md 3.1):
// the kind proposed and whether it is old, "" with no proposal; sep parts it from the rest.
func (c *CrossModel) proposedHead(r readmodel.DashRow, sep string) string {
	m := r.Review
	if m == nil || m.Event == "" || r.Section != readmodel.DashReview {
		return ""
	}
	s := proposedMark(c.lang, m, stDim) + stDim.Render(sep)
	if m.Old {
		s += stWarn.Render(readmodel.TextProposalOld.In(c.lang)) + stDim.Render(sep)
	}
	return s
}

// hasMarksLine reports whether one of rows of section 4 has the reviews' second line.
func hasMarksLine(rows []readmodel.DashRow) bool {
	return slices.ContainsFunc(rows, func(r readmodel.DashRow) bool { return r.Review != nil })
}

// dashReviewNotes are the notes of the repositories whose reviews' marks were not read, or
// not all (design.md 7.1), of those the section's filter keeps: always on section 4, on
// section 1 while its filter goes by the marks.
func (c *CrossModel) dashReviewNotes() []dashNote {
	d := c.dash
	if f := d.filters[d.sec]; d.sec != readmodel.DashApprovals && !(d.sec == readmodel.DashReview && f.byMarks()) {
		return nil
	}
	keep := d.filters[d.sec].repos
	var out []dashNote
	for _, cr := range c.crossRepos() {
		k := cr.RepoKey()
		if len(keep) > 0 && !slices.Contains(keep, k) {
			continue
		}
		switch {
		case cr.ReviewsFailed:
			out = append(out, dashNote{key: k, repo: cr.Name, text: termsafe.TextOf(tDashReviewsFailed.In(c.lang))})
		case cr.ReviewsMore:
			out = append(out, dashNote{key: k, repo: cr.Name, text: termsafe.TextOf(tDashReviewsMore.In(c.lang))})
		}
	}
	return out
}
