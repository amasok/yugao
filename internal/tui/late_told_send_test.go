package tui

import (
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// sendKinds are the two screens to send: the replies of one's own pull request and the
// review of another person's.
func sendKinds(t *testing.T) []lateKind {
	t.Helper()
	ks := lateKinds()[1:3]
	if ks[0].name != "S mine" || ks[1].name != "S theirs" {
		t.Fatalf("the screens to send are %q and %q", ks[0].name, ks[1].name)
	}
	return ks
}

// prepsOf are the readings of a screen to send among what cmd brings.
func prepsOf(cmd tea.Cmd) (out []tea.Msg) {
	for _, msg := range msgsOf(cmd) {
		switch msg.(type) {
		case respPrepMsg, reviewPrepMsg:
			out = append(out, msg)
		}
	}
	return out
}

// Read again while the user is on the diff, the screen to send left: that it could not be
// is told, with what was done just before.
func TestSendReadAgainFailureIsToldOnTheDiff(t *testing.T) {
	t.Parallel()
	for _, k := range sendKinds(t) {
		for _, told := range []string{"", "withdrawn"} {
			m, p, _ := lateModel(t)
			hand(m, msgsOf(k.ask(m)))
			ss := m.top().(*sendAllView)
			ss.told = told
			p.err = errors.New("offline")
			got := msgsOf(lateAgain()[k.name](m))
			m.drop(ss)
			m.sendKept = ss
			hand(m, got)
			want := "送る画面を読み直せませんでした: offline"
			if told != "" {
				want = told + "。" + want
			}
			if m.status != want || !m.isErr || m.sendKept != ss || ss.loading {
				t.Errorf("%s: said %q, kept %v, loading %v", k.name, m.status, m.sendKept == ss, ss.loading)
			}
		}
	}
}

// Gone back to with H, also by way of another change (whose overview is the one read): the
// screen to send left is read again, and y approves nothing till it was.
func TestSendGoneBackToWaitsForItsReading(t *testing.T) {
	t.Parallel()
	for _, k := range sendKinds(t) {
		for _, other := range []bool{false, true} {
			for _, fail := range []bool{false, true} {
				m, p, _ := lateModel(t)
				hand(m, msgsOf(k.ask(m)))
				ss := m.top().(*sendAllView)
				id := m.changeID
				m.drop(ss)
				m.sendKept = ss
				if other {
					m.open("chg_other")
				}
				if fail {
					p.err = errors.New("offline")
				}
				p.local = 9 // (written meanwhile)
				cmd := m.restore(navPlace{kind: navSend, change: id})
				if !k.top(m) {
					t.Fatalf("%s: back on %T", k.name, m.top())
				}
				if yes(m); p.n != 0 {
					t.Errorf("%s, another change %v: y approved the old one", k.name, other)
				}
				got := prepsOf(cmd)
				if len(got) != 1 {
					t.Errorf("%s, another change %v: read again %d times", k.name, other, len(got))
				}
				hand(m, got)
				if k.top(m) == fail || m.isErr != fail {
					t.Errorf("%s, another change %v, fail %v: on %T, said %q", k.name, other, fail, m.top(), m.status)
				}
				if now := m.sendShown(id); !fail && (now == nil || now == ss || now.loading) {
					t.Errorf("%s, another change %v: not read again", k.name, other)
				}
			}
		}
	}
}
