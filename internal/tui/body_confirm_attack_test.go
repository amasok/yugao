package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on the title and body's screen opened from the confirmation screens (#253).

var bodyConfirms = map[string]func(*testing.T, int, int, int) (*Model, *sendRec){"publish": pubConfirm, "edit": editConfirm}

func confirmsSent(r *sendRec) int { return len(r.sent) + len(r.wrote) }

// The question of y says what answers it at any width: cut, the user cannot tell that y
// sends.
func TestBodyConfirmQuestionFitsNarrow(t *testing.T) {
	t.Parallel()
	for name, open := range bodyConfirms {
		for _, w := range []int{50, 60, 80, 120} {
			for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
				m, _ := open(t, w, 40, 1)
				m.lang = l
				pressing(m, "y")
				if m.confirm == nil {
					t.Fatalf("%s: not asked", name)
				}
				if out := screenOf(m); !strings.Contains(out, "(y/N)") {
					t.Errorf("%s w %d %v: the question lost its (y/N):\n%s", name, w, l, out)
				}
			}
		}
	}
}

// Narrow and ASCII: the note and the keys that send and cancel stay, no line runs over.
func TestBodyConfirmNarrowFits(t *testing.T) {
	t.Parallel()
	for name, open := range bodyConfirms {
		for _, w := range []int{50, 80, 120} {
			for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
				m, _ := open(t, w, 40, 2)
				m.lang = l
				out := screenOf(m)
				for _, line := range strings.Split(out, "\n") {
					if cellWidth(line) > w {
						t.Errorf("%s w %d %v: %d cells: %q", name, w, l, cellWidth(line), line)
					}
				}
				flat := strings.ReplaceAll(strings.ReplaceAll(out, " ", ""), "\n", "")
				key := "cで開く"
				if l == i18n.En {
					key = "copensit"
				}
				// (the panel's sides stay between the wrapped parts)
				flat = strings.NewReplacer("│", "", "|", "").Replace(flat)
				if !strings.Contains(flat, key) {
					t.Errorf("%s w %d %v: the note lost its key:\n%s", name, w, l, out)
				}
				lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
				for _, k := range []string{" y ", " ? "} {
					if !strings.Contains(lines[len(lines)-1], k) {
						t.Errorf("%s w %d %v: no %q in %q", name, w, l, k, lines[len(lines)-1])
					}
				}
			}
		}
	}
}

// The screen is read again once, only when back on it: not while a thread's screen or the
// key list is over the title and body's, and not again on the messages after.
func TestBodyConfirmReadsOnceThroughDeeperScreens(t *testing.T) {
	t.Parallel()
	for name, open := range bodyConfirms {
		m, rec := open(t, 100, 40, 1)
		m.ov.Threads = []readmodel.Thread{aboutThread("th_K7W2QX", "body", 3, 3, "もっと短く")}
		m.ovGen++
		var got []any
		press := func(keys ...string) {
			for _, msg := range pressing(m, keys...) {
				got = append(got, msg)
			}
		}
		press("c")
		theBody(t, m)
		press("?", "j")
		press("enter")
		if onTop[*bodyView](m) {
			t.Fatalf("%s: no thread's screen", name)
		}
		press("?", "esc", "esc")
		theBody(t, m)
		if len(got) != 0 || rec.reads != 0 {
			t.Fatalf("%s: read before back: %d", name, rec.reads)
		}
		_, cmd := m.Update(keyMsg("esc"))
		first := readings(cmd)
		_, c2 := m.Update(struct{}{})
		_, c3 := m.Update(struct{}{})
		if n := len(first) + len(readings(c2)) + len(readings(c3)); n != 1 || rec.reads != 1 {
			t.Fatalf("%s: %d readings (%d asked)", name, n, rec.reads)
		}
		hand(m, first)
		pressing(m, "y")
		if m.confirm == nil {
			t.Errorf("%s: y after the reading: %q", name, m.status)
		}
	}
}

// The reading fails: nothing is left to approve with y, and the screen opens again later.
func TestBodyConfirmReadingFails(t *testing.T) {
	t.Parallel()
	for name, open := range bodyConfirms {
		m, rec := open(t, 100, 40, 1)
		pressing(m, "c")
		rec.err = errors.New("offline")
		hand(m, pressing(m, "esc"))
		if pubOf(m) != nil || editOf(m) != nil {
			t.Errorf("%s: the screen with the old body stayed", name)
		}
		if !m.isErr || !strings.Contains(m.status, "offline") {
			t.Errorf("%s: status %q", name, m.status)
		}
		pressing(m, "y", "y")
		if confirmsSent(rec) != 0 {
			t.Errorf("%s: sent", name)
		}
	}
}

// The question of y is up and another reading replaces the screen: y answers the old one
// and sends nothing.
func TestBodyConfirmQuestionOutlivesItsScreen(t *testing.T) {
	t.Parallel()
	for name, open := range bodyConfirms {
		m, rec := open(t, 100, 40, 1)
		pressing(m, "y")
		if m.confirm == nil {
			t.Fatalf("%s: not asked", name)
		}
		if name == "publish" {
			pv := rec.pub
			pv.Body = "別の本文"
			m.Update(prepMsg{id: m.ov.ID, pv: pv})
		} else {
			pv := rec.edit
			pv.AfterBody = termsafe.TextOf("別の本文")
			m.Update(editPrepMsg{id: m.ov.ID, pv: pv})
		}
		pressing(m, "y")
		if confirmsSent(rec) != 0 {
			t.Errorf("%s: the answer to the old question sent %v %v", name, rec.sent, rec.wrote)
		}
	}
}

// Several writes running at the way back: read after the last one only, once.
func TestBodyConfirmWaitsForEveryWrite(t *testing.T) {
	t.Parallel()
	for name, open := range bodyConfirms {
		m, rec := open(t, 100, 40, 1)
		pressing(m, "c")
		one := m.track(func() tea.Msg { return doneMsg{} })
		two := m.track(func() tea.Msg { return doneMsg{} })
		pressing(m, "esc")
		_, cmd := m.Update(one())
		if len(readings(cmd)) != 0 || rec.reads != 0 {
			t.Fatalf("%s: read with a write running", name)
		}
		pressing(m, "c", "e", "y")
		if !(onTop[*pubView](m) || onTop[*editView](m)) || m.confirm != nil || m.input != nil || confirmsSent(rec) != 0 {
			t.Fatalf("%s: a key was taken before the reading", name)
		}
		_, cmd = m.Update(two())
		if n := len(readings(cmd)); n != 1 {
			t.Fatalf("%s: %d readings", name, n)
		}
	}
}

// longTitles gives the rewrite of the group's [3] titles of the usual length in Japanese.
type longTitles struct{ *groupPublisher }

func (p longTitles) PrepareEdit(_ context.Context, _ actor.Actor, ref string) (readmodel.EditPreview, error) {
	return readmodel.EditPreview{ChangeID: ref, Number: 43, BodyThreads: 1,
		BeforeTitle: termsafe.TextOf("期限のないタスクを最後に並べる"),
		AfterTitle:  termsafe.TextOf("期限のないタスクを一覧の最後に並べる")}, nil
}

// The group's line before the second y is all that tells of the threads (no question
// there): a title does not push the count off it.
func TestBodyConfirmGroupCountNotCut(t *testing.T) {
	t.Parallel()
	for _, w := range []int{80, 100} {
		m, _, pub, _ := groupModel(t, "")
		m.width = w
		m.opt.Publish = longTitles{pub}
		mpress(m, "y")
		if out := screenOf(m); !strings.Contains(out, "題・本文に未解決 1") {
			t.Errorf("w %d: the count is cut off:\n%s", w, out)
		}
	}
}
