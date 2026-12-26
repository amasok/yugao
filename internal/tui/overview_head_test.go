package tui

import (
	"context"
	"fmt"
	"image/color"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/mdrender"
	"github.com/amasok/yugao/internal/termsafe"
)

// The overview's head set apart from the description (#313, openspec/changes/archive/2026-12-24-overview-reading
// design.md 2).

// headModels are the overviews by how their head is laid out.
func headModels(t *testing.T, w int) map[string]*Model {
	t.Helper()
	ms := splitModels(t, w)
	for _, m := range ms {
		setTitle(m, "期限のないタスクを最後に並べる")
		m.ov.CreatedByKind, m.ov.CreatedBy = "user", "user:tui"
		m.stats = [][2]int{{48, 12}}
	}
	return ms
}

// headColors is c's sequences by the parts of the head.
func headColors(c Colors) (title, author, agent, branch, add, del string) {
	p := darkPalette
	if c.Light {
		p = lightPalette
	}
	on := func(c color.Color) string {
		s, _, _ := strings.Cut(lipgloss.NewStyle().Foreground(c).Render("x"), "x")
		return s
	}
	t, _, _ := strings.Cut(lipgloss.NewStyle().Foreground(p.Accent).Bold(true).Render("x"), "x")
	return t, on(p.Author), on(p.Agent), on(p.Hunk), on(p.Add), on(p.Del)
}

func TestOverviewHeadColors(t *testing.T) {
	defer useColors(Colors{})
	for _, c := range []Colors{{}, {Light: true}, {NoColor: true}} {
		useColors(c)
		title, _, agent, branch, add, del := headColors(c)
		for name, m := range headModels(t, 120) {
			label := fmt.Sprintf("%+v %s", c, name)
			m.ov.Head, m.ov.Base = "feat/x", "main"
			got := m.overviewHead(100)
			all := strings.Join(got, "\n")
			text, _, _, _, _ := m.prDescription()
			for _, want := range []string{
				title + " " + oneLine(text) + "\x1b[m",
				add + " ● あなたが始めた\x1b[m", // (what the user did: #363)
				branch + "feat/x\x1b[m" + stDim.Render(" → ") + branch + "main\x1b[m",
				add + "+48\x1b[m", del + "−12\x1b[m",
			} {
				if !strings.Contains(all, want) {
					t.Errorf("%s: no %q in\n%q", label, want, all)
				}
			}
			if beforePR(m.ov) != strings.Contains(all, stDim.Render("PR の前")) {
				t.Errorf("%s: before the PR:\n%q", label, all)
			}
			// One blank line, the last.
			for i, l := range got {
				if (strings.TrimSpace(ansi.Strip(l)) == "") != (i == len(got)-1) {
					t.Errorf("%s: line %d of %d is %q", label, i, len(got), l)
				}
			}
			m.ov.CreatedByKind, m.ov.CreatedBy = "agent", "agent:cli"
			if all := strings.Join(m.overviewHead(100), "\n"); !strings.Contains(all, agent+" ◆ agent:cli") {
				t.Errorf("%s: an agent's: %q", label, all)
			}
		}
	}
}

// The order and the words of the lines are as before; the description comes after the blank
// line, in one column and in two.
func TestOverviewHeadLines(t *testing.T) {
	t.Parallel()
	const state = " feat/x → main ・ +48 −12"
	for _, w := range []int{40, 80, 120} {
		for name, m := range headModels(t, w) {
			m.ov.Head, m.ov.Base = "feat/x", "main"
			setTitle(m, "短い題")
			want := " 短い題\n ● あなたが始めた\n" + state + "\n\n"
			if beforePR(m.ov) {
				want = " 短い題\n PR の前 ・" + state + "\n ● あなたが始めた\n\n"
			}
			lw := w
			if w >= navWide {
				lw, _ = splitWidths(w, m.splitAt(w))
			}
			got := ansi.Strip(strings.Join(m.overviewLeft(lw), "\n"))
			if flat := strings.Join(strings.Fields(got), " "); !strings.HasPrefix(flat, strings.Join(strings.Fields(want), " ")) {
				t.Errorf("%s, %d: the left begins\n%s", name, w, got)
			}
			head := m.overviewHead(lw)
			if next := strings.Split(got, "\n")[len(head)]; head[len(head)-1] != "" || !strings.HasPrefix(next, "─ ") {
				t.Errorf("%s, %d: after the head: %q", name, w, next)
			}
			if w == 80 && !strings.HasPrefix(got, want) {
				t.Errorf("%s, %d: the left begins\n%s", name, w, got)
			}
		}
	}
}

func setTitle(m *Model, s string) {
	m.ov.Title = termsafe.TextOf(s)
	if m.ov.PR != nil {
		m.ov.PR.Title = m.ov.Title
	}
}

// No line is wider than its column, nothing of the text is lost, and each line a part is
// folded to is in the part's color.
func TestOverviewHeadFolds(t *testing.T) {
	t.Parallel()
	title, _, _, branch, you, _ := headColors(Colors{})
	const (
		long = "期限のないタスクを最後に並べ、同じ期限の順は保つようにする (sort: keep the order of the same due date)"
		head = "octocat:feature/とても長い枝の名前-with-a-very-long-name-that-does-not-fit"
	)
	flat := func(s string) string { return strings.Join(strings.Fields(ansi.Strip(s)), "") }
	for w := 8; w <= 130; w++ {
		for name, m := range headModels(t, 120) {
			setTitle(m, long)
			m.ov.Head, m.ov.Base = head, "release/2026-12"
			got := m.overviewHead(w)
			all := strings.Join(got, "\n")
			for _, l := range got {
				if cellWidth(l) > w-1 {
					t.Fatalf("%s, %d: %d cells: %q", name, w, cellWidth(l), l)
				}
			}
			for _, want := range []string{long, head, "release/2026-12", "+48", "−12", "●あなたが始めた"} {
				if !strings.Contains(flat(all), flat(want)) {
					t.Fatalf("%s, %d: %q is not whole in\n%s", name, w, want, ansi.Strip(all))
				}
			}
			// Every line up to the blank one is of one of the parts, colored.
			n := 0
			for n < len(got) && strings.HasPrefix(got[n], title) {
				n++
			}
			if flat(strings.Join(got[:n], "")) != flat(long) {
				t.Fatalf("%s, %d: the lines in the title's color are %q", name, w, got[:n])
			}
			for _, l := range got[n : len(got)-1] {
				if ansi.Strip(l) == l || strings.HasPrefix(l, title) {
					t.Fatalf("%s, %d: %q has no color of its own", name, w, l)
				}
				if strings.Contains(ansi.Strip(l), "octocat") && !strings.Contains(l, branch) {
					t.Fatalf("%s, %d: %q is not in the branch's color", name, w, l)
				}
				if strings.Contains(ansi.Strip(l), "あ") && !strings.HasPrefix(l, you) {
					t.Fatalf("%s, %d: %q is not in the user's color", name, w, l)
				}
			}
		}
	}
}

// A title with no space in it is folded at the width, with no blank line before it and its
// next line put in, also when it is just as wide as the line without its indent.
func TestOverviewHeadFoldsWithoutSpaces(t *testing.T) {
	t.Parallel()
	const title = "絞り込みで大文字と小文字を区別しない" // 36 cells
	for w, want := range map[int]string{
		37: " " + title,
		36: " 絞り込みで大文字と小文字を区別しな\n   い",
		20: " 絞り込みで大文字と\n   小文字を区別しな\n   い",
	} {
		if got := strings.Join(foldHead(title, w), "\n"); got != want {
			t.Errorf("%d:\n%s\nwant\n%s", w, got, want)
		}
	}
	m := theirsModel(40, 40, "説明")
	for w := 8; w <= 60; w++ {
		if l := ansi.Strip(m.overviewHead(w)[0]); !strings.HasPrefix(l, " 絞") {
			t.Errorf("%d: the first line is %q", w, l)
		}
	}
}

// A part that does not fit goes whole to the next line.
func TestOverviewHeadLineFoldsBetweenParts(t *testing.T) {
	t.Parallel()
	parts := []headPart{{text: "feat/round-down", style: stHunk}, {text: " → ", style: stDim}, {text: "main", style: stHunk}, {text: " ・ ", style: stDim, sep: true},
		{text: "+48", style: stAdd}, {text: " ", style: stDim}, {text: "−12", style: stDel}}
	for w, want := range map[int]string{
		40: " feat/round-down → main ・ +48 −12",
		30: " feat/round-down → main ・ +48\n   −12",
		20: " feat/round-down →\n   main ・ +48 −12",
		16: " feat/round-down\n   → main ・ +48\n   −12",
		12: " feat/round-\n   down →\n   main\n   +48 −12",
	} {
		lines := headLine(parts, w)
		for i, l := range lines {
			lines[i] = strings.TrimRight(ansi.Strip(l), " ")
		}
		if got := strings.Join(lines, "\n"); got != want {
			t.Errorf("%d:\n%s\nwant\n%s", w, got, want)
		}
	}
}

// The colors of the headings in the Markdown are the palette's Accent and Muted, which
// mdrender keeps a copy of, and NO_COLOR gives the headings their #.
func TestHeadingColors(t *testing.T) {
	defer useColors(Colors{})
	for _, c := range []Colors{{}, {Light: true}, {NoColor: true}} {
		useColors(c)
		m := New(context.Background(), Options{Poll: -1})
		if c.Light {
			m.opt.Theme = mdrender.Light
		}
		got := mdrender.New().Render(context.Background(), "## two\n\n### three\n\n##### five\n\n###### six", 40, m.mdTheme(false)).Text
		if c.NoColor {
			if s := ansi.Strip(got); !strings.Contains(s, "## two") || !strings.Contains(s, "###### six") {
				t.Errorf("NO_COLOR: %q", s)
			}
			continue
		}
		p := th().pal
		for text, col := range map[string]color.Color{"two": p.Accent, "three": p.Accent, "five": p.Muted, "six": p.Muted} {
			seq := strings.TrimSuffix(ansi.Style{}.ForegroundColor(col).String(), "m")
			if line := lineWith(got, text); !strings.Contains(line, seq) {
				t.Errorf("%+v: %q is not in %q", c, line, seq)
			}
		}
	}
}
