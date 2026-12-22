package tui

import (
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// The TUI's lane goes with the user's word and with a plan accepted (#263): the use case
// puts it on a change with none.
func TestLaneGoesWithSayAndPlan(t *testing.T) {
	t.Parallel()
	const lane = review.Lane("prj-a")
	sent := fakeComment("cm_1", me, "見て")
	sent.Draft = false
	m, rec := talkModel(talkThread("th_talk0000001", string(review.TalkAwaitingAgent), sent))
	m.opt.Lane = lane
	onHeading(t, m, "th_talk0000001")
	keyCmd(m, "i")
	saveInput(t, m, "どう?")
	if len(rec.says) != 1 || rec.says[0].Lane != lane {
		t.Errorf("say: %+v", rec.says)
	}
	keyCmd(m, "C")
	saveInput(t, m, "全体では")
	if len(rec.started) != 1 || rec.started[0].Lane != lane {
		t.Errorf("a new thread: %+v", rec.started)
	}

	for _, key := range []string{"a", "e"} {
		m, w := planModel(t, planThread("th_plan0000001", planOf("waiting", 2, "直します")))
		m.opt.Lane = lane
		if key == "e" {
			keyCmd(m, key)
			saveInput(t, m, "人の案")
		} else {
			for _, msg := range msgsOf(keyCmd(m, key)) {
				m.update(msg)
			}
		}
		if len(w.lanes) != 1 || w.lanes[0] != lane {
			t.Errorf("%s: lanes %v (%s)", key, w.lanes, w.got())
		}
	}
}
