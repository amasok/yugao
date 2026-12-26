package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// `yugao tui <where>` and `--approvals` (openspec/changes/archive/2026-12-17-external-tools design-tui.md 1
// 章): the dashboard opens as always, and once its first reading is done what was pointed
// at is opened on it as its row's enter would, once.

// StartAt is what `yugao tui` was pointed at (readmodel.ParseTUITarget checked its form),
// or what a running TUI was given to open (remote.go). The zero value is nothing: the
// dashboard as always.
type StartAt struct {
	// Approvals: section 4 is chosen (--approvals). The other fields are then empty, but
	// for ApprovalsLane and, given through the socket, Typed (what the line below says).
	Approvals bool
	// ApprovalsLane narrows section 4 to it when it is opened from outside (`yugao tui
	// open --approvals-lane`, approval-lane design-ui.md 2.1; "" as it is).
	ApprovalsLane review.Lane
	// Scope is the registration's owner/name ("": the repository the TUI started in).
	Scope string
	// Change is the change named (its id or its branch), or "" for a pull request.
	Change string
	// Number is the pull request's number (0 for a change).
	Number int
	// Typed is what was typed, as it was: shown (made safe and cut) when it is not found.
	Typed string
	// Approval: the change's confirmation screen is opened (`yugao tui open --approval`,
	// tui-open design-tui.md 5 章).
	Approval bool
	// remote: given through the socket (remote.go): what is said on the line below begins
	// with tRemoteOpened (tRemoteOpenedBy with by).
	remote bool
	// by is the agent's name of a place an agent gave (from mcp:<name>), safe and cut to
	// 16 characters ("" given by another).
	by string
	// agentTab: the change is opened on its agent tab (`yugao tui open --tab agent`,
	// agent-watch design-status.md 12.3).
	agentTab bool
}

// StartAtOf is the place t points at, as `yugao tui` opens it.
func StartAtOf(t readmodel.TUITarget) StartAt {
	return StartAt{Approvals: t.Approvals, Scope: t.Scope, Change: t.Change, Number: t.Number, Typed: t.Typed}
}

// pointed reports whether s points at a change or a pull request.
func (s StartAt) pointed() bool { return s.Change != "" || s.Number > 0 }

var (
	tStartNoChange = i18n.New("%s という変更がありません (%s)", "there is no change %s (%s)")
	tStartNotReg   = i18n.New("%s は登録していません (R でリポジトリの管理)", "%s is not registered (R: the repositories)")
	tStartNoPR     = i18n.New("%s が見つかりません (登録したリポジトリの、開いた PR と yugao にある変更だけを開けます)",
		"%s was not found (only the open pull requests of the registered repositories and yugao's changes open)")
	tStartGHWait = i18n.New("GitHub の読みの上限です。読めたら行から開いてください",
		"GitHub's reading limit was reached: open it from its row once it is read")
	tStartGHErr = i18n.New("GitHub を読めませんでした。読めたら行から開いてください",
		"GitHub could not be read: open it from its row once it is read")
	tStartRepoState = i18n.New("%s を開けません: %s", "%s cannot be opened: %s")
	tStartNotRead   = i18n.New("%s はダッシュボードの読んだ変更にありません (%s。R のリポジトリの管理の一覧から開いてください)",
		"%s is not among the changes the dashboard read (%s): open it from the list of R, the repositories")
)

// startTyped is what was typed, safe and on one line, cut to 80 characters.
func startTyped(s string) string { return readmodel.StartTyped(s) }

// startDue opens what the TUI was pointed at once the dashboard's first reading is done
// (settled; a pull request not in a store waits for GitHub's list too). It is dropped when
// the dashboard is left before.
func (c *CrossModel) startDue() tea.Cmd {
	s := c.start
	if s == nil {
		return nil
	}
	if c.approvalDue() && c.used.key.After(c.given.movedAt) {
		// A key since the view set out for an approval's screen: the user is doing something
		// (a write of the preview's, maybe), so it is only kept (open-approval-move design.md
		// 3.1). One kept meanwhile is newer, and stays.
		c.start = nil
		if now := c.opt.Now(); c.given.held(now) == nil {
			from := "cli"
			if s.by != "" {
				from = "mcp:" + s.by
			}
			c.given.kept = &remoteArrived{at: *s, from: from, when: now}
		}
		return nil
	}
	if c.inner != nil || c.way.on() || c.page != pageDash || c.dash == nil {
		// Left for another screen meanwhile: the user chose.
		c.start = nil
		if c.inner == nil {
			c.notesIn = false // (the view's line was seen)
		}
		return nil
	}
	if !c.settled() || c.lettersTaken() {
		return nil // (what is being typed or asked is done first: late_ask.go)
	}
	c.asks.lateNow = true
	cmd, done := c.resolveStart(*s)
	if done {
		c.start = nil
		if c.notesIn && c.inner == nil && !c.way.on() && c.isErr {
			// Not gone into (why is on the line below): the notes of [keys] after it, on
			// this line, not on a screen gone into later.
			c.status, c.notesIn = withStartNotes(c.lang, c.status, c.opt.StartNotes), false
		}
	}
	return cmd
}

// startKey is the registration's key of the repository s points at ("" when it is not
// registered).
func (c *CrossModel) startKey(s StartAt) string {
	if s.Scope == "" {
		switch {
		case c.opt.Here != nil:
			return c.opt.Here.Key
		case c.opt.StartRepo != "":
			return c.opt.StartRepo
		}
		return ""
	}
	for _, r := range c.reg.Repos {
		if r.GitHub != "" && strings.EqualFold(r.GitHub, s.Scope) {
			return r.RepoKey()
		}
	}
	if c.opt.Here != nil {
		// The repository started in, read by its temporary entry while it is not registered.
		if cr, ok := c.repos[c.opt.Here.Key]; ok && cr.GitHub != "" && strings.EqualFold(cr.GitHub, s.Scope) {
			return c.opt.Here.Key
		}
	}
	return ""
}

// resolveStart opens what s points at on the dashboard (design-tui.md 1.2), or says on the
// line below why it cannot (1.3). done is false while a pull request not in a store waits
// for GitHub's list to be read.
func (c *CrossModel) resolveStart(s StartAt) (cmd tea.Cmd, done bool) {
	if !s.pointed() {
		return nil, true
	}
	typed := startTyped(s.Typed)
	key := c.startKey(s)
	if key == "" {
		what := s.Scope
		if what == "" {
			what = s.Typed
		}
		c.startErr(s, tStartNotReg.F(c.lang, startTyped(what)))
		return nil, true
	}
	all := c.dashAll()
	var cands []readmodel.DashRow
	for _, sec := range readmodel.DashSections {
		for _, r := range all[sec] {
			if r.Key == key && startMatches(r, s) {
				cands = append(cands, r)
			}
		}
	}
	// A change of the store first (one opened, then the newest), then GitHub's list.
	slices.SortStableFunc(cands, func(a, b readmodel.DashRow) int {
		if a.Imported() != b.Imported() {
			if a.Imported() {
				return -1
			}
			return 1
		}
		if a.Closed != b.Closed {
			if !a.Closed {
				return -1
			}
			return 1
		}
		return b.Updated.Compare(a.Updated)
	})
	if len(cands) > 0 && (cands[0].Imported() || c.othersRead()) {
		return c.startOpen(cands[0], s), true
	}
	cr, read := c.repos[key]
	stateBad := read && !c.isHere(key) && cr.Status != readmodel.CrossOK
	if s.Number == 0 {
		if stateBad {
			c.startErr(s, tStartRepoState.F(c.lang, oneLine(c.repoLabel(key, "")), cr.Reason.String()))
			return nil, true
		}
		if read && (cr.More > 0 || len(cr.Closed) >= review.MaxCrossClosed) {
			// The dashboard read part of the store only: it may be beyond what was read.
			c.startErr(s, tStartNotRead.F(c.lang, startTyped(s.Change), oneLine(c.repoLabel(key, ""))))
			return nil, true
		}
		c.startErr(s, tStartNoChange.F(c.lang, startTyped(s.Change), oneLine(c.repoLabel(key, ""))))
		return nil, true
	}
	switch {
	case !c.othersRead() && !c.othWait && c.othErr == "":
		return nil, false // GitHub's list not read yet: waited for
	case len(cands) > 0:
		return c.startOpen(cands[0], s), true
	case stateBad:
		c.startErr(s, tStartRepoState.F(c.lang, oneLine(c.repoLabel(key, "")), cr.Reason.String()))
	case c.others == nil && c.othWait:
		c.startErr(s, tStartGHWait.In(c.lang))
	case c.others == nil:
		c.startErr(s, tStartGHErr.In(c.lang))
	default:
		c.startErr(s, tStartNoPR.F(c.lang, typed))
	}
	return nil, true
}

// othersRead reports whether GitHub's list was read.
func (c *CrossModel) othersRead() bool { return c.others != nil }

// startMatches reports whether the dashboard's row r is what s points at: a change by its
// id or its branch, a pull request by its number.
func startMatches(r readmodel.DashRow, s StartAt) bool {
	if r.Section == readmodel.DashApprovals {
		return false // the change's row of section 1 is the one opened
	}
	switch r.Kind {
	case readmodel.DashOther, readmodel.DashTheirs, readmodel.DashChange, readmodel.DashMinePR:
	default:
		return false
	}
	if s.Number > 0 {
		return r.Number == s.Number
	}
	return r.Imported() && (r.ChangeID == s.Change || r.Head.String() == s.Change)
}

// startOpen opens row r as its enter would, the dashboard's place left on it first: its
// section, the cursor on it (the section's first row when a filter hides it), so that
// coming back (esc, H) is there. With s.Approval, the change's confirmation screen is
// opened as the dashboard's S does (dashSend; tui-open design-tui.md 5 章の 4), and
// section 4, when on show, is what is come back to (open-approval-move design.md 3.3).
func (c *CrossModel) startOpen(r readmodel.DashRow, s StartAt) tea.Cmd {
	d := c.dash
	c.want = openWant{} // (of a key before, whose change was not opened after all)
	if s.Approval && d.sec == readmodel.DashApprovals {
		d.live = false
		c.approvalsCursor(r)
	} else {
		if d.sec != r.Section {
			c.dashTo(r.Section)
		}
		d.live = false
		d.sel[d.sec] = r.ID()
	}
	if !s.Approval {
		if s.agentTab {
			return c.dashEnterOn(r, tabAgent)
		}
		return c.dashEnter(r)
	}
	band := ""
	if s.remote {
		band = c.remoteBand(s)
	}
	r.Section = readmodel.DashApprovals // (refused, it says why)
	cmd := c.dashSendFrom(r, band)
	if cmd == nil && c.way.wait == nil && s.remote && c.status != "" { // (waiting, it is of before)
		c.status = c.remotePrefix(s, c.status)
	}
	return cmd
}

// ownRow is r, or, of a row of GitHub's search (which has no confirmation) whose pull
// request is in the store, its change's own row.
func (c *CrossModel) ownRow(r readmodel.DashRow) readmodel.DashRow {
	if r.Kind != readmodel.DashOther || !r.Imported() {
		return r
	}
	for _, t := range c.repos[r.Key].TheirsOpen {
		if t.ChangeID == r.ChangeID {
			r.Kind, r.Theirs = readmodel.DashTheirs, &t
			break
		}
	}
	return r
}

// approvalsCursor puts section 4's cursor on a row of r's change: where it is when it is on
// one, else the change's approval, or another row of it, the first shown. With none shown it
// stays.
func (c *CrossModel) approvalsCursor(r readmodel.DashRow) {
	d := c.dash
	rows := c.dashRows()
	of := func(x readmodel.DashRow) bool { return x.Imported() && x.Key == r.Key && x.ChangeID == r.ChangeID }
	rank := func(x readmodel.DashRow) int {
		if approvalRow(x) {
			return 0
		}
		return 1
	}
	if len(rows) == 0 || of(rows[d.cursor(rows)]) {
		return
	}
	best := -1
	for i, x := range rows {
		if of(x) && (best < 0 || rank(x) < rank(rows[best])) {
			best = i
		}
	}
	if best >= 0 {
		d.sel[d.sec] = rows[best].ID()
	}
}

// startErr shows text, made safe, as an error on the line below: after "外から開きました: "
// when s was given through the socket (tui-open design-tui.md 5 章の 3).
func (c *CrossModel) startErr(s StartAt, text string) {
	if s.remote {
		text = c.remotePrefix(s, text)
	}
	c.status, c.isErr = text, true
}
