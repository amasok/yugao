package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

// The dashboard after a merge (#258, openspec/changes/archive/2026-12-23-pr-followup design-merge.md 5 章):
// the merge just made with its cleanup's progress on top of 2 自分の PR (mergeCard), the
// changes merged in the last day in grey, and what a cleanup left (DashLeft), which X tries
// to remove again.

var (
	tCardMerged  = i18n.New("✓ %s #%d を merge しました (%s)", "✓ merged %s #%d (%s)")
	tCardHow     = i18n.New("%s → %s", "%s → %s")
	tCardClosed  = i18n.New("変更を閉じました", "the change is closed")
	tCardGone    = i18n.New("消した worktree: %s", "worktree removed: %s")
	tCardRunning = i18n.New("片付けています…", "cleaning up…")

	// Of a stack's layers (openspec/changes/archive/2026-12-25-stacked-prs design-tui.md 2.2).
	tCardMergedN = i18n.New("✓ %s %s を merge しました (%s)", "✓ merged %s %s (%s)")
	tCardClosedN = i18n.New("変更を %d つ閉じました", "%d changes are closed")
	tCardLeft    = i18n.New("残り %d 枚: %s", "%d left: %s")
	tCardMovedOn = i18n.New("GitHub が %s の上に積み直しました", "GitHub stacked it again on %s")
	tCardUpper   = i18n.New("いちばん上のブランチは、#%d の base でなくなってから消します (手元は b のあと。10 分を過ぎたら X で)", "the topmost branch goes once it is no longer the base of #%d (the one here after b; past 10 minutes, by X)")

	tMergedAgo = i18n.New("✓ merge 済み (%s)", "✓ merged (%s)")
	tLeftRowOf = i18n.New("⚠ %s", "⚠ %s")
	tLeftHead  = i18n.New("片付けで残したもの", "left by the cleanup")
	tLeftX     = i18n.New("確かめてから X で消せます。場所は X を押すと出ます (y を押すまで消しません)",
		"look at it, then X removes it: X shows where it is, and nothing is removed before y")
	tLeftGHKeys  = i18n.New("enter で開いて、r で送り直すか x で捨てます", "enter opens it: r sends it again, x drops it")
	tLeftNoUndo  = i18n.New("片付けに失敗しても merge は戻しません", "the merge is not undone when the cleanup fails")
	tMergedStays = i18n.New("merge 済みの行は 24 時間だけ残ります", "a merged row stays for 24 hours")

	tDashKeyLeft  = i18n.New("X 残った worktree を消す", "X remove what is left")
	tDashKeyLeftB = i18n.New("X 残ったブランチを消す", "X remove the branch left")
	tLeftNotHere  = i18n.New("X は、片付けで残したものがある ⚠ の行の上で使います", "X is for a ⚠ row, of what a cleanup left")
	tLeftLooking  = i18n.New("残したものを確かめています…", "looking at what is left…")
	tLeftBusy     = i18n.New("いま片付けています", "it is being cleaned up now")
	tLeftNoOpen   = i18n.New("このリポジトリを開けないので、片付けられません", "this repository cannot be opened, so it cannot be cleaned up")
	tLeftAsk      = i18n.New("%s を消しますか", "remove %s?")
	tLeftYN       = i18n.New(" (y/N)", " (y/N)")
	tLeftTree     = i18n.New("worktree %s", "worktree %s")
	tLeftFixTree  = i18n.New("@f の worktree %s", "@f's worktree %s")
	tLeftBranch   = i18n.New("ブランチ %s", "branch %s")
	tLeftAnd      = i18n.New(" と", " and ")
	tLeftRemoving = i18n.New("片付けています…", "cleaning up…")
	tLeftAnother  = i18n.New("ほかの yugao が片付けています。少し待ってください", "another yugao is cleaning it up: wait a little")
	tDashHelpLeft = i18n.New("             2 の灰色の行は merge 済み (24 時間だけ)、⚠ の行は片付けで残したもの",
		"             in 2, a grey row is merged (for 24 hours), a ⚠ row is what a cleanup left")
	tDashHelpLeftX = i18n.New("             ⚠ の行  X 確かめ直して消す (y/N)  enter 閉じた変更を開く",
		"             a ⚠ row  X check again and remove it (y/N)  enter open the closed change")
	errLeftNoOpen = i18n.Errorf(tLeftNoOpen)
)

// cardFor is how long the merge's card stays with no key pressed.
const cardFor = time.Minute

// mergeCard is a merge this TUI approved and sent, till it is shown and read.
type mergeCard struct {
	from  string                // the change whose screen it was approved on
	made  []readmodel.MergeMade // one, or a stack's layers from the bottom
	left  []layerLeft           // the stack's that stay open
	repo  string                // the repository's name to show
	steps []cardStep            // those chosen, in the order they are done
	where string                // where the TUI went, after leaving the worktree removed
	also  []string              // what else the send said went wrong
	at    time.Time             // shown since, or last changed
}

// afterMerge is what the view knows of the merges sent here and of their cleanups. It is
// never copied nor cleared as a whole (run): each part ends on its own.
type afterMerge struct {
	// card is the merge just made: from takeCard (or goOn) till a key is pressed.
	card *mergeCard
	// said is said on top of the dashboard: after a work tree was left (gotMoved), or merges
	// went on after their repository's screen was left (gotFollowLeft), till a repository is
	// gone into.
	said []movedLine
	// moving: the TUI leaves the work tree a cleanup removes, and the program ends for it
	// (moveDue; never put down).
	moving bool
	// why is how the steps of the cleanups run here went, by change and step: till the TUI
	// ends.
	why map[string]readmodel.CleanupDone
	// X on a row of what is left: seq is which one is waited for (a key ends it), busy while
	// what is left is removed, with run held (Close waits for it, so that a worktree goes
	// whole and is recorded).
	seq  int
	busy bool
	run  sync.Mutex
}

// keyed follows a key on the view: the card is read, and what X was reading is not asked
// about.
func (a *afterMerge) keyed() {
	a.card = nil
	a.seq++
}

// underway reports whether what is left is being removed, or a work tree is being left.
func (a *afterMerge) underway() bool { return a.busy || a.moving }

// noteLeft keeps how the steps of ch went.
func (a *afterMerge) noteLeft(ch readmodel.CleanupChange) {
	if a.why == nil {
		a.why = map[string]readmodel.CleanupDone{}
	}
	for _, s := range ch.Steps {
		a.why[string(ch.ChangeID)+"\x00"+string(s.Step)] = s
	}
}

// cardStep is a step of the cleanup of change (a layer's, of a stack).
type cardStep struct {
	change string
	readmodel.CleanupDone
}

// layerLeft is a layer of a stack that stays when those under it are merged; change is ""
// when it is none here.
type layerLeft struct {
	change string
	number int
}

// mergeSent is a merge approved here, waiting to be sent.
type mergeSent struct {
	change string   // whose screen it was approved on
	goes   []string // the changes merged
	left   []layerLeft
	steps  []cardStep // to be done
}

// sentOf is what of the screen to merge its card needs.
func sentOf(pv readmodel.MergePreview) *mergeSent {
	out := &mergeSent{change: pv.ChangeID, goes: []string{pv.ChangeID}}
	if s := pv.Stack; s != nil {
		out.goes = nil
		for i, x := range s.Layers {
			if i < s.Merging {
				out.goes = append(out.goes, x.ChangeID)
			} else {
				out.left = append(out.left, layerLeft{x.ChangeID, x.Number})
			}
		}
	}
	for _, s := range review.CleanupSteps {
		if pv.Cleanup == nil || len(out.goes) == 0 {
			break
		}
		for i, it := range pv.Cleanup.Items {
			if it.Step != s || !pv.Cleanup.Chosen(i) {
				continue
			}
			of := out.goes[len(out.goes)-1] // (the base's is the topmost's)
			if it.Layer > 0 && it.Layer <= len(out.goes) {
				of = out.goes[it.Layer-1]
			}
			out.steps = append(out.steps, cardStep{of, readmodel.CleanupDone{Step: s, State: review.CleanupPending}})
		}
	}
	return out
}

// cardOf makes the card of the merge approved here when res made it, and gives what of its
// stack stays.
func (m *Model) cardOf(res readmodel.SendResult) []layerLeft {
	if m.merged == nil {
		return nil
	}
	k := &mergeCard{from: m.merged.change, left: m.merged.left, steps: m.merged.steps}
	for _, x := range res.Made {
		if slices.Contains(m.merged.goes, x.ChangeID) {
			k.made = append(k.made, x)
		}
	}
	if len(k.made) == 0 {
		return nil
	}
	if len(k.made) < len(m.merged.goes) {
		k.steps = nil // only a part went in: nothing is cleaned up
	}
	m.card, m.merged = k, nil
	return k.left
}

// of reports whether change is one the card's merge merged.
func (k *mergeCard) of(change string) bool {
	return k != nil && slices.ContainsFunc(k.made, func(x readmodel.MergeMade) bool { return x.ChangeID == change })
}

// numberOf is the number of the pull request of change, one merged.
func (k *mergeCard) numberOf(change string) int {
	for _, x := range k.made {
		if x.ChangeID == change {
			return x.Number
		}
	}
	return 0
}

// note writes how the steps of ch went on the card; false: it is not its change.
func (k *mergeCard) note(ch readmodel.CleanupChange, now time.Time) bool {
	if !k.of(string(ch.ChangeID)) {
		return false
	}
	for _, s := range ch.Steps {
		for i := range k.steps {
			if k.steps[i].Step == s.Step && k.steps[i].change == string(ch.ChangeID) {
				k.steps[i].CleanupDone, k.at = s, now
			}
		}
	}
	return true
}

// progress are the card's steps, those of one kind of a stack's layers as one: as the one
// that went worst did, or as one still to be done.
func (k *mergeCard) progress() []readmodel.CleanupDone {
	rank := func(s review.CleanupState) int {
		switch s {
		case review.CleanupDone:
			return 0
		case review.CleanupKept:
			return 2
		case review.CleanupFailed:
			return 3
		}
		return 1
	}
	var out []readmodel.CleanupDone
	for _, s := range k.steps {
		if n := len(out); n > 0 && out[n-1].Step == s.Step {
			if rank(s.State) > rank(out[n-1].State) {
				out[n-1] = s.CleanupDone
			}
			continue
		}
		out = append(out, s.CleanupDone)
	}
	return out
}

// cardDue takes what the screens' cleanups did, and shows the card of the merge just sent
// on the dashboard's 2 自分の PR: from the screen of the repository started in at once (its
// cleanup goes on behind), from another's once its work is done. While something is typed
// or asked, or another change is looked at, it waits (leave takes it then).
func (c *CrossModel) cardDue() tea.Cmd {
	if c.after.moving {
		return nil
	}
	for _, m := range []*Model{c.here, c.inner} {
		if m != nil {
			c.noteCleaned(m)
		}
	}
	c.cardStored()
	in := c.inner
	switch {
	case in == nil:
		// (On the other page it waits for the dashboard, which it is drawn on.)
		if c.here != nil && c.page == pageDash {
			c.takeCard(c.here)
		}
	case in.card == nil, in.changeID != in.card.from, c.asking(), in.asking(), in != c.here && in.typing():
	default:
		return c.leave()
	}
	return nil
}

// takeCard shows the card m has, on the view; false: it has none.
func (c *CrossModel) takeCard(m *Model) bool {
	k := m.card
	if k == nil {
		return false
	}
	c.noteCleaned(m)
	m.card = nil
	key := c.cardRepo(k)
	if key == "" && m == c.here {
		key = c.opt.Here.Key // (not read yet)
	}
	k.repo = oneLine(c.repoLabel(key, m.repoShort()))
	k.at = c.opt.Now()
	c.after.card = k
	if m == c.here {
		c.hereNote = hereNote{} // (the card says it)
	}
	return true
}

// cardStored takes from the stores how the card's steps went that another process did.
func (c *CrossModel) cardStored() {
	k := c.after.card
	if k == nil {
		return
	}
	for _, cr := range c.repos {
		for i := range cr.Merged {
			if k.of(cr.Merged[i].ChangeID) {
				k.stored(c.lang, &cr.Merged[i], c.opt.Now())
			}
		}
	}
}

// stored takes row, of a change the card is of.
func (k *mergeCard) stored(l i18n.Lang, row *readmodel.MergedRow, now time.Time) {
	for _, r := range row.Steps {
		for i := range k.steps {
			s := &k.steps[i]
			if s.Step != r.Step || s.change != row.ChangeID || s.State != review.CleanupPending {
				continue
			}
			switch r.State {
			case review.CleanupDone, review.CleanupKept, review.CleanupFailed:
				s.State, s.Reason, k.at = r.State, r.Reason, now
				if s.Step == review.CleanupBase {
					s.Shown = k.made[0].Base
				}
				if r.State == review.CleanupKept {
					s.Why = readmodel.CleanupWhy(l, r.Reason, review.WorktreeCheck{})
				}
			}
		}
	}
}

// movedOn reports whether GitHub was read to have put the lowest layer left of the card's
// stack on the base merged into.
func (c *CrossModel) movedOn(k *mergeCard) bool {
	if len(k.left) == 0 || k.left[0].change == "" {
		return false
	}
	for _, cr := range c.repos {
		for _, r := range cr.Rows {
			if r.ChangeID == k.left[0].change {
				return r.Base == k.made[0].Base || r.BaseMoved != nil && r.BaseMoved.To == k.made[0].Base
			}
		}
	}
	return false
}

// cardSays reports whether the card says all of msg, a message of a screen's cleanup.
func (c *CrossModel) cardSays(msg tea.Msg) bool {
	d, ok := msg.(cleanedMsg)
	if !ok || c.after.card == nil || d.err != nil || c.page != pageDash {
		return false
	}
	for _, ch := range d.res.Changes {
		if !c.after.card.of(string(ch.ChangeID)) {
			return false
		}
	}
	return true
}

// noteCleaned takes what m's cleanup did since: for the card, and the reasons of what is
// left, which the store has no names of files in.
func (c *CrossModel) noteCleaned(m *Model) {
	for _, ch := range m.cleaned {
		if !m.card.note(ch, c.opt.Now()) {
			c.after.card.note(ch, c.opt.Now())
		}
		c.after.noteLeft(ch)
	}
	m.cleaned = nil
}

// repoShort is the name of the screen's repository ("" when not known).
func (m *Model) repoShort() string {
	if m.ov == nil {
		return ""
	}
	_, name, _ := strings.Cut(m.ov.Repo.String(), "/")
	return name
}

// cardRepo is the registration's key of the repository of card k ("" not found).
func (c *CrossModel) cardRepo(k *mergeCard) string {
	for key, cr := range c.repos {
		for _, r := range cr.Rows {
			if k.of(r.ChangeID) {
				return key
			}
		}
		for _, r := range cr.Merged {
			if k.of(r.ChangeID) {
				return key
			}
		}
	}
	return ""
}

// toDashMine shows the dashboard's 2 自分の PR.
func (c *CrossModel) toDashMine() {
	if c.page != pageDash {
		c.toPage(pageDash)
	}
	c.dashTo(readmodel.DashMine)
}

// cardLines are the card, w cells wide, in at most room lines: in a green frame when there
// is room for it; none a minute after it was last changed.
func (c *CrossModel) cardLines(w, room int) []string {
	k := c.after.card
	if k == nil || room < 1 || c.opt.Now().Sub(k.at) >= cardFor {
		return nil
	}
	l := c.lang
	top := k.made[len(k.made)-1] // (its commit is the last on the base)
	how := oneLine(top.Base)
	if top.Commit != "" {
		how += " " + shortOID(top.Commit)
	}
	if top.Method != "" {
		how = tCardHow.F(l, top.Method, how)
	}
	did, closed := tCardMerged.F(l, k.repo, top.Number, how), tCardClosed.In(l)
	if n := len(k.made); n > 1 {
		did, closed = tCardMergedN.F(l, k.repo, numbersOf(l, k.made), how), tCardClosedN.F(l, n)
	}
	lines := []string{stAdd.Bold(true).Render(did) + stDim.Render(tSep.In(l)+closed)}
	for _, s := range k.also {
		lines = append(lines, "  "+stErr.Render(oneLine(s)))
	}
	lines = append(lines, "  "+readmodel.CleanupProgress(l, k.progress(), oneLine(top.Base), func(s review.CleanupState, t string) string {
		switch s {
		case review.CleanupDone:
			return strings.ReplaceAll(t, "✓", stAdd.Render("✓"))
		case review.CleanupKept, review.CleanupFailed:
			return stWarn.Render(t)
		}
		return stDim.Render(t)
	}))
	if len(k.left) > 0 {
		s := leftLine(l, k.left)
		if c.movedOn(k) {
			s += tSep.In(l) + tCardMovedOn.F(l, oneLine(top.Base))
		}
		lines = append(lines, "  "+s)
	}
	if s := c.cardEnd(k); s != "" {
		lines = append(lines, "  "+s)
	}
	if room >= len(lines)+2 && w >= panelMin {
		for i := range lines {
			lines[i] = " " + lines[i]
		}
		return frameLines(gl().Round, stAdd, stAdd, "", lines, w, len(lines)+2, false)
	}
	lines = lines[:min(len(lines), room)]
	for i := range lines {
		lines[i] = cut(" "+lines[i], w)
	}
	return lines
}

// cardEnd is the card's last line: what was left and why, or the worktree removed and
// where the TUI is now.
func (c *CrossModel) cardEnd(k *mergeCard) string {
	l := c.lang
	var bad, end, gone []string
	tree := map[string]review.CleanupReason{} // by change
	waits, upper := false, false
	topmost := k.made[len(k.made)-1].ChangeID
	for _, s := range k.steps {
		if s.Step == review.CleanupWorktree && s.State != review.CleanupDone {
			tree[s.change] = s.Reason
		}
		if s.Step == review.CleanupWorktree && s.State == review.CleanupDone && s.Shown != "" {
			gone = append(gone, oneLine(s.Shown))
		}
		if s.State == review.CleanupPending || s.State == review.CleanupRunning {
			// The branch the layer left is on goes only once that is on the base.
			if len(k.left) > 0 && s.change == topmost && (s.Step == review.CleanupBranch || s.Step == review.CleanupGHBranch) {
				upper = true
			} else {
				waits = true
			}
		}
		if t := s.Trouble(l); t != "" && (s.Step != review.CleanupBranch || tree[s.change] == "" || s.Reason != tree[s.change]) {
			if t = oneLine(t); len(k.made) > 1 {
				t = tMergeLeftSays.F(l, "#"+itoa(k.numberOf(s.change)), t)
			}
			bad = append(bad, t) // (a branch kept with its worktree goes without saying)
		}
	}
	if upper && !waits {
		end = append(end, tCardUpper.F(l, k.left[0].number))
	}
	if len(gone) > 1 {
		for i := range gone {
			gone[i] = folderOf(gone[i])
		}
	}
	if len(gone) > 0 {
		end = append(end, tCardGone.F(l, strings.Join(gone, tSep.In(l))))
	}
	switch {
	case len(bad) > 0:
		return stWarn.Render(strings.Join(bad, tSep.In(l)))
	case waits:
		end = append(end, tCardRunning.In(l))
	}
	if k.where != "" {
		end = append(end, k.where)
	}
	return stDim.Render(strings.Join(end, tSep.In(l)))
}

// mergedRow reports whether r is a change merged shown for a day (not with is:closed only).
func (c *CrossModel) mergedRow(r readmodel.DashRow) bool {
	return r.Kind == readmodel.DashChange && r.Merged.Recent(c.opt.Now())
}

// dashShows reports whether r is of the rows condition f begins from: the closed ones with
// is:closed, the others and those merged lately without, and what is left.
func (c *CrossModel) dashShows(f dashFilter, r readmodel.DashRow) bool {
	if r.Kind == readmodel.DashLeft {
		return !f.has("closed") && (r.Merged.GHBranch != "" || len(r.Merged.Left(c.opt.Now())) > 0)
	}
	return r.Closed == f.has("closed") || !f.has("closed") && c.mergedRow(r)
}

// dashCount is how many of rows are counted: neither what is left nor, without is:closed,
// the changes merged (they ask for nothing).
func dashCount(rows []readmodel.DashRow, f dashFilter) int {
	n := 0
	for _, r := range rows {
		if dashCounted(f, r) {
			n++
		}
	}
	return n
}

func dashCounted(f dashFilter, r readmodel.DashRow) bool {
	// (nor a faint row of a stack: its layer is counted in its own section)
	return r.Kind != readmodel.DashResult && r.Kind != readmodel.DashLeft && r.Kind != readmodel.DashStackRef &&
		r.Closed == f.has("closed")
}

// leftKeys are the items of the keys' line on a row of what is left; without the preview X
// goes first, not to be dropped on a narrow screen.
func (c *CrossModel) leftKeys(r readmodel.DashRow, filter i18n.Text) []i18n.Text {
	items := []i18n.Text{tKeyOpenLarge, tDashKeyPreview, filter}
	left, x := r.Merged.Left(c.opt.Now()), tDashKeyLeft
	if len(left) == 1 && left[0].Step == review.CleanupBranch {
		x = tDashKeyLeftB
	}
	if c.dashPreviewOn() {
		items[1] = tDashKeyHide
		if len(left) > 0 {
			items = append(items, x)
		}
		return items
	}
	if len(left) > 0 {
		items = []i18n.Text{tKeyOpenLarge, x, tDashKeyPreview, filter}
	}
	if max(c.width, 20) < 60 {
		items = slices.DeleteFunc(items, func(t i18n.Text) bool { return t == tDashKeyPreview })
	}
	return items
}

// mergedLine is a merged row, grey, its state in place of the columns from the update on;
// tall: on 2 lines, the state on the right.
func (k dashCols) mergedLine(c *CrossModel, r readmodel.DashRow, now time.Time, w int, tall bool) []string {
	word := c.mergedWord(r, now)
	if tall {
		ls := k.tallLines(c, r, now, w)
		tw := max(w-cellWidth(word)-2, 8)
		head := "  " + c.stackMark(r).first + fit("#"+itoa(r.Number), max(k.num+1, cellWidth(itoa(r.Number))+1)) + " "
		return []string{stDim.Render(fit(head+oneLine(r.Title), tw)) + "  " + stAdd.Render(word), ls[1]}
	}
	s := "  " + c.stackMark(r).first
	if k.repo > 0 {
		s += fit(c.repoLabel(r.Key, r.Repo), k.repo) + " "
	}
	s += fit(itoa(r.Number), k.num) + " " + fit(oneLine(r.Title), k.title) + " "
	if k.who > 0 {
		s += fit(r.Author, k.who) + " "
	}
	return []string{stDim.Render(s) + stAdd.Render(cut(word, max(w-cellWidth(s), 1)))}
}

// mergedWord is a merged row's state, in place of the columns from the update on.
func (c *CrossModel) mergedWord(r readmodel.DashRow, now time.Time) string {
	return tMergedAgo.F(c.lang, ago(c.lang, now, r.Merged.MergedAt))
}

// leftOf are the words of a row of what is left: what (one line each) and why.
func (c *CrossModel) leftOf(r readmodel.DashRow, now time.Time) (out []leftWord) {
	m := r.Merged
	for _, s := range m.Left(now) {
		what, why := readmodel.LeftWords(c.lang, s, m.Gone[review.CleanupWorktree])
		// Tried in this process and not changed since: with the names of the files.
		if d, ok := c.after.why[r.ChangeID+"\x00"+string(s.Step)]; ok && d.State == s.State && d.Reason == s.Reason && why != "" &&
			(s.Step != review.CleanupBranch || !m.Gone[review.CleanupWorktree]) {
			why = d.Why
		}
		if s.Step == review.CleanupBranch && len(out) > 0 && !m.Gone[review.CleanupWorktree] {
			why = "" // (it stays with its worktree, said above)
		}
		out = append(out, leftWord{what, oneLine(why), s.Step})
	}
	if m.GHBranch != "" {
		out = append(out, leftWord{readmodel.LeftGHBranch(c.lang), "", review.CleanupGHBranch})
	}
	return out
}

type leftWord struct {
	what, why string
	step      review.CleanupStep
}

// leftLines is row r of what is left, on one line or (tall) two: the worktree first, the
// rest being in the preview.
func (c *CrossModel) leftLines(r readmodel.DashRow, now time.Time, w int, tall bool) []string {
	ws := c.leftOf(r, now)
	if len(ws) == 0 {
		return []string{""}
	}
	first := ws[0]
	for _, x := range ws {
		if x.step == review.CleanupWorktree {
			first = x
		}
	}
	id := "#" + itoa(r.Number)
	if c.dash == nil || c.dash.oneRepo() == "" {
		id = c.repoLabel(r.Key, r.Repo) + " " + id
	}
	parts := []string{tLeftRowOf.F(c.lang, first.what), id}
	why := first.why
	if why == "" && first.step == review.CleanupGHBranch {
		why = tLeftGHKeys.In(c.lang)
	}
	in := "  " + strings.Repeat(" ", c.stackGutter()) // under the stacks' lines, as the other rows
	if tall {
		return []string{stWarn.Render(cut(in+strings.Join(parts, tSep.In(c.lang)), w)), stDim.Render(cut(in+"  "+why, w))}
	}
	if why != "" {
		parts = append(parts, why)
	}
	return []string{stWarn.Render(cut(in+strings.Join(parts, tSep.In(c.lang)), w))}
}

// leftPreview is the preview of a row of what is left. A worktree's path is not known to be
// the approval's here, so it is shown by X only, which verifies it.
func (c *CrossModel) leftPreview(r readmodel.DashRow, w int, now time.Time) []string {
	l := c.lang
	out := []string{" " + stHeader.Render(cut(r.Title, w-1)), " " + cut(c.repoLabel(r.Key, r.Repo)+" #"+itoa(r.Number), w-1), "",
		" " + stDim.Render(cut(tLeftHead.In(l), w-1))}
	here := false
	for _, x := range c.leftOf(r, now) {
		out = append(out, wrap(stWarn.Render(tLeftRowOf.F(l, x.what)), " ", w)...)
		if x.why != "" {
			out = append(out, wrap(x.why, "   ", w)...)
		}
		if x.step == review.CleanupGHBranch {
			out = append(out, wrap(tLeftGHKeys.In(l), "   ", w)...)
		}
		here = here || x.step.OnThisComputer()
	}
	out = append(out, "")
	if here {
		out = append(out, wrap(tLeftX.In(l), " ", w)...)
	}
	for _, s := range wrap(tLeftNoUndo.In(l), " ", w) {
		out = append(out, stDim.Render(s))
	}
	return append(out, "", stDim.Render(" "+cut(tDashPrevEnter.In(l), w-1)))
}

// mergedLines are what the preview of a change merged says of it.
func (c *CrossModel) mergedLines(r readmodel.DashRow, w int, now time.Time) []string {
	m := r.Merged
	out := []string{" " + stAdd.Render(cut(c.mergedWord(r, now), w-1))}
	var steps []readmodel.CleanupDone
	for _, s := range m.Steps {
		st := s.State
		if m.Gone[s.Step] {
			st = review.CleanupDone
		}
		steps = append(steps, readmodel.CleanupDone{Step: s.Step, State: st})
	}
	if len(steps) > 0 {
		out = append(out, wrap(readmodel.CleanupProgress(c.lang, steps, oneLine(m.Base), func(_ review.CleanupState, t string) string { return t }), " ", w)...)
	}
	return append(out, " "+stDim.Render(cut(tMergedStays.In(c.lang), w-1)), "")
}

// X on a row of what is left (design-merge.md 5.3): the approval is read and verified, the
// user asked about what it names, and on y everything is looked at again.

type (
	leftAskMsg = late.Reply[leftTicket, leftRead]
	leftTicket int // which reading (afterMerge.seq): a key pressed since is another
	leftRead   struct {
		key  string
		plan readmodel.RetryPlan
		err  error
	}
	leftDoneMsg struct {
		key  string
		plan readmodel.RetryPlan
		res  readmodel.CleanupResult
		err  error
	}
)

// withCleaner runs do with the cleanup of repository key: of the screen started in, or of a
// screen opened for it as enter opens one, and closed after.
func (c *CrossModel) withCleaner(key string, do func(context.Context, Cleaner) error) func() error {
	ctx := c.ctx
	if c.isHere(key) {
		cl := c.opt.Here.Options.Cleanup
		return func() error {
			if cl == nil {
				return errLeftNoOpen
			}
			return do(ctx, cl)
		}
	}
	enter, trees, enterWT := c.opt.Enter, c.opt.Worktrees, c.opt.EnterWorktree
	bare := c.repos[key].Bare
	return func() error {
		var opt Options
		var closing func() error
		var err error
		switch {
		case bare && trees != nil && enterWT != nil:
			var ws readmodel.RepoWorktrees
			if ws, err = trees(ctx, key); err != nil {
				return err
			}
			err = errLeftNoOpen
			for _, r := range ws.Rows {
				if opt, closing, err = enterWT(ctx, key, r.Open.String(), WorktreeEnter{}); err == nil {
					break
				}
			}
		case !bare && enter != nil:
			opt, closing, err = enter(ctx, key, false, 0)
		default:
			err = errLeftNoOpen
		}
		if err != nil {
			return err
		}
		if opt.Cleanup == nil {
			err = errLeftNoOpen
		} else {
			// No screen is shown in the work tree it was opened in.
			opt.Cleanup.Left()
			err = do(ctx, opt.Cleanup)
		}
		if closing != nil {
			err = errors.Join(err, closing())
		}
		return err
	}
}

// dashClean is X.
func (c *CrossModel) dashClean(r readmodel.DashRow) tea.Cmd {
	switch {
	case r.Kind != readmodel.DashLeft:
		c.setStatus(tLeftNotHere.In(c.lang))
		return nil
	case len(r.Merged.Left(c.opt.Now())) == 0:
		c.setStatus(tLeftGHKeys.In(c.lang))
		return nil
	case c.after.busy:
		c.setStatus(tLeftBusy.In(c.lang))
		return nil
	}
	c.after.seq++
	at, key, id := leftTicket(c.after.seq), r.Key, r.ChangeID
	c.setStatus(tLeftLooking.In(c.lang))
	read := leftRead{key: key}
	run := c.withCleaner(key, func(ctx context.Context, cl Cleaner) error {
		var err error
		read.plan, err = cl.PrepareRetry(ctx, me, id)
		return err
	})
	return func() tea.Msg {
		read.err = run()
		return late.Of(at, read)
	}
}

// gotLeftAsk asks about what the approval names. A key pressed since X, or another screen,
// drops it: the user looks elsewhere.
func (c *CrossModel) gotLeftAsk(msg leftAskMsg) tea.Cmd {
	read, ok := msg.Take(late.At(leftTicket(c.after.seq)).If(c.inner == nil && c.page == pageDash && !c.typing()))
	if !ok {
		return nil
	}
	c.status = ""
	if read.err != nil {
		c.setErr(read.err)
		return c.loadReg() // (it may be gone, or done elsewhere)
	}
	c.confirm = &confirmState{text: c.leftAsk(read.plan, max(c.width, 20)-1-c.markWidth()), yes: func() tea.Cmd {
		c.after.busy = true
		c.setStatus(tLeftRemoving.In(c.lang))
		done := leftDoneMsg{key: read.key, plan: read.plan}
		run := c.withCleaner(read.key, func(ctx context.Context, cl Cleaner) error {
			var err error
			done.res, err = cl.RetryCleanup(ctx, me, read.plan)
			return err
		})
		return func() tea.Msg {
			c.after.run.Lock()
			defer c.after.run.Unlock()
			done.err = run()
			return done
		}
	}}
	return nil
}

// markWidth is the room the mark of a place given takes on the line below (frame).
func (c *CrossModel) markWidth() int {
	if m := c.remoteMark(); m != "" {
		return cellWidth(markFit(m, max(c.width, 20))) + 1
	}
	return 0
}

// leftAsk is the question about plan in w cells: the paths are shortened in their middle
// first, and (y/N) is always there.
func (c *CrossModel) leftAsk(plan readmodel.RetryPlan, w int) string {
	l := c.lang
	yn := tLeftYN.In(l)
	text := func(short func(string) string) string {
		var parts []string
		for _, s := range plan.Steps {
			shown := oneLine(s.Shown)
			switch s.Step {
			case review.CleanupBranch:
				parts = append(parts, tLeftBranch.F(l, shown))
			case review.CleanupFix:
				parts = append(parts, tLeftFixTree.F(l, short(shown)))
			default:
				parts = append(parts, tLeftTree.F(l, short(shown)))
			}
		}
		return tLeftAsk.F(l, strings.Join(parts, tLeftAnd.In(l)))
	}
	out := text(func(s string) string { return s })
	for _, short := range []func(string) string{func(p string) string { return midPath(p, 2) }, func(p string) string { return midPath(p, 0) }} {
		if cellWidth(out)+cellWidth(yn) <= w {
			break
		}
		out = text(short)
	}
	return cut(out, max(w-cellWidth(yn), 1)) + yn
}

// midPath is path p with its first head parts, … and its last part.
func midPath(p string, head int) string {
	parts := strings.Split(p, "/")
	if len(parts) <= head+2 {
		return p
	}
	return strings.Join(append(append([]string{}, parts[:head]...), gl().Ellipsis, parts[len(parts)-1]), "/")
}

func (c *CrossModel) gotLeftDone(msg leftDoneMsg) tea.Cmd {
	c.after.busy = false
	for _, ch := range msg.res.Changes {
		c.after.noteLeft(ch)
	}
	line, bad := msg.res.Line(c.lang)
	if msg.res.Move && msg.err == nil && c.here != nil && c.isHere(msg.key) {
		// It is the work tree the TUI is in: left first (moveDue), and removed from the
		// place opened elsewhere (goOn), as the user said yes to.
		c.opt.Here.retry, c.here.moveOut = &msg.plan, true
		c.setStatus(tCleanMoving.In(c.lang))
		return nil
	}
	switch {
	case msg.err != nil:
		if c.ctx.Err() == nil {
			c.setErr(msg.err)
		}
	case line == "" && msg.res.Left:
		c.setStatus(tLeftAnother.In(c.lang))
	default:
		c.status, c.isErr = line, bad
	}
	if c.inner != nil {
		return nil // (read again on going back)
	}
	return c.loadReg()
}
