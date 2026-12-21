package readmodel

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
)

// The conversation's marks are a mark of what a person read: no JSON the agents or
// status --json read has them (design-status.md 11.5).
func TestAttackConvMarksNotInJSON(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	marks := review.ConversationMarks{Unread: 5, AwaitingSince: now, ReadAt: now}
	row := CrossRowOf("api", review.CrossChange{Marks: marks})
	if row.Unread != 5 || row.AwaitingSince == nil {
		t.Fatalf("the row lost the marks: %+v", row)
	}
	theirs, _ := TheirsOpenOf([]review.CrossTheirs{{ID: "chg_01J0000000000000000000AAAA", Number: 3, Title: "t", Marks: marks}})
	if len(theirs) != 1 || theirs[0].Unread != 5 {
		t.Fatalf("theirs lost the marks: %+v", theirs)
	}
	since := now
	for name, v := range map[string]any{
		"CrossRow":  row,
		"TheirsRow": theirs[0],
		"Overview":  Overview{Unread: 5, AwaitingSince: &since, ReadAt: now},
		"CrossRepo": CrossRepo{Name: "api", Rows: []CrossRow{row}, TheirsOpen: theirs},
	} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		s := strings.ToLower(string(b))
		for _, bad := range []string{"unread", "awaiting_since", "awaitingsince"} {
			if strings.Contains(s, bad) {
				t.Errorf("%s's JSON has %q: %s", name, bad, b)
			}
		}
	}
}

// Marks the store holds as they are: zero and a negative count show as none, a huge one
// is bounded.
func TestAttackConvMarksOfBounds(t *testing.T) {
	t.Parallel()
	if u, a := ConvMarksOf(review.ConversationMarks{}); u != 0 || a != nil {
		t.Errorf("zero marks = %d %v", u, a)
	}
	if u, _ := ConvMarksOf(review.ConversationMarks{Unread: -1 << 62}); u != 0 {
		t.Errorf("negative = %d", u)
	}
	if u, _ := ConvMarksOf(review.ConversationMarks{Unread: 1 << 62}); u != MaxCount+1 {
		t.Errorf("huge = %d", u)
	}
	m := review.ConversationMarks{AwaitingSince: time.Unix(1, 0)}
	_, a := ConvMarksOf(m)
	m.AwaitingSince = time.Unix(2, 0)
	if a == nil || !a.Equal(time.Unix(1, 0)) {
		t.Errorf("the pointer aliases the argument: %v", a)
	}
}
