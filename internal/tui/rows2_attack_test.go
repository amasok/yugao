package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The lists of rows of 2 lines (#206) on screens of every size: no line wider than the
// screen, no more lines than its height, the cursor's row whole (its bar on every line of
// it) after every move, and no control character from GitHub on any line.

const evilText = "ev\x1b]0;pwn\x07il\x1b[31m red\x1b[0m\rcr\ttab\u202eRTL"

// roomy is a screen on which the key help leaves room for rows (a low or narrow one fills
// itself with the help, as on main).
func roomy(w, h int) bool { return (w >= 80 && h >= 10) || h >= 24 }

// rowsScreen fails on a line wider than w, more than h lines, and a control character.
func rowsScreen(t *testing.T, raw string, w, h int, how string) []string {
	t.Helper()
	lines := strings.Split(raw, "\n")
	// A screen of 20 cells wraps the key help over more lines than a low one has (as on main).
	if len(lines) > h && roomy(w, h) {
		t.Fatalf("%s: %d lines in %d:\n%s", how, len(lines), h, ansi.Strip(raw))
	}
	for i, l := range lines {
		if sw := ansi.StringWidth(l); sw > w {
			t.Fatalf("%s: line %d is %d wide in %d: %q", how, i, sw, w, ansi.Strip(l))
		}
	}
	// Only styles (CSI ... m) may be in the screen: no OSC, no bell, no CR, no bidi.
	for _, bad := range []string{"\x1b]", "\x07", "\r", "\u202e", "\t"} {
		if strings.Contains(raw, bad) {
			t.Fatalf("%s: %q on the screen:\n%s", how, bad, ansi.Strip(raw))
		}
	}
	return lines
}

// bars is how many lines of lines carry the cursor's bar, and the index of the first.
func bars(lines []string) (n, first int) {
	first = -1
	for i, l := range lines {
		if strings.HasPrefix(ansi.Strip(l), "▌") || strings.Contains(ansi.Strip(l), "▌") {
			if first < 0 {
				first = i
			}
			n++
		}
	}
	return n, first
}

func listModelOf(w, h, n int) *Model {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	m := New(context.Background(), Options{Poll: -1, Now: func() time.Time { return now }})
	m.width, m.height = w, h
	var items []readmodel.BoardItem
	for i := 0; i < n; i++ {
		it := item(fmt.Sprintf("chg_%d", i), fmt.Sprintf("feat/%d-%s", i, evilText), "user", "open", now.Add(-time.Duration(i)*time.Minute))
		it.Head = termsafe.TextOf(fmt.Sprintf("feat/%d-%s", i, evilText))
		it.Title = termsafe.TextOf(fmt.Sprintf("title %d %s", i, evilText))
		if i%3 == 1 {
			it.PRNumber, it.State = 100+i, "published"
			it.GH = &readmodel.GHBoard{State: "OPEN", Author: termsafe.TextOf("al\x1b[2mice\x07")}
		}
		items = append(items, it)
	}
	m.gotBoard(items)
	return m
}

// The list of changes: sizes around the boundary of 2 lines (room 7 and 8), narrow and low
// screens, the cursor moved by every key; the cursor's row always shows whole.
func TestAttackListRowsEverySize(t *testing.T) {
	t.Parallel()
	for _, w := range []int{20, 33, 80, 120} {
		for h := 6; h <= 40; h++ {
			m := listModelOf(w, h, 12)
			for _, k := range []string{"", "j", "j", "j", "ctrl+d", "ctrl+d", "ctrl+f", "G", "ctrl+u", "ctrl+b", "k", "gg", "G", "k", "k"} {
				if k != "" {
					press(m, k)
				}
				how := fmt.Sprintf("w%d h%d key %q", w, h, k)
				lines := rowsScreen(t, m.render(), w, h, how)
				n, first := bars(lines)
				if n < 1 || n > 2 {
					t.Fatalf("%s: %d lines carry the bar:\n%s", how, n, screenOf(m))
				}
				if n == 1 && first+1 < len(lines) && strings.HasPrefix(strings.TrimRight(ansi.Strip(lines[first+1]), " "), "    ") && h >= 14 {
					// 1 line is only for a list too low for 2 lines.
					t.Fatalf("%s: the cursor's row shows only its first line:\n%s", how, screenOf(m))
				}
			}
		}
	}
}

// The switch from 2 lines to 1 is at room 8 of the list: the same changes show on 2 lines
// at the height where 4 rows of 2 fit and on 1 line one line lower.
func TestAttackListRowsSwitchAtRoom8(t *testing.T) {
	t.Parallel()
	seenTall, seenShort := false, false
	for h := 6; h <= 40; h++ {
		m := listModelOf(120, h, 12)
		l := m.stack[0].(*listView)
		room := m.room(l.keys(m))
		lines := rowsScreen(t, m.render(), 120, h, fmt.Sprintf("h%d", h))
		second := 0
		for _, ln := range lines {
			p := unframed(ansi.Strip(ln)) // the list is in a panel (#209)
			if strings.HasPrefix(p, "                 ") && strings.Trim(p, " "+gl().Round.Right) != "" {
				second++
			}
		}
		if tallRows(room) != (second > 0) {
			t.Errorf("h%d room %d: %d second lines", h, room, second)
		}
		seenTall, seenShort = seenTall || second > 0, seenShort || second == 0
	}
	if !seenTall || !seenShort {
		t.Errorf("the heights did not cross the boundary")
	}
}

// The filter's line takes one line of the room: the page of ctrl+d and the view agree, and
// a filter that matches nothing shows its word.
func TestAttackListRowsFilter(t *testing.T) {
	t.Parallel()
	for _, h := range []int{9, 10, 11, 12, 13, 20} {
		m := listModelOf(80, h, 12)
		press(m, "/")
		press(m, "t", "i", "t", "enter")
		for _, k := range []string{"G", "ctrl+u", "ctrl+d", "ctrl+d", "k"} {
			press(m, k)
			how := fmt.Sprintf("h%d key %q", h, k)
			lines := rowsScreen(t, m.render(), 80, h, how)
			if n, _ := bars(lines); n < 1 {
				t.Fatalf("%s: the cursor is not shown:\n%s", how, screenOf(m))
			}
		}
		press(m, "/")
		press(m, "z", "z", "z", "z", "enter")
		rowsScreen(t, m.render(), 80, h, "no match")
	}
}

// The dashboard on every size, in every section: the cursor's row whole after every move,
// and nothing from GitHub's strings on a second line.
func TestAttackDashRowsEverySize(t *testing.T) {
	t.Parallel()
	for _, w := range []int{20, 40, 80, 120, 200} {
		for _, h := range raceThin(ints(8, 36)) {
			c := dashModel(t, w, h)
			var prs []readmodel.OtherPR
			for i := 0; i < 14; i++ {
				prs = append(prs, readmodel.OtherPR{Key: "web", Repo: "web", Number: 300 + i,
					Title: termsafe.TextOf(fmt.Sprintf("t%d %s", i, evilText)), Author: termsafe.TextOf("bob" + evilText),
					Ask: "direct", UpdatedAt: reposNow.Add(-time.Duration(i) * time.Hour)})
			}
			c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: prs}})
			for _, sec := range []string{"1", "2", "3", "4"} {
				rpress(c, sec)
				for _, k := range []string{"j", "j", "j", "ctrl+d", "ctrl+d", "G", "ctrl+u", "k", "g", "G", "ctrl+b", "ctrl+f"} {
					rpress(c, k)
					how := fmt.Sprintf("w%d h%d sec %s key %q", w, h, sec, k)
					lines := rowsScreen(t, c.View().Content, w, h, how)
					rows := c.dashRows()
					if len(rows) == 0 {
						continue
					}
					if n, _ := bars(lines); n < 1 && roomy(w, h) && h >= 16 {
						t.Fatalf("%s: the cursor's row is not shown (%d rows):\n%s", how, len(rows), crossScreen(c))
					}
				}
			}
		}
	}
}

// With room for 2 lines the cursor's row of sections 1-3 shows both its lines, after every
// move, and the first row on the screen starts with its first line.
func TestAttackDashRowsTallCursorWhole(t *testing.T) {
	t.Parallel()
	for _, h := range []int{30, 33, 36, 40} {
		c := dashModel(t, 120, h)
		var prs []readmodel.OtherPR
		for i := 0; i < 20; i++ {
			prs = append(prs, readmodel.OtherPR{Key: "web", Repo: "web", Number: 300 + i, Title: termsafe.TextOf(fmt.Sprintf("t%d", i)),
				Author: "bob", Ask: "direct", UpdatedAt: reposNow.Add(-time.Duration(i) * time.Hour)})
		}
		c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: prs}})
		rpress(c, "1")
		for step := 0; step < 30; step++ {
			k := []string{"j", "j", "j", "ctrl+d", "k", "ctrl+u", "G", "k", "ctrl+f", "g"}[step%10]
			rpress(c, k)
			lines := rowsScreen(t, c.View().Content, 120, h, fmt.Sprintf("h%d key %q", h, k))
			n, _ := bars(lines)
			if n != 2 {
				t.Fatalf("h%d key %q: %d lines of the cursor's row:\n%s", h, k, n, crossScreen(c))
			}
			// The top of the rows (the line under the blank one below the sections) is a first line.
			var body []string
			for _, l := range lines {
				if p := ansi.Strip(l); strings.Contains(p, "#") || strings.Contains(p, "▌") {
					body = append(body, p)
				}
			}
			if len(body) > 0 && strings.HasPrefix(body[0], "                ") {
				t.Fatalf("h%d key %q: the rows start on a second line:\n%s", h, k, crossScreen(c))
			}
		}
	}
}

// onScreenRows is how many items of 2 lines (first lines) the screen shows.
func onScreenRows(lines []string, marker string) int {
	// Only the rows shown whole (a first line and the second under it); one cut by the
	// bottom of the screen is not counted.
	n := 0
	for i, l := range lines {
		if strings.Contains(ansi.Strip(l), marker) && i+1 < len(lines) && strings.Contains(ansi.Strip(lines[i+1]), "feat/") {
			n++
		}
	}
	return n
}

// ctrl+f moves a screen of rows and ctrl+d half of one, a row of 2 lines counted as 2: from
// the top of a long list the cursor lands on the row just below the screen's rows.
func TestAttackListPageKeysCountTwoLines(t *testing.T) {
	t.Parallel()
	for _, h := range []int{16, 24, 30, 40} {
		m := listModelOf(120, h, 40)
		rows := onScreenRows(strings.Split(ansi.Strip(m.render()), "\n"), "title ")
		if rows < 3 || rows > 20 {
			t.Fatalf("h%d: %d rows on the screen:\n%s", h, rows, screenOf(m))
		}
		press(m, "ctrl+d")
		if got := listCursorTitle(t, m); got != max(rows/2, 1) {
			t.Errorf("h%d: ctrl+d went to row %d, want %d (%d rows show)", h, got, max(rows/2, 1), rows)
		}
		press(m, "ctrl+u")
		press(m, "ctrl+f")
		if got := listCursorTitle(t, m); got != rows {
			t.Errorf("h%d: ctrl+f went to row %d, want %d", h, got, rows)
		}
	}
}

// listCursorTitle is the number in the title of the row under the cursor.
func listCursorTitle(t *testing.T, m *Model) int {
	t.Helper()
	for _, l := range bodyLines(m.render()) { // the list is in a panel (#209)
		if strings.HasPrefix(l, "▌") {
			var n int
			if i := strings.Index(l, "title "); i >= 0 {
				if _, err := fmt.Sscanf(l[i:], "title %d", &n); err == nil {
					return n
				}
			}
		}
	}
	t.Fatalf("no cursor row:\n%s", screenOf(m))
	return -1
}

// ctrl+d on the dashboard moves a quarter of the room in lines in rows of 2 lines (half of
// the rows that show), and half of it in rows of 1.
func TestAttackDashPageKeysCountTwoLines(t *testing.T) {
	t.Parallel()
	for _, h := range []int{14, 20, 26, 32, 40} {
		c := dashModel(t, 120, h)
		var prs []readmodel.OtherPR
		for i := 0; i < 40; i++ {
			prs = append(prs, readmodel.OtherPR{Key: "web", Repo: "web", Number: 300 + i, Title: termsafe.TextOf(fmt.Sprintf("t%d", i)),
				Author: "bob", Ask: "direct", UpdatedAt: reposNow.Add(-time.Duration(i) * time.Minute)})
		}
		c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: prs}})
		rpress(c, "1", "g")
		room := c.dashRoom()
		want := max(room/2, 1)
		if tallRows(room) {
			want = max(room/4, 1)
		}
		cur := c.dash.cursor(c.dashRows())
		rpress(c, "ctrl+d")
		if got := c.dash.cursor(c.dashRows()) - cur; got != want {
			t.Errorf("h%d room %d: ctrl+d moved %d rows, want %d", h, room, got, want)
		}
	}
}

// With room for 2 lines, a repository's row shows both after every move.
func TestAttackReposRowsTallCursorWhole(t *testing.T) {
	t.Parallel()
	var names []string
	for i := 0; i < 14; i++ {
		names = append(names, fmt.Sprintf("repo%02d", i))
	}
	read := map[string]readmodel.CrossRepo{}
	for i, n := range names {
		if i%4 != 3 {
			read[n] = okRepo(n, xrow(n, fmt.Sprintf("chg_%02d00000000000000000000000", i), "user"))
		}
	}
	for _, h := range []int{17, 18, 19, 20, 22, 25, 30, 36} {
		c := reposModel(t, reposOpts(), 120, h, regOf(names...), read)
		c.reposOpen = true // no repository folded away: the rows scroll
		for _, k := range []string{"j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "j", "ctrl+d", "k", "G", "k", "k", "ctrl+u", "ctrl+f", "g", "J"} {
			rpress(c, k)
			lines := rowsScreen(t, c.View().Content, 120, h, k)
			n, first := bars(lines)
			if n == 0 || !strings.Contains(ansi.Strip(lines[first]), "repo") {
				continue // the folded row has 1 line
			}
			if n != 2 {
				t.Fatalf("h%d key %q: %d lines of the cursor's row:\n%s", h, k, n, crossScreen(c))
			}
		}
	}
}

// The dashboard with the preview beside it (p, wide enough): the left part and the preview
// together stay in the width.
func TestAttackDashRowsWithPreview(t *testing.T) {
	t.Parallel()
	for _, w := range []int{81, 100, 120, 160} {
		for _, h := range []int{14, 24, 40} {
			c := dashModel(t, w, h)
			rpress(c, "p")
			for _, k := range []string{"", "j", "G", "k"} {
				if k != "" {
					rpress(c, k)
				}
				rowsScreen(t, c.View().Content, w, h, fmt.Sprintf("w%d h%d key %q", w, h, k))
			}
		}
	}
}

// Screen 1 (the repositories) with many repositories: the same invariants, the filter
// too.
func TestAttackReposRowsEverySize(t *testing.T) {
	t.Parallel()
	var names []string
	for i := 0; i < 14; i++ {
		names = append(names, fmt.Sprintf("repo%02d", i))
	}
	for _, w := range []int{20, 40, 80, 120} {
		for h := 8; h <= 36; h++ {
			read := map[string]readmodel.CrossRepo{}
			for i, n := range names {
				if i%2 == 0 {
					r := xrow(n, fmt.Sprintf("chg_%02d00000000000000000000000", i), "user")
					r.Head = termsafe.TextOf("feat/" + evilText)
					r.Title = termsafe.TextOf(evilText)
					read[n] = okRepo(n, r)
				}
			}
			c := reposModel(t, reposOpts(), w, h, regOf(names...), read)
			for _, k := range []string{"j", "j", "ctrl+d", "ctrl+d", "G", "ctrl+u", "k", "g", "G", "ctrl+b", "ctrl+f"} {
				rpress(c, k)
				how := fmt.Sprintf("w%d h%d key %q", w, h, k)
				lines := rowsScreen(t, c.View().Content, w, h, how)
				if n, _ := bars(lines); n < 1 && roomy(w, h) {
					t.Fatalf("%s: the cursor's row is not shown:\n%s", how, crossScreen(c))
				}
			}
			typeFilter(c, "repo1")
			lines := rowsScreen(t, c.View().Content, w, h, fmt.Sprintf("w%d h%d filtered", w, h))
			if n, _ := bars(lines); n < 1 && roomy(w, h) {
				t.Fatalf("w%d h%d filtered: the cursor is not shown:\n%s", w, h, crossScreen(c))
			}
		}
	}
}
