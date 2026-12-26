package tui

// The files of the diff marked seen (#432, openspec/changes/archive/2026-12-26-diff-reading design-seen.md): v
// marks the file, ]v and [v go to the next one not seen, on the diff, its file tree and the
// list of files. A mark is what the file's diff was when it was put (its digest), told
// against the diff of the whole change read last, whatever range is on the screen: so it
// goes off by itself when that file's diff changes. Not what the user saw of what is to be
// sent (send_item.go): nothing here is read by an approval.

import (
	"context"
	"errors"
	"path"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// fileSeenState are the marks of the open change's files (Model.fseen; enter clears it).
type fileSeenState struct {
	// marks are the digests of the files marked seen, by their paths' keys (nil: not read,
	// or not readable; the screens then say nothing of them).
	marks map[[32]byte][32]byte
	at    int64 // when a mark was last written here (Model.seq): a reading begun before has it not
	busy  int64 // the write on its way (0: none): v waits for it
	// whole are the digests of the files of of (Model.diff), by their paths' keys.
	whole map[[32]byte][32]byte
	of    *readmodel.Diff
	// changed are the files changed since they were seen, as last told; told: once read.
	changed map[[32]byte]bool
	told    bool
	note    int // files newly changed, to be said once the diff is on the screen
}

// fileSeenMsg is the end of the write of a mark.
type fileSeenMsg struct {
	change      string
	id          int64 // fileSeenState.busy
	key, digest [32]byte
	seen        bool
	name        string // the file's, to say
	mode        string // the range on the screen when v was pressed
	onDiff      bool   // v was pressed on the diff's lines (not on the tree nor the list)
	err         error
}

// wholeDigests are the digests of the files of the whole change's diff (nil: not read).
func (m *Model) wholeDigests() map[[32]byte][32]byte {
	if m.diff == nil {
		return nil
	}
	if s := &m.fseen; s.of != m.diff {
		s.of, s.whole = m.diff, make(map[[32]byte][32]byte, len(m.diff.Files))
		for _, f := range m.diff.Files {
			s.whole[f.PathKey] = f.Digest
		}
	}
	return m.fseen.whole
}

// seenShown reports whether the marks are shown on the diff on the screen: once they and the
// whole change's diff are read, and not on the diff of a thread's fixes.
func (m *Model) seenShown() bool {
	return m.fseen.marks != nil && m.diff != nil && m.gitErr == "" && m.dview.rng.mode != app.RangeThread
}

// seenTakes reports whether v marks files in the range on the screen.
func (m *Model) seenTakes() bool { return m.seenShown() && m.dview.rng.mode != app.RangeTrunk }

// seenOf is whether f is seen (readmodel.FileSeen), changed since (FileChanged) or neither
// (""). in is false for a file the whole change's diff does not have: put back as it was, it
// is no file to read.
func (m *Model) seenOf(f *readmodel.DiffFile) (seen string, in bool) {
	now, in := m.wholeDigests()[f.PathKey]
	if !in {
		return "", false
	}
	switch then, ok := m.fseen.marks[f.PathKey]; {
	case !ok:
		return "", true
	case then == now:
		return readmodel.FileSeen, true
	}
	return readmodel.FileChanged, true
}

// seenCount are the files on the screen (one for a path given twice, its type changed) the
// whole change has: all of them, those not seen, and of these those changed since.
func (m *Model) seenCount() (all, left, changed int) {
	sd := m.shown()
	if sd == nil {
		return 0, 0, 0
	}
	had := make(map[[32]byte]bool, len(sd.Files))
	for i := range sd.Files {
		f := &sd.Files[i]
		s, in := m.seenOf(f)
		if !in || had[f.PathKey] {
			continue
		}
		had[f.PathKey] = true
		all++
		if s != readmodel.FileSeen {
			left++
		}
		if s == readmodel.FileChanged {
			changed++
		}
	}
	return all, left, changed
}

// seenMark is the mark of f in the lists of files, one cell wide.
func (m *Model) seenMark(f *readmodel.DiffFile) string {
	switch s, _ := m.seenOf(f); s {
	case readmodel.FileSeen:
		return stYou.Bold(true).Render("✓")
	case readmodel.FileChanged:
		return stWarn.Render("↻")
	}
	return " "
}

// seenName is a file's name (or its letter) in the lists: dim once it is seen.
func (m *Model) seenName(f *readmodel.DiffFile, s string) string {
	if seen, _ := m.seenOf(f); seen == readmodel.FileSeen {
		return stDim.Render(s)
	}
	return s
}

// seenKeyHint is v in the keys' line of the diff.
func (m *Model) seenKeyHint() i18n.Text {
	if f := m.diffFile(); f != nil {
		if s, _ := m.seenOf(f); s == readmodel.FileSeen {
			return tKeyUnsee
		}
	}
	return tKeySee
}

// seenRefusal is why v does not mark f now ("" : it does).
func (m *Model) seenRefusal(f *readmodel.DiffFile) string {
	l, sd := m.lang, m.shown()
	switch {
	case m.dview.rng.mode == app.RangeThread:
		return tSeenFixOnly.In(l)
	case m.dview.rng.mode == app.RangeTrunk:
		return tSeenTrunk.In(l)
	case m.gitErr != "":
		return tSeenNoWhole.In(l)
	case m.diff == nil || m.ov == nil || sd.HeadOID != m.diff.HeadOID ||
		m.ov.BaseOID != m.diff.BaseOID || m.ov.HeadOID != m.diff.HeadOID:
		// What is on the screen may not be what the mark would be put on.
		return tSeenReading.In(l)
	case m.fseen.marks == nil || m.opt.Seen == nil:
		return tSeenNoMarks.In(l)
	}
	if _, in := m.seenOf(f); !in {
		return tSeenPutBack.In(l)
	}
	return ""
}

// toggleSeen is v on file i of the diff on the screen: it marks it seen, or takes the mark
// off, and moves nothing. The mark is shown once it is written.
func (m *Model) toggleSeen(i int, onDiff bool) tea.Cmd {
	sd := m.shown()
	if sd == nil && m.gitErr == "" {
		m.setStatus(tSeenReading.In(m.lang))
	}
	if sd == nil || i < 0 || i >= len(sd.Files) {
		return nil
	}
	f := &sd.Files[i]
	if why := m.seenRefusal(f); why != "" {
		m.setStatus(why)
		return nil
	}
	if m.fseen.busy != 0 {
		return nil // (what the first v wrote is not known yet)
	}
	s, _ := m.seenOf(f)
	id := m.seq.Add(1)
	m.fseen.busy = id
	msg := fileSeenMsg{change: m.changeID, id: id, key: f.PathKey, digest: m.wholeDigests()[f.PathKey],
		seen: s != readmodel.FileSeen, name: path.Base(oneLine(f.Path)), mode: m.dview.rng.mode, onDiff: onDiff}
	in := app.FileSeenInput{Change: msg.change, Base: m.diff.BaseOID, Head: m.diff.HeadOID, PathKey: msg.key, Digest: msg.digest, Seen: msg.seen}
	for k := range m.wholeDigests() {
		in.Files = append(in.Files, k)
	}
	sn := m.opt.Seen
	return m.track(func() tea.Msg {
		msg.err = sn.MarkFileSeen(m.ctx, me, in)
		return msg
	})
}

// gotFileSeen shows the mark written, and says how many files are left.
func (m *Model) gotFileSeen(msg fileSeenMsg) tea.Cmd {
	here := msg.change == m.changeID
	if here && m.fseen.busy == msg.id {
		m.fseen.busy = 0
	}
	switch {
	case errors.Is(msg.err, app.ErrChanged):
		if here {
			m.setStatus(tSeenMoved.In(m.lang))
		}
		return m.reload()
	case msg.err != nil:
		m.setErr(msg.err)
		return nil
	case !here || m.fseen.marks == nil:
		return m.reload()
	}
	m.fseen.at = m.seq.Add(1)
	if msg.seen {
		m.fseen.marks[msg.key] = msg.digest
	} else {
		delete(m.fseen.marks, msg.key)
	}
	m.tellChanged()
	m.setStatus(m.seenSaid(msg))
	return m.reload()
}

// seenAllWide is the width tSeenAll fits in beside the place H goes back to.
const seenAllWide = 120

// seenSaid is what is said once the mark of msg is written.
func (m *Model) seenSaid(msg fileSeenMsg) string {
	l, name := m.lang, cut(msg.name, 30)
	all, left, _ := m.seenCount()
	part := m.inRange()
	if n := m.hiddenIn(msg.key); msg.seen && n > 0 && all > 0 && msg.mode == m.dview.rng.mode {
		return m.seenHiding(msg, name, all, left, n)
	}
	switch {
	case all == 0 || msg.mode != m.dview.rng.mode:
		// The range was changed meanwhile: its files are not those v was pressed among.
		if msg.seen {
			return tSeenOnAlone.F(l, name)
		}
		return tSeenOffAlone.In(l)
	case !msg.seen:
		return tSeenOff.F(l, left)
	case left == 0 && part:
		return firstFit(m.statusRoom(), tSeenAllPart.N(l, all, all), tSeenAllPartShort.F(l, all))
	case left == 0 && m.width < seenAllWide:
		return firstFit(m.statusRoom(), tSeenAllShort.F(l, all), tSeenAllLeast.F(l, all))
	case left == 0:
		return firstFit(m.statusRoom(), tSeenAll.N(l, all, all), tSeenAllShort.F(l, all), tSeenAllLeast.F(l, all))
	}
	on := func(name string) string { return tSeenOn.F(l, name, left) }
	switch {
	case part:
		return m.sayOf(name, func(name string) string { return tSeenOnPart.F(l, name, left) }, on)
	case msg.onDiff:
		return m.sayOf(name, func(name string) string { return tSeenOnDiff.F(l, name, left) },
			func(name string) string { return tSeenOnOff.F(l, name, left) }, on)
	}
	return m.sayOf(name, on)
}

// sayOf is the first of forms, what is said of the file name, that fits the line, its name
// cut to no less than 12 cells for it; the last with less of the name when none does.
func (m *Model) sayOf(name string, forms ...func(name string) string) string {
	const least = 12
	room := m.statusRoom()
	for i, f := range forms {
		s := f(name)
		over := cellWidth(s) - room
		if over <= 0 {
			return s
		}
		if w := cellWidth(name) - over; w >= least || i == len(forms)-1 {
			return f(cut(name, max(w, 1)))
		}
	}
	return ""
}

// nextUnseen is the file not seen after file from (step 1) or before it (-1) on the diff on
// the screen, round its ends (round: it did), or -1 with why there is none.
func (m *Model) nextUnseen(from, step int) (i int, round bool, why string) {
	l, sd := m.lang, m.shown()
	switch {
	case sd == nil && m.gitErr == "":
		return -1, false, tSeenReading.In(l)
	case sd == nil || len(sd.Files) == 0:
		return -1, false, tDiffNoMoreFiles.In(l)
	case m.dview.rng.mode == app.RangeThread:
		return -1, false, tSeenFixOnly.In(l)
	case m.gitErr != "":
		return -1, false, tSeenNoWhole.In(l)
	case m.diff == nil:
		return -1, false, tSeenReading.In(l)
	case m.fseen.marks == nil:
		return -1, false, tSeenNoMarks.In(l)
	}
	n := len(sd.Files)
	from = max(min(from, n-1), 0)
	here := sd.Files[from].PathKey
	for k := 1; k < n; k++ {
		at := from + step*k
		j := (at%n + n) % n
		f := &sd.Files[j]
		if s, in := m.seenOf(f); !in || s == readmodel.FileSeen || f.PathKey == here {
			continue
		}
		// The first of a path given twice.
		for j > 0 && sd.Files[j-1].PathKey == f.PathKey {
			j--
		}
		return j, at < 0 || at >= n, ""
	}
	if _, left, _ := m.seenCount(); left > 0 {
		return -1, false, tSeenOnlyThis.In(l)
	}
	return -1, false, tSeenNoneLeft.In(l)
}

// stepUnseen is ]v and [v (s) from file from: the file to go to, -1 for none, said.
func (m *Model) stepUnseen(from int, s string) int {
	step := 1
	if s == "[v" {
		step = -1
	}
	i, round, why := m.nextUnseen(from, step)
	switch {
	case why != "":
		m.setStatus(why)
	case round && step > 0:
		m.setStatus(tSeenToFirst.In(m.lang))
	case round:
		m.setStatus(tSeenToLast.In(m.lang))
	}
	return i
}

// readSeen reads the marks with the change's overview: nil when they cannot be read, which
// keeps the overview from nothing.
func readSeen(ctx context.Context, q Reads, change string) map[[32]byte][32]byte {
	marks, err := q.FileSeen(ctx, me, change)
	if err != nil {
		return nil
	}
	if marks == nil {
		marks = map[[32]byte][32]byte{}
	}
	return marks
}

// gotSeen puts on the marks read from begun on, unless one was written here since.
func (m *Model) gotSeen(marks map[[32]byte][32]byte, begun int64) {
	if begun < m.fseen.at {
		return
	}
	m.fseen.marks = marks
	m.tellChanged()
}

// tellChanged notes the files newly changed since they were seen, to be said once
// (saySeenChanged). Those changed when the change is opened are only what later ones are
// told against.
func (m *Model) tellChanged() {
	s := &m.fseen
	if s.marks == nil || m.diff == nil || m.ov == nil || m.gitErr != "" ||
		m.ov.BaseOID != m.diff.BaseOID || m.ov.HeadOID != m.diff.HeadOID {
		return // (the diff on show is not the one the marks are to be told against)
	}
	now := map[[32]byte]bool{}
	fresh := 0
	for k, d := range m.wholeDigests() {
		if then, ok := s.marks[k]; ok && then != d {
			now[k] = true
			if s.told && !s.changed[k] {
				fresh++
			}
		}
	}
	s.changed, s.told = now, true
	s.note = min(s.note+fresh, len(now))
}

// saySeenChanged says the files newly changed, when the diff is on the screen: an error
// shown stays.
func (m *Model) saySeenChanged() {
	if m.fseen.note == 0 || m.isErr || m.input != nil || m.confirm != nil || !m.seenShown() || !onTop[*diffView](m) && !onTop[*filesView](m) {
		return
	}
	n := m.fseen.note
	m.fseen.note = 0
	m.setStatus(tSeenChanged.N(m.lang, n, n))
}

// seenTitle is the title of the file tree and of the list of files, in w cells: all the
// files of the diff and those left.
func (m *Model) seenTitle(files, w int) string {
	l := m.lang
	all, left, _ := m.seenCount()
	focus := m.dview.treeFocus
	var forms []string
	switch {
	case !m.seenShown() || all == 0:
		if focus {
			return tTreeFocused.F(l, files)
		}
		return tTreeTitle.F(l, files)
	case left == 0:
		forms = []string{tTreeAllSeen.F(l, files), tTreeAllSeenShort.F(l, files)}
	default:
		forms = []string{tTreeLeft.F(l, files, left), tTreeLeftShort.F(l, left, files)}
	}
	for i, s := range forms {
		if focus {
			s = tTreeMarked.F(l, s)
		}
		if cellWidth(s) <= w || i == len(forms)-1 {
			return s
		}
	}
	return ""
}

var (
	tKeySee      = i18n.New("v 見た", "v seen")
	tKeyUnsee    = i18n.New("v 見たを外す", "v not seen")
	tKeySeeOrNot = i18n.New("v 見た/外す", "v seen/not")
	tKeyTreeDiff = i18n.New("l 差分へ戻る", "l back to the diff")
	tKeyUnseen   = i18n.New("]v 次の見ていないもの", "]v next not seen")

	tSeenOnDiff   = i18n.New("✓ %s を見た ・ 残り %d ・ ]v で次へ ・ v で外す", "✓ %s seen · %d left · ]v next, v takes it off")
	tSeenOnOff    = i18n.New("✓ %s を見た ・ 残り %d ・ v で外す", "✓ %s seen · %d left · v takes it off")
	tSeenOn       = i18n.New("✓ %s を見た ・ 残り %d", "✓ %s seen · %d left")
	tSeenOnPart   = i18n.New("✓ %s を見た ・ 残り %d ・ 変更全体について付けました", "✓ %s seen · %d left · marked for the whole change")
	tSeenOff      = i18n.New("「見た」を外しました ・ 残り %d", "no longer marked seen · %d left")
	tSeenOnAlone  = i18n.New("✓ %s を見た", "✓ %s seen")
	tSeenOffAlone = i18n.New("「見た」を外しました", "no longer marked seen")
	tSeenAllShort = i18n.New("✓ 全部見ました (%d) ・ 手元の印だけ (GitHub・「送るもの」とは別)", "✓ all seen (%d) · for you only, not GitHub or sending")
	tSeenAllLeast = i18n.New("✓ 全部見ました (%d) ・ 手元の印だけ", "✓ all seen (%d) · for you only")
	tSeenAll      = i18n.NewN("✓ 全部見ました (%d ファイル) ・ 手元の印だけ。GitHub と「送るもの」には影響しません",
		"✓ all seen (%d file) · marks for you only: nothing for GitHub or what to send",
		"✓ all seen (%d files) · marks for you only: nothing for GitHub or what to send")
	tSeenAllPart = i18n.NewN("✓ この範囲は全部見ました (%d ファイル) ・ 変更全体について付けました",
		"✓ all of this range seen (%d file) · marked for the whole change",
		"✓ all of this range seen (%d files) · marked for the whole change")
	tSeenAllPartShort = i18n.New("✓ この範囲は全部見ました (%d)", "✓ all of this range seen (%d)")

	tSeenChanged = i18n.NewN("↻ 見たあとに %d ファイルが変わりました ・ ]v で次の見ていないファイルへ",
		"↻ %d file changed since you saw it · ]v to the next not seen",
		"↻ %d files changed since you saw them · ]v to the next not seen")

	tSeenFixOnly  = i18n.New("1 つのスレッドの修正だけを見ています (「見た」は付きません)", "only one thread's fixes are shown: no file is marked seen here")
	tSeenTrunk    = i18n.New("この段だけにすると「見た」を付けられます (R)", "show this layer only (R) to mark a file seen")
	tSeenNoWhole  = i18n.New("全体の差分が読めないため「見た」を付けられません", "the whole diff cannot be read, so no file is marked seen")
	tSeenReading  = i18n.New("差分を読み直しています", "the diff is being read again")
	tSeenNoMarks  = i18n.New("「見た」の印を読めていません (ctrl+r で読み直す)", "the marks of seen are not read (ctrl+r reads again)")
	tSeenPutBack  = i18n.New("変更全体では元に戻っています (「見た」は要りません)", "the whole change puts this file back as it was: nothing to mark")
	tSeenInRange  = i18n.New("範囲を選んでいる途中です (esc で範囲をやめてから v)", "a range is being picked (esc drops it, then v)")
	tSeenMoved    = i18n.New("差分が変わりました。読み直しました", "the diff changed: it was read again")
	tSeenToFirst  = i18n.New("最後まで見たので、先頭の見ていないファイルへ移りました", "past the end: on the first file not seen")
	tSeenToLast   = i18n.New("先頭まで来たので、最後の見ていないファイルへ移りました", "past the top: on the last file not seen")
	tSeenOnlyThis = i18n.New("ほかに見ていないファイルはありません", "no other file is left to see")
	tSeenNoneLeft = i18n.New("見ていないファイルはありません", "no file is left to see")

	tTreeLeft         = i18n.New("ファイル %d ・ 残り %d", "Files %d · %d left")
	tTreeLeftShort    = i18n.New("残り %d/%d", "%d/%d left")
	tTreeAllSeen      = i18n.New("ファイル %d ・ 全部見た", "Files %d · all seen")
	tTreeAllSeenShort = i18n.New("全部見た (%d)", "all seen (%d)")
	tTreeMarked       = i18n.New("▸ %s", "▸ %s")
	tFilesSeen        = i18n.New("ファイル %d ・ 見た %d ・ 残り %d", "Files %d · %d seen, %d left")
	tFilesChanged     = i18n.New("見たあとに変わった %d", "%d changed since")
	tPanelLeft        = i18n.New("残り %d", "%d left")
	tPanelSeen        = i18n.New("✓ 見た", "✓ seen")
	tPanelChanged     = i18n.New("↻ 見たあとに変わった", "↻ changed since seen")
)
