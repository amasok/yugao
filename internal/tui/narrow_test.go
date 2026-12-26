package tui

import (
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// What a narrow screen keeps of its lines: the way back and out, what is said of a mark, the
// legends whole.

// The keys' line of the diff with spaces hidden keeps w, how they come back, at 60 cells;
// with room for all, nothing is dropped.
func TestNarrowDiffKeepsSpaceBack(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, tc := range hintCasesSeen() {
			if !strings.HasPrefix(tc.name, "spaces hidden") {
				continue
			}
			for _, w := range []int{60, 80} {
				_, keys := openLines(tc.make(t, l, w, 30))
				if !strings.Contains(keys, tKeySpaceBack.In(l)) || !strings.HasSuffix(keys, tKeysAll.In(l)) || cellWidth(keys) > w {
					t.Errorf("%s, %s, %d cells: %q", tc.name, l, w, keys)
				}
			}
		}
	}
	// A search takes two places of the six: w stays.
	m, _, _ := seenModel(120, 30, spaceFiles())
	seenKeys(m, "w", "/", "b", "enter")
	if _, keys := openLines(m); !strings.Contains(keys, "esc 検索をやめる") || !strings.Contains(keys, "w 空白を戻す") {
		t.Errorf("while searching: %q", keys)
	}
}

// What v and w say is not cut, beside the place H goes back to or not: how to take the mark
// off, how many lines were hidden and how to have them back stay as far as they can.
func TestNarrowSeenSaidWhole(t *testing.T) {
	t.Parallel()
	const short, long = "upload.go", "internal_upload_retry_handler.go"
	for _, tc := range []struct {
		l    i18n.Lang
		w    int
		name string
		back bool
		// of v, of w, and of v with spaces hidden
		seen, hid, seenHid string
	}{
		{i18n.Ja, 60, short, false, "✓ upload.go を見た ・ 残り 3 ・ ]v で次へ ・ v で外す", "空白を隠しました ・ ここ 4 行 ・ 全体 5 行 (w で戻す)", "✓ upload.go を見た ・ 残り 3 ・ 隠れた空白 4 行"},
		{i18n.Ja, 60, short, true, "✓ upload.go を見た ・ 残り 3 ・ v で外す", "空白を隠しました ・ 全体 5 行 (w で戻す)", "✓ upload.go を見た ・ 隠れた空白 4 行"},
		{i18n.Ja, 60, long, false, "✓ internal_uploa… を見た ・ 残り 3 ・ ]v で次へ ・ v で外す", "空白を隠しました ・ ここ 4 行 ・ 全体 5 行 (w で戻す)", "✓ internal_upload_retr… を見た ・ 残り 3 ・ 隠れた空白 4 行"},
		{i18n.Ja, 80, short, true, "✓ upload.go を見た ・ 残り 3 ・ ]v で次へ ・ v で外す", "空白を隠しました ・ ここ 4 行 ・ 全体 5 行 (w で戻す)", "✓ upload.go を見た ・ 残り 3 ・ 隠れた空白 4 行"},
		{i18n.En, 60, short, true, "✓ upload.go seen · 3 left · v takes it off", "spaces hidden · lines: 5 in all (w shows)", "✓ upload.go seen · 3 left · spaces hidden: 4"},
	} {
		files := spaceFiles()
		files[0].Path = termsafe.Text("a/" + tc.name)
		m, _, _ := seenModel(tc.w, 30, files)
		m.lang, m.opt.BackFromOverview = tc.l, tc.back
		says := func(want string) {
			t.Helper()
			line, _ := openLines(m)
			line, _, _ = strings.Cut(line, " H ← ")
			if got := strings.TrimSpace(line); got != want {
				t.Errorf("%s, %d cells, %s, back %v: %q\nwant %q", tc.l, tc.w, tc.name, tc.back, got, want)
			}
		}
		seenKeys(m, "v")
		says(tc.seen)
		seenKeys(m, "v", "w")
		says(tc.hid)
		seenKeys(m, "v")
		says(tc.seenHid)
	}
}

// Whatever the width from 60 on, the language and the place of H, no line said of v or w ends
// in "…", with all the files seen and in a range too.
func TestNarrowSeenNeverCut(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for w := 60; w <= 130; w += 5 {
			for _, back := range []bool{false, true} {
				m, _, _ := seenModel(w, 30, spaceFiles()[:2])
				m.lang, m.opt.BackFromOverview = l, back
				check := func(what string) {
					t.Helper()
					line, _ := openLines(m)
					line, _, _ = strings.Cut(line, " H ← ")
					if line = strings.TrimSpace(line); line == "" || strings.HasSuffix(line, "…") {
						t.Errorf("%s, %d cells, back %v, %s: %q", l, w, back, what, line)
					}
				}
				for _, k := range []string{"v", "v", "w", "v", "]", "v", "w", "v", "v"} {
					seenKeys(m, k)
					if k == "]" {
						seenKeys(m, "v")
						continue
					}
					check(k)
				}
				msg := fileSeenMsg{key: m.diff.Files[0].PathKey, seen: true, name: "upload.go", mode: app.RangeSinceReview}
				m.dview.rng.mode, m.dview.rng.diff = app.RangeSinceReview, m.diff
				m.setStatus(m.seenSaid(msg))
				check("in a range")
			}
		}
	}
}

// The marks of the diff and of the list of files are whole in ? at 80 cells.
func TestNarrowHelpMarksWhole(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, v := range []view{&diffView{}, &filesView{}} {
			m, _, _ := seenModel(80, 90, spaceFiles())
			m.lang = l
			if _, ok := v.(*filesView); ok {
				m.pushView(v)
			}
			seenKeys(m, "?")
			s := screenOf(m)
			marks := 0
			for _, line := range v.help(m) {
				if !strings.ContainsAny(line, "✓↻⋯▾▸▍") && !strings.Contains(line, " ~ ") {
					continue
				}
				marks++
				if !strings.Contains(s, strings.TrimSpace(line)) {
					t.Errorf("%T, %s: cut: %q", v, l, line)
				}
			}
			if marks == 0 {
				t.Errorf("%T, %s: no marks", v, l)
			}
		}
	}
}

// The stacks' legend is whole beside the preview at 120 cells, and in fewer words at 60.
func TestNarrowStackLegend(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		l    i18n.Lang
		w    int
		want string
	}{
		{i18n.En, 120, "┆ joined by base only  faint: in another section (not counted)  "},
		{i18n.Ja, 120, "┆ 点線: base でつないだだけ  薄い行: ほかのセクションの段 (数えない)  "},
		{i18n.En, 60, "┆ joined by base only  faint: in another section  "},
		{i18n.Ja, 60, "┆ base でつないだだけ  薄い行: ほかのセクション  "},
	} {
		c := stackLocalModel(t, tc.w, 30)
		c.lang = tc.l
		if tc.w == 120 {
			c.dash.preview, c.dash.previewSet = true, true
		}
		rpress(c, "2")
		if s := crossScreen(c); !strings.Contains(s, tc.want) {
			t.Errorf("%s, %d cells: no %q:\n%s", tc.l, tc.w, tc.want, s)
		}
	}
}

// With a layer to be stacked again and one whose base changed, the legend's ⚠ says both.
func TestLegendWarnOfBoth(t *testing.T) {
	t.Parallel()
	stale := readmodel.DashRow{Stack: &readmodel.Stack{Layers: []readmodel.StackLayer{{Stale: "x"}}}}
	moved := readmodel.DashRow{Change: &readmodel.CrossRow{BaseMoved: &readmodel.BaseMoved{}}}
	for _, rows := range [][]readmodel.DashRow{{stale, moved}, {moved, stale},
		{{Stack: &readmodel.Stack{Layers: []readmodel.StackLayer{{Stale: "x"}, {BaseMoved: true}}}}}} {
		if x, ok := legendWarn(rows); !ok || x.name != tShortBothWarn {
			t.Errorf("both: %q, %v", x.name.In(i18n.Ja), ok)
		}
	}
	if x, ok := legendWarn([]readmodel.DashRow{stale}); !ok || x.name != tShortRestack {
		t.Errorf("one to stack again: %q, %v", x.name.In(i18n.Ja), ok)
	}
	for l, want := range map[i18n.Lang]string{i18n.Ja: "◆提案 ⚠積み直し・base ", i18n.En: "◆proposal ⚠restack, base "} {
		for _, w := range []int{60, 80, 120} {
			c := stackModel(t, w, 30, true, true)
			c.lang = l
			for _, r := range c.repos {
				for i := range r.Rows {
					if r.Rows[i].PRNumber == 364 {
						r.Rows[i].BaseMoved = &readmodel.BaseMoved{From: "feat/lower", To: "main"}
					}
				}
			}
			rpress(c, "2")
			s := crossScreen(c)
			if l == i18n.En && w == 80 {
				want = "⚠restack, base " // (all the marks fit)
			}
			if !strings.Contains(s, want) {
				t.Errorf("%s, %d cells: no %q:\n%s", l, w, want, s)
			}
		}
	}
}

var styleSeq = regexp.MustCompile(`\x1b\[[0-9;:]*m`)

// A styled text folded is in its style on every line, which ends it: a line is drawn by
// itself. What is not styled in it stays so, and so does the text.
func TestFoldedLinesKeepTheirStyle(t *testing.T) {
	t.Parallel()
	const plain, styled = "そのまま読める文です。", "下の段が変わりました。積み直しが要ります。b で見ます。"
	inkOf := func(lines []string) (in, out string) {
		for _, l := range lines {
			on := false
			for len(l) > 0 {
				if at := styleSeq.FindStringIndex(l); at != nil && at[0] == 0 {
					on = l[:at[1]] != "\x1b[m"
					l = l[at[1]:]
					continue
				}
				_, w, n, _ := nextCell(l, 0)
				if w > 0 && l[:n] != " " {
					if on {
						in += l[:n]
					} else {
						out += l[:n]
					}
				}
				l = l[n:]
			}
			if on {
				t.Errorf("a line ends in its style: %q", l)
			}
		}
		return in, out
	}
	nospace := func(s string) string { return strings.ReplaceAll(s, " ", "") }
	for name, fold := range map[string]func(string, string, int) []string{"foldWords": foldWords, "wrap": wrap[string], "foldCommand": foldCommand} {
		for _, w := range []int{14, 20, 30, 60} {
			for _, st := range []string{stWarn.Render(styled), stDim.Render(styled), "\x1b[1m\x1b[33m" + styled + "\x1b[m"} {
				lines := fold(plain+" "+st+" "+plain, "  ", w)
				in, out := inkOf(lines)
				if in != nospace(styled) || out != nospace(plain+plain) {
					t.Errorf("%s, %d cells: styled %q, not %q\n%q", name, w, in, out, lines)
				}
				for _, l := range lines {
					if !strings.HasPrefix(ansi.Strip(l), "  ") || strings.HasPrefix(l, "\x1b") {
						t.Errorf("%s, %d cells: the indent of %q", name, w, l)
					}
				}
			}
		}
	}
	// With no style nothing is added.
	if got := strings.Join(foldWords(plain+plain, " ", 24), "\n") + strings.Join(wrap(plain+plain, " ", 24), "\n"); strings.Contains(got, "\x1b") {
		t.Errorf("not styled: %q", got)
	}
}

// gn's window while it waits keeps n and esc at 60 cells, and says y sends with "submit";
// where the longer word fits it stays.
func TestNarrowNudgeKeepsEsc(t *testing.T) {
	t.Parallel()
	busy := agentPane("w3:p1", "w3:t1", "")
	busy.Status = app.PaneWorking
	for _, tc := range []struct {
		l      i18n.Lang
		w      int
		submit bool
		want   string
	}{
		{i18n.Ja, 60, false, "y 今すぐ貼る  n 待つのをやめる  esc 閉じる  ? すべて"},
		{i18n.Ja, 60, true, "y 貼って送る  n 待つのをやめる  esc 閉じる  ? すべて"},
		{i18n.Ja, 80, true, "y 貼って送る  n 待つのをやめる  t 別の相手を選ぶ  esc 閉じる  ? すべて"},
		{i18n.Ja, 120, true, "y 貼って Enter を押す  n 待つのをやめる  t 別の相手を選ぶ  esc 閉じる  ? すべて"},
		{i18n.En, 60, false, "y paste now  n stop waiting  esc close  ? all keys"},
		{i18n.En, 60, true, "y paste and send  n stop waiting  esc close  ? all keys"},
	} {
		var change func(*app.NudgeDeskOptions)
		if tc.submit {
			change = nudgeSubmit
		}
		f := newNudgeFix(t, tc.l, tc.w, change, busy)
		pumpKeys(f.m, "s", "y")
		f.look(0)
		f.gn()
		if _, keys := f.foot(); strings.TrimSpace(keys) != tc.want {
			t.Errorf("%s, %d cells, submit %v: %q\nwant %q", tc.l, tc.w, tc.submit, keys, tc.want)
		}
	}
}

// ? on gn's window says what y does by the setting, and that it only pastes into a screen not
// known to be free.
func TestNudgeHelpBySetting(t *testing.T) {
	t.Parallel()
	unsure := agentPane("w3:p1", "w3:t1", "")
	unsure.Status = app.PaneUnknown
	f := newNudgeFix(t, i18n.Ja, 80, nudgeSubmit, unsure)
	f.gn()
	f.m.height = 60
	pumpKeys(f.m, "?")
	if s := screenOf(f.m); !strings.Contains(s, "伝える     y 貼る\n") || strings.Contains(s, "Enter を押す") {
		t.Errorf("not known to be free:\n%s", s)
	}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, submit := range []bool{false, true} {
			var change func(*app.NudgeDeskOptions)
			want, not := tNudgeHelpPut, tNudgeHelpSend
			if submit {
				change = nudgeSubmit
				want, not = not, want
			}
			f := newNudgeFix(t, l, 80, change, agentPane("w3:p1", "w3:t1", ""))
			f.gn()
			f.m.height = 60
			pumpKeys(f.m, "?")
			has := map[string]bool{}
			for _, line := range strings.Split(screenOf(f.m), "\n") {
				has[strings.TrimRight(line, " ")] = true
			}
			if !has[want.In(l)] || has[not.In(l)] {
				t.Errorf("%s, submit %v: no line %q:\n%s", l, submit, want.In(l), screenOf(f.m))
			}
		}
	}
}
