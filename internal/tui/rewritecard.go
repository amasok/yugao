package tui

// The rewrites of the title and body the agents propose (#253, openspec/changes/archive/2026-12-23-body-threads
// design-screens.md 1・6 章): a plan's frame with what it tells and, made by yugao from the
// texts of now, the lines it changes. Every line changed is drawn, and raw: accepting it
// writes them at once.

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

var (
	tCardRewrite      = i18n.New("◆ 書き換え案", "◆ rewrite")
	tCardRewriteYours = i18n.New("あなたの書き換え案", "your rewrite")
	tCardRewriteStale = i18n.New("もとの本文が変わりました", "the text it was made on changed")
	tCardVerRewrite   = i18n.New("前の版 書き換え案", "earlier version, rewrite")
	// The records of a rewrite, as those of a plan (tCardRecPlanAccepted).
	tCardRecRewriteDiscarded = i18n.New("✗ 捨てた書き換え案", "✗ rewrite thrown away")
	tCardRecRewriteAccepted  = i18n.New("✓ 受け入れた書き換え案", "✓ rewrite accepted")
	tCardRecRewriteEdited    = i18n.New("直して受け入れた書き換え案 (もとの説明)", "rewrite edited and accepted (the agent's note)")

	// What it changes: the title's word, the body's.
	tRewriteHead     = i18n.New("── 題 %s ・ 本文 %s ──", "── title %s · body %s ──")
	tRewriteKeep     = i18n.New("変えない", "unchanged")
	tRewriteChange   = i18n.New("変える", "changed")
	tRewriteChanged  = i18n.New("書き換えた", "rewritten")
	tRewriteCount    = i18n.New("+%d −%d 行", "+%d −%d lines")
	tRewriteTitleDel = i18n.New("題 − %s", "title − %s")
	tRewriteTitleAdd = i18n.New("題 + %s", "title + %s")
	tRewriteSkipped  = i18n.NewN("… 変わらない %d 行", "… %d unchanged line", "… %d unchanged lines")
	tRewriteNewTitle = i18n.New("── 案の題 ──", "── its title ──")
	tRewriteNewBody  = i18n.New("── 案の本文 (全文) ──", "── its body, whole ──")
	tRewriteCannot   = i18n.New("⚠ この案は受け入れられません。agent の置き直しを待つか、r で頼みます",
		"⚠ this cannot be accepted: wait for the agent to put it again, or ask with r")

	tRewriteProp     = i18n.New("書き換え案", "rewrite")
	tRewriteAccepted = i18n.New("書き換え案を受け入れた", "rewrite accepted")
	// What a said, before the pull request and after it.
	tRewriteOKBody  = i18n.New("受け入れました。本文を書き換えました (続きは r)", "accepted: the body is rewritten (r to go on)")
	tRewriteOKTitle = i18n.New("受け入れました。題を書き換えました (続きは r)", "accepted: the title is rewritten (r to go on)")
	tRewriteOKBoth  = i18n.New("受け入れました。題と本文を書き換えました (続きは r)", "accepted: the title and body are rewritten (r to go on)")
	tRewriteOKAfter = i18n.New("受け入れました。まだ送っていません (E で確かめて承認)", "accepted, not sent yet (E to check and approve)")
	tRewriteIsIn    = i18n.New("受け入れた書き換え案は、もう題・本文に入っています", "an accepted rewrite is in the title and body already")
	tRewriteEditing = i18n.New("書き換え案を直す (1 行目が題、空行のあとが本文。保存すると受け入れたことになります)",
		"edit the rewrite (the first line is the title, the body after a blank line; saving accepts it)")
)

// rewriteContext is how many unchanged lines are drawn before and after a changed one.
const rewriteContext = 2

// rewriteKey is what a rewrite's rows were made of.
type rewriteKey struct {
	prop         string // propKey: the texts it puts, and the digest of those it was made on
	width        int
	whole, stale bool
	ascii        bool
	theme        *theme
	lang         i18n.Lang
}

// rewriteCacheMax is how many rewrites' rows are kept.
const rewriteCacheMax = 16

// staleRewrite reports whether rw, waiting, was made on other texts than those on the screen.
func (m *Model) staleRewrite(rw *readmodel.PlanRewrite) bool {
	return rw != nil && (rw.Stale || m.ov == nil || rw.Base != m.ov.TextBase)
}

// staleProposal is staleRewrite of proposal p, when it waits.
func (m *Model) staleProposal(p readmodel.DraftItem) bool {
	return p.Proposal == "waiting" && m.staleRewrite(p.Rewrite)
}

// rewriteHidden warns of what GitHub would not show of the body rw puts (nil: nothing).
func (m *Model) rewriteHidden(rw *readmodel.PlanRewrite) []string {
	if !rw.Body {
		return nil
	}
	if hid := review.HiddenParts(rw.ToBody.String()); len(hid) > 0 {
		return []string{hiddenPartsWarn(m.lang, hid)}
	}
	return nil
}

// planRewriteLines are the lines of t's plan's rewrite in width cells, warn first (what
// GitHub would not show), under its note: what changes of the title and body of now, line by
// line; that it cannot be accepted; or, whole (the thread's own screen), the texts it puts.
func (m *Model) planRewriteLines(t readmodel.Thread, width int, whole bool) (warn, lines []string) {
	p := t.Plan
	key := rewriteKey{prop: propKey(planProposal(t)), width: width, whole: whole, ascii: gl().ascii, theme: th(), lang: m.lang,
		stale: p.State == "waiting" && m.staleRewrite(p.Rewrite)}
	if p.State != "waiting" {
		key.prop = p.State + "\x00" + key.prop
	}
	if d, ok := m.rewrites[key]; ok {
		return d[0], d[1]
	}
	warn = m.rewriteHidden(p.Rewrite)
	switch {
	case p.State != "waiting":
		lines = m.rewriteTexts(p.Rewrite, tRewriteChanged, width, whole)
	case key.stale:
		if whole {
			lines = m.rewriteTexts(p.Rewrite, tRewriteChange, width, true)
		}
		lines = append(lines, styled(stWarn.Render, wrap(tRewriteCannot.In(m.lang), "", width))...)
	case whole:
		lines = m.rewriteTexts(p.Rewrite, tRewriteChange, width, true)
	default:
		lines = m.rewriteDiff(p.Rewrite, width)
	}
	if m.rewrites == nil || len(m.rewrites) >= rewriteCacheMax {
		m.rewrites = map[rewriteKey][2][]string{}
	}
	m.rewrites[key] = [2][]string{warn, lines}
	return warn, lines
}

// styled is ss each drawn by f.
func styled(f func(...string) string, ss []string) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = f(s)
	}
	return out
}

// rawLines is s broken into rows of width cells, nothing of it dropped.
func rawLines(s string, width int) []string {
	return strings.Split(hardwrapCells(expandTabs(s), max(width, 1), true), "\n")
}

// rewriteTexts are which of the texts rw changes (in the word changed) and, whole, the
// texts it puts, raw.
func (m *Model) rewriteTexts(rw *readmodel.PlanRewrite, changed i18n.Text, width int, whole bool) []string {
	l := m.lang
	word := func(on bool) string {
		if on {
			return changed.In(l)
		}
		return tRewriteKeep.In(l)
	}
	out := []string{stDim.Render(cut(tRewriteHead.F(l, word(rw.Title), word(rw.Body)), width))}
	if !whole {
		return out
	}
	put := func(head i18n.Text, changed bool, text termsafe.Text) {
		if !changed {
			return
		}
		out = append(out, stDim.Render(cut(head.In(l), width)))
		for _, s := range strings.Split(text.String(), "\n") {
			out = append(out, rawLines(s, width)...)
		}
	}
	put(tRewriteNewTitle, rw.Title, rw.ToTitle)
	put(tRewriteNewBody, rw.Body, rw.ToBody)
	return out
}

// rewriteDiff is what rw changes of the texts on the screen: every line changed, and the
// others counted but for those next to a change.
func (m *Model) rewriteDiff(rw *readmodel.PlanRewrite, width int) []string {
	l := m.lang
	title, body := tRewriteKeep.In(l), tRewriteKeep.In(l)
	var ls []readmodel.EditLine
	if rw.Title {
		title = tRewriteChange.In(l)
	}
	if rw.Body {
		var added, removed int
		ls, added, removed = app.EditDiff(review.NormalizeNL(m.ov.TextBody.String()), rw.ToBody.String())
		body = tRewriteCount.F(l, added, removed)
	}
	out := []string{stDim.Render(cut(tRewriteHead.F(l, title, body), width))}
	if rw.Title {
		out = append(out, styled(stDel.Render, rawLines(tRewriteTitleDel.F(l, oneLine(m.ov.TextTitle)), width))...)
		out = append(out, styled(stAdd.Render, rawLines(tRewriteTitleAdd.F(l, oneLine(rw.ToTitle)), width))...)
	}
	near := make([]bool, len(ls))
	for i, x := range ls {
		if x.Op == " " {
			continue
		}
		for j := max(i-rewriteContext, 0); j <= min(i+rewriteContext, len(ls)-1); j++ {
			near[j] = true
		}
	}
	for i := 0; i < len(ls); i++ {
		if !near[i] {
			n := 1
			for i+n < len(ls) && !near[i+n] {
				n++
			}
			if n > 1 { // (one line takes no more room than its count)
				out = append(out, stDim.Render(cut("  "+tRewriteSkipped.N(l, n, n), width)))
				i += n - 1
				continue
			}
		}
		mark, draw := "  ", func(s ...string) string { return strings.Join(s, "") }
		switch ls[i].Op {
		case "+":
			mark, draw = "+ ", stAdd.Render
		case "-":
			mark, draw = "− ", stDel.Render
		}
		for j, s := range rawLines(ls[i].Text.String(), width-cellWidth(mark)) {
			if j > 0 {
				mark = strings.Repeat(" ", cellWidth(mark))
			}
			out = append(out, draw(mark+s))
		}
	}
	return out
}

// rewriteDone is what a says once rewrite rw is accepted.
func (m *Model) rewriteDone(rw *readmodel.PlanRewrite) string {
	t := tRewriteOKBody
	switch {
	case m.ov == nil || !beforePR(m.ov):
		t = tRewriteOKAfter
	case rw.Title && rw.Body:
		t = tRewriteOKBoth
	case rw.Title:
		t = tRewriteOKTitle
	}
	return t.In(m.lang)
}

// rewriteShown reports whether rewrite p is the one its thread is drawn with: a proposal of
// a conversation read later than the threads is on no screen yet.
func (m *Model) rewriteShown(p readmodel.DraftItem) bool {
	th := m.findThread(p.Thread)
	return th != nil && th.Plan != nil && propKey(planProposal(*th)) == propKey(p)
}

// rewriteInput is the input e opens on rewrite p: the title and the body as they would be.
func (m *Model) rewriteInput(p readmodel.DraftItem) inputState {
	title, body := m.ov.TextTitle.String(), review.NormalizeNL(m.ov.TextBody.String())
	if p.Rewrite.Title {
		title = p.Rewrite.ToTitle.String()
	}
	if p.Rewrite.Body {
		body = p.Rewrite.ToBody.String()
	}
	seen := p.Rewrite.Seen(p.Body, p.Version)
	return inputState{kind: inAcceptEdit, thread: p.Thread, initial: title + "\n\n" + body, version: p.Version, plan: true,
		rewrite: &seen, title: tRewriteProp.In(m.lang), header: tRewriteEditing.In(m.lang)}
}

// saveRewrite accepts the rewrite the input holds as the user edited it, text the title and
// the body. Refused, the input stays open with the text.
func (m *Model) saveRewrite(text string) tea.Cmd {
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
	id, seen, rv, lane := m.input.thread, *m.input.rewrite, m.opt.Review, m.opt.Lane
	done := m.rewriteDone(&readmodel.PlanRewrite{Title: m.ov != nil && title != m.ov.TextTitle.String(),
		Body: m.ov != nil && body != review.NormalizeNL(m.ov.TextBody.String())})
	return func() tea.Msg {
		_, err := rv.EditRewrite(m.ctx, me, lane, id, seen, title, body)
		return doneMsg{status: done, err: err, saved: true, after: func(m *Model) {
			m.input = nil
			m.dview.setOpen(m, id, false)
		}}
	}
}

// acceptRewrite is a on rewrite p, drawn: accepted as it was drawn, its thread is folded.
func (m *Model) acceptRewrite(p readmodel.DraftItem) tea.Cmd {
	rv, lane, seen := m.opt.Review, m.opt.Lane, p.Rewrite.Seen(p.Body, p.Version)
	return m.write(m.rewriteDone(p.Rewrite), func(ctx context.Context) error {
		_, err := rv.AcceptRewrite(ctx, me, lane, p.Thread, seen)
		return err
	}, func(m *Model) { m.dview.setOpen(m, p.Thread, false) })
}
