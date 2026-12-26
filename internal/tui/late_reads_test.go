package tui

import (
	"context"
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// When the repository's screen takes what was read behind it (late_msgs_test.go): the
// messages are those the commands make, given back with the model moved on.

const (
	lateNone   = ""
	lateRead   = "read"
	lateFailed = "failed"
)

// lateReads answers every reading, with err when there is one.
type lateReads struct {
	Reads
	err error
}

func (q *lateReads) Overview(_ context.Context, _ actor.Actor, id string) (readmodel.Overview, error) {
	return readmodel.Overview{ID: id, Body: lateRead}, q.err
}
func (q *lateReads) FileSeen(context.Context, actor.Actor, string) (map[[32]byte][32]byte, error) {
	return nil, q.err
}
func (q *lateReads) Commits(context.Context, string) ([]readmodel.Commit, error) { return nil, q.err }
func (q *lateReads) Diff(context.Context, string, string) (readmodel.Diff, error) {
	return readmodel.Diff{Note: lateRead}, q.err
}
func (q *lateReads) DiffRange(context.Context, actor.Actor, app.DiffInput) (readmodel.Diff, error) {
	return readmodel.Diff{Note: lateRead}, q.err
}
func (q *lateReads) DiffSpaces(context.Context, actor.Actor, app.DiffSpacesInput) (readmodel.DiffSpaces, error) {
	return readmodel.DiffSpaces{Files: make([]readmodel.FileSpaces, 1), Hidden: 1}, q.err
}
func (q *lateReads) OriginCode(context.Context, actor.Actor, string) (readmodel.OriginCode, error) {
	return readmodel.OriginCode{}, q.err
}
func (q *lateReads) TouchedDiff(context.Context, actor.Actor, string) (readmodel.TouchedDiff, error) {
	return readmodel.TouchedDiff{}, q.err
}
func (q *lateReads) FindOpenspec(context.Context, actor.Actor, string) (readmodel.Openspec, error) {
	return readmodel.Openspec{}, q.err
}
func (q *lateReads) OpenspecFile(context.Context, actor.Actor, string, string, string) (readmodel.OpenspecContent, error) {
	return readmodel.OpenspecContent{}, q.err
}
func (q *lateReads) Messages(context.Context, actor.Actor, string, string) (readmodel.Messages, error) {
	return readmodel.Messages{Messages: []readmodel.Message{{ID: "msg_1"}}}, q.err
}
func (q *lateReads) Drafts(context.Context, actor.Actor, string) (readmodel.Drafts, error) {
	return readmodel.Drafts{}, q.err
}
func (q *lateReads) Requests(context.Context, actor.Actor, string) (readmodel.Requests, error) {
	return readmodel.Requests{}, q.err
}
func (q *lateReads) ProposalVersions(context.Context, actor.Actor, string) ([]readmodel.ProposalVersion, error) {
	return []readmodel.ProposalVersion{{Kind: kindReply, Version: 1}}, q.err
}
func (q *lateReads) VersionDiff(context.Context, actor.Actor, string, review.ProposalKind, int) (readmodel.VersionDiff, error) {
	return readmodel.VersionDiff{Changed: 2}, q.err
}

// lateReadModel is the diff of chg_x on show, with what lateReads reads.
func lateReadModel(fail bool) *Model {
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	q := &lateReads{}
	if fail {
		q.err = errors.New("offline")
	}
	m.opt.Query = q
	m.opt.Watchers = func(context.Context, string) (readmodel.ChangeWatchers, error) {
		return readmodel.ChangeWatchers{Watchers: []readmodel.Watcher{{}}}, q.err
	}
	m.ov.BaseOID, m.ov.HeadOID = "b1", "h1"
	return m
}

func lateState(read, failed bool) string {
	switch {
	case read:
		return lateRead
	case failed:
		return lateFailed
	}
	return lateNone
}

// A reading of the change is shown for what it was asked for only; what is on show now is
// read again instead when it reads by what it is of, and nothing is left as being read.
func TestLateReadsOfTheChange(t *testing.T) {
	t.Parallel()
	file := func(m *Model) tea.Cmd {
		m.spec.res = &readmodel.Openspec{Changes: []readmodel.OpenspecEntry{{Name: "x", Found: true,
			Files: []readmodel.OpenspecFile{{Path: "a.md", Kind: readmodel.SpecFile}, {Path: "b.md", Kind: readmodel.SpecFile}}}}}
		tab := &openspecTab{}
		for i, r := range tab.rows(m) {
			if r.file != nil && r.file.Path == "a.md" {
				tab.cur, tab.sel = i, r.key()
			}
		}
		return tab.openFile(m)
	}
	kinds := []struct {
		name  string
		ask   func(m *Model) tea.Cmd
		state func(m *Model) string
		// busy is what is being read, now what is to be: read again when what came is not of
		// it (nil: nothing is read again).
		busy, now func(m *Model) string
		// ofHead: what was read is of the head too.
		ofHead bool
	}{
		{name: "overview", ask: (*Model).loadOverview,
			state: func(m *Model) string { return lateState(m.ov != nil && m.ov.Body.String() == lateRead, m.isErr) }},
		{name: "git", ask: func(m *Model) tea.Cmd { return m.loadGit(false) }, ofHead: true,
			state: func(m *Model) string { return lateState(m.diff != nil && m.diff.Note == lateRead, m.gitErr != "") },
			busy:  func(m *Model) string { return m.gitBusy },
			now: func(m *Model) string {
				if m.ov == nil {
					return ""
				}
				return m.ov.BaseOID + ".." + m.ov.HeadOID
			}},
		{name: "openspec", ask: (*Model).loadSpec, ofHead: true,
			state: func(m *Model) string { return lateState(m.spec.res != nil, m.spec.err != "") },
			busy:  func(m *Model) string { return m.spec.busy }, now: (*Model).specKey},
		{name: "range", ask: func(m *Model) tea.Cmd { return m.loadRange(false) }, ofHead: true,
			state: func(m *Model) string {
				return lateState(m.dview.rng.diff != nil && m.dview.rng.diff.Note == lateRead, m.dview.rng.err != "")
			},
			busy: func(m *Model) string { return m.dview.rng.busy }, now: (*Model).rangeKey},
		{name: "spaces", ask: func(m *Model) tea.Cmd {
			m.dview.rng.diff = &readmodel.Diff{BaseOID: "b", HeadOID: m.ov.HeadOID, Files: []readmodel.DiffFile{sampleFile()}}
			m.dview.space.on = true
			return m.spaceCmd()
		},
			// (of the diff on show, not of the overview: the head's move gives it another)
			state: func(m *Model) string { return lateState(len(m.dview.space.got) > 0, m.isErr && !m.dview.space.on) }},
		{name: "conversation", ask: (*Model).loadConv, ofHead: true,
			state: func(m *Model) string { return lateState(len(m.conv.msgs) > 0, m.conv.err != "") },
			busy:  func(m *Model) string { return m.conv.busy }, now: (*Model).convKey},
		{name: "versions", ask: func(m *Model) tea.Cmd {
			m.versions = map[string][]readmodel.ProposalVersion{"th_1": nil}
			return m.readVersions("th_1")
		},
			// Failed, those kept are taken away.
			state: func(m *Model) string {
				vs, kept := m.versions["th_1"]
				return lateState(len(vs) > 0, !kept)
			}},
	}
	for _, k := range kinds {
		for _, tc := range []struct {
			name string
			move func(m *Model)
			took func(ofHead bool) bool
		}{
			{"here", func(*Model) {}, func(bool) bool { return true }},
			{"another screen above", func(m *Model) { newRefsOver(m) }, func(bool) bool { return true }},
			{"the head moved", func(m *Model) { m.ov.HeadOID = "h2"; m.ovGen++ }, func(ofHead bool) bool { return !ofHead }},
			{"another change", func(m *Model) {
				ov := *m.ov
				ov.ID, ov.BaseOID, ov.HeadOID = "chg_other", "b9", "h9"
				m.changeID, m.ov = "chg_other", &ov
			}, func(bool) bool { return false }},
			{"another change, not read yet", func(m *Model) { m.changeID, m.ov = "chg_other", nil }, func(bool) bool { return false }},
			{"no change", func(m *Model) { m.changeID, m.ov = "", nil }, func(bool) bool { return false }},
		} {
			for _, fail := range []bool{false, true} {
				m := lateReadModel(fail)
				m.dview.rng.mode = app.RangeSinceReview
				// (moved before the reading ran: what it is of is of when it was asked for)
				cmd := k.ask(m)
				tc.move(m)
				got := msgsOf(cmd)
				if len(got) != 1 {
					t.Fatalf("%s: %d messages", k.name, len(got))
				}
				m.update(got[0])
				want := lateNone
				if tc.took(k.ofHead) {
					want = lateState(!fail, fail)
				}
				if s := k.state(m); s != want {
					t.Errorf("%s, %s, fail %v: %q, want %q", k.name, tc.name, fail, s, want)
				}
				if k.busy == nil {
					continue
				}
				again := ""
				if !tc.took(k.ofHead) {
					again = k.now(m)
				}
				if b := k.busy(m); b != again {
					t.Errorf("%s, %s, fail %v: reading %q, want %q", k.name, tc.name, fail, b, again)
				}
			}
		}
	}

	// The file of the openspec tab: while it is the one chosen.
	for _, fail := range []bool{false, true} {
		for _, other := range []bool{false, true} {
			m := lateReadModel(fail)
			cmd := file(m)
			busy := ""
			if other {
				m.spec.fileKey, m.spec.fileBusy, busy = "x/b.md", "x/b.md", "x/b.md"
			}
			got := msgsOf(cmd)
			hand(m, got)
			want := lateNone
			if !other {
				want = lateState(!fail, fail)
			}
			if s := lateState(m.spec.file != nil, m.spec.fileErr != ""); s != want || m.spec.fileBusy != busy || len(got) != 1 {
				t.Errorf("file, another chosen %v, fail %v: %q (reading %q), want %q", other, fail, s, m.spec.fileBusy, want)
			}
		}
	}
}

// The watchers of a change left are not shown, nor those shown before it; a reading that
// failed keeps what was shown.
func TestLateWatchers(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, change string
		fail         bool
		n            int
		of           string
	}{
		{"here", "chg_x", false, 1, "chg_x"},
		{"here, failed", "chg_x", true, 2, "chg_x"},
		{"another change", "chg_other", false, 0, ""},
		{"another change, failed", "chg_other", true, 0, ""},
		{"no change", "", false, 0, ""},
	} {
		m := lateReadModel(tc.fail)
		m.watch, m.watchOf = readmodel.ChangeWatchers{Watchers: make([]readmodel.Watcher, 2)}, "chg_x"
		cmd := m.loadWatch()
		m.changeID = tc.change
		hand(m, msgsOf(cmd))
		if len(m.watch.Watchers) != tc.n || m.watchOf != tc.of || m.watchBusy {
			t.Errorf("%s: %d of %q, reading %v", tc.name, len(m.watch.Watchers), m.watchOf, m.watchBusy)
		}
	}
}

// What a response screen reads is kept on the screens that wait for it, wherever they are
// on the stack, and on no other.
func TestLateReadsOfTheResponse(t *testing.T) {
	t.Parallel()
	ver := verKey{kind: kindReply, version: 2, body: termsafe.TextOf("b"), before: termsafe.TextOf("a")}
	for _, k := range []struct {
		name  string
		ask   func(m *Model, rv *responseView) tea.Cmd
		state func(rv *responseView) string
		busy  func(rv *responseView) bool
		// other makes rv wait for another reading of its thread (nil: there is one only).
		other func(rv *responseView)
	}{
		{"fix", func(m *Model, rv *responseView) tea.Cmd { return rv.loadFix(m) },
			func(rv *responseView) string { return lateState(rv.fix != nil, rv.fixErr != "") },
			func(rv *responseView) bool { return rv.fixBusy != "" },
			func(rv *responseView) { rv.fixBusy = "other" }},
		{"touched", func(m *Model, rv *responseView) tea.Cmd { return rv.loadTouched(m) },
			func(rv *responseView) string { return lateState(rv.touched != nil, rv.touchedErr != "") },
			func(rv *responseView) bool { return rv.touchedBusy != "" },
			func(rv *responseView) { rv.touchedBusy = "other" }},
		{"origin", func(m *Model, rv *responseView) tea.Cmd { return rv.loadOrigin(m) },
			func(rv *responseView) string {
				return lateState(rv.origin != nil && rv.origin.Missing == "", rv.origin != nil && rv.origin.Missing != "")
			}, nil, nil},
		{"version", func(m *Model, rv *responseView) tea.Cmd { return rv.loadVerDiff(m, ver) },
			func(rv *responseView) string {
				d, ok := rv.diffs[ver]
				return lateState(ok && d.err == "" && d.d.Changed == 2, d.err != "")
			},
			func(rv *responseView) bool { return len(rv.diffBusy) > 0 },
			func(rv *responseView) {
				k := ver
				k.version = 3
				rv.diffBusy = map[verKey]bool{k: true}
			}},
	} {
		for _, fail := range []bool{false, true} {
			read := lateState(!fail, fail)
			for _, tc := range []struct {
				name string
				move func(m *Model, rv *responseView)
				want string
				busy bool
			}{
				{"here", func(*Model, *responseView) {}, read, false},
				{"another screen above", func(m *Model, _ *responseView) { newRefsOver(m) }, read, false},
				{"another change", func(m *Model, _ *responseView) { m.changeID = "chg_other" }, read, false},
				{"another thread", func(_ *Model, rv *responseView) { *rv = responseView{thread: "th_2"} }, lateNone, false},
				{"closed", func(m *Model, rv *responseView) { m.drop(rv) }, lateNone, true},
				{"another reading", func(_ *Model, rv *responseView) { k.other(rv) }, lateNone, true},
			} {
				if tc.name == "another reading" && k.other == nil {
					continue
				}
				m := lateReadModel(fail)
				m.ov.Threads = []readmodel.Thread{{ID: "th_1", Touched: "t1", Anchor: &readmodel.Anchor{},
					FixCommits: []readmodel.FixCommit{{OID: "f1"}}}}
				rv := &responseView{thread: "th_1"}
				m.pushView(rv)
				cmd := k.ask(m, rv)
				tc.move(m, rv)
				got := msgsOf(cmd)
				if len(got) != 1 {
					t.Fatalf("%s: %d messages", k.name, len(got))
				}
				m.update(got[0])
				if s := k.state(rv); s != tc.want {
					t.Errorf("%s, %s, fail %v: %q, want %q", k.name, tc.name, fail, s, tc.want)
				}
				if k.busy != nil && k.busy(rv) != tc.busy {
					t.Errorf("%s, %s, fail %v: reading %v", k.name, tc.name, fail, !tc.busy)
				}
			}
		}
	}
}

// lateSync answers what is read before a question, with err when there is one.
type lateSync struct {
	noAutoLink
	err error
}

func (s *lateSync) FindLink(context.Context, actor.Actor, string) (app.LinkChoices, error) {
	return oneChoice(), s.err
}

// oneChoice is a pull request #12 to link.
func oneChoice() app.LinkChoices {
	return app.LinkChoices{Repo: "acme/web", Complete: true,
		Choices: []app.LinkChoice{{Candidate: app.LinkCandidate{Repo: "acme/web", PR: review.OpenPR{Number: 12, Title: "t"}}}}}
}
func (s *lateSync) StartCandidates(context.Context, actor.Actor) ([]review.OpenPR, error) {
	return []review.OpenPR{{Number: 12, Title: "t"}}, s.err
}
func (s *lateSync) Others(context.Context) (readmodel.Others, error) {
	return readmodel.Others{PRs: []readmodel.OtherPR{{Number: 12}}}, s.err
}
func (s *lateSync) TheirsSettings(context.Context) ([]string, []outbox.PushRun, error) {
	return []string{"core.hooksPath"}, nil, s.err
}

// A question whose reading was asked for at a place left since is not asked; its failure is
// said anywhere. Once it waits for the typing, only the change and the screen are looked at.
func TestLateQuestions(t *testing.T) {
	t.Parallel()
	for _, k := range []struct {
		name string
		ask  func(m *Model) tea.Cmd
	}{
		{"start", (*Model).startFromPR},
		{"others", (*Model).readOthers},
		{"their start", func(m *Model) tea.Cmd { return m.startTheirs(12, "PR #12", "") }},
		{"their fetch", func(m *Model) tea.Cmd { return m.fetchTheirs("chg_x") }},
	} {
		for _, tc := range []struct {
			name          string
			move, waiting func(m *Model)
			asked         bool
		}{
			{"here", func(*Model) {}, nil, true},
			{"another screen above", func(m *Model) { newRefsOver(m) }, nil, true},
			{"another change", func(m *Model) { m.changeID = "chg_other" }, nil, false},
			{"left and back", func(m *Model) { m.stay++ }, nil, false},
			{"waited", func(*Model) {}, func(*Model) {}, true},
			{"left and back while it waited", func(*Model) {}, func(m *Model) { m.stay++ }, true},
			{"another change while it waited", func(*Model) {}, func(m *Model) { m.changeID = "chg_other" }, false},
		} {
			for _, fail := range []bool{false, true} {
				m := lateReadModel(false)
				s := &lateSync{}
				if fail {
					s.err = errors.New("offline")
				}
				m.opt.Sync = s
				cmd := k.ask(m)
				tc.move(m)
				got := msgsOf(cmd)
				if len(got) != 1 {
					t.Fatalf("%s: %d messages", k.name, len(got))
				}
				if tc.waiting != nil {
					press(m, "/")
				}
				m.Update(got[0])
				if said := m.isErr && m.status == "offline"; said != fail {
					t.Errorf("%s, %s, fail %v: said %q", k.name, tc.name, fail, m.status)
				}
				if tc.waiting != nil {
					if m.confirm != nil || m.others != nil || (m.late != nil) == fail {
						t.Errorf("%s, %s, fail %v: did not wait", k.name, tc.name, fail)
					}
					tc.waiting(m)
					press(m, "esc")
				}
				if asked := m.confirm != nil || m.others != nil; asked != (tc.asked && !fail) {
					t.Errorf("%s, %s, fail %v: asked %v", k.name, tc.name, fail, asked)
				}
			}
		}
	}
}

// lateCross is peekOnly with a registration to read again.
type lateCross struct{ peekOnly }

func (lateCross) Registration(context.Context) (app.Registration, error) {
	return app.Registration{}, nil
}

// The view's own: the worktrees to choose one of, the data to make after a fetch, what is
// left of a cleanup, and the results under a request.
func TestLateReadsOfTheView(t *testing.T) {
	t.Parallel()
	moves := []struct {
		name string
		move func(c *CrossModel)
	}{
		{"here", func(*CrossModel) {}},
		{"another page", func(c *CrossModel) {
			if c.page == pageRepos {
				c.toPage(pageDash)
			} else {
				c.toPage(pageRepos)
			}
		}},
		{"gone in and back", func(c *CrossModel) { c.gen++ }},
		{"inside", func(c *CrossModel) { c.inner, c.into.cancel = diffModel(nil), func() {} }},
	}
	two := readmodel.RepoWorktrees{Rows: []readmodel.WorktreeRow{wtRow("a"), wtRow("b")}}
	for _, tc := range moves {
		here := tc.name == "here"
		for _, fail := range []bool{false, true} {
			var wt string
			c := bareTheirsModel(t, two, &wt)
			if fail {
				c.opt.Worktrees = func(context.Context, string) (readmodel.RepoWorktrees, error) {
					return readmodel.RepoWorktrees{}, errors.New("offline")
				}
			}
			cmd := c.toWorktree("web", wtFollow{})
			tc.move(c)
			c.updateMsg(msgsOf(cmd)[0])
			if picked, said := c.wtPick != nil, c.isErr; picked != (here && !fail) || said != (here && fail) {
				t.Errorf("worktrees, %s, fail %v: picked %v, said %v", tc.name, fail, picked, said)
			}
		}

		var ran []string
		f := &fakeRepoReg{fetchPath: "web"}
		c := missingModel(f, &ran, readmodel.CrossRepo{})
		c.opt.Cross = lateCross{peekOnly{repo: readmodel.CrossRepo{Key: "web", Name: "web", Status: readmodel.CrossNoData}}}
		c.fetch.q, c.fetch.follow = []app.RepoGet{{GitHub: "acme/web"}}, &fetchFollow{}
		fetched := msgsOf(c.gotGetRan(getRanMsg{g: c.fetch.q[0], ran: true}))
		_, cmd := c.updateMsg(fetched[0])
		tc.move(c)
		var peek []tea.Msg
		for _, msg := range msgsOf(cmd) {
			if _, ok := msg.(fetchPeekMsg); ok {
				peek = append(peek, msg)
			}
		}
		if len(peek) != 1 {
			t.Fatalf("%d stores read after the fetch", len(peek))
		}
		c.updateMsg(peek[0])
		if asked := c.confirm != nil; asked != here {
			t.Errorf("fetched, %s: asked %v", tc.name, asked)
		}

		for _, fail := range []bool{false, true} {
			cl := &fakeCleaner{retry: retryPlan()}
			if fail {
				cl.retryErr = errors.New("offline")
			}
			c := leftModel(t, cl)
			cmd := c.key(keyMsg("X"))
			tc.move(c)
			c.updateMsg(cmd())
			// (the view's time is not looked at: a repository gone into takes the screen, and
			// the keys to go there are others)
			took := here || tc.name == "gone in and back"
			if asked, said := c.confirm != nil, c.isErr; asked != (took && !fail) || said != (took && fail) {
				t.Errorf("left, %s, fail %v: asked %v, said %v", tc.name, fail, asked, said)
			}
		}
	}
	for name, move := range map[string]func(c *CrossModel){
		"another key": func(c *CrossModel) { c.key(keyMsg("k")) },
		"typing":      func(c *CrossModel) { c.dash.typing = true },
	} {
		c := leftModel(t, &fakeCleaner{retry: retryPlan()})
		cmd := c.key(keyMsg("X"))
		move(c)
		if c.updateMsg(cmd()); c.confirm != nil {
			t.Errorf("left, %s: asked", name)
		}
	}
}

// A request's results are kept when they are of the reading waited for, a repository gone
// into since or not; of the view's time before, they are let go and wanted again.
func TestLateResults(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		move func(c *CrossModel, s *dashRes)
		took bool
		busy string
	}{
		{"here", func(*CrossModel, *dashRes) {}, true, ""},
		{"inside", func(c *CrossModel, _ *dashRes) { c.inner = diffModel(nil) }, true, ""},
		{"gone in and back", func(c *CrossModel, _ *dashRes) { c.gen++ }, false, ""},
		{"another reading", func(_ *CrossModel, s *dashRes) { s.busy = "m2" }, false, "m2"},
		{"none waited for", func(_ *CrossModel, s *dashRes) { s.busy = "" }, false, ""},
	} {
		for _, fail := range []bool{false, true} {
			hv, _ := hereResults(t, 160, 44, "user")
			c := hv.c
			s := &dashRes{mark: "m0", busy: "m1"}
			c.dash.res = map[string]*dashRes{resKey(hereKeyAPI, "c1"): s}
			if fail {
				c.opt.Here.Options.Query = &lateReads{err: errors.New("offline")}
			}
			cmd := c.dashResLoad(hereKeyAPI, "c1", "m1")
			tc.move(c, s)
			c.updateMsg(cmd())
			want, mark := lateNone, "m0"
			if tc.took {
				want, mark = lateState(!fail, fail), "m1"
			}
			if got := lateState(len(s.items) > 0, s.err != ""); got != want || s.mark != mark || s.busy != tc.busy {
				t.Errorf("%s, fail %v: %q of %q (reading %q), want %q", tc.name, fail, got, s.mark, s.busy, want)
			}
		}
	}
}
