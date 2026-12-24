package tui

import (
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// What yugao asks the watching agents by itself (#257, openspec/changes/archive/2026-12-23-pr-followup
// design-respond.md 2.5): the dashboard's mark of a pull request watched, its preview's words
// of the agent and of the setting, and the writer of such a request.

var (
	tAutoWriter  = i18n.New("自動 (設定)", "automatic (setting)")
	tAutoKind    = i18n.New("%s (自動)", "%s (automatic)")
	tAutoOn      = i18n.New("自動で頼む: 入", "ask by itself: on")
	tAutoOff     = i18n.New("自動で頼む: 切", "ask by itself: off")
	tAutoReplies = i18n.New("返信案 %s", "replies %s")
	tAutoPlans   = i18n.New("対応案 %s", "plans %s")
	tAutoHint    = i18n.New("新しいコメントは @ で頼むか、設定 [agent] auto_request で自動にできます",
		"Ask about new comments with @, or let yugao ask by itself with the setting [agent] auto_request")

	tPrevGitHub     = i18n.New("GitHub", "GitHub")
	tPrevNew        = i18n.New("新しい", "new")
	tPrevChangesBy  = i18n.New("変更の依頼 (%s)", "changes requested (%s)")
	tPrevHeadSame   = i18n.New("head 同じ", "same head")
	tPrevHeadDiffer = i18n.New("head 違う", "head differs")
	tPrevNewCount   = i18n.New("%s %s 件", "%s %s")
)

// kindAuto is the author's kind of what yugao wrote as the user's setting says
// (actor.KindAuto): neither the user's words nor an agent's.
const kindAuto = "auto"

// msgWriter is who wrote msg as the conversation shows it, from its author column (never
// from its body).
func msgWriter(l i18n.Lang, msg readmodel.Message) string {
	switch msg.AuthorKind {
	case "user":
		if msg.FromChrome() {
			return tRoleYouChrome.In(l)
		}
		return tConvYou.In(l)
	case kindAuto:
		return tAutoWriter.In(l)
	}
	return gl().Agent + " " + oneLine(msg.Author)
}

// crossKindWord is the kind of request q in words, with who asked when the user did not.
func crossKindWord(l i18n.Lang, q readmodel.CrossRequest) string {
	w := reqKindWord(l, q.Kind)
	if q.Auto() {
		return tAutoKind.F(l, w)
	}
	return w
}

// watchedLocal is the last column of row r: s, with the mark of an agent watching the change.
func (c *CrossModel) watchedLocal(r readmodel.DashRow, s string) string {
	if _, ok := c.rowWatch(r); !ok {
		return s
	}
	if s == "" || s == "-" {
		return watchMark
	}
	return s + " " + watchMark
}

// minePreview reports whether r is an open pull request of the user's imported here: what
// yugao may ask about by itself.
func minePreview(r readmodel.DashRow) bool {
	return r.Section == readmodel.DashMine && r.Imported() && !r.Closed && r.Number > 0 && r.Change != nil
}

// mineGitHubLines are the preview's lines of GitHub on a pull request of the user's, as last
// synced: the review's state (who asks for changes), the checks and whether the heads are
// the same; and the threads with something new, by whom and when the newest was written.
func (c *CrossModel) mineGitHubLines(r readmodel.DashRow, w int, now time.Time) []string {
	l, g := c.lang, r.Change
	sep := tSep.In(l)
	var out []string
	if g.PRState == review.PROpen {
		state := decisionWord(l, g.ReviewDecision)
		// (GitHub gives no decision where no review is required)
		if len(g.ChangesBy) > 0 && (g.ReviewDecision == "" || g.ReviewDecision == "CHANGES_REQUESTED") {
			names := make([]string, len(g.ChangesBy))
			for i, s := range g.ChangesBy {
				names[i] = paint(stAuthor, oneLine(s))
			}
			state = tPrevChangesBy.F(l, strings.Join(names, ", "))
		}
		if state == "" {
			state = tGhOpen.In(l)
		}
		rest := ""
		if m := dashCI(g.Checks); m != "" {
			rest += sep + tDashPrevCI.F(l, m)
		}
		room := w - 1 - previewName
		switch g.Heads {
		case readmodel.HeadsSame:
			// (without room, who asks says more than that nothing differs)
			if s := rest + sep + tPrevHeadSame.In(l); cellWidth(state+s) <= room {
				rest = s
			}
		case readmodel.HeadsDiffer:
			rest += sep + tPrevHeadDiffer.In(l)
		}
		// Long names are cut, not what follows them.
		state = cut(state, max(room-cellWidth(rest), 1))
		out = append(out, previewLine(tPrevGitHub.In(l), state+rest, w))
	}
	if n := r.States.New; !r.Many && n > 0 {
		s := stNew.Render(tPrevNewCount.F(l, gl().New, unreadCount(n)))
		if !g.NewAt.IsZero() {
			if g.NewBy != "" {
				s += " " + paint(stAuthor, oneLine(g.NewBy))
			}
			s += sep + ago(l, now, g.NewAt)
		}
		out = append(out, previewLine(tPrevNew.In(l), s, w))
	}
	return out
}

// mineAgentLines are the preview's lines of the agent on a pull request of the user's: who
// watches it, whether yugao asks it by itself, and the proposals waiting.
func (c *CrossModel) mineAgentLines(r readmodel.DashRow, w int, now time.Time) []string {
	l := c.lang
	who := c.previewWatch(r, now)
	if _, ok := c.rowWatch(r); ok {
		who = watchMark + " " + who
	}
	var out []string
	if c.opt.AutoRequest == nil {
		out = append(out, previewLine(tPrevAgent.In(l), who, w))
	} else {
		auto := tAutoOff.In(l)
		if c.autoRequest {
			auto = tAutoOn.In(l)
		}
		if one := who + tSep.In(l) + auto; cellWidth(one) <= w-1-previewName {
			out = append(out, previewLine(tPrevAgent.In(l), one, w))
		} else {
			// No room for both on one line: the setting is kept in sight.
			out = append(out, previewLine(tPrevAgent.In(l), who, w), previewLine("", auto, w))
		}
	}
	if r.Many {
		out = append(out, previewLine(tPrevPlans.In(l), tDashMany.In(l), w))
	} else if n := r.Proposals; n > 0 {
		var parts []string
		plans := min(r.Plans, n)
		if n > plans {
			parts = append(parts, tAutoReplies.F(l, unreadCount(n-plans)))
		}
		if plans > 0 {
			parts = append(parts, tAutoPlans.F(l, unreadCount(plans)))
		}
		out = append(out, previewLine(tPrevPlans.In(l), stProposal.Render(gl().Agent+" "+strings.Join(parts, tSep.In(l))), w))
	}
	if c.opt.AutoRequest != nil && !c.autoRequest {
		for _, s := range wrap(tAutoHint.In(l), " ", w) {
			out = append(out, stDim.Render(s))
		}
	}
	return append(out, "")
}
