package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// Both notes of the revocations are told together, on the line and on the merge's card,
// and neither hides the other (#237, #239).
func TestAttackSendTellsBothNotesOfRevokes(t *testing.T) {
	t.Parallel()
	for _, card := range []*mergeCard{nil, {}} {
		m := &Model{card: card}
		m.gotSend(sendMsg{res: readmodel.SendResult{Sent: 1, Responded: []string{"c1"}, RevokeFailed: 1, RevokesNearFull: true}})
		for _, want := range []string{"返信を送りました", "取り消しを記録できませんでした", "上限に近づいています"} {
			if !strings.Contains(m.status, want) {
				t.Errorf("status = %q, without %q", m.status, want)
			}
		}
		if card != nil {
			also := strings.Join(card.also, "\n")
			if len(card.also) != 2 || !strings.Contains(also, "取り消しを記録できませんでした") || !strings.Contains(also, "上限に近づいています") {
				t.Errorf("card = %q", card.also)
			}
		}
	}
}
