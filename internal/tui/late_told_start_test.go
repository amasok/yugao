package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// starts is every way to start a review: each gives id ("" none) and err.
type starts struct {
	noAutoLink
	Threads
	id    string
	err   error
	shown []string // the settings asked about first
}

func (s *starts) change() review.Change {
	return review.Change{ID: review.ChangeID(s.id), PRNumber: 12}
}

func (s *starts) StartFromPR(context.Context, actor.Actor, review.OpenPR) (review.Change, readmodel.SyncResult, error) {
	return s.change(), readmodel.SyncResult{}, s.err
}

func (s *starts) StartMine(context.Context, actor.Actor, app.StartMineInput) (review.Change, readmodel.SyncResult, error) {
	return s.change(), readmodel.SyncResult{}, s.err
}

func (s *starts) TheirsSettings(context.Context) ([]string, []outbox.PushRun, error) {
	return s.shown, nil, nil
}

func (s *starts) StartTheirsOf(context.Context, actor.Actor, review.Lane, int, string, *app.TheirsConfirm) (review.Change, readmodel.SyncResult, error) {
	return s.change(), readmodel.SyncResult{}, s.err
}

func (s *starts) StartReview(context.Context, actor.Actor, app.StartInput) (review.Change, error) {
	return s.change(), s.err
}

// startWay begins a start on m, whose sync and review are s.
type startWay struct {
	name  string
	said  string // what is said of the review started
	begin func(m *Model, s *starts) tea.Cmd
}

// yesTo answers the question on show.
func yesTo(m *Model) tea.Cmd {
	yes := m.confirm.yes
	m.confirm = nil
	return yes()
}

func startWays() []startWay {
	return []startWay{
		{"own pull request", "PR #12 から始めました", func(m *Model, _ *starts) tea.Cmd {
			m.askStart(review.OpenPR{Number: 12, Title: "t"})
			return yesTo(m)
		}},
		{"own from the dashboard", "PR #12 から始めました", func(m *Model, _ *starts) tea.Cmd {
			return m.startMine(app.StartMineInput{Number: 12, Head: "feat/y", Base: "main"})
		}},
		{"another person's", "PR #12 から始めました", func(m *Model, _ *starts) tea.Cmd {
			return m.startTheirs(12, "PR #12", "")
		}},
		{"another person's, asked", "PR #12 から始めました", func(m *Model, s *starts) tea.Cmd {
			s.shown = []string{"core.hooksPath"}
			hand(m, msgsOf(m.startTheirs(12, "PR #12", "")))
			return yesTo(m)
		}},
		{"planned", "feat/y のレビューを始めました", func(m *Model, _ *starts) tea.Cmd {
			return m.startPlanned(termsafe.TextOf("feat/y"))
		}},
	}
}

const startedID = "chg_started"

func startsModel(t *testing.T, s *starts) *Model {
	t.Helper()
	m, _ := viewModel(t, nil)
	m.opt.Sync, m.opt.Review = s, s
	return m
}

// A review started opens where it was asked for only; the user gone to another screen stays
// there, and is told.
func TestStartedOpensOnlyWhereAsked(t *testing.T) {
	t.Parallel()
	for _, w := range startWays() {
		for _, tc := range []struct {
			where string
			move  func(m *Model)
			opens bool
		}{
			{"here", func(*Model) {}, true},
			{"another change opened", func(m *Model) { m.open("chg_other") }, false},
			{"another screen above", func(m *Model) { newRefsOver(m) }, false},
			{"back on the list", func(m *Model) { m.pop() }, false},
			{"left and back", func(m *Model) { m.stay++ }, false},
		} {
			s := &starts{id: startedID}
			m := startsModel(t, s)
			got := msgsOf(w.begin(m, s))
			tc.move(m)
			top, change := m.top(), m.changeID
			hand(m, got)
			if opened := m.changeID == startedID; opened != tc.opens {
				t.Errorf("%s, %s: opened %v", w.name, tc.where, opened)
			}
			if !tc.opens && (m.top() != top || m.changeID != change) {
				t.Errorf("%s, %s: the screen moved", w.name, tc.where)
			}
			if m.status != w.said || m.isErr {
				t.Errorf("%s, %s: said %q", w.name, tc.where, m.status)
			}
		}
	}
}

// What a start that failed says, and one whose review started but was not read from GitHub.
func TestStartFailureIsToldAnywhere(t *testing.T) {
	t.Parallel()
	for _, w := range startWays() {
		for _, away := range []bool{false, true} {
			for _, started := range []bool{false, true} {
				if started && w.name == "planned" {
					continue // (nothing of GitHub is read for it)
				}
				s := &starts{err: errors.New("offline")}
				if started {
					s.id = startedID
				}
				m := startsModel(t, s)
				got := msgsOf(w.begin(m, s))
				if away {
					m.open("chg_other")
				}
				hand(m, got)
				want := "offline"
				if started && away {
					want = w.said + "。offline"
				}
				if m.status != want || !m.isErr {
					t.Errorf("%s, away %v, started %v: said %q", w.name, away, started, m.status)
				}
				if opened := m.changeID == startedID; opened != (started && !away) {
					t.Errorf("%s, away %v, started %v: opened %v", w.name, away, started, opened)
				}
			}
		}
	}
}

// A change there is already opens where it was asked for only, too.
func TestStartOfOneThereAlreadyOpensOnlyWhereAsked(t *testing.T) {
	t.Parallel()
	exists := &app.ExistsError{ID: startedID}
	mine := func(m *Model) tea.Cmd {
		return m.startMine(app.StartMineInput{Number: 12, Head: "feat/y", Base: "main"})
	}
	for _, tc := range []struct {
		name, say string
		err       error
		begin     func(m *Model) tea.Cmd
	}{
		{"own, linked", "もう yugao の変更とつながっています", &app.MineStartError{Reason: app.MineLinked, Number: 12, ID: startedID}, mine},
		{"own, started", "既に始めています", exists, mine},
		{"planned", "既に始めています", exists, func(m *Model) tea.Cmd { return m.startPlanned(termsafe.TextOf("feat/y")) }},
	} {
		for _, away := range []bool{false, true} {
			m := startsModel(t, &starts{err: tc.err})
			got := msgsOf(tc.begin(m))
			if away {
				m.open("chg_other")
			}
			hand(m, got)
			if opened := m.changeID == startedID; opened == away {
				t.Errorf("%s, away %v: opened %v", tc.name, away, opened)
			}
			if m.isErr || !strings.Contains(m.status, tc.say) {
				t.Errorf("%s, away %v: said %q", tc.name, away, m.status)
			}
		}
	}
}

// Gone out of the repository while a review is started: the way out waits for it, and the
// dashboard tells it.
func TestStartedIsToldOnTheWayOut(t *testing.T) {
	t.Parallel()
	for _, w := range startWays() {
		c := backModel(t)
		goIn(t, c, "", enterReq{})
		s := &starts{id: startedID}
		in := c.inner
		in.opt.Sync, in.opt.Review = s, s
		cmd := w.begin(in, s)
		c.backOut()
		if c.inner == nil {
			t.Fatalf("%s: did not wait", w.name)
		}
		for _, msg := range msgsOf(cmd) {
			giveInner(c, msg)
		}
		if c.inner != nil || c.status != w.said || c.isErr || in.changeID != "" {
			t.Errorf("%s: inside %v, opened %q, said %q", w.name, c.inner != nil, in.changeID, c.status)
		}
	}
}
