package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// ffEnds is a fast-forward that ends with res and err, and notes the changes whose screen
// was read.
type ffEnds struct {
	res  readmodel.FFResult
	err  error
	read []string
}

func (f *ffEnds) PrepareFastForward(_ context.Context, _ actor.Actor, id string) (readmodel.FFPreview, error) {
	f.read = append(f.read, id)
	return ffPreview(id), nil
}

func (f *ffEnds) RunFastForward(context.Context, actor.Actor, readmodel.FFPreview) (readmodel.FFResult, error) {
	return f.res, f.err
}

func ffGuide(reason string) readmodel.FFResult {
	return readmodel.FFResult{Guide: &readmodel.FFGuide{Reason: reason, Text: termsafe.TextOf("why not")}}
}

// ffTaking is a model on the fast-forward's screen, y pressed: what came of it.
func ffTaking(t *testing.T, f *ffEnds) (*Model, []tea.Msg) {
	t.Helper()
	m, _, _ := lateModel(t)
	m.opt.FastForward = f
	m.Update(ffPrep(m.changeID, ffPreview(m.changeID), nil))
	_, cmd := m.Update(keyMsg("y"))
	got := msgsOf(cmd)
	if len(got) != 1 || !m.sendingNow() {
		t.Fatalf("y: %d messages, sending %v", len(got), m.sendingNow())
	}
	return m, got
}

// What a fast-forward ended with is told wherever the user is by then, its screen closed or
// under another, and nothing but its own screen goes.
func TestFastForwardEndIsTold(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		f     ffEnds
		say   string
		isErr bool
	}{
		{"done", ffEnds{res: readmodel.FFResult{Done: true}}, "GitHub のコミットを 1 つ取り込みました", false},
		{"failed", ffEnds{err: errors.New("disk full")}, "GitHub のコミットを取り込めませんでした: disk full", true},
		{"stopped", ffEnds{res: ffGuide(string(outbox.FFLocalMoved))}, "GitHub のコミットを取り込めませんでした: why not", true},
	} {
		for _, where := range []string{"closed", "another change above", "another change, closed"} {
			f := tc.f
			m, got := ffTaking(t, &f)
			ff := m.top().(*ffView)
			if where != "closed" {
				m.open("chg_other")
			}
			if where != "another change above" {
				m.drop(ff)
			}
			top, change := m.top(), m.changeID
			hand(m, got)
			if m.status != tc.say || m.isErr != tc.isErr {
				t.Errorf("%s, %s: said %q (error %v)", tc.name, where, m.status, m.isErr)
			}
			if m.top() != top || m.changeID != change {
				t.Errorf("%s, %s: the screen moved", tc.name, where)
			}
			if m.sendingNow() || m.working() {
				t.Errorf("%s, %s: still going on", tc.name, where)
			}
			if there := slices.Contains(m.stack, view(ff)); there != (where == "another change above" && tc.name != "done") {
				t.Errorf("%s, %s: its screen there %v", tc.name, where, there)
			}
		}
	}
}

// The settings that run changed: the fast-forward's screen reads its own change again,
// whichever is open by then; with the screen closed, it is told.
func TestFastForwardReadsItsOwnChangeAgain(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		move func(m *Model)
		read bool
	}{
		{"on it", func(*Model) {}, true},
		{"another change above", func(m *Model) { m.open("chg_other") }, true},
		{"another change shown", func(m *Model) { m.open("chg_other"); m.ov = &readmodel.Overview{}; m.ov.ID = "chg_other" }, true},
		{"closed", func(m *Model) { m.pop() }, false},
	} {
		f := &ffEnds{res: ffGuide(string(outbox.FFRunsChanged))}
		m, got := ffTaking(t, f)
		id := m.changeID
		tc.move(m)
		for _, msg := range got {
			_, cmd := m.Update(msg)
			hand(m, ffPreps(cmd))
		}
		ff := viewOf[*ffView](m)
		if !tc.read {
			if len(f.read) != 0 || ff != nil || !m.isErr || !strings.HasSuffix(m.status, "why not") {
				t.Errorf("%s: read %v, said %q", tc.name, f.read, m.status)
			}
			continue
		}
		if !slices.Equal(f.read, []string{id}) || ff == nil || ff.pv.ChangeID != id || ff.reading || ff.busy {
			t.Errorf("%s: read %v, the screen %+v", tc.name, f.read, ff)
		}
		if m.status != "why not" {
			t.Errorf("%s: said %q", tc.name, m.status)
		}
	}
}

// Closed while it is read again for the settings that changed, the fast-forward not done is
// told all the same.
func TestFastForwardClosedWhileReadAgainIsTold(t *testing.T) {
	t.Parallel()
	m, got := ffTaking(t, &ffEnds{res: ffGuide(string(outbox.FFRunsChanged))})
	_, cmd := m.Update(got[0])
	preps := ffPreps(cmd)
	m.pop()
	m.setStatus("before")
	hand(m, preps)
	if want := "GitHub のコミットを取り込めませんでした: why not"; len(preps) != 1 || m.status != want || !m.isErr {
		t.Errorf("read again %d times, said %q (error %v)", len(preps), m.status, m.isErr)
	}
}

// ffPreps are the readings of the fast-forward's screen among what cmd brings (cmd alone:
// it is no batch then).
func ffPreps(cmd tea.Cmd) (out []tea.Msg) {
	for _, msg := range msgsOf(cmd) {
		if p, ok := msg.(ffPrepMsg); ok {
			out = append(out, p)
		}
	}
	return out
}

// Gone out of the repository while a fast-forward runs with its screen closed, the way out
// waits for it, and the dashboard tells its end.
func TestFastForwardEndIsToldOnTheWayOut(t *testing.T) {
	t.Parallel()
	for _, fail := range []bool{false, true} {
		c := backModel(t)
		goIn(t, c, "", enterReq{})
		f := &ffEnds{res: readmodel.FFResult{Done: true}}
		if fail {
			f.err = errors.New("disk full")
		}
		in := c.inner
		in.opt.FastForward = f
		in.changeID = "chg_x"
		in.pushView(&ffView{pv: ffPreview("chg_x")})
		_, cmd := in.Update(keyMsg("y"))
		in.pop()
		c.backOut()
		if c.inner == nil {
			t.Fatal("did not wait for the fast-forward")
		}
		for _, msg := range msgsOf(cmd) {
			giveInner(c, msg)
		}
		want := "GitHub のコミットを 1 つ取り込みました"
		if fail {
			want = "GitHub のコミットを取り込めませんでした: disk full"
		}
		if c.inner != nil || c.status != want || c.isErr != fail {
			t.Errorf("fail %v: inside %v, said %q", fail, c.inner != nil, c.status)
		}
	}
}
