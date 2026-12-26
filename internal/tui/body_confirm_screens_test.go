package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// The confirmation screens that send the title and body, read again under what c opens.

// A choice made while the screen is read again stays.
func TestBodyConfirmChoiceWhileRead(t *testing.T) {
	t.Parallel()
	m, _ := pubConfirm(t, 100, 40, 1)
	got := pressing(m, "c", "esc")
	pressing(m, "D")
	hand(m, got)
	if !pubOf(m).draft {
		t.Error("D pressed while it was read is gone")
	}
}

// P or E pressed twice: the second reading, in after c opened the title and body's screen,
// does not come up over it.
func TestBodyConfirmOpenedTwice(t *testing.T) {
	t.Parallel()
	for name, open := range bodyConfirms {
		m, rec := open(t, 100, 40, 1)
		pressing(m, "c")
		theBody(t, m)
		if name == "publish" {
			m.Update(pubPrep(m.ov.ID, rec.pub, nil))
		} else {
			m.Update(editPrep(m.ov.ID, rec.edit, nil))
		}
		theBody(t, m)
		hand(m, pressing(m, "esc"))
		if v, ok := m.top().(interface{ rereading() bool }); !ok || v.rereading() || rec.reads != 1 {
			t.Errorf("%s: %d readings, on %T still read again", name, rec.reads, m.top())
		}
		// One asked for while the title and body's screen is up counts itself out.
		pressing(m, "c")
		cmd := m.prepareEdit("")
		if name == "publish" {
			cmd = m.prepare(false, m.keepPub(), "")
		}
		hand(m, readings(cmd))
		theBody(t, m)
		hand(m, pressing(m, "esc"))
		if v, ok := m.top().(interface{ rereading() bool }); !ok || v.rereading() {
			t.Errorf("%s: on %T, read again for ever", name, m.top())
		}
	}
}

// The rows of E begin in the same column, the title's too when it stays.
func TestEditTitleKeptLinesUp(t *testing.T) {
	t.Parallel()
	for _, w := range []int{120, 80, 50} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			m, _ := editConfirm(t, w, 44, 0)
			m.lang = l
			want := "  題       (変えない)"
			if l == i18n.En {
				want = "  title    (kept)"
			}
			if out := strings.ReplaceAll(screenOf(m), "│", " "); !strings.Contains(out, "\n"+want) {
				t.Errorf("w %d %v: the title is out of line:\n%s", w, l, out)
			}
		}
	}
}

// From what c says on a published change's overview to the title and body: E, then c.
func TestBodyFromOverviewThroughE(t *testing.T) {
	t.Parallel()
	m, rec := editConfirm(t, 120, 44, 0)
	pressing(m, "esc")
	if !onTop[*overviewView](m) {
		t.Fatalf("on %T, not the overview", m.top())
	}
	pressing(m, "c")
	if m.status != tBodyFromE.In(m.lang) || !onTop[*overviewView](m) {
		t.Fatalf("c says %q on %T", m.status, m.top())
	}
	hand(m, pressing(m, "E"))
	if v := toSendOf(m); v == nil || v.sel != sendEditKey {
		t.Fatalf("E is on %T: %q", m.top(), m.status)
	}
	pressing(m, "c")
	theBody(t, m)
	wantLines(t, screenOf(m), "題と本文 ─ ", "PR のあと")
	hand(m, pressing(m, "esc"))
	if !onTop[*sendView](m) || rec.reads != 2 || confirmsSent(rec) != 0 {
		t.Errorf("back on %T after %d readings", m.top(), rec.reads)
	}
}
