package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// refsModel is the fake change's overview with references set as given, writing on the
// fake's writes.
func refsModel(t *testing.T, set func(c *fakeChange)) (*Model, *fakeQuery, *fakeChange) {
	t.Helper()
	q, c := fakeFixture()
	if set != nil {
		set(c)
	}
	opt := q.options()
	opt.Poll, opt.SyncPoll, opt.Review = -1, -1, q.writes()
	m := New(context.Background(), opt)
	m.width, m.height = 120, 30
	m.changeID = c.ov.ID
	refsReread(m, q)
	m.pushView(m.oview)
	return m, q, c
}

// refsReread reads the open change's overview again from q.
func refsReread(m *Model, q *fakeQuery) {
	ov, _ := q.Overview(context.Background(), me, m.changeID)
	m.ov = &ov
}

// refsRun runs a save's command and its end on m.
func refsRun(m *Model, cmd tea.Cmd) {
	for i := 0; cmd != nil && i < 4; i++ {
		msg := cmd()
		cmd = nil
		switch msg.(type) {
		case trackedMsg, refsDoneMsg:
			_, next := m.update(msg)
			if _, ok := msg.(trackedMsg); ok {
				cmd = nil
			}
			_ = next // the reread is done by refsReread
		}
	}
}

func refsType(m *Model, s string) {
	for _, r := range s {
		keyCmd(m, string(r))
	}
}

// The overview's line of the references (design.md 6.1).
func TestRefsOverviewLine(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                   string
		prj, prjBy, asa, asaBy string
		want                   []string
		not                    []string
	}{
		{name: "both", prj: "prj-security", prjBy: "user", asa: "desk:3f9a0c1d2e4b5a69", asaBy: "agent",
			want: []string{"prj prj-security (あなた) ・ asagao desk:3f9a0c1d2e4b5a69 (エージェント)"}},
		{name: "prj only", prj: "web.v2", prjBy: "agent", want: []string{"prj web.v2 (エージェント)"}, not: []string{"asagao"}},
		{name: "cleared", prjBy: "user", asa: "1209876543210987", asaBy: "agent",
			want: []string{"prj なし (あなたが空にした) ・ asagao 1209876543210987 (エージェント)"}},
		{name: "none", not: []string{"prj", "asagao"}},
		{name: "bad form", prj: "Bad Value", prjBy: "agent", not: []string{"Bad Value", "prj "}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, _ := refsModel(t, func(c *fakeChange) {
				c.ov.Prj, c.ov.PrjBy, c.ov.Asagao, c.ov.AsagaoBy = tc.prj, tc.prjBy, tc.asa, tc.asaBy
			})
			m.width = 240 // (the left half holds the line on one)
			s := screenOf(m)
			for _, w := range tc.want {
				if !strings.Contains(s, w) {
					t.Errorf("overview lacks %q:\n%s", w, s)
				}
			}
			for _, n := range tc.not {
				if strings.Contains(s, n) {
					t.Errorf("overview has %q:\n%s", n, s)
				}
			}
		})
	}
}

// R opens the band; Enter writes only the field changed, as the user's; the agent's
// asagao stays the agent's.
func TestRefsSaveChangedOnly(t *testing.T) {
	t.Parallel()
	m, q, c := refsModel(t, func(c *fakeChange) {
		c.ov.Asagao, c.ov.AsagaoBy = "1209876543210987", "agent"
	})
	keyCmd(m, "R")
	if _, ok := m.top().(*refsView); !ok {
		t.Fatalf("R opened %T", m.top())
	}
	s := screenOf(m)
	for _, w := range []string{"参照 (Tab で移る", "asagao › 1209876543210987"} {
		if !strings.Contains(s, w) {
			t.Errorf("band lacks %q:\n%s", w, s)
		}
	}
	refsType(m, "prj-security")
	refsRun(m, keyCmd(m, "enter"))
	if q.refsCalls != 1 {
		t.Fatalf("SetRefs called %d times", q.refsCalls)
	}
	r := c.chg.Refs
	if r.Prj != "prj-security" || r.PrjBy != actor.KindUser || r.Asagao != "1209876543210987" || r.AsagaoBy != actor.KindAgent {
		t.Errorf("refs = %+v", r)
	}
	if _, ok := m.top().(*refsView); ok {
		t.Error("the band stayed open after saving")
	}
	if !strings.Contains(m.status, "参照を保存しました") {
		t.Errorf("status = %q", m.status)
	}
}

// Opening and closing (Esc, or Enter with nothing changed) writes nothing; ctrl+s does
// nothing.
func TestRefsNoWriteWithoutChange(t *testing.T) {
	t.Parallel()
	m, q, _ := refsModel(t, func(c *fakeChange) { c.ov.Prj, c.ov.PrjBy = "web", "agent" })
	keyCmd(m, "R")
	keyCmd(m, "ctrl+s")
	if _, ok := m.top().(*refsView); !ok {
		t.Fatalf("ctrl+s closed the band: %T", m.top())
	}
	keyCmd(m, "enter")
	if _, ok := m.top().(*refsView); ok {
		t.Error("Enter with nothing changed left the band open")
	}
	keyCmd(m, "R")
	refsType(m, "x")
	keyCmd(m, "esc")
	if _, ok := m.top().(*refsView); ok {
		t.Error("Esc left the band open")
	}
	if q.refsCalls != 0 {
		t.Errorf("SetRefs called %d times", q.refsCalls)
	}
}

// A value not of its form stays in the band with why, and nothing is written.
func TestRefsBadFormStays(t *testing.T) {
	t.Parallel()
	m, q, _ := refsModel(t, nil)
	keyCmd(m, "R")
	keyCmd(m, "tab")
	refsType(m, "desk:")
	keyCmd(m, "enter")
	if _, ok := m.top().(*refsView); !ok {
		t.Fatalf("the band closed on a bad value: %T", m.top())
	}
	if s := screenOf(m); !strings.Contains(s, "asagao の形が違います") {
		t.Errorf("no reason shown:\n%s", s)
	}
	if q.refsCalls != 0 {
		t.Errorf("SetRefs called %d times", q.refsCalls)
	}
}

// q and y are typed; ? and R are not typed and do not open the help; a paste keeps only
// the characters of the forms.
func TestRefsKeysAndPaste(t *testing.T) {
	t.Parallel()
	m, _, _ := refsModel(t, nil)
	keyCmd(m, "R")
	refsType(m, "qy?R")
	v, ok := m.top().(*refsView)
	if !ok || m.help {
		t.Fatalf("top %T, help %v", m.top(), m.help)
	}
	if v.vals[refsPrj] != "qy" {
		t.Errorf("prj = %q", v.vals[refsPrj])
	}
	keyCmd(m, "tab")
	m.update(tea.PasteMsg{Content: "desk:3F9a\n0c\x1b[31m"})
	if v.vals[refsAsagao] != "desk:39a0c31m" {
		t.Errorf("asagao = %q", v.vals[refsAsagao])
	}
	keyCmd(m, "backspace")
	keyCmd(m, "ctrl+u")
	if v.vals[refsAsagao] != "" {
		t.Errorf("ctrl+u left %q", v.vals[refsAsagao])
	}
}

// Another person's PR's change and a closed change take references too; the user may
// put a key the user cleared.
func TestRefsTheirsAndClosed(t *testing.T) {
	t.Parallel()
	for _, set := range []func(c *fakeChange){
		func(c *fakeChange) { c.ov.Role, c.ov.PRNumber = string(review.RoleTheirs), 34 },
		func(c *fakeChange) { c.ov.State = string(review.StateClosed); c.ov.PrjBy = "user" },
	} {
		m, q, c := refsModel(t, set)
		keyCmd(m, "R")
		if _, ok := m.top().(*refsView); !ok {
			t.Fatalf("R opened %T", m.top())
		}
		refsType(m, "p1")
		refsRun(m, keyCmd(m, "enter"))
		if q.refsCalls != 1 || c.chg.Refs.Prj != "p1" || c.chg.Refs.PrjBy != actor.KindUser {
			t.Errorf("calls %d, refs %+v", q.refsCalls, c.chg.Refs)
		}
		refsReread(m, q)
		if s := screenOf(m); !strings.Contains(s, "prj p1 (あなた)") {
			t.Errorf("overview lacks the new value:\n%s", s)
		}
	}
}
