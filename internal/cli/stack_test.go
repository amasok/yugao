package cli

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The help of diff tells of every range it takes.
func TestDiffHelpRanges(t *testing.T) {
	t.Parallel()
	for _, r := range []string{app.RangeAll, app.RangeSinceReview, app.RangeSent, app.RangeThread, app.RangeTrunk} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			if !strings.Contains(hDiffLong.In(l), "\n  "+r+" ") || !strings.Contains(hfDiffRange.In(l), r) {
				t.Errorf("%s is not in the help (%v)", r, l)
			}
		}
	}
}

// The line of what is next in a stack: stacking again says what on (the layer under it,
// the trunk, or GitHub's own rebase of the stack), and a GitHub stack is merged on GitHub.
func TestStackNextLines(t *testing.T) {
	t.Parallel()
	stack := func(stale string, next readmodel.StackNext) *readmodel.Stack {
		return &readmodel.Stack{Trunk: "main", Size: 2, Position: 2, Next: next, Layers: []readmodel.StackLayer{
			{Position: 2, Here: true, ChangeID: "01HERE", Stale: stale}, {Position: 1, ChangeID: "01LOWER", Stale: stale}}}
	}
	for _, tc := range []struct {
		s      *readmodel.Stack
		ja, en string
	}{
		{stack(review.StaleLowerAdded, readmodel.StackNext{Kind: readmodel.NextRestack, Layer: 2}),
			"次: 2 段目を下の段に積み直す (手順は yugao review restack 01HERE)", "next: stack layer 2 again on the one under it (yugao review restack 01HERE says how)"},
		{stack(review.StaleLowerRewritten, readmodel.StackNext{Kind: readmodel.NextRestack, Layer: 2}),
			"次: 2 段目を下の段に積み直す (手順は yugao review restack 01HERE)", "next: stack layer 2 again on the one under it (yugao review restack 01HERE says how)"},
		{stack(review.StaleLowerLanded, readmodel.StackNext{Kind: readmodel.NextRestack, Layer: 1}),
			"次: 1 段目を土台 main に積み直す (下の段は土台に入りました。手順は yugao review restack 01HERE)", "next: stack layer 1 again on the trunk main (the layer under it went into the trunk; yugao review restack 01HERE says how)"},
		{stack(review.StaleTrunkMoved, readmodel.StackNext{Kind: readmodel.NextRestack, Layer: 1}),
			"次: GitHub で stack を積み直す (土台が進みました。手順は yugao review restack 01HERE)", "next: rebase the stack on GitHub (the trunk went ahead; yugao review restack 01HERE says how)"},
		{stack("", readmodel.StackNext{Kind: readmodel.NextReply, Layer: 2, Count: 1}),
			"次: 返事を待っている指摘 1 件に答える", "next: answer the 1 comment waiting for an answer"},
		{stack("", readmodel.StackNext{Kind: readmodel.NextReply, Layer: 2, Count: 3}),
			"次: 返事を待っている指摘 3 件に答える", "next: answer the 3 comments waiting for an answer"},
		{stack("", readmodel.StackNext{Kind: readmodel.NextMerge, Layer: 2}), "次: merge できる", "next: it can be merged"},
		{stack("", readmodel.StackNext{Kind: readmodel.NextNone}), "", ""},
		{stack("", readmodel.StackNext{Kind: "\x1b[2J"}), "", ""},
	} {
		if ja, en := stackNext(i18n.Ja, tc.s), stackNext(i18n.En, tc.s); ja != tc.ja || en != tc.en {
			t.Errorf("%+v:\n%q\n%q", tc.s.Next, ja, en)
		}
	}
	gh := stack("", readmodel.StackNext{Kind: readmodel.NextMerge, Layer: 2})
	gh.GitHub = 7
	if got := stackNext(i18n.Ja, gh); got != "次: merge できる" {
		t.Errorf("a GitHub stack: %q", got)
	}
	if got := stackPosition(i18n.Ja, gh); got != "重なり 2/2 (土台 main・GitHub の stack)" {
		t.Errorf("%q", got)
	}
	// (The trunk's name went through termsafe in the type; here it is kept on one line.)
	gh.GitHub, gh.Loose, gh.Trunk = 0, 1, "main\nx"
	if got := stackPosition(i18n.En, gh); strings.Contains(got, "\n") || !strings.HasPrefix(got, "stack 2/2 (trunk ") {
		t.Errorf("%q", got)
	}
}
