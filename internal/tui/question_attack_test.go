package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// In any room that can hold its id, state and short mark, with a long full width path, a
// question only thread's heading is no wider than the room where another thread's is not.
func TestAttackQuestionHeadWidths(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, state := range []review.TalkState{review.TalkAwaitingAgent, review.TalkOpen, review.TalkResolved} {
			th := questionThread("th_q0000000001", string(state))
			const long = "とても長い日本語のディレクトリ名/さらに長い日本語のファイル名.go"
			th.Anchor.Path, th.Anchor.Current.Path = long, long
			other := th
			other.Question = false
			// Below the id, the state and the short mark, the heading cannot fit: the screen
			// cuts it (TestAttackQuestionScreenWidths).
			least := cellWidth(short(th.ID) + tSep.In(l) + headStateShort(l, th) + tSep.In(l) + tQuestionOnlyShort.In(l))
			for w := least; w <= 200; w++ {
				s := threadHead(l, th, w)
				if cellWidth(threadHead(l, other, w)) <= w && cellWidth(s) > w {
					t.Fatalf("%s %s in %d cells: %q", l, state, w, s)
				}
			}
		}
	}
}

// The screen itself never passes the terminal's width.
func TestAttackQuestionScreenWidths(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for w := 30; w <= 130; w += 7 {
			th := questionThread("th_q0000000001", string(review.TalkOpen))
			th.Talk.First.Body = termsafe.TextOf(strings.Repeat("全角の質問", 30))
			m, _ := talkModel(th)
			m.lang = l
			m.ov.Role = "theirs"
			m.width = w
			m.dview.built = ""
			m.dview.clamp(m)
			for _, line := range strings.Split(ansi.Strip(m.render()), "\n") {
				if cellWidth(line) > w {
					t.Fatalf("%s %d cells: %d, %q", l, w, cellWidth(line), line)
				}
			}
		}
	}
}
