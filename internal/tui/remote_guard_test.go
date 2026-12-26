package tui

import (
	"context"
	"strings"
	"testing"
	"time"
)

// The questions of ghq get and of the places found are guarded too when a move through
// the socket brings them up; the other keys that change what is sent wait on the
// confirmation screens opened from outside (r, + on a PR's; v, p on the sending of many).
func TestRemoteGuardsMoreQuestionsAndKeys(t *testing.T) {
	t.Parallel()
	c, _, k := remoteModel(t, nil)
	give(c, remoteChange, "cli", false, time.Time{})
	q0 := c.question()
	c.getAsk = &getPlan{}
	c.guardAsk(remoteMsg{}, q0)
	if c.question() == nil || c.asks.noYTill.IsZero() || !k.Now().Before(c.asks.noYTill) {
		t.Errorf("ghq get's question not guarded: %v", c.asks.noYTill)
	}

	now := reposNow
	for _, tc := range []struct {
		name string
		mk   func() view
		keys []string
	}{
		{"pub", func() view { return &pubView{} }, []string{"r", "a"}},
		{"send", func() view { return newSendView("c1") }, []string{"v", "p", "t", "y", "space"}},
	} {
		for _, key := range tc.keys {
			v := tc.mk()
			m := New(context.Background(), Options{Now: func() time.Time { return now }})
			m.width, m.height = 100, 30
			m.pushView(v)
			m.remoteConfirm = "外から開きました"
			m.openedFromOutside(nil, v)
			v.key(m, key)
			if !strings.Contains(m.status, "1 秒待ってから") {
				t.Errorf("%s %s at once: status %q", tc.name, key, m.status)
			}
		}
	}
}
