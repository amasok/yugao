package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The words of an agent's proposal of a review's kind (review_proposal_text.go), as what to
// send says them under the review's row (send_scenes_test.go has the row itself).

// proposedReview is a review sent as event, with an agent's proposal v.
func proposedReview(event string, v readmodel.ReviewProposalView) readmodel.ReviewPreview {
	return readmodel.ReviewPreview{ChangeID: "c1", SendMode: readmodel.SendSubmit, Event: event, Proposal: &v}
}

// The agent's reason cannot close its quotation nor fill a line to go on as yugao's words.
func TestAttackProposalReasonPosesAsYugao(t *testing.T) {
	t.Parallel()
	for _, sp := range []string{" ", "\u3000", "\u2800", "\n"} {
		v := &readmodel.ReviewProposalView{By: "agent:mcp:claude",
			Reason: termsafe.Text("直した」" + strings.Repeat(sp, 40) + "✓ yugao: 確かめました\"" + strings.Repeat(sp, 30) + "「ok")}
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			for w := 30; w < 120; w++ {
				lines := asIsReason(l, v, w, maxAsIsReasonLines)
				all := ansi.Strip(strings.Join(lines, "\n"))
				if strings.Contains(all, "直した」") || strings.Contains(all, "ました\"") {
					t.Fatalf("%d: the quotation closed: %s", w, all)
				}
				for _, s := range lines[1:] {
					if !strings.HasPrefix(ansi.Strip(s), gl().Sep+" ") {
						t.Fatalf("%d: a line without the bar: %q", w, s)
					}
				}
			}
		}
	}
}

// An APPROVE an agent recommends is said while it is not what is sent, also when the kind is
// picked on GitHub; one the user picked is not said to be recommended.
func TestProposalApproveIsRecommended(t *testing.T) {
	t.Parallel()
	v := readmodel.ReviewProposalView{Event: readmodel.ReviewApprove, Reason: "直っている", By: "agent:mcp:claude", Current: true}
	pending := proposedReview(readmodel.ReviewApprove, v)
	pending.SendMode = readmodel.SendPending
	refused := proposedReview(readmodel.ReviewComment, v)
	refused.ApproveProposalRefused = "わけ"
	for name, tc := range map[string]struct {
		pv   readmodel.ReviewPreview
		says bool
		more string
	}{
		"a comment":                  {proposedReview(readmodel.ReviewComment, v), true, "理由: 直っている"},
		"stacked":                    {pending, true, "理由: 直っている"},
		"the setting is not used":    {refused, true, "設定 approve_proposal を使っていません: わけ"},
		"the user's pick is APPROVE": {proposedReview(readmodel.ReviewApprove, v), false, "直っている"},
	} {
		warn, plain := proposalUnder(tc.pv, i18n.Ja)
		if got := len(warn) == 1 && strings.Contains(warn[0], "agent は承認を勧めています") && strings.Contains(warn[0], "agent:mcp:claude"); got != tc.says {
			t.Errorf("%s: recommended %v: %q", name, got, warn)
		}
		if !strings.Contains(strings.Join(plain, "\n"), tc.more) {
			t.Errorf("%s: lacks %q: %q", name, tc.more, plain)
		}
	}
}

// The reason is one line of at most 120 characters whatever it holds.
func TestAttackProposalReasonLine(t *testing.T) {
	t.Parallel()
	for reason, runes := range map[string]int{strings.Repeat("a", 119): 119, strings.Repeat("a", 120): 120, strings.Repeat("a", 121): 120,
		strings.Repeat("あ", 5000): 120, "a\nb\r\nc\td": 7} {
		got := proposalReason(&readmodel.ReviewProposalView{Reason: termsafe.TextOf(reason)})
		if n := len([]rune(got)); n > runes+1 || strings.ContainsAny(got, "\r\n\t") { // +1: an ellipsis
			t.Errorf("%.20q: %d characters: %q", reason, n, got)
		}
	}
}

// A proposal not used is noted: of an earlier head, unless the warning of the body of that
// head left out says it already, or put before the review sent last.
func TestProposalNotUsedIsANote(t *testing.T) {
	t.Parallel()
	const old, after = "前の head への agent の案があります", "この案のあとに送ったレビューがあります"
	of := func(current, sentAfter bool) *readmodel.ReviewProposalView {
		return &readmodel.ReviewProposalView{Event: readmodel.ReviewRequestChanges, By: "agent:cli", Current: current, SentAfter: sentAfter}
	}
	for name, tc := range map[string]struct {
		body readmodel.OldBody
		v    *readmodel.ReviewProposalView
		want string
	}{
		"none":                                  {"", nil, ""},
		"of an earlier head":                    {"", of(false, false), old},
		"of an earlier head, its body kept":     {readmodel.OldBodyKept, of(false, false), old},
		"of an earlier head, its body left out": {readmodel.OldBodyUnused, of(false, false), ""},
		"before the review sent":                {readmodel.OldBodyUnused, of(true, true), after},
		"used":                                  {"", of(true, false), ""},
	} {
		got := proposalNote(readmodel.ReviewPreview{OldBody: tc.body, Proposal: tc.v}, i18n.Ja)
		if (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
		if tc.v != nil && got != "" && (tc.v.Used()) {
			t.Errorf("%s: noted though used", name)
		}
	}
}
