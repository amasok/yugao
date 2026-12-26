package tui

// The openspec tab of the review screen (openspec/changes/archive/2026-12-17-tui-redesign design-review.md 7.2):
// the changes the description and the GitHub comments name (app.Query.FindOpenspec), their
// files as a tree with where each is read from, the file opened beside it (drawn through
// mdrender, or raw with m), and where each change was found. d goes to the file in the
// diff's tab when the diff has it.

import (
	"hash/fnv"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// specState is what the open change's openspec tab read: the changes found (for key, the
// change and what they were found from) and the file opened.
type specState struct {
	key, busy string
	res       *readmodel.Openspec
	err       string
	fileKey   string // the file read: change, name and path
	fileBusy  string
	file      *readmodel.OpenspecContent
	fileErr   string
}

type (
	specMsg  = late.Reply[keyTicket, specRead]
	specRead struct {
		res readmodel.Openspec
		err error
	}
	specFileMsg  = late.Reply[keyTicket, specFileRead]
	specFileRead struct {
		res readmodel.OpenspecContent
		err error
	}
)

// specKey is what the changes found are read again on: the change, its base and head,
// and the threads and comments the names are found in, with a hash of the description's
// and the comments' text (an edited one names other changes).
func (m *Model) specKey() string {
	if m.ov == nil {
		return ""
	}
	h := fnv.New64a()
	text := func(s string) {
		h.Write([]byte(itoa(len(s))))
		h.Write([]byte{0})
		h.Write([]byte(s))
	}
	text(m.ov.Body.String())
	n := 0
	for _, th := range m.ov.Threads {
		n += len(th.Comments)
		for _, c := range th.Comments {
			text(c.Body.String())
		}
	}
	return m.changeID + "|" + m.ov.BaseOID + "|" + m.ov.HeadOID + "|" + itoa(len(m.ov.Threads)) + "|" + itoa(n) +
		"|" + strconv.FormatUint(h.Sum64(), 16)
}

// loadSpec reads the openspec changes of the open change when what they are found from
// moved since they were read.
func (m *Model) loadSpec() tea.Cmd {
	key := m.specKey()
	if key == "" || m.opt.Query == nil || key == m.spec.key || key == m.spec.busy {
		return nil
	}
	m.spec.busy = key
	id, q := m.changeID, m.opt.Query
	return func() tea.Msg {
		res, err := q.FindOpenspec(m.ctx, me, id)
		return late.Of(keyTicket(key), specRead{res: res, err: err})
	}
}

// gotSpec keeps the changes read, when they are of the change open now.
func (m *Model) gotSpec(msg specMsg) tea.Cmd {
	readEnded(&m.spec.busy, msg)
	key := m.specKey()
	read, ok := msg.Take(keySlot(key))
	if !ok {
		return m.loadSpec()
	}
	m.spec.key, m.spec.res, m.spec.err = key, nil, ""
	m.spec.file, m.spec.fileKey, m.spec.fileErr = nil, "", ""
	if read.err != nil {
		m.spec.err = errText(read.err)
		return nil
	}
	m.spec.res = &read.res
	return m.reopenSpec()
}

// specFound is how many changes the tab shows found (-1: not read yet).
func (m *Model) specFound() int {
	if m.spec.res == nil || m.spec.key != m.specKey() {
		return -1
	}
	n := 0
	for _, e := range m.spec.res.Changes {
		if e.Found {
			n++
		}
	}
	return n
}

// specRow is one row of the tree: a change's heading (file nil) or one of its files.
type specRow struct {
	change *readmodel.OpenspecEntry
	file   *readmodel.OpenspecFile
}

// key is the row's file as change/path ("" for a heading).
func (r specRow) key() string {
	if r.file == nil {
		return ""
	}
	return r.change.Name + "/" + r.file.Path
}

// openspecTab is the openspec tab (a view, an mdView): the row under the cursor (by its
// file, so that it stays on it when the changes are read again), whether the file has the
// keys (tab) and the two scrolls.
type openspecTab struct {
	cur   int
	sel   string
	focus bool
	off   int
	coff  int
	// bodyRoom is how many lines of the file were last shown, under its heading: the paging
	// keys move half of it (#270).
	bodyRoom int
	// again is the file opened when the tab was left with ! (cross_waits.go), opened again
	// and scrolled to where it was once the changes are read (nil: none).
	again *specAgain
}

// specAgain is openspecTab's file opened: its row's key, whether it has the keys, and its
// scroll.
type specAgain struct {
	key   string
	focus bool
	coff  int
}

// reopenSpec opens the file of again, on the tabs of the stack, once the changes are read.
func (m *Model) reopenSpec() tea.Cmd {
	t := m.tabsOnStack()
	if t == nil || t.spec.again == nil {
		return nil
	}
	if r, ok := t.spec.selected(m); !ok || r.key() != t.spec.again.key {
		t.spec.again = nil // (it is gone)
		return nil
	}
	return t.spec.openFile(m)
}

// tabsOnStack is the review screen on the stack (nil: none).
func (m *Model) tabsOnStack() *tabsView {
	for i := len(m.stack) - 1; i >= 0; i-- {
		if t, ok := m.stack[i].(*tabsView); ok {
			return t
		}
	}
	return nil
}

func (t *openspecTab) rows(m *Model) []specRow {
	if m.spec.res == nil {
		return nil
	}
	var out []specRow
	for i := range m.spec.res.Changes {
		e := &m.spec.res.Changes[i]
		out = append(out, specRow{change: e})
		for j := range e.Files {
			out = append(out, specRow{change: e, file: &e.Files[j]})
		}
	}
	return out
}

// settle puts the cursor on the row of sel when it is there, else keeps it in range and on
// a file.
func (t *openspecTab) settle(rows []specRow) {
	if t.sel != "" {
		for i, r := range rows {
			if r.key() == t.sel {
				t.cur = i
				return
			}
		}
	}
	t.cur = max(min(t.cur, len(rows)-1), 0)
	for i := t.cur; i < len(rows); i++ {
		if rows[i].file != nil {
			t.cur, t.sel = i, rows[i].key()
			return
		}
	}
	if len(rows) > 0 && rows[t.cur].change != nil {
		t.sel = rows[t.cur].key()
	}
}

func (t *openspecTab) selected(m *Model) (specRow, bool) {
	rows := t.rows(m)
	t.settle(rows)
	if t.cur < len(rows) {
		return rows[t.cur], true
	}
	return specRow{}, false
}

func (*openspecTab) title(m *Model) string {
	if n := m.specFound(); n >= 0 {
		return tSpecTitle.F(m.lang, n)
	}
	return tSpecTitleBare.In(m.lang)
}

// keys: design-screens.md 2.5 (a narrow screen drops them from the right).
func (*openspecTab) keys(m *Model) string { return tSpecKeys.In(m.lang) }

func (*openspecTab) help(m *Model) []string { return []string{tSpecHelp.In(m.lang)} }

func (t *openspecTab) showsMD(m *Model) bool { return m.spec.file != nil }

// specTreeW is the tree's width beside the file.
const specTreeW = 42

func (t *openspecTab) lines(m *Model, w, room int) []string {
	switch {
	case m.spec.err != "":
		return []string{" " + cut(m.spec.err, w-2)}
	case m.specFound() < 0:
		return []string{" " + tFixLoading.In(m.lang)}
	case len(m.spec.res.Changes) == 0:
		out := wrap(tSpecNone.In(m.lang), " ", w-1)
		if m.spec.res.HeadMissing { // the diff was not looked at
			out = append(out, stDim.Render(cut(" "+tSpecHeadGone.In(m.lang), w)))
		}
		if m.spec.res.DiffUnread {
			out = append(out, stDim.Render(cut(" "+tSpecNoDiff.In(m.lang), w)))
		}
		return out
	}
	if w < navWide {
		if t.focus {
			return t.fileLines(m, w-1, room)
		}
		return t.treeLines(m, w-1, room)
	}
	lw := specTreeW
	return sideBySide(t.treeLines(m, lw, room), t.fileLines(m, w-lw-4, room), lw, w-lw-4, room)
}

// treeLines are the changes and their files, the cursor's row marked, then where the
// change under the cursor was found.
func (t *openspecTab) treeLines(m *Model, w, room int) []string {
	rows := t.rows(m)
	t.settle(rows)
	o := m.spec.res
	var notes []string
	if o.HeadMissing {
		notes = append(notes, stDim.Render(cut(" "+tSpecHeadGone.In(m.lang), w)))
	}
	if o.DiffUnread {
		notes = append(notes, stDim.Render(cut(" "+tSpecNoDiff.In(m.lang), w)))
	}
	if o.NoDefault {
		notes = append(notes, stDim.Render(cut(" "+tSpecNoDefault.In(m.lang), w)))
	}
	var places []string
	if r, ok := t.selected(m); ok {
		places = t.placeLines(m, *r.change, w)
	}
	listRoom := max(room-len(notes)-len(places), 3)
	// A tree: 1 line a row, the cursor's marked as in the other lists (#206); while the
	// file on the right has the keys, the cursor's row is only dimmed with the bar.
	var items itemLines
	for i, r := range rows {
		line := t.rowLine(m, r, w)
		if i == t.cur && t.focus {
			line = stDim.Render(cut(gl().Bar+strings.TrimPrefix(ansi.Strip(line), " "), w))
		}
		items.add(line)
	}
	var out []string
	out = append(out, notes...)
	out = append(out, items.viewMarked(&t.off, t.cur, listRoom, w, !t.focus)...)
	if o.More > 0 {
		out = append(out, stDim.Render(cut(" "+tSpecMore.F(m.lang, o.More), w)))
	}
	return append(out, places...)
}

// rowLine is one row of the tree: a change's folder, or a file with where it is read from.
func (t *openspecTab) rowLine(m *Model, r specRow, w int) string {
	if r.file == nil {
		e := r.change
		head := " ▾ " + strings.TrimPrefix(e.Dir, "openspec/") + "/"
		if !e.Found {
			return stDim.Render(cut(head+"  "+tSpecNotInTree.In(m.lang), w))
		}
		if e.Truncated {
			head += "  " + tSpecTruncated.In(m.lang)
		}
		return cut(head, w)
	}
	f := r.file
	depth := strings.Count(f.Path, "/")
	name := f.Path[strings.LastIndex(f.Path, "/")+1:]
	label := "   " + strings.Repeat("  ", depth) + name
	var tags []string
	if tk := f.Tasks; tk != nil {
		tags = append(tags, itoa(tk.Done)+"/"+itoa(tk.Total))
	}
	tags = append(tags, specFromWord(m.lang, *f))
	line := spread(label, strings.Join(tags, " "), w)
	if f.Kind != readmodel.SpecFile {
		return stDim.Render(line)
	}
	return line
}

// specFromWord is a file's short word of where it is read from.
func specFromWord(l i18n.Lang, f readmodel.OpenspecFile) string {
	switch {
	case f.Kind == readmodel.SpecSymlink:
		return tSpecSymlink.In(l)
	case f.Kind == readmodel.SpecSubmodule:
		return tSpecSubmodule.In(l)
	case f.Diff == "deleted":
		return tSpecDeleted.In(l)
	case f.Diff == "added":
		return tSpecInDiff.In(l) + " A"
	case f.Diff != "":
		return tSpecInDiff.In(l) + " M"
	}
	return tSpecNotInDiff.In(l)
}

// placeLines are where change e was found, under a heading.
func (t *openspecTab) placeLines(m *Model, e readmodel.OpenspecEntry, w int) []string {
	if len(e.Places) == 0 && e.Hidden == 0 {
		return nil
	}
	out := []string{"", stDim.Render(cut(" "+tSpecPlaces.In(m.lang), w))}
	for _, p := range e.Places {
		var s string
		switch p.Kind {
		case readmodel.SpecPlaceDescription:
			s = tSpecPlaceDesc.F(m.lang, p.Line)
		case readmodel.SpecPlaceDiff:
			s = tSpecPlaceDiff.In(m.lang)
		default:
			at, _ := time.Parse(time.RFC3339, p.At)
			s = tSpecPlaceComment.F(m.lang, oneLine(p.Author), p.Line, ago(m.lang, m.opt.Now(), at))
		}
		out = append(out, cut("  "+s, w))
	}
	if e.Hidden > 0 {
		out = append(out, stDim.Render(cut("  "+tSpecHiddenPlaces.F(m.lang, e.Hidden), w)))
	}
	return out
}

// fileLines are the file opened: its path, where it is read from, tasks.md's boxes, and
// its text drawn (or raw) in w cells, from the content's scroll.
func (t *openspecTab) fileLines(m *Model, w, room int) []string {
	r, ok := t.selected(m)
	if !ok || r.file == nil {
		return []string{stDim.Render(cut(" "+tSpecPick.In(m.lang), w))}
	}
	f := r.file
	head := []string{cut(" "+r.change.Dir+"/"+f.Path, w), stDim.Render(cut(" "+specFromLine(m, *f), w))}
	var body []string
	switch {
	case f.Kind != readmodel.SpecFile:
		body = []string{cut(" "+tSpecNotRead.In(m.lang), w)}
	case m.spec.fileKey != r.key():
		body = []string{stDim.Render(cut(" "+tSpecOpenHint.In(m.lang), w))}
	case m.spec.fileErr != "":
		body = []string{cut(" "+m.spec.fileErr, w)}
	case m.spec.file == nil:
		body = []string{" " + tFixLoading.In(m.lang)}
	default:
		c := m.spec.file
		if tk := c.Tasks; tk != nil {
			head = append(head, cut(" "+tSpecProgress.F(m.lang, bar(tk.Done, tk.Total, 8), tk.Done, tk.Total, len(tk.Ticked)), w))
			for i, s := range tk.Ticked {
				if i == 5 {
					head = append(head, stDim.Render(cut(own("   …"), w)))
					break
				}
				head = append(head, cut("  + "+oneLine(s), w))
			}
		}
		text, cutOff := c.Text.CutBytes(maxCommentDraw)
		body = mdLinesWhole(m, text, " ", w, m.raw)
		if cutOff {
			body = append(body, stDim.Render(cut(" "+tSpecCut.In(m.lang), w)))
		}
	}
	head = append(head, stDim.Render(strings.Repeat(gl().Rule, max(w, 1))))
	t.bodyRoom = max(room-len(head), 1)
	t.coff = max(min(t.coff, len(body)-t.bodyRoom), 0)
	end := min(t.coff+t.bodyRoom, len(body))
	return append(head, body[t.coff:end]...)
}

// specFromLine is where a file is read from, in words.
func specFromLine(m *Model, f readmodel.OpenspecFile) string {
	switch {
	case f.Kind == readmodel.SpecSymlink || f.Kind == readmodel.SpecSubmodule:
		return tSpecNotRead.In(m.lang)
	case f.From == readmodel.SpecFromBase:
		return tSpecFromBase.F(m.lang, shortOID(f.OID))
	case f.From == readmodel.SpecFromHead && f.Diff != "":
		return tSpecFromHead.F(m.lang, shortOID(f.OID))
	case f.From == readmodel.SpecFromHead:
		return tSpecFromHeadOnly.F(m.lang, shortOID(f.OID))
	}
	branch := ""
	if m.spec.res != nil {
		branch = m.spec.res.DefaultBranch
	}
	return tSpecFromDefault.F(m.lang, oneLine(branch), shortOID(f.OID))
}

// bar is n of total as a bar of width cells.
func bar(n, total, width int) string {
	if total <= 0 {
		return strings.Repeat(gl().Empty, width)
	}
	k := min(n*width/total, width)
	return strings.Repeat(gl().Full, k) + strings.Repeat(gl().Empty, width-k)
}

// openFile reads the file under the cursor (a file only), and gives it the keys.
func (t *openspecTab) openFile(m *Model) tea.Cmd {
	r, ok := t.selected(m)
	if !ok || r.file == nil {
		return nil
	}
	t.focus, t.coff = true, 0
	if r.file.Kind != readmodel.SpecFile {
		m.setStatus(tSpecNotRead.In(m.lang))
		return nil
	}
	key := r.key()
	if key == m.spec.fileKey && (m.spec.file != nil || m.spec.fileBusy == key) {
		return nil
	}
	m.spec.fileKey, m.spec.file, m.spec.fileErr, m.spec.fileBusy = key, nil, "", key
	id, q, name, path := m.changeID, m.opt.Query, r.change.Name, r.file.Path
	return func() tea.Msg {
		res, err := q.OpenspecFile(m.ctx, me, id, name, path)
		return late.Of(keyTicket(key), specFileRead{res: res, err: err})
	}
}

// gotSpecFile keeps the file read, when it is still the one asked for.
func (m *Model) gotSpecFile(msg specFileMsg) {
	readEnded(&m.spec.fileBusy, msg)
	read, ok := msg.Take(keySlot(m.spec.fileKey))
	if !ok {
		return
	}
	if read.err != nil {
		m.spec.fileErr = errText(read.err)
		return
	}
	m.spec.file = &read.res
	if t := m.tabsOnStack(); t != nil && t.spec.again != nil && t.spec.again.key == m.spec.fileKey {
		t.spec.focus, t.spec.coff, t.spec.again = t.spec.again.focus, t.spec.again.coff, nil
	}
}

func (t *openspecTab) key(m *Model, s string) tea.Cmd {
	t.again = nil
	rows := t.rows(m)
	t.settle(rows)
	move := func(d int) {
		for i := t.cur + d; i >= 0 && i < len(rows); i += d {
			if rows[i].file != nil {
				t.cur, t.sel, t.coff = i, rows[i].key(), 0
				return
			}
		}
	}
	scroll := func(d int) { t.coff = max(t.coff+d, 0) }
	page := max(t.bodyRoom/2, 1)
	switch s {
	case "q", "esc":
		if t.focus {
			t.focus = false
			return nil
		}
		m.pop()
		return nil
	case "tab":
		t.focus = !t.focus
		return nil
	case "m":
		toggleRaw(m)
		return nil
	case "enter":
		return t.openFile(m)
	case "d":
		return t.toDiff(m)
	case "@":
		return m.openAskOn("", askSpot{})
	}
	if t.focus {
		switch s {
		case "j", "down":
			scroll(1)
		case "k", "up":
			scroll(-1)
		case "ctrl+d", "ctrl+f", "space":
			scroll(page)
		case "ctrl+u", "ctrl+b":
			scroll(-page)
		case "home":
			t.coff = 0
		case "G", "end":
			t.coff = 1 << 30
		}
		return nil
	}
	switch s {
	case "j", "down", "}":
		move(1)
	case "k", "up", "{":
		move(-1)
	case "home":
		t.cur, t.sel = 0, ""
		t.settle(rows)
	case "G", "end":
		t.cur = len(rows)
		move(-1)
	}
	return nil
}

// toDiff shows the file under the cursor on the diff's tab, when the diff has it.
func (t *openspecTab) toDiff(m *Model) tea.Cmd {
	r, ok := t.selected(m)
	if !ok || r.file == nil || !r.file.InDiff() {
		m.setStatus(tSpecNotInDiffStatus.In(m.lang))
		return nil
	}
	tabs, ok := topAs[*tabsView](m)
	if !ok {
		return nil
	}
	cmd := tabs.switchTo(m, tabDiff)
	d := m.dview
	d.want = &navPlace{kind: navDiff, change: m.changeID, file: termsafe.TextOf(r.change.Dir + "/" + r.file.Path)}
	m.applyDiffWant()
	return cmd
}

// errText is err's words, terminal-safe.
func errText(err error) string {
	return termsafe.ErrorText(err).String()
}
