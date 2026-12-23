package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The overview's split moved and one column alone (openspec/changes/overview-split).

// fakeLayout is a Layout whose writes are counted.
type fakeLayout struct {
	memoryLayout
	saves int
	err   error
}

func (l *fakeLayout) Save() error { l.saves++; return l.err }

const splitDesc = "パーサが空の入力で落ちるのを直します。空の入力は空の結果を返し、改行だけの入力も同じにします。\n\n| 打った語 | 前 | 後 |\n|---|---|---|\n| list Foo | Foo だけ | Foo と foo |"

// splitModels are the overviews with their own columns, w cells wide on the terminal.
func splitModels(t *testing.T, w int) map[string]*Model {
	t.Helper()
	long := readmodel.DiffFile{Path: termsafe.PathText("internal/とても/長い/パスの/フォルダ/parser_with_a_long_name_test.go"), Status: "modified"}
	theirs := theirsModel(w, 60, splitDesc, sentThreads()...)
	theirs.ov.PRURL = "https://github.com/acme/tasknote/pull/42"
	theirs.diff.Files = append(theirs.diff.Files, long)
	var opened []string
	pub := publishedModel(t, "https://github.com/octo/hello/pull/1", &opened)
	pub.width, pub.height = w, 60
	pub.ov.PRURL = "https://github.com/octo/hello/pull/1"
	pub.diff = &readmodel.Diff{Files: []readmodel.DiffFile{{Path: "a.go", Status: "modified"}}}
	pub.stack = []view{&listView{}, pub.newTabs(tabOverview)}
	local := canvasModel(t, w, 60)
	local.diff.Files = append(local.diff.Files, long)
	return map[string]*Model{"before the PR": local, "published": pub, "theirs": theirs}
}

func splitTo(m *Model, pct int) { m.opt.Layout = &fakeLayout{memoryLayout: memoryLayout{left: pct}} }

func ovPlain(m *Model, w int) []string {
	return strings.Split(ansi.Strip(strings.Join(m.overviewLines(m.oview, w), "\n")), "\n")
}

// At 40% the overview is what it was before the split could be moved.
func TestSplitDefaultAsBefore(t *testing.T) {
	t.Parallel()
	for _, w := range []int{100, 117, 147} {
		for name, m := range splitModels(t, w+3) {
			got := ovPlain(m, w)
			lw := w * 2 / 5
			rw := w - lw - 1
			left := m.overviewLeft(lw)
			var right []string
			if beforePR(m.ov) {
				right = append(reflow(m.overviewSent(reflowWidth), rw), m.commitLines(rw, true)...)
				right = append(right, m.reviewStatusLines(rw, m.opt.Now())...)
				right = append(right, reflow(append(m.askBox(reflowWidth, m.opt.Now()), m.filesAndThreads(reflowWidth)...), rw)...)
			} else {
				right = reflow(m.overviewRight(reflowWidth), rw)
			}
			for i := range max(len(left), len(right)) {
				var l, r string
				if i < len(left) {
					l = left[i]
				}
				if i < len(right) {
					r = right[i]
				}
				want := strings.ReplaceAll(ansi.Strip(fit(l, lw)+gl().Sep+cut(r, rw)), nbsp, " ")
				if i >= len(got) || got[i] != want {
					t.Fatalf("%s, %d: line %d is not %q:\n%s", name, w, i, want, strings.Join(got, "\n"))
				}
			}
			splitTo(m, splitDefault)
			if !slices.Equal(got, ovPlain(m, w)) {
				t.Errorf("%s, %d: 40%% kept is drawn otherwise", name, w)
			}
		}
	}
}

// The table of design.md 1 章: both columns have 30 cells at least; a kept part outside is
// drawn at the end nearest to it and stays as it is.
func TestSplitRange(t *testing.T) {
	t.Parallel()
	for w, want := range map[int][2]int{100: {30, 65}, 117: {30, 70}, 147: {25, 75}, 400: {20, 80}} {
		m := theirsModel(w+3, 30, "説明")
		for kept, drawn := range map[int]int{20: want[0], 80: want[1], 40: 40, 55: 55} {
			splitTo(m, kept)
			if got := m.splitAt(w); got != drawn {
				t.Errorf("%d cells, %d%%: drawn at %d%%, want %d%%", w, kept, got, drawn)
			}
			m.render()
			if m.opt.Layout.OverviewLeft() != kept {
				t.Errorf("%d cells: %d%% was changed by drawing", w, kept)
			}
		}
	}
	// From what is drawn, not from what is kept.
	m := theirsModel(120, 30, "説明")
	splitTo(m, 80)
	press(m, "<")
	if got := m.opt.Layout.OverviewLeft(); got != 65 {
		t.Errorf("< from 80%% drawn at 70%%: %d%%", got)
	}
	splitTo(m, 80)
	press(m, ">")
	if got := m.opt.Layout.OverviewLeft(); got != 80 || !strings.Contains(m.status, "これ以上は動かせません") {
		t.Errorf("> at the end: %d%%, %q", got, m.status)
	}
}

func TestSplitKeys(t *testing.T) {
	t.Parallel()
	for name, m := range splitModels(t, 120) {
		l := &fakeLayout{memoryLayout: memoryLayout{left: splitDefault}}
		m.opt.Layout = l
		first := screenOf(m)
		for range 3 {
			if cmd := keyCmd(m, ">"); cmd == nil {
				t.Fatalf("%s: nothing to write", name)
			} else {
				cmd()
			}
		}
		s := screenOf(m)
		if l.left != 55 || l.saves != 3 || !strings.Contains(s, " 説明 55% ・ 右 45% (= で元に戻す)") {
			t.Errorf("%s: %d%%, %d writes:\n%s", name, l.left, l.saves, s)
		}
		press(m, "=")
		if got := screenOf(m); got != first {
			t.Errorf("%s: = did not bring the first screen back:\n%s", name, got)
		}
		if keyCmd(m, "=") != nil {
			t.Errorf("%s: = at 40%% writes", name)
		}
		for range 2 {
			press(m, "<")
		}
		if l.left != 30 || strings.Contains(m.status, "これ以上") {
			t.Errorf("%s: %d%% %q", name, l.left, m.status)
		}
		if cmd := keyCmd(m, "<"); cmd != nil || l.left != 30 || m.status != tOvSplitEnd.In(m.lang) {
			t.Errorf("%s: past the end: %d%% %q", name, l.left, m.status)
		}
	}
	// With no layout given, the keys work in memory.
	m := theirsModel(120, 40, "説明")
	press(m, ">", ">")
	if m.splitAt(117) != 50 || !strings.Contains(m.status, "説明 50%") {
		t.Errorf("%d%% %q", m.splitAt(117), m.status)
	}
}

// Whatever the split, in both languages, no line is wider than the panel's room.
func TestSplitLinesFit(t *testing.T) {
	t.Parallel()
	for _, lang := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, w := range []int{100, 117, 147} {
			for name, m := range splitModels(t, w+3) {
				m.lang, m.gitErr = lang, "fatal: "+strings.Repeat("長い理由 ", 40)
				for pct := splitMin; pct <= splitMax; pct += splitStep {
					splitTo(m, pct)
					for side := range ovSides {
						m.oview.side = side
						for _, l := range m.overviewLines(m.oview, w) {
							if cellWidth(l) > w {
								t.Errorf("%s, %d cells, %d%%, side %d: %d cells: %q", name, w, pct, side, cellWidth(l), ansi.Strip(l))
							}
						}
					}
				}
			}
		}
	}
}

func TestOverviewAloneCycle(t *testing.T) {
	t.Parallel()
	for name, m := range splitModels(t, 120) {
		m.height = 80
		first := screenOf(m)
		press(m, "z")
		left := screenOf(m)
		wantOrder(t, left, "説明だけを表示中 ・ z で右だけ", string(m.ov.Title))
		if strings.Contains(left, "ファイル (") || strings.Contains(left, "agent に頼む (@)") {
			t.Errorf("%s: the right is shown:\n%s", name, left)
		}
		if below := strings.Contains(left, "コミット ("); below == beforePR(m.ov) {
			t.Errorf("%s: the commits below: %v", name, below)
		}
		press(m, ">")
		if m.status != tOvSplitAlone.In(m.lang) || m.splitAt(117) != splitDefault {
			t.Errorf("%s: moved with one column: %q", name, m.status)
		}
		m.oview.off = 3
		press(m, "z")
		if m.oview.off != 0 {
			t.Errorf("%s: the scroll stays at %d", name, m.oview.off)
		}
		right := screenOf(m)
		wantOrder(t, right, "右だけを表示中 ・ z で両方", "ファイル (")
		if strings.Contains(right, "説明 (") {
			t.Errorf("%s: the description is shown:\n%s", name, right)
		}
		if listsThreads(m.ov) != strings.Contains(right, "GitHub のスレッド") {
			t.Errorf("%s: the lists below:\n%s", name, right)
		}
		press(m, "z")
		if got := screenOf(m); got != first {
			t.Errorf("%s: three z are not the first screen:\n%s", name, got)
		}
	}
}

// The description alone still says what is wrong, above the title.
func TestDescriptionAloneKeepsTroubles(t *testing.T) {
	t.Parallel()
	for name, m := range splitModels(t, 120) {
		title := string(m.ov.Title)
		if name == "published" {
			title = "feat/x"
		}
		m.oview.side = ovLeft
		m.ov.Outbox = []readmodel.PublishOp{{Approval: "publish_pr", Kind: "create_pr", State: "pending"}}
		if s := canvasOverview(m, 117); strings.Contains(s, "送り出し") {
			t.Errorf("%s: one on its way is said:\n%s", name, s)
		}
		for _, st := range []string{"held", "failed"} {
			m.ov.Outbox = []readmodel.PublishOp{{Approval: "publish_pr", Kind: "create_pr", State: st, Message: "GitHub が断りました"}}
			lines := m.overviewOutbox(117)
			wantOrder(t, canvasOverview(m, 117), "説明だけを表示中", "GitHub が断りました", strings.TrimSpace(ansi.Strip(lines[len(lines)-1])), title)
		}
		m.ov.Outbox, m.gitErr = nil, "壊れています"
		wantOrder(t, canvasOverview(m, 117), "説明だけを表示中", "git を読めません: 壊れています", title)
	}
	m := splitModels(t, 120)["theirs"]
	m.oview.side, m.ov.PR.FetchNeeded = ovLeft, true
	push := strings.TrimSpace(tTheirsNewPush.In(m.lang))
	wantOrder(t, canvasOverview(m, 117), "説明だけを表示中", push, string(m.ov.Title))
	if s := canvasOverview(m, 117); strings.Count(s, push) != 1 || strings.Contains(s, "外部:") {
		t.Errorf("more than the push:\n%s", s)
	}
}

// Too narrow for two columns, the keys change nothing and say why; wide again, what was
// chosen is back. 99 cells inside are too few, 100 are enough.
func TestSplitNarrow(t *testing.T) {
	t.Parallel()
	for _, w := range []int{80, 102} {
		m := theirsModel(w, 40, "説明", sentThreads()...)
		l := &fakeLayout{memoryLayout: memoryLayout{left: 55}}
		m.opt.Layout, m.oview.side = l, ovLeft
		before := strings.Join(ovPlain(m, w-3), "\n")
		if strings.Contains(before, "表示中") {
			t.Errorf("%d: one column alone:\n%s", w, before)
		}
		for _, k := range []string{"<", ">", "=", "z"} {
			if cmd := keyCmd(m, k); cmd != nil || l.left != 55 || m.oview.side != ovLeft || m.status != tOvSplitFlat.In(m.lang) {
				t.Errorf("%d, %s: %d%%, side %d, %q", w, k, l.left, m.oview.side, m.status)
			}
			if !strings.Contains(screenOf(m), "この幅では縦に並べています。割合は端末の幅を広げると変えられます") {
				t.Errorf("%d: cut:\n%s", w, screenOf(m))
			}
		}
		m.width = 103
		if s := screenOf(m); !strings.Contains(s, "説明だけを表示中") {
			t.Errorf("wide again:\n%s", s)
		}
		press(m, "z", "z", ">")
		if l.left != 60 {
			t.Errorf("at 103: %d%% %q", l.left, m.status)
		}
	}
}

// Another change opens with both columns; the same one, and a tab gone to and back, keep
// the one shown.
func TestAloneNotKept(t *testing.T) {
	t.Parallel()
	m := theirsModel(120, 40, "説明")
	m.opt.Query = &fakeQuery{}
	press(m, "z", "2", "1")
	if m.oview.side != ovLeft {
		t.Fatal("lost with the tab")
	}
	m.enter("chg_a")
	if m.oview.side != ovLeft {
		t.Fatal("lost with the same change")
	}
	m.enter("chg_b")
	if m.oview.side != ovBoth {
		t.Fatal("kept for another change")
	}
	// Nothing read of it yet: the keys work.
	press(m, ">", "z")
	if m.oview.side != ovLeft || m.splitAt(117) != 45 {
		t.Errorf("side %d, %d%%", m.oview.side, m.splitAt(117))
	}
}

// The scroll stays when the split moves, and so does the selected row on the screen.
func TestSplitKeepsRow(t *testing.T) {
	t.Parallel()
	m := theirsModel(120, 24, strings.Repeat("とても長い説明の行がここにあって、幅を変えると折り返しの数が変わります。", 60), sentThreads()...)
	o := m.oview
	m.render()
	for n := 0; !o.selOn && n < 400; n++ {
		press(m, "j")
		m.render()
	}
	if !o.selOn {
		t.Fatal("no row selected")
	}
	for _, k := range []string{"<", "<", ">", ">", ">", ">", "="} {
		press(m, k)
		m.render()
		if !o.onScreen(o.sel) || !o.selOn {
			t.Fatalf("%s: the row went off the screen (%d in [%d, %d))", k, o.selLine, o.from, o.to)
		}
	}
	o.off, o.selOn = 5, false
	m.render()
	press(m, ">")
	m.render()
	if o.off != 5 {
		t.Errorf("the scroll went to %d", o.off)
	}
}

// A width that cannot be kept is said, and holds on the screen.
func TestSplitNotKept(t *testing.T) {
	t.Parallel()
	m := theirsModel(120, 40, "説明")
	m.opt.Layout = &fakeLayout{memoryLayout: memoryLayout{left: splitDefault}, err: errors.New("だめ\x1b[31m")}
	m.Update(keyCmd(m, ">")())
	if !strings.HasPrefix(m.status, "幅を残せません (この TUI の中では効きます): だめ") || strings.Contains(m.status, "\x1b") || !m.isErr || m.splitAt(117) != 45 {
		t.Errorf("%q, %d%%", m.status, m.splitAt(117))
	}
}
