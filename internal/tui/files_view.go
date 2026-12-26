package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Files.

// filesView is the file list of the diff shown (a view, view.go). cur is the file
// under the cursor.
type filesView struct {
	cur int
}

// title is how many files there are, and how many were seen and are left (file_seen.go),
// those changed since on the right, with whether w hides spaces (diff_space.go).
func (*filesView) title(m *Model) string {
	sd := m.shown()
	if sd == nil {
		return tFilesTitle.In(m.lang)
	}
	all, left, changed := m.seenCount()
	s := tTreeTitle.F(m.lang, len(sd.Files))
	var right []string
	if m.seenShown() && all > 0 {
		s = tFilesSeen.F(m.lang, len(sd.Files), all-left, left)
		if changed > 0 {
			right = append(right, tFilesChanged.F(m.lang, changed))
		}
	}
	if t := m.spaceFilesTitle(); t != "" {
		right = append(right, t)
	}
	if len(right) == 0 {
		return s
	}
	return spread(s, stWarn.Render(strings.Join(right, tSep.In(m.lang))), max(m.width, 20)-1)
}

func (*filesView) keys(m *Model) string {
	if m.seenTakes() {
		return hintJoin(m.lang, tKeyToFile, tKeySeeOrNot, tKeyUnseen)
	}
	return tKeyToFile.In(m.lang)
}

func (*filesView) help(m *Model) []string { return helpOf(m, tFilesHelp) }

func (fv *filesView) lines(m *Model, w, room int) []string {
	sd := m.shown()
	if sd == nil {
		return []string{tListLoading.In(m.lang)}
	}
	// On a screen with room, a file takes 2 lines (#206): its letter and path (from where
	// it was moved), then dim its counts and its unresolved threads.
	tall := tallRows(room)
	h := 1
	if tall {
		h = 2
	}
	marked, sp := m.seenShown(), m.spaces()
	off := 0
	return uniformView(len(sd.Files), h, &off, fv.cur, room, w-1, true, func(i int) []string {
		f := sd.Files[i]
		add, del := fileStats(f)
		if sd == m.diff {
			add, del = m.fileStat(i)
		}
		stats := "+" + itoa(add) + " -" + itoa(del)
		if f.Binary {
			stats = tBinary.In(m.lang)
		}
		if s := m.spaceMark(sp, i); s != "" {
			stats += "  " + s
		}
		unresolved := ""
		if n := m.unresolvedIn(f.Path); n > 0 {
			unresolved = tListUnresolved.F(m.lang, n)
		}
		p := oneLine(f.Path)
		if f.OldPath != "" {
			p = oneLine(f.OldPath) + " " + gl().RightArrow + " " + p
		}
		name, indent := "  "+statusLetter(f.Status)+" "+p, "    "
		if marked {
			name, indent = " "+m.seenMark(&f)+" "+m.seenName(&f, statusLetter(f.Status)+" "+p), "     "
		}
		if tall {
			return []string{cut(name, w-1), metaLine(indent, w-1, stats, unresolved)}
		}
		extra := stats
		if unresolved != "" {
			extra += "  " + unresolved
		}
		return []string{spread(name, extra, w-1)}
	})
}

func (fv *filesView) key(m *Model, s string) tea.Cmd {
	n := 0
	if sd := m.shown(); sd != nil {
		n = len(sd.Files)
	}
	switch s {
	case "q", "esc":
		m.pop()
	case "@":
		return m.openAskOn("", askSpot{})
	case "j", "down":
		fv.cur = min(fv.cur+1, max(n-1, 0))
	case "k", "up":
		fv.cur = max(fv.cur-1, 0)
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b":
		fv.cur = pageMove(fv.cur, n, m.room(fv.keys(m)), s)
	case "home":
		fv.cur = 0
	case "G":
		fv.cur = max(n-1, 0)
	case "v":
		fv.cur = max(min(fv.cur, n-1), 0) // (fewer files since it was moved)
		return m.toggleSeen(fv.cur, false)
	case "w":
		return m.toggleSpaces()
	case "]v", "[v":
		if i := m.stepUnseen(fv.cur, s); i >= 0 {
			fv.cur = i
		}
	case "enter":
		if n == 0 {
			return nil
		}
		m.pop()
		m.gotoFile(fv.cur)
	}
	return nil
}
