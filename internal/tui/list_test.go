package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

func item(id, head, turn, state string, updated time.Time) readmodel.BoardItem {
	return readmodel.BoardItem{ChangeSummary: readmodel.ChangeSummary{ID: id, Head: termsafe.Text(head), Base: "main", Turn: turn, State: state, Title: termsafe.Text(head)},
		UpdatedAt: updated}
}

// The list puts the user's turn first (published changes whose pull request is open
// too, with its state), then the agent's, then those whose pull request was closed on
// GitHub; closed ones fold into one row; / filters (design.md 5.1 of review-response).
func TestListOrderAndFilter(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	m := New(context.Background(), Options{Poll: -1, Now: func() time.Time { return now }})
	m.width, m.height = 120, 30
	pub := item("chg_3", "feat/store", "user", "published", now.Add(-30*time.Hour))
	pub.PRNumber = 12
	pub.GH = &readmodel.GHBoard{State: "CLOSED"}
	open := item("chg_5", "feat/open-pr", "user", "published", now.Add(-time.Hour))
	open.PRNumber = 13
	open.GH = &readmodel.GHBoard{State: "OPEN", ReviewDecision: "CHANGES_REQUESTED", Awaiting: 2, NeedsAgent: 3, Picked: 2,
		ChecksState: "FAILURE"}
	ag := item("chg_2", "fix/termsafe", "agent", "open", now.Add(-time.Minute))
	ag.HandedOffAt = now.Add(-12 * time.Minute)
	m.gotBoard([]readmodel.BoardItem{
		pub, ag, open,
		item("chg_4", "old/one", "user", "closed", now),
		item("chg_1", "feat/anchor-map", "user", "open", now.Add(-5*time.Minute)),
	})
	s := screenOf(m)
	order := []string{"● あなたの番", "feat/anchor-map", "feat/open-pr", "PR #13  変更の依頼  未対応 3  送る 2  CI ✗", "◆ エージェント",
		"12 分前に渡した", "✗ PR 閉じた", "PR #12", "昨日", "閉じた (1)"}
	at := 0
	for _, w := range order {
		i := strings.Index(s[at:], w)
		if i < 0 {
			t.Fatalf("%q is not after the earlier rows:\n%s", w, s)
		}
		at += i
	}
	if strings.Contains(s, "old/one") || !strings.Contains(s, "あなたの番 2 ・ エージェントの番 1") {
		t.Fatalf("list:\n%s", s)
	}
	press(m, "G", "enter")
	if !strings.Contains(screenOf(m), "old/one") {
		t.Fatal("enter on the folded row did not open it")
	}
	press(m, "/")
	m.Update(keyMsg("t"))
	m.Update(keyMsg("e"))
	m.Update(keyMsg("r"))
	m.Update(keyMsg("enter"))
	if s := screenOf(m); !strings.Contains(s, "fix/termsafe") || strings.Contains(s, "feat/anchor-map") {
		t.Fatalf("filter:\n%s", s)
	}
}
