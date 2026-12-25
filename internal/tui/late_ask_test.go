package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/settings"
	"github.com/amasok/yugao/internal/tui/late"
)

// The questions that come once work behind the screen ended (#299, late_ask.go).

// lateMsgs are the answers asked for at the place m is at.
func lateMsgs(m *Model) map[string]tea.Msg {
	return map[string]tea.Msg{
		"link":     findLinkMsg{Reply: late.Of(m.spot(), app.LinkCandidate{Repo: "acme/web", PR: review.OpenPR{Number: 12, Title: "t"}})},
		"start":    candidatesMsg{Reply: late.Of(m.spot(), []review.OpenPR{{Number: 12, Title: "t"}})},
		"settings": theirsSettingsMsg{Reply: late.Of(m.spot(), theirsSettings{number: 12, shown: []string{"core.hooksPath"}})},
	}
}

// While an input, the diff's search or the line after : is typed, the question waits: the y
// typed is a letter. It comes once the typing ended.
func TestLateAskWaitsForTyping(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"link", "start", "settings"} {
		m, _ := keysInput(t, i18n.Ja, nil)
		m.Update(lateMsgs(m)[name])
		press(m, "y")
		if m.confirm != nil || m.input == nil || !strings.Contains(m.input.ta.Value(), "aby") {
			t.Fatalf("%s: over the input: confirm %v", name, m.confirm)
		}
		m.input = nil // (closed)
		m.Update(tickMsg{})
		if m.confirm == nil || m.late != nil {
			t.Errorf("%s: not asked once the input closed", name)
		}

		for _, keys := range [][2]string{{"/", "enter"}, {"/", "esc"}, {":", "esc"}} {
			m = diffModel([]readmodel.DiffFile{sampleFile()})
			press(m, keys[0])
			m.Update(lateMsgs(m)[name])
			if m.confirm != nil || !m.mo.typing() {
				t.Fatalf("%s: asked over %s", name, keys[0])
			}
			if keys[0] == "/" {
				press(m, "y")
				if m.mo.word != "y" {
					t.Fatalf("%s: y did not go to the search: %q", name, m.mo.word)
				}
			}
			press(m, keys[1])
			if m.confirm == nil || !m.confirm.late {
				t.Errorf("%s: %s %s: not asked", name, keys[0], keys[1])
			}
		}
	}
}

// A screen that takes letters itself (the list's filter) holds the question as well.
func TestLateAskWaitsForFilter(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	for len(m.stack) > 1 {
		m.pop()
	}
	press(m, "/")
	if !m.lettersTaken() {
		t.Fatal("/ on the list is no filter")
	}
	m.Update(lateMsgs(m)["start"])
	press(m, "y")
	if m.confirm != nil {
		t.Fatal("asked over the filter")
	}
	press(m, "enter")
	if m.confirm == nil {
		t.Error("not asked once the filter was typed")
	}
}

// A question for a change or a screen left while it waited is dropped.
func TestLateAskDropped(t *testing.T) {
	t.Parallel()
	for name, leave := range map[string]func(*Model){
		"another change": func(m *Model) { m.changeID = "chg_other" },
		"another screen": func(m *Model) { m.pop() },
	} {
		m := diffModel([]readmodel.DiffFile{sampleFile()})
		press(m, "/")
		m.Update(lateMsgs(m)["link"])
		leave(m)
		press(m, "esc")
		m.Update(tickMsg{})
		if m.confirm != nil || m.late != nil {
			t.Errorf("%s: asked: %+v", name, m.confirm)
		}
	}
}

// A question whose answer comes after the change, or the screen behind the view, was left is
// dropped, typing or not; an error is said at once.
func TestLateAskLeftBeforeItCame(t *testing.T) {
	t.Parallel()
	for _, typed := range []bool{false, true} {
		for name, leave := range map[string]func(*Model){
			"another change": func(m *Model) { m.changeID = "chg_other" },
			"left behind":    func(m *Model) { m.stay++ },
		} {
			m := diffModel([]readmodel.DiffFile{sampleFile()})
			at := m.spot()
			leave(m)
			if typed {
				press(m, "/")
			}
			m.Update(findLinkMsg{Reply: late.Of(at, app.LinkCandidate{})})
			m.Update(candidatesMsg{Reply: late.Of(at, []review.OpenPR{{Number: 1}})})
			m.Update(theirsSettingsMsg{Reply: late.Of(at, theirsSettings{shown: []string{"x"}})})
			m.Update(othersReadMsg{Reply: late.Of(at, readmodel.Others{PRs: []readmodel.OtherPR{{Number: 1}}})})
			if typed {
				press(m, "esc")
			}
			if m.confirm != nil || m.others != nil || m.late != nil {
				t.Errorf("typed %v, %s: asked", typed, name)
			}
		}
	}
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	press(m, "/")
	m.Update(findLinkMsg{err: errors.New("offline"), Reply: late.Of(m.spot(), app.LinkCandidate{})})
	if !m.isErr || m.late != nil {
		t.Error("the error waited")
	}

	// Of the view: another page or section, or gone into a repository meanwhile.
	for name, leave := range map[string]func(*CrossModel){
		"page":    func(c *CrossModel) { c.toPage(pageRepos) },
		"section": func(c *CrossModel) { c.Update(keyMsg("2")) },
		"gen":     func(c *CrossModel) { c.gen++ },
	} {
		for _, typed := range []bool{false, true} {
			c, _, _ := remoteModel(t, nil)
			msg := fetchedOf(c, "web", readmodel.CrossRepo{Name: "web", Status: readmodel.CrossNoData}, &fetchFollow{})
			msg.at = c.spot()
			if typed {
				c.mig = &migState{name: "api"}
				c.Update(msg)
				c.mig = nil
			}
			before := *c.spot()
			leave(c)
			if before == *c.spot() {
				t.Fatalf("%s: not left", name)
			}
			if !typed {
				c.Update(msg)
			}
			c.Update(crossWatchMsg{})
			if c.question() != nil || c.late != nil {
				t.Errorf("%s, waiting %v: asked", name, typed)
			}
		}
	}
}

// The screen of the repository started in, left while the answer was on its way, asks
// nothing when it is gone into again.
func TestLateAskHereLeft(t *testing.T) {
	t.Parallel()
	h := newHere(t, true)
	c := h.c
	in := c.here
	c.inner = in
	at := in.spot()
	c.leaveHere()
	c.Update(hereMsg{msg: candidatesMsg{Reply: late.Of(at, []review.OpenPR{{Number: 1}})}})
	if in.confirm != nil || in.late != nil {
		t.Error("asked behind the view")
	}
}

// A question the user's own key asked is not replaced by one that comes late.
func TestLateAskWaitsForOwnQuestion(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	yes := 0
	m.ask("own (y/N)", func() tea.Cmd { yes++; return nil })
	m.Update(lateMsgs(m)["link"])
	press(m, "y")
	if yes != 1 || m.confirm == nil || !m.confirm.late {
		t.Errorf("yes %d, then %+v", yes, m.confirm)
	}
}

// The screen run without the view (tui.Run) makes a question that came late wait as well.
func TestLateAskWaitsWithoutTheView(t *testing.T) {
	t.Parallel()
	for _, typed := range []bool{false, true} {
		m := diffModel([]readmodel.DiffFile{sampleFile()})
		now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
		m.opt.Now = func() time.Time { return now }
		if typed {
			press(m, "/")
		}
		yes := 0
		m.askLate(func() tea.Cmd {
			m.ask("late (y/N)", func() tea.Cmd { yes++; return nil })
			return nil
		})
		if typed {
			now = now.Add(time.Minute)
			press(m, "esc")
		}
		now = now.Add(remoteWaitY - time.Millisecond)
		press(m, "y")
		if yes != 0 || m.confirm == nil || !strings.Contains(m.View().Content, tConfirmWait.In(m.lang)) {
			t.Fatalf("typed %v: y before the second: yes %d, confirm %v", typed, yes, m.confirm)
		}
		now = now.Add(time.Millisecond)
		press(m, "y")
		if yes != 1 || m.confirm != nil || m.confirmNote != "" {
			t.Errorf("typed %v: y after the second: yes %d, confirm %v", typed, yes, m.confirm)
		}

		// The user's own takes it at once; n on a late one needs no wait.
		m.ask("own (y/N)", func() tea.Cmd { yes++; return nil })
		press(m, "y")
		if yes != 2 {
			t.Errorf("typed %v: the user's own question waited", typed)
		}
		m.Update(lateMsgs(m)["link"])
		press(m, "n")
		if m.confirm != nil {
			t.Errorf("typed %v: n waited", typed)
		}
	}
}

// The result of an approval leaves the screen of another change as it is, whatever it says;
// the change's own closes.
func TestApprovalResultOfAnotherChange(t *testing.T) {
	t.Parallel()
	screens := map[string]struct {
		v    func() view
		got  func(m *Model, id string, err error)
		busy func(v view) bool
	}{
		"publish": {func() view {
			return &pubView{confirmBase: confirmBase{busy: true}, pv: readmodel.PublishPreview{ChangeID: "chg_x"}}
		},
			func(m *Model, id string, err error) {
				m.gotConfirmDone(confirmDoneMsg{id: id, kind: readmodel.ScreenPublish, err: err})
			},
			func(v view) bool { return v.(*pubView).busy }},
		"review": {func() view {
			return &sendAllView{confirmBase: confirmBase{busy: true}, rev: &readmodel.ReviewPreview{ChangeID: "chg_x"}}
		},
			func(m *Model, id string, err error) {
				m.gotConfirmDone(confirmDoneMsg{id: id, kind: readmodel.ScreenReview, err: err})
			},
			func(v view) bool { return v.(*sendAllView).busy }},
		"respond": {func() view {
			return &sendAllView{confirmBase: confirmBase{busy: true}, resp: &readmodel.RespondPreview{ChangeID: "chg_x"}}
		},
			func(m *Model, id string, err error) {
				m.gotConfirmDone(confirmDoneMsg{id: id, kind: readmodel.ScreenRespond, err: err})
			},
			func(v view) bool { return v.(*sendAllView).busy }},
		"edit": {func() view {
			ev := &editView{confirmBase: confirmBase{busy: true}}
			ev.pv.ChangeID = "chg_x"
			return ev
		},
			func(m *Model, id string, err error) {
				m.gotConfirmDone(confirmDoneMsg{id: id, kind: readmodel.ScreenEdit, err: err})
			},
			func(v view) bool { return v.(*editView).busy }},
		"merge": {func() view {
			ms := &mergeView{confirmBase: confirmBase{busy: true}}
			ms.pv.ChangeID = "chg_x"
			return ms
		},
			func(m *Model, id string, err error) {
				m.gotConfirmDone(confirmDoneMsg{id: id, kind: readmodel.ScreenMerge, err: err})
			},
			func(v view) bool { return v.(*mergeView).busy }},
		"link": {func() view {
			lv := &linkView{confirmBase: confirmBase{busy: true}}
			lv.pv.ChangeID = "chg_x"
			return lv
		},
			func(m *Model, id string, err error) {
				m.gotConfirmDone(confirmDoneMsg{id: id, kind: readmodel.ScreenLink, err: err})
			},
			func(v view) bool { return v.(*linkView).busy }},
	}
	for name, s := range screens {
		for _, err := range []error{nil, app.ErrChanged, errors.New("offline")} {
			m := diffModel([]readmodel.DiffFile{sampleFile()})
			v := s.v()
			m.pushView(v)
			kept := &sendAllView{rev: &readmodel.ReviewPreview{ChangeID: "chg_x"}}
			m.sendKept = kept
			s.got(m, "chg_other", err)
			if m.top() != v || !s.busy(v) || m.sendKept != kept || m.merged != nil {
				t.Errorf("%s, %v: the result of another change touched the screen", name, err)
			}
			if err != nil && !m.isErr {
				t.Errorf("%s, %v: not said: %q", name, err, m.status)
			}
			if err == app.ErrChanged {
				continue // (publish and send read the screen again)
			}
			s.got(m, "chg_x", err)
			if m.top() == v {
				t.Errorf("%s, %v: its own result left the screen open", name, err)
			}
		}
	}
}

// On show, a question that came late takes no y for a second, also when a key ended what it
// waited for; one the user's own key asked takes it at once.
func TestLateAskTakesNoYForASecond(t *testing.T) {
	t.Parallel()
	for _, typed := range []bool{false, true} {
		c, _, k, m, _ := innerInput(t, settings.InputPreview)
		m.input, m.opt.Now = nil, c.opt.Now
		if typed {
			m.pushView(m.dview)
			m.diff = &readmodel.Diff{Files: []readmodel.DiffFile{sampleFile()}}
			c.Update(keyMsg("/"))
		}
		k.add(time.Minute)
		giveInner(c, lateMsgs(m)["link"])
		if typed {
			c.Update(keyMsg("y"))
			k.add(time.Minute)
			c.Update(keyMsg("esc"))
		}
		if m.confirm == nil {
			t.Fatalf("typed %v: not asked", typed)
		}
		k.add(remoteWaitY - time.Millisecond)
		c.Update(keyMsg("y"))
		if m.confirm == nil || m.inflight != 0 || !strings.Contains(markLine(c), "1 秒待ってから y で承認してください") {
			t.Fatalf("typed %v: y before the second: inflight %d\n%s", typed, m.inflight, markLine(c))
		}
		k.add(time.Millisecond)
		c.Update(keyMsg("y"))
		if m.confirm != nil || m.inflight != 1 {
			t.Errorf("typed %v: y after the second: confirm %v inflight %d", typed, m.confirm, m.inflight)
		}
	}

	// The user's own, right after a late one was declined.
	c, _, _, m, _ := innerInput(t, settings.InputPreview)
	m.input = nil
	giveInner(c, lateMsgs(m)["link"])
	c.Update(keyMsg("n"))
	c.Update(keyMsg("X"))
	if m.confirm == nil {
		t.Fatalf("X asked nothing: %q", m.status)
	}
	c.Update(keyMsg("y"))
	if m.confirm != nil || m.inflight != 1 {
		t.Errorf("y on the user's own question was refused: %q", m.status)
	}
}

// The view's own questions: held while a filter is typed, dropped on another page, and no y
// for a second.
func TestLateAskOnTheView(t *testing.T) {
	t.Parallel()
	msgs := func(c *CrossModel) map[string]tea.Msg {
		return map[string]tea.Msg{
			"row":     rowLookMsg{key: "/r/web", Reply: late.Of(c.ticket(), rowLook{gh: "acme/web", look: app.RepoLook{GitHub: "acme/web", Places: []app.RepoPlace{{Path: "/r/web", Shown: "~/r/web"}}}})},
			"get":     rowLookMsg{key: "/r/web", Reply: late.Of(c.ticket(), rowLook{gh: "acme/web", plan: &getPlan{row: true}})},
			"fetched": fetchedOf(c, "web", readmodel.CrossRepo{Name: "web", Status: readmodel.CrossNoData}, &fetchFollow{}),
			"migrate": migPeekMsg{name: "web", Reply: late.Of(c.ticket(), readmodel.CrossRepo{Name: "web", Status: readmodel.CrossOlder})},
			"worktree": wtListMsg{key: "web", Reply: late.Of(c.ticket(), wtRead{list: readmodel.RepoWorktrees{Name: "web",
				Store: readmodel.CrossRepo{Status: readmodel.CrossNoData}, Rows: []readmodel.WorktreeRow{{}}}})},
		}
	}
	names := []string{"row", "get", "fetched", "migrate", "worktree"}
	for _, name := range names {
		c, log, k := remoteModel(t, nil)
		c.Update(keyMsg("/"))
		if !c.lettersTaken() {
			t.Fatal("/ opened no filter")
		}
		c.Update(msgs(c)[name])
		c.Update(keyMsg("y"))
		if c.question() != nil {
			t.Fatalf("%s: asked over the filter", name)
		}
		c.Update(keyMsg("esc"))
		q := c.question()
		if q == nil {
			t.Fatalf("%s: not asked once the filter closed (%q)", name, c.status)
		}
		c.Update(keyMsg("y"))
		if c.question() != q || len(log.got()) != 0 || !strings.Contains(c.status, "1 秒待ってから") {
			t.Errorf("%s: y at once: question %v status %q", name, c.question(), c.status)
		}
		k.add(remoteWaitY)
		c.Update(keyMsg("y"))
		if c.question() == q {
			t.Errorf("%s: y after the second was refused: %q", name, c.status)
		}

		// Not typing: asked at once, the second waited all the same; twice asks once.
		c, _, _ = remoteModel(t, nil)
		c.Update(msgs(c)[name])
		q = c.question()
		c.Update(msgs(c)[name])
		if q == nil || c.question() != q || c.late != nil {
			t.Errorf("%s: asked twice", name)
		}
		c.Update(keyMsg("y"))
		if c.question() != q {
			t.Errorf("%s: y at once was taken", name)
		}

		// Left for another page while it waited.
		c, _, _ = remoteModel(t, nil)
		c.Update(keyMsg("/"))
		c.Update(msgs(c)[name])
		c.toPage(pageRepos)
		c.Update(crossWatchMsg{})
		if c.question() != nil || c.late != nil {
			t.Errorf("%s: asked on another page", name)
		}
	}
}
