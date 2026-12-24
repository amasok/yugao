package tui

import (
	"slices"
	"strings"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// What the overview of one's own pull request says of the answers sent and of merging it
// (openspec/changes/archive/2026-12-23-pr-followup design-respond.md 4・6 章).

// roundsShown is how many rounds the overview lists: the older ones are counted.
const roundsShown = 8

// labeled is parts joined by sep after a label, on lines of w cells, the next lines under
// the first part.
func labeled(label string, parts []string, sep string, w int) []string {
	pad := strings.Repeat(" ", cellWidth(label))
	var out []string
	for _, s := range joinWrapped(parts, sep, max(w-cellWidth(label), 1)) {
		out = append(out, wrap(s, pad, w)...)
	}
	out[0] = label + strings.TrimPrefix(out[0], pad)
	return out
}

// respondSent reports whether the latest approval answered on the pull request, all of it
// done: the GitHub part's "sent" line then says all that the progress's part would.
func (m *Model) respondSent() bool {
	ov := m.ov
	return m.responding() && ov.LastSent != nil &&
		!slices.ContainsFunc(ov.Outbox, func(o readmodel.PublishOp) bool { return o.State != "done" })
}

// sentLines are what the last sending sent and when: after it ended, where its progress was.
// None while the approval that made the pull request is the latest one (its own part stays,
// publishSent).
func (m *Model) sentLines(w int) []string {
	ov, l := m.ov, m.lang
	if isTheirs(ov.BoardItem) || ov.LastSent == nil || len(ov.LastSent.Ops) == 0 || m.publishSent() {
		return nil
	}
	of, nth := map[string]int{}, map[string]int{}
	for _, o := range ov.LastSent.Ops {
		of[o.Kind]++
	}
	var parts, warns []string
	for _, o := range ov.LastSent.Ops {
		nth[o.Kind]++
		parts = append(parts, opName(l, o, nth[o.Kind], of[o.Kind])+" ✓")
		if s := "⚠ " + o.Warning.String(); o.Warning != "" && !slices.Contains(warns, s) {
			warns = append(warns, s)
		}
	}
	end := "  " + ago(l, m.opt.Now(), ov.LastSent.At)
	if m.respondSent() {
		end += m.approvalMark()
	}
	parts[len(parts)-1] += end
	out := labeled(tGhSent.In(l), parts, own(" → "), w)
	for _, s := range warns {
		out = append(out, wrap(s, "   ", w)...)
	}
	return out
}

// approvalMark is the latest approval's fingerprint and whether it was made in the browser.
func (m *Model) approvalMark() string {
	s := ""
	if fp := m.ov.OutboxFingerprint; len(fp) >= 12 {
		// The same digits approval show prints (design-output.md 3 章).
		s += tOutboxPrint.F(m.lang, fp[:12])
	}
	if m.ov.OutboxByWeb {
		// Approved in the browser (openspec/changes/archive/2026-12-07-web-approval design.md 7 章).
		s += tOutboxByWeb.In(m.lang)
	}
	return s
}

// mergeLines are whether the pull request can be merged, by the rules M opens by.
func (m *Model) mergeLines(w int) []string {
	st, l := m.ov.Merge, m.lang
	if st == nil {
		return nil
	}
	label := tGhMerge.In(l)
	if !st.Ready {
		var why []string
		for _, s := range st.Why {
			why = append(why, oneLine(s))
		}
		why[0] = tGhMergeNotYet.F(l, why[0])
		return labeled(label, why, tSep.In(l), w)
	}
	can := tGhMergeCan.In(l)
	if st.State != "" {
		can = tGhMergeCanState.F(l, oneLine(st.State))
	}
	out := labeled(label, []string{can, tGhMergeKey.In(l)}, tSep.In(l), w)
	if st.Warning != "" {
		for _, s := range wrap("⚠ "+oneLine(st.Warning), "   ", w) {
			out = append(out, stWarn.Render(s))
		}
	}
	return out
}

// approvers are the repository's people (anyone can approve a public one's) whose latest
// review approves one's own pull request, when it counts as approved: GitHub says so or,
// where no review is required (GitHub then says nothing), nobody asks for changes.
func (m *Model) approvers() []readmodel.PRReviewer {
	ov := m.ov
	if ov.PR == nil || isTheirs(ov.BoardItem) || ov.PR.ReviewDecision != "" && ov.PR.ReviewDecision != "APPROVED" {
		return nil
	}
	var out []readmodel.PRReviewer
	for _, r := range ov.PR.Reviewers {
		switch {
		case r.State == "APPROVED" && r.Insider:
			out = append(out, r)
		case r.State == "CHANGES_REQUESTED" && ov.PR.ReviewDecision == "":
			return nil
		}
	}
	return out
}

// mergeApproved reports whether one's own pull request is approved and can be merged.
func (m *Model) mergeApproved() bool {
	return m.ov.Merge != nil && m.ov.Merge.Ready && len(m.approvers()) > 0
}

// publishedTitles are the forms of what the heading says of a published change, the longest
// first: that it is approved and can be merged, the round after an answer was sent, or its
// pull request's number (design-respond.md 4.2).
func (m *Model) publishedTitles() []string {
	ov, l := m.ov, m.lang
	switch {
	case m.mergeApproved():
		return []string{tTurnApproved.In(l), tTurnApprovedShort.In(l)}
	case len(ov.Rounds) > 0 && !m.prClosed():
		s := tRoundN.F(l, len(ov.Rounds)+1)
		forms := []string{s}
		if ov.GH != nil && ov.GH.NewComments > 0 {
			s += tSep.In(l) + tTurnNewReplies.N(l, ov.GH.NewComments, gl().New, ov.GH.NewComments)
			forms = append(forms, s)
		}
		s += tSep.In(l) + tTurnSentAgo.F(l, ago(l, m.opt.Now(), ov.Rounds[len(ov.Rounds)-1].SentAt))
		forms = append(forms, s)
		slices.Reverse(forms)
		return forms
	}
	return []string{m.turnText(ov.BoardItem)}
}

// publishedTitle is the heading of a published change in w cells: the longest of
// publishedTitles that head leaves room for, or the shortest.
func (m *Model) publishedTitle(head string, w int) string {
	forms := m.publishedTitles()
	for _, s := range forms {
		if cellWidth(head)+1+cellWidth(s) <= w {
			return spread(head, s, w)
		}
	}
	return spreadCut(head, forms[len(forms)-1], w)
}

// roundLines are the record of one's own pull request (design-respond.md 6.2): a line for
// each round sent, and who approved it. None before the first answer and the approval.
func (m *Model) roundLines(w int) []string {
	ov, l := m.ov, m.lang
	approved := m.approvers()
	if isTheirs(ov.BoardItem) || len(ov.Rounds) == 0 && len(approved) == 0 {
		return nil
	}
	now := m.opt.Now()
	out := []string{rule(tRoundsRule.In(l), w)}
	rounds := ov.Rounds
	if n := len(rounds) - roundsShown; n > 0 {
		out = append(out, stDim.Render(cut("   "+gl().Ellipsis+" "+tRoundsOlder.N(l, n, n), w)))
		rounds = rounds[n:]
	}
	type line struct{ label, did, sent string }
	var lines []line
	label, did := cellWidth(tRoundApproved.In(l)), 0
	for _, r := range rounds {
		sent := tRoundSent.F(l, ago(l, now, r.SentAt))
		if r.Pending {
			sent = tRoundStacked.F(l, ago(l, now, r.SentAt))
		}
		ln := line{tRoundN.F(l, r.N), roundWords(l, r), sent}
		label, did = max(label, cellWidth(ln.label)), max(did, cellWidth(ln.did))
		lines = append(lines, ln)
	}
	pad := 3 + label + 3
	for _, ln := range lines {
		head := "   " + fit(ln.label, label) + "   "
		if room := pad + did + 3 + cellWidth(ln.sent); room <= w {
			out = append(out, head+fit(ln.did, did)+"   "+ln.sent)
			continue
		}
		// No room for the columns: when it was sent goes under what was done.
		body := wrap(ln.did+"\n"+ln.sent, strings.Repeat(" ", pad), w)
		body[0] = head + strings.TrimLeft(body[0], " ")
		for _, s := range body {
			out = append(out, cut(s, w))
		}
	}
	if len(approved) > 0 {
		var who []string
		for _, r := range approved {
			s := "✓ " + oneLine(r.Login)
			if !r.At.IsZero() {
				s += tSep.In(l) + ago(l, now, r.At)
			}
			who = append(who, s)
		}
		out = append(out, labeled("   "+fit(tRoundApproved.In(l), label)+"   ", who, tCIListSep.In(l), w)...)
	}
	return out
}

// roundWords is what was done in a round: others' comments, the talk, the fixes and the
// replies, those that are none left out.
func roundWords(l i18n.Lang, r readmodel.Round) string {
	var steps, last []string
	if r.Comments > 0 {
		steps = append(steps, tRoundComments.N(l, r.Comments, r.Comments))
	}
	if r.Talk > 0 {
		steps = append(steps, tRoundTalk.F(l, r.Talk))
	}
	if len(r.Fixes) > 0 {
		s := tRoundFixes.F(l, strings.Join(r.Fixes, " "))
		if r.MoreFixes > 0 {
			s += tRoundMoreFixes.F(l, r.MoreFixes)
		}
		last = append(last, s)
	}
	if r.Replies > 0 {
		last = append(last, tRoundReplies.N(l, r.Replies, r.Replies))
	}
	if len(last) > 0 {
		steps = append(steps, strings.Join(last, tSep.In(l)))
	}
	if len(steps) == 0 {
		return tRoundOther.In(l)
	}
	return strings.Join(steps, own(" → "))
}

// withdrawnLines are whose requests for changes were dismissed on GitHub, under the state.
func withdrawnLines(l i18n.Lang, pr *readmodel.PRState, w int) []string {
	var out []string
	for _, r := range pr.Reviewers {
		if r.Withdrawn {
			out = append(out, cut(strings.Repeat(" ", 12)+tGhWithdrawn.F(l, oneLine(r.Login)), w))
		}
	}
	return out
}

// sinceSent reports whether the diff screen shows what changed since the last sending (and
// not the whole change instead).
func (m *Model) sinceSent() bool {
	return m.dview.rng.mode == app.RangeSent && m.sinceNarrowed()
}

// unchangedSinceSent are the change's files the diff since the last sending does not have
// (none when the whole change is shown instead).
func (m *Model) unchangedSinceSent() []termsafe.Text {
	sd := m.shown()
	if !m.sinceSent() || m.diff == nil {
		return nil
	}
	in := map[termsafe.Text]bool{}
	for _, f := range sd.Files {
		in[f.Path] = true
	}
	var out []termsafe.Text
	for _, f := range m.diff.Files {
		if !in[f.Path] {
			out = append(out, f.Path)
		}
	}
	return out
}

// sentTitles are the forms of the diff's title since the last sending, the longest first.
func (m *Model) sentTitles() []string {
	l, ov := m.lang, m.ov
	from := ov.SentOID
	if d := m.dview.rng.diff; d != nil {
		from = d.BaseOID
	}
	forms := []string{tRangeTitleSent.F(l, shortOID(from), shortOID(ov.HeadOID)), tRangeTitleSentShort.In(l)}
	if h := m.gh.head; h != nil && h.Known && !h.GitHubOnly() && h.Ahead > 0 {
		forms = append([]string{forms[0] + tSep.In(l) + tRangeUnpushed.F(l, h.Ahead)}, forms...)
	}
	return forms
}

// ghResolvedWord is a thread resolved on GitHub, in words: by whom when it is known.
func ghResolvedWord(l i18n.Lang, g *readmodel.ThreadGitHub) string {
	if g.ResolvedBy == "" {
		return tStateResolved.In(l)
	}
	return tGhResolvedBy.F(l, oneLine(g.ResolvedBy))
}
