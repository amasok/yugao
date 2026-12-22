package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// hostilePV is the screen with long and hostile texts.
func hostilePV(id string) readmodel.PublishPreview {
	pv := canvasPV(id)
	pv.Title = termsafe.TextOf(strings.Repeat("とても長い題", 30))
	pv.Commits = append(pv.Commits,
		readmodel.PublishCommit{OID: "aaaaaaa000", Subject: termsafe.TextOf("evil\x1b[2J\x1b]52;c;aGk=\x07\r\n\tsubject‮" + strings.Repeat("全角の題", 20)),
			Unreviewed: true, Plans: []readmodel.CommitPlan{{Thread: "th_\x1b[31m9F2A\nx", Version: 12}, {Thread: "th_2", Version: 1}}})
	pv.Unreviewed = 1
	var body strings.Builder
	for i := range 40 {
		fmt.Fprintf(&body, "mark%02d\n\n", i)
	}
	pv.Body = termsafe.TextOf(body.String())
	return pv
}

// Every size, language and way of looking at the screen to publish: nothing past the edges,
// no control character, what is sent at the foot, and every line of the body reached by both
// j and a page.
func TestPubScreenAtEverySize(t *testing.T) {
	t.Parallel()
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, w := range []int{20, 40, 80, 120} {
			for _, h := range []int{11, 12, 13, 14, 24} {
				for _, key := range []string{"j", "ctrl+f", "ctrl+d"} {
					m, c := viewModel(t, nil)
					m.lang, m.width, m.height = lang, w, h
					m.update(prepMsg{id: c.ov.ID, pv: hostilePV(c.ov.ID)})
					m.pubRaw = true
					name := fmt.Sprintf("%v %dx%d %s", lang, w, h, key)
					pin := strings.TrimSpace(tPubSendsPin.In(lang))
					seen := map[string]bool{}
					for range 250 {
						s := ansi.Strip(m.render())
						ls := strings.Split(s, "\n")
						if len(ls) > h {
							t.Fatalf("%s: %d lines", name, len(ls))
						}
						for _, l := range ls {
							if cellWidth(l) > max(w, 20) {
								t.Fatalf("%s: wide line %q", name, l)
							}
							if strings.ContainsAny(l, "\x1b\r\t\x07‮") {
								t.Fatalf("%s: control in %q", name, l)
							}
						}
						// (w 20: what is sent may take more lines than a short screen has)
						if h >= 14 && w >= 40 && !strings.Contains(s, pin) {
							t.Fatalf("%s: what is sent is not at the foot (off %d):\n%s", name, pubOf(m).off, s)
						}
						for i := range 40 {
							if mk := fmt.Sprintf("mark%02d", i); strings.Contains(s, mk) {
								seen[mk] = true
							}
						}
						keyCmd(m, key)
					}
					if len(seen) != 40 {
						t.Errorf("%s: %d lines of the body never shown", name, 40-len(seen))
					}
				}
			}
		}
	}
}

// Kept at the foot from 12 lines of the terminal, and not under.
func TestPubPinFromTwelveLines(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		h    int
		want bool
	}{{11, false}, {12, true}} {
		m, ch := viewModel(t, nil)
		m.width, m.height = 100, c.h
		m.update(prepMsg{id: ch.ov.ID, pv: hostilePV(ch.ov.ID)})
		if s := ansi.Strip(m.render()); strings.Contains(s, "送るもの:") != c.want {
			t.Errorf("height %d: pinned %v, want %v:\n%s", c.h, !c.want, c.want, s)
		}
	}
}

// The reviewers' cursor and the + line stay on the screen above what is sent, and what is
// sent follows each choice.
func TestPubReviewersAboveThePin(t *testing.T) {
	t.Parallel()
	for _, h := range []int{12, 14, 24} {
		m, c := viewModel(t, nil)
		m.width, m.height = 80, h
		pv := hostilePV(c.ov.ID)
		pv.Reviewers = nil
		for i := range 20 {
			pv.Reviewers = append(pv.Reviewers, readmodel.PublishReviewer{ID: fmt.Sprint(i), Name: termsafe.TextOf(fmt.Sprintf("user%02d", i)), Source: readmodel.SourceSettings})
		}
		m.update(prepMsg{id: c.ov.ID, pv: pv})
		keyCmd(m, "r")
		for i := range 20 {
			s := ansi.Strip(m.render())
			if name := fmt.Sprintf("user%02d", i); !strings.Contains(s, name) {
				t.Fatalf("height %d: the cursor's row %s is not shown:\n%s", h, name, s)
			}
			keyCmd(m, "space")
			if want, s := fmt.Sprintf("レビューの依頼 %d", i+1), ansi.Strip(m.render()); !strings.Contains(s, want) {
				t.Fatalf("height %d: lacks %q:\n%s", h, want, s)
			}
			keyCmd(m, "j")
		}
		keyCmd(m, "+")
		for _, k := range []string{"z", "q", "z"} {
			keyCmd(m, k)
		}
		if s := ansi.Strip(m.render()); !strings.Contains(s, "zqz") {
			t.Errorf("height %d: the + line is not shown:\n%s", h, s)
		}
	}
}

// The overview after sending, whatever became of the operations, in both languages and
// narrow: no line past the width, the record only when all is done.
func TestOverviewSentStatesAtEveryWidth(t *testing.T) {
	t.Parallel()
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, w := range []int{30, 40, 80, 120} {
			for _, state := range []string{"done", "pending", "sending", "held", "failed", "discarded"} {
				m := sentModel(t, w, "open", "resolved")
				m.lang = lang
				m.ov.Outbox[len(m.ov.Outbox)-1].State = state
				m.ov.Outbox[len(m.ov.Outbox)-1].Message = termsafe.TextOf(strings.Repeat("長い理由 reason ", 20))
				name := fmt.Sprintf("%v w%d %s", lang, w, state)
				lines := append(m.overviewOutbox(w), m.nextLines(w)...)
				lines = append(lines, m.ghLocalLines(w)...)
				for _, l := range lines {
					if got := cellWidth(strings.TrimRight(ansi.Strip(l), " ")); got > w {
						t.Errorf("%s: %d cells: %q", name, got, ansi.Strip(l))
					}
				}
				s := plain(lines)
				if got := strings.Contains(s, "yugao approval") || strings.Contains(s, "approval show"); got != (state == "done") {
					t.Errorf("%s: record %v:\n%s", name, got, s)
				}
				if got := len(m.nextLines(w)) > 0; got != (state == "done") {
					t.Errorf("%s: next %v", name, got)
				}
			}
		}
	}
}
