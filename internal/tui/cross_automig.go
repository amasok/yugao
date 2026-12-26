package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The stores of an older yugao migrated when the view opens, without the user asked for
// each (#377, openspec/changes/archive/2026-12-25-store-auto-migrate design.md 3・4 章): once, after the first
// reading of every registered repository, one store after another by
// CrossOptions.AutoMigrate. Like the migration of a row's y it takes no key while it runs,
// but ctrl+c: the store being migrated is finished, the rest are left, and the TUI ends.

// AutoMigrated is how CrossOptions.AutoMigrate ended for one repository.
type AutoMigrated struct {
	// Done: its store was migrated. Current: it was not, and is of this build's version
	// now (another yugao migrated it): not counted as a failure.
	Done, Current bool
	// Why it was left as it was, when neither: Bare (a bare repository's worktree is
	// chosen first), Copied (the version of a copy that is in backups/ already, above 0),
	// or Why, words to show as they are.
	Bare   bool
	Copied int
	Why    string
}

// autoMig is the migration on opening: waiting for the first reading (and for what the
// user types to close), then running.
type autoMig struct {
	// skip: not in this run (the TUI was pointed at something, or the user went into a
	// repository before the first reading ended): only said, once the stores were read.
	skip bool
	// Running: the stores to migrate, the one being migrated, and how the others ended.
	running       bool
	waiting       bool // till the view's work stopped
	todo          []autoItem
	at            int
	moved, failed int
	stop          bool // ctrl+c (or a quit from outside): end once this one is done
	// cutOthers: the first reading of GitHub was stopped for it, and is begun again after.
	cutOthers bool
}

type autoItem struct {
	key  string
	from int
}

// autoMigMsg is one store's migration ended.
type autoMigMsg struct {
	key string
	res AutoMigrated
}

// autoRunning reports whether the migration on opening runs.
func (c *CrossModel) autoRunning() bool { return c.auto != nil && c.auto.running }

// storesRead reports whether every registered repository's store was read, none being
// read now: the first reading, when the migration on opening is still to come.
func (c *CrossModel) storesRead() bool {
	if !c.reg.ok || c.regBusy > 0 || len(c.queue) > 0 || len(c.peeking) > 0 {
		return false
	}
	for _, r := range c.reg.Repos {
		if _, ok := c.repos[r.RepoKey()]; !ok {
			return false
		}
	}
	return true
}

// autoTodo are the registered repositories whose stores are of an older yugao as last
// read, in the registration's order, each with the version read.
func (c *CrossModel) autoTodo() []autoItem {
	var todo []autoItem
	for _, r := range c.reg.Repos {
		k := r.RepoKey()
		if cr, ok := c.repos[k]; ok && cr.Status == readmodel.CrossOlder && !c.isHere(k) {
			todo = append(todo, autoItem{key: k, from: cr.Version})
		}
	}
	return todo
}

// autoDue starts the migration on opening once the first reading ended, on the view with
// nothing open (design.md 3 章 の「いつ」). After every message, before startDue.
func (c *CrossModel) autoDue() tea.Cmd {
	a := c.auto
	if a == nil || a.running {
		return nil
	}
	if c.inner != nil {
		// Gone into a repository before it began: not in this run.
		a.skip = true
		return nil
	}
	if c.start != nil {
		// A place to go to was given from outside meanwhile (answered "opened"): the view
		// goes there, as when the TUI was started pointed at it.
		a.skip = true
	}
	if c.onTheWay() || !c.storesRead() {
		return nil
	}
	todo := c.autoTodo()
	if a.skip || len(todo) == 0 {
		c.auto = nil
		// (a bare repository's is never migrated unasked: not promised for the next time)
		n := 0
		for _, it := range todo {
			if !c.repos[it.key].Bare {
				n++
			}
		}
		if n > 0 {
			c.autoSkipped(tAutoSkipped.N(c.lang, n, n))
		}
		return nil
	}
	if c.unfinished() || c.asks.late != nil || c.lettersTaken() || c.writes > 0 || c.after.underway() {
		return nil // (once what is typed, asked or written is done)
	}
	// The view's work is stopped and waited for, as on the way into a repository.
	a.cutOthers = c.othBusy && c.others == nil
	c.bgCancel()
	c.gen++
	c.queue = nil
	a.running, a.todo, a.waiting = true, todo, !c.idle()
	c.way.migrating = true
	c.autoLine()
	if a.waiting {
		return nil
	}
	return c.autoNext()
}

// autoSkipped says text, that nothing is migrated in this run: on the first screen gone
// into when the view is about to go to what the TUI was pointed at, else on the view.
func (c *CrossModel) autoSkipped(text string) {
	if c.start != nil {
		c.opt.StartNotes = append(c.opt.StartNotes[:len(c.opt.StartNotes):len(c.opt.StartNotes)], text)
		c.notesIn = true
		return
	}
	if c.status != "" {
		text = tPubNoteJoin.F(c.lang, c.status, text)
	}
	c.status = text
}

// autoLine is the line shown while the migration runs.
func (c *CrossModel) autoLine() {
	a := c.auto
	label := c.repoLabel(a.todo[a.at].key, "")
	if a.stop {
		c.way.line = tAutoMigratingStop.F(c.lang, a.at+1, len(a.todo), label)
		return
	}
	c.way.line = tAutoMigrating.F(c.lang, a.at+1, len(a.todo), label)
}

// autoNext migrates the next store.
func (c *CrossModel) autoNext() tea.Cmd {
	a := c.auto
	a.waiting = false
	c.autoLine()
	it, ctx, run := a.todo[a.at], c.ctx, c.opt.AutoMigrate
	return func() tea.Msg { return autoMigMsg{key: it.key, res: run(ctx, it.key, it.from)} }
}

// autoStop asks the migration to end the TUI once the store being migrated is done: at
// once when none is yet (the view's work is still waited for), nothing more being begun.
func (c *CrossModel) autoStop() tea.Cmd {
	a := c.auto
	a.stop = true
	if a.waiting {
		return c.autoQuit()
	}
	c.autoLine()
	return nil
}

// autoQuit ends the TUI for a migration stopped: the stores left stay as they were.
func (c *CrossModel) autoQuit() tea.Cmd {
	c.quitting = true
	if r := c.opt.Remote; r != nil {
		r.end()
	}
	return tea.Quit
}

// autoAlone reports whether the migration on opening is all that goes on: nothing typed,
// asked or chosen is left unfinished, and nothing else runs that would end halfway with
// the TUI (the screen of the repository started in works behind the view). The view's own
// readings and sync are not looked at: the migration stopped them.
func (c *CrossModel) autoAlone() bool {
	if c.writing() || c.approvalDue() || c.writes > 0 || c.after.underway() {
		return false
	}
	if m := c.here; m != nil && (m.running() || m.moveOut) {
		return false
	}
	return c.peek.m == nil || !c.peek.m.running()
}

// gotAutoMig counts one store's migration, and goes on to the next or ends: the view's
// work begins again, once, and the registration is read again.
func (c *CrossModel) gotAutoMig(msg autoMigMsg) tea.Cmd {
	a := c.auto
	if a == nil || !a.running || a.at >= len(a.todo) || a.todo[a.at].key != msg.key {
		return nil
	}
	switch r := msg.res; {
	case r.Done:
		a.moved++
		delete(c.autoWhy, msg.key)
	case r.Current:
		delete(c.autoWhy, msg.key)
	default:
		a.failed++
		if c.autoWhy == nil {
			c.autoWhy = map[string]string{}
		}
		c.autoWhy[msg.key] = c.autoWhyText(r)
	}
	a.at++
	if a.stop {
		return c.autoQuit() // (the rest stay as they were)
	}
	if a.at < len(a.todo) {
		return c.autoNext()
	}
	c.auto, c.way.line, c.way.migrating = nil, "", false
	c.resumeBG()
	var said string
	switch {
	case a.failed > 0 && a.moved > 0:
		said = tAutoMovedSome.F(c.lang, a.moved, a.failed)
	case a.failed > 0:
		said = tAutoMovedNone.N(c.lang, a.failed, a.failed)
	case a.moved > 0:
		said = tAutoMoved.N(c.lang, a.moved, a.moved)
	}
	if said != "" {
		// What the line said on opening (why this screen, the notes on the settings) stays.
		if c.status != "" {
			said = tPubNoteJoin.F(c.lang, c.status, said)
		}
		c.status, c.isErr = said, c.isErr || a.failed > 0
	}
	// The first reading of GitHub was stopped: it is begun again, once, also inside a
	// repository (where nothing else reads it but g). One that has not come back yet is
	// dropped when it does, and read then (othRedo).
	var others tea.Cmd
	if a.cutOthers && c.others == nil {
		if c.othBusy {
			c.othRedo = true
		} else {
			others = c.readOthers(false)
		}
	}
	var sync tea.Cmd
	if c.opt.Auto > 0 {
		sync = c.syncOwn(false) // (the stores migrated can be written now)
	}
	return tea.Batch(c.loadReg(), others, sync)
}

// autoWhyText is the words of a repository's row for a store left as it was.
func (c *CrossModel) autoWhyText(r AutoMigrated) string {
	switch {
	case r.Bare:
		return tAutoWhyBare.In(c.lang)
	case r.Copied > 0:
		return tAutoWhyCopy.F(c.lang, r.Copied)
	}
	return tAutoWhyFailed.F(c.lang, oneLine(termsafe.Visible(r.Why)))
}

// autoWhyOf is why the store of the repository key was not migrated on opening, while its
// row still says it is of an older yugao ("" otherwise).
func (c *CrossModel) autoWhyOf(key string) string {
	why, ok := c.autoWhy[key]
	if !ok {
		return ""
	}
	if cr, read := c.repos[key]; !read || cr.Status != readmodel.CrossOlder {
		return ""
	}
	return why
}
