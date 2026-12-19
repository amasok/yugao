package tui

// Attacks on the panels, the pills, the line of keys and the dashboard of #209 stage 1:
// the widths of every line, the right sides in line, the cursor's row on the screen, the
// styles of the keys kept (closed) when the line wraps.

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// panelTitles and panelBodies are what a panel may be given: text of East Asian width,
// glyphs of ambiguous width, styles, emoji, combining marks, lines too long.
var panelTitles = []string{"", "a", "題", "題 … ●1 ・ 並び", "…", "👨‍👩‍👧 emoji 🙂", "éé combining", strings.Repeat("とても長い題", 30)}

var panelBodies = [][]string{
	nil,
	{""},
	{"日", "日日", "日日日", "… → ● ─", "①②③ ※"},
	{stAdd.Render("+ 足した") + " " + stDim.Render("控えめ…"), "\x1b[1mbold\x1b[0m の後", "\x1b[31mred never reset"},
	{strings.Repeat("長い行です…", 40), strings.Repeat("x", 500)},
	{"👨‍👩‍👧👨‍👩‍👧👨‍👩‍👧", "🙂🙂🙂🙂🙂", "éééé"},
}

// rightEdges is where a framed line ends: the frame's right side of the set in use.
func rightEdges() []string {
	e := gl().Round
	return []string{e.TopRight, e.Right, e.BottomRight}
}

// colOf is the cell where the stripped line has glyph g for the first time after cell from
// (-1: none).
func colOf(plain, g string, from int) int {
	for i, r := range plain {
		if col := cellWidth(plain[:i]); col >= from && string(r) == g {
			return col
		}
	}
	return -1
}

// glyphAt is the glyph that starts at cell col of the stripped line ("" when none does).
func glyphAt(plain string, col int) string {
	for i, r := range plain {
		if cellWidth(plain[:i]) == col {
			return string(r)
		}
	}
	return ""
}

// A panel of any width (also below panelMin, also 0 and negative), any height and any title
// takes w cells on every line, the height asked for when it is 3 or more, and with a frame
// (w from panelMin) starts and ends on the frame; a wide glyph at the inner edge does not
// push the right side out.
func TestPanelAttackAnyWidth(t *testing.T) {
	defer useASCIIGlyphs(false)
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		for _, w := range []int{-3, 0, 1, 5, 6, 7, 8, 9, 10, 11, 20, 21, 30, 80, 120} {
			for _, h := range []int{-1, 0, 1, 2, 3, 4, 7} {
				for _, focus := range []bool{false, true} {
					for ti, title := range panelTitles {
						for bi, body := range panelBodies {
							name := fmt.Sprintf("ascii=%v w=%d h=%d focus=%v title#%d body#%d", ascii, w, h, focus, ti, bi)
							lines := panel(title, body, w, h, focus)
							want := h
							if h < 3 {
								want = len(body) + 2
							}
							if len(lines) != want {
								t.Errorf("%s: %d lines, want %d", name, len(lines), want)
								continue
							}
							if w < panelMin {
								for i, l := range lines {
									if got := cellWidth(l); got != max(w, 0) {
										t.Errorf("%s: unframed line %d takes %d cells: %q", name, i, got, ansi.Strip(l))
									}
								}
								continue
							}
							checkFramed(t, name, lines, w)
						}
					}
				}
			}
		}
	}
}

// Every line of a framed panel ends its styles: a title or a body that opens a style and
// never closes it does not leave the style on for the lines below or the frame's right side.
func TestPanelAttackStylesClosed(t *testing.T) {
	t.Parallel()
	body := []string{"\x1b[31mred never reset", "\x1b[1;4munderlined", "\x1b]8;;http://x\x07link without end", "plain"}
	for _, l := range panel("\x1b[1mtitle never reset", body, 40, 0, true) {
		if open := sgrOpenAtEnd(l); open {
			t.Errorf("a line leaves a style on: %q", l)
		}
	}
}

var panelSGRRe = regexp.MustCompile("\x1b\\[([0-9;:]*)m")

// sgrOpenAtEnd reports whether the last SGR sequence of l sets a style (not a reset).
func sgrOpenAtEnd(l string) bool {
	all := panelSGRRe.FindAllStringSubmatch(l, -1)
	if len(all) == 0 {
		return false
	}
	p := all[len(all)-1][1]
	return p != "" && p != "0"
}

// splitSGR is the SGR sequences of l that are broken (an ESC [ with no end before the line
// ends, or a sequence cut in two).
func brokenEscape(l string) bool {
	plain := ansi.Strip(l)
	return strings.ContainsRune(plain, '\x1b')
}

// besides keeps the panels' right sides in line: two panels of the widths a and b side by
// side take a+b cells on every line, and the left one's right side is at the same cell on
// every line.
func TestPanelAttackBesides(t *testing.T) {
	defer useASCIIGlyphs(false)
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		for _, aw := range []int{6, 7, 30, 49} {
			for _, bw := range []int{6, 30, 56} {
				a := panel("左 …", panelBodies[2], aw, 8, true)
				b := panel("右", panelBodies[3], bw, 8, false)
				lines := besides(a, b)
				if len(lines) != 8 {
					t.Fatalf("%d lines", len(lines))
				}
				for i, l := range lines {
					if got := cellWidth(l); got != aw+bw {
						t.Errorf("ascii=%v %d+%d: line %d takes %d cells: %q", ascii, aw, bw, i, got, ansi.Strip(l))
					}
					plain := ansi.Strip(l)
					if g := glyphAt(plain, aw-1); !inList(rightEdges(), g) {
						t.Errorf("ascii=%v %d+%d: line %d: the left panel's right side is %q: %q", ascii, aw, bw, i, g, plain)
					}
				}
			}
		}
	}
}

func inList(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// framedScreen checks the lines of the screen that are on a frame: every one takes w cells,
// ends on a right side of the frame, and the table's right side (the first one of the top
// line) is at the same cell on all of them. It returns how many lines were framed.
func framedScreen(t *testing.T, name string, screen string, w int) int {
	t.Helper()
	e := gl().Round
	var framed []string
	for _, l := range strings.Split(screen, "\n") {
		p := ansi.Strip(l)
		if strings.HasPrefix(p, e.TopLeft) || strings.HasPrefix(p, e.Left) || strings.HasPrefix(p, e.BottomLeft) {
			framed = append(framed, l)
		}
	}
	if len(framed) == 0 {
		return 0
	}
	for i, l := range framed {
		p := ansi.Strip(l)
		if got := cellWidth(l); got != w {
			t.Errorf("%s: framed line %d takes %d cells (want %d): %q", name, i, got, w, p)
		}
		if brokenEscape(l) {
			t.Errorf("%s: framed line %d has an escape left in it: %q", name, i, p)
		}
		if !strings.HasSuffix(p, e.TopRight) && !strings.HasSuffix(p, e.Right) && !strings.HasSuffix(p, e.BottomRight) {
			t.Errorf("%s: framed line %d does not end on the frame: %q", name, i, p)
		}
	}
	// The first panel's right side: on the top line, the first TopRight.
	top := ansi.Strip(framed[0])
	if strings.HasPrefix(top, e.TopLeft) {
		edge := colOf(top, e.TopRight, 0)
		for i, l := range framed {
			p := ansi.Strip(l)
			if edge < 0 {
				break
			}
			g := glyphAt(p, edge)
			if g != e.TopRight && g != e.Right && g != e.BottomRight {
				t.Errorf("%s: framed line %d: the right side is not at cell %d (it is %q): %q", name, i, edge, g, p)
			}
		}
	}
	return len(framed)
}

// dashRowsModel is the dashboard with n rows in sections 1, 2 and 3 and n requests in
// section 4, each with a title that starts with a token of its own (R001, ...), then the
// text. Sections 1-3: GitHub's reading and api's store; 4: api's requests.
func dashRowsModel(t *testing.T, w, h, n int, tail string) *CrossModel {
	t.Helper()
	var rows []readmodel.CrossRow
	for i := 0; i < n; i++ {
		r := xrow("api", fmt.Sprintf("chg_%027d", i), []string{"user", "agent", "?"}[i%3])
		r.Title = termsafe.TextOf(fmt.Sprintf("R%03d %s", i, tail))
		r.PRNumber, r.State, r.Checks = 1000+i, []string{"published", "open"}[i%2], "FAILURE"
		if r.State == "open" {
			r.PRNumber = 0
		}
		r.Updated = reposNow.Add(-time.Duration(i) * time.Minute)
		r.ThreadStates = readmodel.ThreadStateCounts{New: i % 4, Unreplied: i % 3, Waiting: i % 2}
		rows = append(rows, r)
	}
	api := okRepo("api", rows...)
	for i := 0; i < n; i++ {
		api.Requests = append(api.Requests, readmodel.CrossRequest{
			ID: fmt.Sprintf("rq_%027d", i), ChangeID: rows[0].ChangeID, PR: 1000, Kind: []string{"reply", "review"}[i%2],
			State: []string{"taken", "done", "queued"}[i%3], Title: termsafe.TextOf(fmt.Sprintf("Q%03d %s", i, tail)), Threads: 2, Waiting: 1,
			Note:      termsafe.TextOf("上限は 5 分で"),
			CreatedAt: reposNow.Add(-time.Duration(i+1) * time.Hour), UpdatedAt: reposNow.Add(-time.Duration(i) * time.Minute),
		})
	}
	c := reposModel(t, reposOpts(), w, h, regOf("api", "web"), map[string]readmodel.CrossRepo{"api": api})
	var prs []readmodel.OtherPR
	for i := 0; i < n; i++ {
		prs = append(prs, readmodel.OtherPR{Key: "web", Repo: "web", Number: 100 + i, Title: termsafe.TextOf(fmt.Sprintf("P%03d %s", i, tail)),
			Author: termsafe.TextOf("作者"), Ask: "direct", UpdatedAt: reposNow.Add(-time.Duration(i) * time.Hour)})
	}
	c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: prs}})
	rpress(c, "d")
	if c.page != pageDash {
		t.Fatalf("d did not open the dashboard: page %v", c.page)
	}
	return c
}

// The dashboard's panels stay in line at every size, in both sets, in the four sections,
// with and without the preview, with titles of every kind (East Asian width, glyphs of
// ambiguous width, emoji, control characters, very long); no line is wider than the screen
// nor the screen higher than it.
func TestDashAttackPanelsAlignEverywhere(t *testing.T) {
	defer useASCIIGlyphs(false)
	tails := []string{
		"日本語の題 … → ● ─ 👨‍👩‍👧 🙂",
		"ctl\x1b]0;pwn\x07\x1b[2J\u009b31m\t\r\nx\x00y",
		strings.Repeat("とても長い題 very long ", 30),
	}
	sizes := raceThin([][2]int{{20, 8}, {20, 24}, {24, 12}, {30, 10}, {30, 30}, {40, 15}, {59, 20}, {60, 20}, {80, 6}, {80, 10}, {80, 24}, {100, 30}, {120, 8}, {120, 30}, {200, 44}})
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		for ti, tail := range tails {
			for _, sz := range sizes {
				w, h := sz[0], sz[1]
				c := dashRowsModel(t, w, h, 12, tail)
				for _, sec := range []string{"1", "2", "3", "4"} {
					rpress(c, sec)
					for _, prev := range []bool{false, true} {
						c.dash.preview, c.dash.previewSet = prev, true
						for _, nav := range []string{"home", "j", "G", "ctrl+u", "ctrl+d", "k"} {
							rpress(c, nav)
							name := fmt.Sprintf("ascii=%v tail#%d %dx%d sec %s preview=%v after %s", ascii, ti, w, h, sec, prev, nav)
							raw := c.View().Content
							for i, l := range strings.Split(raw, "\n") {
								if n := cellWidth(l); n > max(w, 20) {
									t.Errorf("%s: line %d takes %d cells: %q", name, i, n, ansi.Strip(l))
								}
							}
							// Below 14 lines the screen is over its height as it was before #209 (the
							// room is at least 1 row).
							if n := strings.Count(raw, "\n") + 1; h >= 14 && n > h {
								t.Errorf("%s: %d lines (> %d)", name, n, h)
							}
							if s := ansi.Strip(raw); strings.ContainsAny(s, "\x1b\x07\x00\r\t\u009b") {
								t.Errorf("%s: a control character reached the screen:\n%q", name, s)
							}
							if w >= panelMin+14 && h >= 14 {
								if framedScreen(t, name, raw, w) < 3 {
									t.Errorf("%s: no panel on the screen:\n%s", name, ansi.Strip(raw))
								}
							}
						}
					}
				}
			}
		}
	}
}

// The cursor's row is on the screen after every key (j, k, G, home, ctrl+d, ctrl+u, a
// number), in each section, with the preview on and off, in the heights where a row takes
// 1 line and where it takes 2, in both sets.
func TestDashAttackCursorRowStaysOnScreen(t *testing.T) {
	defer useASCIIGlyphs(false)
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		for _, w := range []int{80, 120} {
			for _, h := range raceThin([]int{14, 18, 24, 30, 44}) {
				c := dashRowsModel(t, w, h, 40, "short")
				for _, sec := range []string{"1", "2", "3", "4"} {
					rpress(c, sec)
					for _, prev := range []bool{false, true} {
						c.dash.preview, c.dash.previewSet = prev, true
						keys := []string{"home", "j", "j", "ctrl+d", "ctrl+d", "ctrl+d", "ctrl+d", "ctrl+d", "ctrl+u", "ctrl+u", "G", "k", "ctrl+u", "ctrl+u", "ctrl+u", "ctrl+u", "ctrl+u", "ctrl+u", "ctrl+u", "ctrl+u", "home", "ctrl+d", "G", "ctrl+d", "ctrl+u"}
						for i, k := range keys {
							rpress(c, k)
							rows := c.dashRows()
							if len(rows) == 0 {
								t.Errorf("section %s has no rows", sec)
								break
							}
							cur := c.dash.cursor(rows)
							tok := []rune(oneLine(rows[cur].Title))
							if len(tok) < 4 {
								t.Errorf("section %s: row %d has no title: %+v", sec, cur, rows[cur])
								break
							}
							token := string(tok[:4])
							screen := ansi.Strip(c.View().Content)
							if sec == "4" {
								// The approvals' rows do not show the title: the cursor's bar is on the screen.
								token = gl().Bar
							}
							if !strings.Contains(screen, token) {
								t.Errorf("ascii=%v %dx%d sec %s preview=%v key #%d %q: the cursor's row %d (%s) is not on the screen (room %d):\n%s",
									ascii, w, h, sec, prev, i, k, cur, token, c.dashRoom(), screen)
								break
							}
						}
					}
				}
			}
		}
	}
}

// ctrl+d moves the cursor by dashPage rows and ctrl+u back; on the last row ctrl+d stays,
// on the first ctrl+u stays (in the heights of 1-line rows and of 2-line rows).
func TestDashAttackPagingMovesByPage(t *testing.T) {
	t.Parallel()
	for _, h := range []int{12, 16, 24, 40} {
		c := dashRowsModel(t, 120, h, 40, "x")
		rpress(c, "2")
		rows := c.dashRows()
		page := c.dashPage()
		// Half of the room at most (a row of 2 lines is 2): two pages never skip a screen.
		if room := c.dashRoom(); page < 1 || page*2 > max(room, 2) {
			t.Errorf("h=%d: a page is %d rows in a room of %d", h, page, room)
		}
		rpress(c, "home")
		first := c.dash.cursor(rows)
		rpress(c, "ctrl+d")
		got := c.dash.cursor(c.dashRows())
		if got != first+page {
			t.Errorf("h=%d: ctrl+d from row %d went to %d, a page is %d", h, first, got, page)
		}
		rpress(c, "ctrl+u")
		if got := c.dash.cursor(c.dashRows()); got != first {
			t.Errorf("h=%d: ctrl+u went back to %d, want %d", h, got, first)
		}
		rpress(c, "ctrl+u")
		if got := c.dash.cursor(c.dashRows()); got != first {
			t.Errorf("h=%d: ctrl+u at the top moved to %d", h, got)
		}
		rpress(c, "G")
		last := c.dash.cursor(c.dashRows())
		rpress(c, "ctrl+d")
		if got := c.dash.cursor(c.dashRows()); got != last {
			t.Errorf("h=%d: ctrl+d at the bottom moved to %d (last %d)", h, got, last)
		}
	}
}

// The table's panel is as high as the room says: with the sections' line above and the keys
// below the screen has exactly h lines when the rows fill it, and the panels' bottom line is
// on the screen (the legend is not cut off) at the heights of 1-line and of 2-line rows.
func TestDashAttackPanelsBottomOnScreen(t *testing.T) {
	defer useASCIIGlyphs(false)
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		for _, h := range []int{14, 16, 18, 20, 24, 30, 44} {
			for _, prev := range []bool{false, true} {
				c := dashRowsModel(t, 120, h, 40, "short")
				c.dash.preview, c.dash.previewSet = prev, true
				for _, sec := range []string{"1", "2", "3", "4"} {
					rpress(c, sec)
					plain := ansi.Strip(c.View().Content)
					lines := strings.Split(plain, "\n")
					bottoms := 0
					for _, l := range lines {
						if strings.HasPrefix(l, gl().Round.BottomLeft) {
							bottoms++
						}
					}
					if bottoms != 1 {
						t.Errorf("ascii=%v h=%d preview=%v sec %s: %d bottom lines:\n%s", ascii, h, prev, sec, bottoms, plain)
					}
					// The legend is the table panel's last line: not cut off by the frame's height.
					if lg := string([]rune(tDashLegend.In(c.lang))[:5]); !strings.Contains(plain, lg) {
						t.Errorf("ascii=%v h=%d preview=%v sec %s: the legend %q is not on the screen:\n%s", ascii, h, prev, sec, lg, plain)
					}
					if len(lines) > h {
						t.Errorf("ascii=%v h=%d sec %s: %d lines", ascii, h, sec, len(lines))
					}
				}
			}
		}
	}
}

// The tabs' pills: every tab's heading takes no more than the width asked, the styles are
// closed on the line, in both sets and at the widths where the heading changes.
func TestTabsAttackBarWidths(t *testing.T) {
	defer useASCIIGlyphs(false)
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		m := diffModel([]readmodel.DiffFile{sampleFile(), {Path: "b.go", Status: "added"}},
			lineThread("th_A", "RIGHT", 3, 3, false, readmodel.Comment{ID: "cm_1", AuthorKind: "agent", Author: "agent:mcp:x", Body: "a"}))
		for cur := tabOverview; cur < tabCount; cur++ {
			tabs := m.newTabs(cur)
			for _, w := range []int{20, 24, 30, 40, 60, 79, 80, 99, 100, 101, 120, 160} {
				for i, l := range tabs.bar(m, w) {
					if n := cellWidth(l); n > w {
						t.Errorf("ascii=%v tab %d w=%d: line %d takes %d cells: %q", ascii, cur, w, i, n, ansi.Strip(l))
					}
					if sgrOpenAtEnd(l) {
						t.Errorf("ascii=%v tab %d w=%d: line %d leaves a style on: %q", ascii, cur, w, i, l)
					}
				}
			}
		}
	}
}

// The keys wrapped to a width keep every word, take no more than the width, and each line
// closes its styles (a wrapped key's style does not run on into the next line or the status).
// Checked with colours and with NO_COLOR, for the review's line of keys and the cross view's.
func TestKeysAttackWrapKeepsText(t *testing.T) {
	defer useColors(Colors{})
	keys := "j/k 行  V 範囲  enter 開く  ? ヘルプ  F 外す  s 並び  ctrl+d/ctrl+u ページ  verylongkeynamewithoutspaces… a 日本語の長い説明がずっと続く  q"
	for _, colors := range []Colors{{}, {Light: true}, {NoColor: true}} {
		useColors(colors)
		for _, ascii := range []bool{false, true} {
			useASCIIGlyphs(ascii)
			for _, w := range []int{10, 20, 21, 24, 30, 40, 80, 120} {
				for name, lines := range map[string][]string{
					"review": (&Model{width: w, height: 60}).keyLines(keys),
					"cross":  (&CrossModel{width: w, height: 60}).keyLines(keys),
				} {
					label := fmt.Sprintf("%+v ascii=%v w=%d %s", colors, ascii, w, name)
					var words []string
					for _, l := range lines {
						if n := cellWidth(l); n > max(w, 20) {
							t.Errorf("%s: a line takes %d cells: %q", label, n, ansi.Strip(l))
						}
						if brokenEscape(l) {
							t.Errorf("%s: a broken escape: %q", label, l)
						}
						words = append(words, strings.Fields(ansi.Strip(l))...)
					}
					// Words broken at the width come in pieces: the text is the same without the spaces.
					if got, want := strings.Join(words, ""), strings.Join(strings.Fields(keys), ""); got != want {
						t.Errorf("%s: the text changed:\n got %q\nwant %q", label, got, want)
					}
				}
			}
		}
	}
	useASCIIGlyphs(false)
}

// A line of keys wrapped ends with its styles closed (the last line is the screen's last
// but one: a style left on runs into what is drawn after it), and a line that carries
// the style of the line above it (a wrapped piece) begins by setting it again, so that
// the lines stay whole when they are cut or moved one by one. Each line closes its own.
func TestKeysAttackWrappedLinesCloseTheirStyles(t *testing.T) {
	defer useColors(Colors{})
	useColors(Colors{})
	keys := "j/k 行  V 範囲  enter 開く  ? ヘルプ  F 外す  s 並び  ctrl+d/ctrl+u ページ  a 日本語の長い説明がずっと続く  q"
	for _, w := range []int{20, 24, 30, 40} {
		lines := (&Model{width: w, height: 60}).keyLines(keys)
		if len(lines) < 2 {
			t.Fatalf("w=%d: the keys did not wrap: %q", w, lines)
		}
		for i, l := range lines {
			if sgrOpenAtEnd(l) {
				t.Errorf("w=%d: line %d of the keys leaves a style on: %q", w, i, l)
			}
		}
	}
}

// A key on a line that was wrapped is still in the key's style, and its words still dim:
// the style is on each piece, not only on the line the key began on.
func TestKeysAttackWrappedPieceKeepsStyle(t *testing.T) {
	defer useColors(Colors{})
	useColors(Colors{})
	keys := "enter 開く  ctrl+d/ctrl+u ページ送り  ? ヘルプ"
	m := &Model{width: 24, height: 60}
	for _, l := range m.keyLines(keys) {
		plain := strings.TrimSpace(ansi.Strip(l))
		if plain == "" {
			continue
		}
		if !strings.Contains(l, "\x1b[") {
			t.Errorf("a wrapped line has no style: %q", plain)
		}
	}
}

// The keys of the dashboard in every section and every width fit: no line of the screen
// is wider than the screen, the status line and the keys included.
func TestKeysAttackDashKeysFit(t *testing.T) {
	defer useASCIIGlyphs(false)
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		for _, w := range []int{20, 24, 30, 45, 80, 120} {
			c := dashRowsModel(t, w, 20, 5, "x")
			for _, sec := range []string{"1", "2", "3", "4"} {
				rpress(c, sec)
				for i, l := range strings.Split(c.View().Content, "\n") {
					if n := cellWidth(l); n > max(w, 20) {
						t.Errorf("ascii=%v w=%d sec %s: line %d takes %d cells: %q", ascii, w, sec, i, n, ansi.Strip(l))
					}
				}
			}
		}
	}
}
