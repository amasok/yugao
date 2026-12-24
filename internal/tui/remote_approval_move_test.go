package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// --approval while section 4 is only looked at (openspec/changes/archive/2026-12-23-open-approval-move,
// #305): it goes, and esc comes back to section 4; what is kept says why.

const (
	moveOther  = "chg_other00000000000000000001"
	moveTarget = "acme/api:" + readChange
)

// moveCross reads repos again as they are on leaving a repository.
type moveCross struct {
	hereCross
	repos map[string]readmodel.CrossRepo
}

func (m *moveCross) Registration(context.Context) (app.Registration, error) {
	return app.Registration{Repos: regOf("api", "web")}, nil
}

func (m *moveCross) Peek(_ context.Context, name string) readmodel.CrossRepo { return m.repos[name] }

// moveSender is fakeSender with an outbox that has nothing to send.
type moveSender struct{ fakeSender }

func (*moveSender) Send(context.Context) (readmodel.SendResult, error) {
	return readmodel.SendResult{}, nil
}

// moveModel is section 4 on show with two approvals of api's, the cursor on the other
// change's; the change of moveTarget opens with the fake, published, its confirmation to
// send made by the moveSender.
func moveModel(t *testing.T) (*CrossModel, *remoteClock) {
	t.Helper()
	q, ch := fakeFixture()
	ch.ov.State = string(review.StatePublished)
	row := func(id string, n int, ago time.Duration) readmodel.CrossRow {
		r := xrow("api", id, "user")
		r.State, r.PRNumber, r.Mark, r.Title, r.Updated = "published", n, readmodel.MarkUser, termsafe.TextOf("PR "+itoa(n)), reposNow.Add(-ago)
		return r
	}
	repos := map[string]readmodel.CrossRepo{"web": okRepo("web"),
		"api": okRepo("api", row(moveOther, 6, time.Minute), row(readChange, 7, time.Hour))}
	pub := &moveSender{}
	c, _, k := remoteModel(t, func(o *CrossOptions) {
		now := o.Now
		o.Cross = &moveCross{repos: repos}
		o.Enter = func(context.Context, string, bool, int) (Options, func() error, error) {
			opt := q.options()
			opt.Publish, opt.Poll, opt.SyncPoll, opt.Now = pub, -1, -1, now
			return opt, func() error { return nil }, nil
		}
	})
	givePeek(c, peekOf{name: "api", repo: repos["api"]})
	c.dashTo(readmodel.DashApprovals)
	c.dash.sel[readmodel.DashApprovals] = approvalID(t, c, moveOther)
	crossScreen(c)
	return c, k
}

// approvalID is the ID of the row of section 4 of change id.
func approvalID(t *testing.T, c *CrossModel, id string) string {
	t.Helper()
	for _, r := range c.dashAll()[readmodel.DashApprovals] {
		if r.ChangeID == id {
			return r.ID()
		}
	}
	t.Fatalf("no row of %s in section 4", id)
	return ""
}

// approve gives target's approval as from, its commands not run.
func approve(c *CrossModel, target, from string) (remoteReply, tea.Cmd) {
	reply := make(chan remoteReply, 1)
	_, cmd := c.Update(remoteMsg{target: target, approval: true, from: from, at: c.opt.Now(), reply: reply})
	return <-reply, cmd
}

// onSection4 fails unless section 4 is on show, its cursor on change id.
func onSection4(t *testing.T, c *CrossModel, id string) {
	t.Helper()
	if c.inner != nil || c.page != pageDash || c.dash.sec != readmodel.DashApprovals || !strings.HasSuffix(dashCurID(c), id) {
		t.Errorf("not on section 4's row of %s: inner %v page %v section %v row %q", id, c.inner != nil, c.page, c.dash.sec, dashCurID(c))
	}
}

// Looked at only: the confirmation opens under a band that names it, takes no y for a
// second, and esc comes back to section 4, on the change's row.
func TestRemoteApprovalFromSection4(t *testing.T) {
	t.Parallel()
	c, k := moveModel(t)
	got, cmd := approve(c, moveTarget, "cli")
	if got.state != remoteOpened || got.why != "" {
		t.Fatalf("%+v", got)
	}
	pumpCross(c, cmd)
	if c.inner == nil || !onTop[*sendAllView](c.inner) {
		t.Fatalf("no confirmation:\n%s", crossScreen(c))
	}
	if s := crossScreen(c); !strings.Contains(s, " 外から開きました: "+moveTarget+" ") {
		t.Errorf("no band:\n%s", s)
	}
	ss := sendOf(c.inner)
	k.add(900 * time.Millisecond)
	c.Update(keyMsg("y"))
	if ss.busy {
		t.Fatal("a y 0.9s after it opened approved")
	}
	k.add(200 * time.Millisecond)
	c.Update(keyMsg("y")) // (what it starts is not run)
	if !ss.busy {
		t.Errorf("a y 1.1s after it opened did nothing: %q", c.inner.status)
	}

	c, k = moveModel(t)
	_, cmd = approve(c, moveTarget, "cli")
	pumpCross(c, cmd)
	k.add(2 * time.Second)
	pressCross(c, "esc")
	pressCross(c, "esc")
	onSection4(t, c, readChange)
	if s := crossScreen(c); !strings.Contains(s, "4 承認待ち 2") {
		t.Errorf("section 4:\n%s", s)
	}
}

// From another section, what is come back to is the change's own, as before.
func TestRemoteApprovalFromOtherSection(t *testing.T) {
	t.Parallel()
	c, _ := moveModel(t)
	c.dashTo(readmodel.DashLocal)
	_, cmd := approve(c, moveTarget, "cli")
	pumpCross(c, cmd)
	pressCross(c, "esc")
	if c.dash.sec != readmodel.DashMine || !strings.HasSuffix(dashCurID(c), readChange) {
		t.Errorf("section %v row %q", c.dash.sec, dashCurID(c))
	}
}

// Section 4's cursor: kept on a row of the same change, else the change's approval before
// its item of a group before another row, and where it is when none is shown.
func TestRemoteApprovalsCursor(t *testing.T) {
	t.Parallel()
	c := approvalsModel(t, 120, 30)
	rows := c.dashRows() // two requests and an approval, all of one change
	r := readmodel.DashRow{Key: rows[0].Key, ChangeID: dashPubID}
	c.dash.sel[c.dash.sec] = rows[1].ID()
	c.approvalsCursor(r)
	if dashCurID(c) != rows[1].ID() {
		t.Errorf("moved off a row of the same change: %q", dashCurID(c))
	}
	c.approvalsCursor(readmodel.DashRow{Key: rows[0].Key, ChangeID: "chg_none"})
	if dashCurID(c) != rows[1].ID() {
		t.Errorf("moved with no row of the change: %q", dashCurID(c))
	}
	// Another change's row first: from it to the approval, not to the request above it.
	cr := c.repos["api"]
	other := xrow("api", moveOther, "user")
	other.Mark = readmodel.MarkUser
	cr.Rows = append(cr.Rows, other)
	c.repos["api"] = cr
	c.dash.sel[c.dash.sec] = approvalID(t, c, moveOther)
	c.approvalsCursor(r)
	if id := dashCurID(c); !strings.HasPrefix(id, string(readmodel.DashApproval)) || !strings.HasSuffix(id, dashPubID) {
		t.Errorf("the cursor is on %q, want the approval", id)
	}
	// Of a group: its item.
	c = groupDashModel(t, 120, "")
	c.dash.sel[c.dash.sec] = c.dashRows()[0].ID()
	c.approvalsCursor(readmodel.DashRow{Key: "api", ChangeID: dashGrpC})
	if id := dashCurID(c); !strings.HasPrefix(id, string(readmodel.DashGroupItem)) {
		t.Errorf("the cursor is on %q, want the group's item", id)
	}
}

// Another person's pull request GitHub's search lists too: its confirmation opens (its row
// of section 1 is the search's, which has none).
func TestRemoteApprovalOfListedReview(t *testing.T) {
	t.Parallel()
	c := marksModel(t, 120, 24, marksRepos())
	c.opt.Enter = (&enterLog{}).enter
	c.dashTo(readmodel.DashApprovals)
	got, cmd := approve(c, "acme/tasknote#42", "cli")
	if got.state != remoteOpened || cmd == nil || c.enterThen == nil {
		t.Fatalf("%+v, cmd %v, status %q", got, cmd != nil, c.status)
	}
	onSection4(t, c, mark42)
}

// The agent's turn: said on the line below, section 4 stays.
func TestRemoteApprovalAgentTurn(t *testing.T) {
	t.Parallel()
	c, _ := moveModel(t)
	cr := c.repos["api"]
	cr.Rows = append([]readmodel.CrossRow(nil), cr.Rows...)
	cr.Rows[1].Turn = "agent"
	c.repos["api"] = cr
	got, _ := approve(c, moveTarget, "cli")
	if got.state != remoteOpened || c.inner != nil || c.dash.sec != readmodel.DashApprovals || !strings.HasPrefix(c.status, "外から開きました: ") {
		t.Errorf("%+v section %v status %q", got, c.dash.sec, c.status)
	}
}

// Section 4 with something else than a look: kept with the mark, and why; the first of the
// table that holds. The keys' list and the preview's write count for an approval's only.
func TestRemoteApprovalHeldFor(t *testing.T) {
	t.Parallel()
	peek := func(set func(m *Model)) func(*CrossModel, *remoteClock) {
		return func(c *CrossModel, _ *remoteClock) {
			c.peek.m = New(context.Background(), Options{})
			c.peek.cancel = func() {}
			set(c.peek.m)
		}
	}
	for _, tc := range []struct {
		name  string
		set   func(c *CrossModel, k *remoteClock)
		why   string
		plain string // the state without --approval
	}{
		{"?", func(c *CrossModel, _ *remoteClock) { c.help = true }, remoteWhyUnfinished, remoteOpened},
		{"preview writes", peek(func(m *Model) { m.inflight = 1 }), remoteWhyBusy, remoteOpened},
		{"preview sends", peek(func(m *Model) { m.sending = true }), remoteWhyBusy, remoteOpened},
		{"preview syncs", peek(func(m *Model) { m.gh.syncing = map[string]bool{"c": true} }), remoteWhyBusy, remoteOpened},
		{"a key 1.9s ago", func(c *CrossModel, k *remoteClock) { press2(c, "j"); k.add(1900 * time.Millisecond) }, remoteWhyKey, remoteHeld},
		{"gone to 0.9s ago", func(c *CrossModel, k *remoteClock) { c.movedAt = k.Now(); k.add(900 * time.Millisecond) }, remoteWhyMoved, remoteHeld},
		{"a filter typed just now", func(c *CrossModel, _ *remoteClock) { press2(c, "/", "a") }, remoteWhyUnfinished, remoteHeld},
		{"writes, a key just now", func(c *CrossModel, k *remoteClock) {
			press2(c, "j")
			peek(func(m *Model) { m.inflight = 1 })(c, k)
		}, remoteWhyBusy, remoteHeld},
	} {
		c, log, k := remoteModel(t, nil)
		c.dashTo(readmodel.DashApprovals)
		tc.set(c, k)
		if got := give(c, remoteChange, "cli", true, time.Time{}); got.state != remoteHeld || got.why != tc.why || len(log.got()) != 0 {
			t.Errorf("%s: %+v went %v, want held %s", tc.name, got, log.got(), tc.why)
		}
		if c.arrived == nil || !strings.Contains(c.remoteMark(), "↪") {
			t.Errorf("%s: no mark", tc.name)
		}
		c, _, k = remoteModel(t, nil)
		c.dashTo(readmodel.DashApprovals)
		tc.set(c, k)
		if got := give(c, remoteChange, "cli", false, time.Time{}); got.state != tc.plain {
			t.Errorf("%s, no --approval: %+v, want %s", tc.name, got, tc.plain)
		}
	}
	// An agent's: kept always, and no word though a confirmation is open.
	c, _, _ := remoteModel(t, nil)
	c.inner = New(context.Background(), Options{})
	c.inner.pushView(&pubView{})
	if got := give(c, remoteChange, "mcp:claude", true, time.Time{}); got.state != remoteHeld || got.why != "" {
		t.Errorf("an agent's: %+v", got)
	}
}

// A confirmation anywhere on the stack keeps any place; a group's screen an approval's,
// what was chosen in it left as it is, no y/N after it closes: ctrl+o goes.
func TestRemoteApprovalHeldOnGroup(t *testing.T) {
	t.Parallel()
	c, _, k := remoteModel(t, nil)
	m, _, _, _ := groupModel(t, "")
	g := m.top().(*groupView)
	c.inner, c.innerCancel = m, func() {}
	c.gen++
	if got, _ := approve(c, remoteChange, "cli"); got.state != remoteHeld || got.why != remoteWhyApproval {
		t.Fatalf("on a group: %+v", got)
	}
	if c.inner != m || m.top() != view(g) || c.arrived == nil || c.arrived.ask {
		t.Fatalf("the group's screen closed, or a y/N is to come: %+v", c.arrived)
	}
	k.add(3 * time.Second)
	c.Update(keyMsg("esc"))
	if c.remoteAsk != nil || c.arrived == nil {
		t.Fatalf("asked %v kept %v after the group closed", c.remoteAsk != nil, c.arrived != nil)
	}
	c.Update(keyMsg("ctrl+o"))
	if c.arrived != nil || c.start == nil && c.enterThen == nil {
		t.Errorf("ctrl+o did not go")
	}
	// Without --approval the group's screen is left as before.
	c, _, _ = remoteModel(t, nil)
	m, _, _, _ = groupModel(t, "")
	c.inner, c.innerCancel = m, func() {}
	if got, _ := giveTab(c, remoteChange, "", "cli"); got.state != remoteOpened {
		t.Errorf("no --approval on a group: %+v", got)
	}
	// Under another screen the confirmation still counts.
	c, _, _ = remoteModel(t, nil)
	c.inner = New(context.Background(), Options{})
	c.inner.pushView(&pubView{})
	c.inner.pushView(&listView{})
	if got, _ := approve(c, remoteChange, "cli"); got.state != remoteHeld || got.why != remoteWhyApproval {
		t.Errorf("under another screen: %+v", got)
	}
}

// Kept on a confirmation: once it closes, asked; y opens the one given, and esc from there
// comes back to section 4.
func TestRemoteApprovalAskedAfterConfirm(t *testing.T) {
	t.Parallel()
	c, k := moveModel(t)
	c.dash.sel[c.dash.sec] = approvalID(t, c, readChange)
	pressCross(c, "S")
	if c.inner == nil || !onTop[*sendAllView](c.inner) {
		t.Fatalf("S opened nothing:\n%s", crossScreen(c))
	}
	k.add(3 * time.Second)
	if got, _ := approve(c, moveTarget, "cli"); got.state != remoteHeld || got.why != remoteWhyApproval {
		t.Fatalf("%+v", got)
	}
	pressCross(c, "esc")
	if c.remoteAsk == nil || !strings.Contains(crossScreen(c), moveTarget+" の承認の確認画面へ移りますか (y/N)") {
		t.Fatalf("not asked:\n%s", crossScreen(c))
	}
	k.add(time.Second)
	pressCross(c, "y")
	if c.inner == nil || !onTop[*sendAllView](c.inner) || !strings.Contains(crossScreen(c), "外から開きました: "+moveTarget) {
		t.Fatalf("y did not open it:\n%s", crossScreen(c))
	}
	k.add(2 * time.Second)
	pressCross(c, "esc")
	pressCross(c, "esc")
	onSection4(t, c, readChange)
}

// ctrl+o to an agent's: the band names the agent and the place.
func TestRemoteBandNames(t *testing.T) {
	t.Parallel()
	c, k := moveModel(t)
	approve(c, moveTarget, "mcp:claude")
	k.add(3 * time.Second)
	pressCross(c, "ctrl+o")
	if s := crossScreen(c); !strings.Contains(s, "claude から: 外から開きました: "+moveTarget) {
		t.Errorf("band:\n%s", s)
	}
}

// waiting is moveModel given the approval while the dashboard reads: gone to once read.
func waiting(t *testing.T) (*CrossModel, *remoteClock) {
	t.Helper()
	c, k := moveModel(t)
	c.regBusy = 1
	if got, cmd := approve(c, moveTarget, "cli"); got.state != remoteOpened {
		t.Fatalf("%+v", got)
	} else {
		pumpCross(c, cmd)
	}
	if c.start == nil || c.inner != nil {
		t.Fatal("it did not wait for the reading")
	}
	return c, k
}

// read ends the reading waiting waits for.
func read(c *CrossModel) {
	c.regBusy = 0
	_, cmd := c.Update(tea.FocusMsg{})
	pumpCross(c, cmd)
}

// While it waits for the dashboard's reading: nothing pressed, it opens; the next place is
// kept (busy) and the first opens.
func TestRemoteApprovalWaits(t *testing.T) {
	t.Parallel()
	c, k := waiting(t)
	k.add(5 * time.Second)
	read(c)
	if c.inner == nil || !onTop[*sendAllView](c.inner) {
		t.Errorf("not opened after the reading:\n%s", crossScreen(c))
	}

	c, k = waiting(t)
	k.add(3 * time.Second)
	if got, _ := approve(c, "acme/api:"+moveOther, "cli"); got.state != remoteHeld || got.why != remoteWhyBusy {
		t.Errorf("the next: %+v", got)
	}
	if got, _ := giveTab(c, "acme/api:"+moveOther, "", "cli"); got.state != remoteHeld || got.why != remoteWhyBusy {
		t.Errorf("the next, no --approval: %+v", got)
	}
	read(c)
	if c.inner == nil || c.inner.changeID != readChange {
		t.Errorf("the first was not opened")
	}
	if c.arrived == nil || c.arrived.at.Change != moveOther {
		t.Errorf("the next is not kept: %+v", c.arrived)
	}
}

// The change gone into and its confirmation still being read, more than a second after the
// move: at each step the next place is kept (busy) and the first opens; a reading that
// failed ends the wait.
func TestRemoteApprovalReadsInside(t *testing.T) {
	t.Parallel()
	const next = "acme/api:" + moveOther
	for _, fails := range []bool{false, true} {
		c, k := moveModel(t)
		_, cmd := approve(c, moveTarget, "cli")
		overview, prep := 0, 0
		var run func(cmd tea.Cmd, depth int)
		run = func(cmd tea.Cmd, depth int) {
			if cmd == nil || depth > 40 {
				return
			}
			msg := cmd()
			if b, ok := msg.(tea.BatchMsg); ok {
				for _, x := range b {
					run(x, depth+1)
				}
				return
			}
			if m, ok := msg.(innerMsg); ok {
				in, at := readOf(m), c.ticket()
				kind := &overview
				p, isPrep := in.(respPrepMsg)
				if isPrep {
					kind = &prep
				}
				if _, isOv := in.(overviewMsg); (isPrep || isOv) && *kind == 0 {
					*kind++
					k.add(2 * time.Second)
					for _, approval := range []bool{true, false} {
						got, _ := approve(c, next, "cli")
						if !approval {
							got, _ = giveTab(c, next, "", "cli")
						}
						if got.state != remoteHeld || got.why != remoteWhyBusy {
							t.Errorf("%T, approval %v: %+v, want held busy", in, approval, got)
						}
					}
				}
				if isPrep && fails {
					p.Reply = respPrep(p.id, readmodel.RespondPreview{}, errors.New("no answer")).Reply
					msg = late.Of(at, tea.Msg(p))
				}
			}
			_, more := c.Update(msg)
			run(more, depth+1)
		}
		run(cmd, 0)
		if overview != 1 || prep != 1 {
			t.Fatalf("overview read %d, confirmation read %d", overview, prep)
		}
		if c.inner == nil || c.inner.changeID != readChange || onTop[*sendAllView](c.inner) == fails {
			t.Errorf("fails %v: the first is not the one gone to:\n%s", fails, crossScreen(c))
		}
		if c.arrived == nil || c.arrived.at.Change != moveOther {
			t.Errorf("the next is not kept: %+v", c.arrived)
		}
		if c.inner.outsideDue() {
			t.Errorf("fails %v: still on its way", fails)
		}
		if fails {
			k.add(2 * time.Second)
			if got, _ := approve(c, next, "cli"); got.state != remoteOpened {
				t.Errorf("after the reading failed: %+v", got)
			}
		}
	}
}

// A key while it waits: not opened, the mark instead and no y/N; one kept meanwhile stays;
// a key dropped just after counts; ctrl+o then goes.
func TestRemoteApprovalWaitsKey(t *testing.T) {
	t.Parallel()
	for _, after := range []time.Duration{100 * time.Millisecond, 3 * time.Second} {
		c, k := waiting(t)
		k.add(after)
		c.Update(keyMsg("k"))
		read(c)
		if c.inner != nil || c.start != nil || c.arrived == nil || c.arrived.ask || c.arrived.at.Change != readChange || c.remoteAsk != nil {
			t.Fatalf("a key after %v: inner %v start %v kept %+v", after, c.inner != nil, c.start != nil, c.arrived)
		}
		if !strings.Contains(crossScreen(c), "↪ 開く先が届きました (ctrl+o)") {
			t.Errorf("no mark:\n%s", crossScreen(c))
		}
		k.add(3 * time.Second)
		pressCross(c, "ctrl+o")
		if c.inner == nil || !onTop[*sendAllView](c.inner) {
			t.Errorf("ctrl+o did not open it:\n%s", crossScreen(c))
		}
	}
	// One kept meanwhile is newer.
	c, k := waiting(t)
	k.add(3 * time.Second)
	approve(c, "acme/api:"+moveOther, "mcp:claude")
	c.Update(keyMsg("k"))
	read(c)
	if c.inner != nil || c.start != nil || c.arrived == nil || c.arrived.from != "mcp:claude" {
		t.Errorf("kept %+v", c.arrived)
	}
	// ctrl+o while the dashboard reads: that key is the move's own.
	c, k = moveModel(t)
	approve(c, moveTarget, "mcp:claude")
	c.regBusy = 1
	k.add(3 * time.Second)
	pressCross(c, "ctrl+o")
	k.add(time.Second)
	read(c)
	if c.inner == nil || !onTop[*sendAllView](c.inner) {
		t.Errorf("ctrl+o during a reading did not open it")
	}
}

// a on the preview while it waits: the write is not stopped, and nothing opens over it.
func TestRemoteApprovalWaitsWrite(t *testing.T) {
	t.Parallel()
	c, wr, _ := peekDash(t, 120, 40)
	clock := &remoteClock{now: reposNow}
	c.opt.Now = clock.Now
	cr := c.repos["api"]
	cr.Reviews = map[string]readmodel.ReviewMark{theirID: {Mark: readmodel.MarkUser, Listed: true, Waiting: 1, Agent: true}}
	c.repos["api"] = cr
	c.dashTo(readmodel.DashApprovals)
	c.dash.sel[c.dash.sec] = approvalID(t, c, theirID)
	c.dash.tab = tabAgent
	peekPress(c, "k", "j")
	crossScreen(c) // (a accepts what was drawn whole)
	clock.add(3 * time.Second)
	c.regBusy = 1
	if got, _ := approve(c, "acme/api#52", "cli"); got.state != remoteOpened {
		t.Fatalf("%+v", got)
	}
	clock.add(3 * time.Second)
	_, write := c.Update(keyMsg("a"))
	pm := c.peek.m
	if pm == nil || pm.inflight == 0 {
		t.Fatalf("a wrote nothing: %q", c.status)
	}
	c.regBusy = 0
	c.Update(tea.FocusMsg{})
	if c.peek.m != pm || pm.ctx.Err() != nil || c.inner != nil || c.opening != "" || c.start != nil || c.arrived == nil {
		t.Errorf("the write was stopped, or the place opened: kept %v", c.arrived != nil)
	}
	peekPump(c, write, 0)
	if got := wr.got(); got != "accept user:tui th_wait" {
		t.Errorf("wrote %q", got)
	}
}
