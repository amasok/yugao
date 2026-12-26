package tui

import (
	"reflect"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// The view of the TUI opened in a repository (openspec/changes/archive/2026-12-15-cross-repo-first
// design-inrepo.md): the repository's screen 2, with the repository's own screen
// (CrossOptions.Here) made once where the TUI started and run behind it. Its sending and
// its syncs go on while screen 2 shows, its notices show on top of screen 2, and its rows
// go into it rather than into a screen made from the registration's path. Going back
// closes nothing.

var (
	tHereUnregistered = i18n.New(
		"登録していません (a で登録すると、リポジトリの外でも出ます)",
		"not registered (register it with a to see it outside the repository too)")
	tHereRegistered = i18n.New("%s を登録しました", "registered %s")
	tHereReading    = i18n.New("読んでいます", "reading")
	tHereOthersOnly = i18n.New(
		"ほかの人の PR は、開いたリポジトリの分だけを読んでいます",
		"other people's pull requests are read of the repository opened in only")
	tHereNoPath = i18n.New("このリポジトリは登録できません", "this repository cannot be registered")
	tHereWait   = i18n.NewN(
		"ほかの人の PR は %d 秒後に g で読めます",
		"the others' pull requests can be read with g in %d second",
		"the others' pull requests can be read with g in %d seconds")
)

// hereMsg is a message of the screen of the repository started in: always its own, on
// whatever time of the view it comes back.
type hereMsg struct{ msg tea.Msg }

// hereNote is what that screen said last behind screen 2 ("" text: nothing): till a key on
// the view, the screen is gone into, or a merge's card says it (takeCard).
type hereNote struct {
	text  string
	isErr bool
}

// isHere reports whether key is the repository the TUI started in.
func (c *CrossModel) isHere(key string) bool {
	return c.here != nil && key != "" && key == c.opt.Here.Key
}

// wrapHere makes cmd's message one of the screen of the repository started in.
func (c *CrossModel) wrapHere(cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	return func() tea.Msg { return hereMsg{msg: cmd()} }
}

// gotHere handles a message of the screen of the repository started in: a batch or a
// sequence of commands is run with each wrapped; Bubble Tea's own go back to the program.
func (c *CrossModel) gotHere(m hereMsg) tea.Cmd {
	if m.msg == nil || c.here == nil {
		return nil
	}
	if _, ok := m.msg.(navOutMsg); ok {
		if c.inner == c.here {
			return c.backOut()
		}
		return nil
	}
	if b, ok := m.msg.(tea.BatchMsg); ok {
		cmds := make([]tea.Cmd, len(b))
		for i, cmd := range b {
			cmds[i] = c.wrapHere(cmd)
		}
		return tea.Batch(cmds...)
	}
	v := reflect.ValueOf(m.msg)
	if v.Kind() == reflect.Slice && v.Type().Elem() == cmdType { // tea.Sequence
		cmds := make([]tea.Cmd, v.Len())
		for i := range cmds {
			cmds[i] = c.wrapHere(v.Index(i).Interface().(tea.Cmd))
		}
		return tea.Sequence(cmds...)
	}
	if t := reflect.TypeOf(m.msg); t.PkgPath() == teaPkg || (t.Kind() == reflect.Pointer && t.Elem().PkgPath() == teaPkg) {
		if c.inner != c.here {
			return nil // (behind screen 2 it quits nothing and runs nothing on the terminal)
		}
		msg := m.msg
		return func() tea.Msg { return msg }
	}
	return c.forwardHere(m.msg)
}

// forwardHere gives msg to the screen of the repository started in. Behind screen 2, what
// it newly says (a sending's end, new comments) shows on top of screen 2 (design-inrepo.md
// 2 章).
func (c *CrossModel) forwardHere(msg tea.Msg) tea.Cmd {
	in := c.here
	status, banner := in.status, in.banner
	_, cmd := in.Update(msg)
	if c.inner != in {
		switch {
		case in.banner != "" && in.banner != banner:
			c.hereNote = hereNote{text: in.banner}
		case c.cardSays(msg):
		case in.status != "" && in.status != status:
			c.hereNote = hereNote{text: in.status, isErr: in.isErr}
		}
	}
	return c.wrapHere(cmd)
}

// enterHere goes into the screen of the repository started in, for req (design-inrepo.md
// 1 章): it is there already, its store open, so nothing is opened or waited for.
func (c *CrossModel) enterHere(req enterReq) tea.Cmd {
	in := c.here
	c.way = wayIn{}
	in.opt.Crumb = termsafe.Visible(baseName(c.opt.Folder)) + " ›"
	in.opt.Scope = c.scopeOf(c.opt.Here.Key)
	in.opt.BackFromOverview = c.page == pageDash && (req.change != "" || req.pr > 0 || req.plan != nil || req.mine > 0)
	if req.at != nil {
		in.opt.BackFromOverview = req.at.home
	}
	if in.opt.BackFromOverview {
		// A new way in from the dashboard, as another repository's screen is made anew: the
		// place before is the dashboard (H, external-tools design-tui.md 1.2), not the
		// places of a former visit.
		in.nav = navStack{}
	}
	in.width, in.height = c.width, c.height
	in.unlooked, in.headLater = c.given.unlooked, "" // (what a former visit left is dropped)
	c.inner, c.into = in, goneInto{cancel: func() {}, repo: c.opt.Here.Key}
	c.status, c.hereNote, c.after.said = "", hereNote{}, nil
	if c.notesIn {
		// Gone into at once on starting (yugao tui <change> inside it): the notes of [keys]
		// the view's line had (input-keys design.md 3.1).
		in.setStatus(withStartNotes(in.lang, in.status, c.opt.StartNotes))
		c.notesIn = false
	}
	cmds := []tea.Cmd{in.reload()}
	switch {
	case req.at != nil:
		cmds = append(cmds, in.putBack(req.at))
	case req.change != "":
		cmds = append(cmds, c.openAt(in, req.change))
	case req.pr > 0:
		cmds = append(cmds, in.startTheirs(req.pr, req.label, req.expect))
	case req.plan != nil:
		cmds = append(cmds, in.startPlannedOn(req.plan.Head, req.planBase, req.planLower))
	case req.mine > 0:
		cmds = append(cmds, in.startMine(req.startMine()))
	}
	return c.wrapHere(tea.Batch(cmds...))
}

// leaveHere goes back from the screen of the repository started in to the view: the screen
// is left on its list, still running behind screen 2.
func (c *CrossModel) leaveHere() tea.Cmd {
	in := c.here
	for len(in.stack) > 1 {
		in.pop()
	}
	in.opt.BackFromOverview = false
	// What the dashboard asked of the change once read is not done after leaving it.
	in.afterOv, in.afterOvID, in.afterAt = nil, "", nil
	in.late, in.lateScr, in.outside = nil, nil, nil
	in.stay++
	c.inner = nil
	c.into.left()
	c.gen++
	c.resumeBG()
	return c.loadReg()
}

// registerHere registers the repository started in, by its temporary entry: checked again
// as the registration's folder tab checks what it registers (wire's Add).
func (c *CrossModel) registerHere() tea.Cmd {
	if c.reg.Refused != "" {
		c.status, c.isErr = c.reg.Refused, true
		return nil
	}
	key := c.opt.Here.Key
	var repo *app.RegisteredRepo
	for _, r := range c.reg.Repos {
		if r.RepoKey() == key {
			repo = &r
			break
		}
	}
	switch {
	case repo == nil:
		c.setStatus(tHereReading.In(c.lang))
		return nil
	case repo.Path == "":
		c.status, c.isErr = tHereNoPath.In(c.lang), true
		return nil
	}
	add := app.RegisteredRepo{Key: repo.Path, Name: repo.Name, GitHub: repo.GitHub, Path: repo.Path}
	status := tHereRegistered.F(c.lang, c.repoLabel(key, ""))
	cross, at, ctx := c.opt.Cross, c.ticket(), c.ctx
	return c.track(func() tea.Msg {
		err := cross.Register(ctx, me, []app.RegisteredRepo{add})
		return crossWriteMsg{err: err, Reply: late.Of(at, crossWritten{status: status})}
	})
}

// hereLines are the lines on top of screen 2 of the repository started in: what its
// screen behind said last, and that it is not registered.
func (c *CrossModel) hereLines(w int) []string {
	if c.here == nil {
		return nil
	}
	if !c.onDashOf(c.opt.Here.Key) {
		// Away from its dashboard: the others' pull requests are still of this repository
		// alone (design-inrepo.md 3 章), which the rows of the others do not say.
		return []string{stDim.Render(cut(" "+tHereOthersOnly.In(c.lang), w))}
	}
	var out []string
	if c.hereNote.text != "" {
		st := stBanner
		if c.hereNote.isErr {
			st = stErr
		}
		out = append(out, st.Render(cut(" "+oneLine(c.hereNote.text), w)))
	}
	if c.reg.ok && !c.reg.here {
		out = append(out, stDim.Render(cut(" "+tHereUnregistered.In(c.lang), w)))
	}
	return out
}

// hereWait says when the others' pull requests may be read again (design-inrepo.md 3 章).
func hereWait(l i18n.Lang, w *app.WaitError) string {
	s := max(int((w.RetryAfter+time.Second-1)/time.Second), 1)
	return tHereWait.N(l, s, s)
}
