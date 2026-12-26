package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
)

// A sentence is folded where a word ends: a particle stays with the Latin word before it, a
// counter with its number, a list's mark with its sentence; a command at its spaces, and a
// word longer than a line after the mark that joins its names (#413).
func TestFoldWords(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		text string
		w    int
		want string
	}{
		{"push はしません。終わったら、差分と打つコマンドを出します", 53, "push はしません。終わったら、差分と打つコマンドを\n出します"},
		{"push はしません。終わったら", 20, "push はしません。\n終わったら"},
		{"・ ローカルのやりとり 5 件は、あとからも読めます", 25, "・ ローカルのやりとり\n5 件は、あとからも\n読めます"},
		{"It does not push. When done", 20, "It does not push.\nWhen done"},
		{"git push '--force-with-lease=a:b'", 26, "git push\n'--force-with-lease=a:b'"},
		{"'--force-with-lease=refs/heads/x:0123456789'", 36, "'--force-with-lease=refs/heads/x:\n0123456789'"},
		{"ああああああああ", 6, "あああ\nあああ\nああ"},
		{"", 10, ""},
	} {
		if got := strings.Join(foldWords(tc.text, "", tc.w), "\n"); got != tc.want {
			t.Errorf("%q in %d:\n%s\nwant\n%s", tc.text, tc.w, got, tc.want)
		}
	}
}

// Whatever the width, no line is wider and no letter is lost, styled or not; one narrower
// than the indent ends too.
func TestFoldWordsWidths(t *testing.T) {
	t.Parallel()
	for w := -3; w < 8; w++ {
		if got := strings.Join(strings.Fields(strings.Join(foldCommand("git push origin", "   ", w), "")), ""); got != "gitpushorigin" {
			t.Errorf("%d: %q", w, got)
		}
	}
	flat := func(s string) string { return strings.Join(strings.Fields(ansi.Strip(s)), "") }
	for _, text := range []string{
		stWarn.Render("⚠ #366: 依頼したレビューが残っています (merge から 10 分を過ぎたら、一覧の ⚠ の行の X で)"),
		"git push '--force-with-lease=refs/heads/feat/due-sort:" + stackOID("6") + "' 'origin'",
		"yugao runs no rebase and no force push · stacking again changes the heads",
	} {
		for w := 8; w <= 130; w++ {
			lines := foldCommand(text, "   ", w)
			for _, l := range lines {
				if cellWidth(l) > w {
					t.Fatalf("%d: %d cells: %q", w, cellWidth(l), l)
				}
			}
			if got := flat(strings.Join(lines, "\n")); got != flat(text) {
				t.Fatalf("%d: %q, want %q", w, got, flat(text))
			}
		}
	}
}

// The screens of stacking again and of a stack's merge at 120 fold no word: neither push
// alone on its line nor a flag cut at its hyphens.
func TestStackScreensFoldAtWords(t *testing.T) {
	t.Parallel()
	m, v := restackModel(t, 120, ovStackOpt{}, nil)
	s := ansi.Strip(screenOf(m))
	hasAllOf(t, s, "push はしません。終わったら、差分と打つコマンドを ", "'--force-with-lease=refs/heads/feat/due-sort: ",
		"'refs/heads/feat/due-sort:refs/heads/feat/due-sort' ")
	hasNoneOf(t, s, "force-with- ", "feat/due- ")
	// What c copies is not folded.
	if got := v.script(m.lang, true); !strings.Contains(strings.Join(got, "\n"), "# "+v.r.Push) {
		t.Errorf("the push copied: %q", got)
	}
	s = ansi.Strip(screenOf(stackMergeModel(t, 120, &stackRec{})))
	hasAllOf(t, s, "GitHub が main の上に積み直し、base を ", " main に変えます", "シェルは消えた ", " フォルダに残ります", "やりとり 5 件は、")
}

// The overview's line of the branches does not end with the mark between its parts.
func TestOverviewHeadNoSeparatorAtTheEnd(t *testing.T) {
	t.Parallel()
	m := ovStackModel(t, 120, ovStackOpt{})
	mark := strings.TrimSpace(tSep.In(m.lang))
	for w := 12; w <= 80; w++ {
		all := ansi.Strip(strings.Join(m.overviewHead(w), "\n"))
		for _, l := range strings.Split(all, "\n") {
			if l = strings.TrimSpace(l); strings.HasSuffix(l, mark) || strings.HasPrefix(l, mark) {
				t.Errorf("%d: %q", w, l)
			}
			if cellWidth(l) > w {
				t.Errorf("%d: too wide: %q", w, l)
			}
		}
	}
	if s := ansi.Strip(strings.Join(m.overviewHead(80), "\n")); !strings.Contains(s, " ・ この段だけ") {
		t.Errorf("with room the parts are on one line:\n%s", s)
	}
}

// ⚠ is in the legend while a layer shown has it, and the legend is not cut: at 80 the short
// names, beside the preview at 120 those of the marks the rows have.
func TestDashStackLegend(t *testing.T) {
	t.Parallel()
	legend := func(c *CrossModel) string {
		for _, l := range strings.Split(ansi.Strip(c.View().Content), "\n") {
			if strings.Contains(l, "…相手") || strings.Contains(l, "…agent") {
				return strings.TrimSpace(strings.Split(l, "│")[1])
			}
		}
		return ""
	}
	for _, tc := range []struct {
		w     int
		stale bool
		sec   string
		want  string
	}{
		{80, true, "2", "●新しい !自分の番 …相手待ち +修正 ✓解決 ✎下書き ◆提案 ◉見張り中 ⚠積み直し"},
		{80, false, "2", "●新しい !自分の番 …相手待ち +修正 ✓解決 ✎下書き ◆提案 ◉見張り中"},
		{120, true, "2", "●新しい !自分の番 …相手待ち ◆提案 ⚠積み直し"},
		{160, false, "2", "●新しい返事 !自分の返事待ち …相手の返事待ち +修正が入った ✓解決 ✎下書き ◆提案 ◉見張り中"},
		// (There the layers to stack again are faint, without the mark.)
		{80, true, "3", "◆受け入れ待ちの案  ●agent の答えが来た  …agent の返事待ち  ◉見張り中"},
	} {
		c := stackModelOf(t, tc.w, 40, true, tc.stale, true)
		if tc.w != 120 {
			c.dash.preview, c.dash.previewSet = false, true
		}
		if tc.w == 120 {
			c.dash.preview, c.dash.previewSet = true, true
		}
		rpress(c, tc.sec)
		if got := legend(c); got != tc.want {
			t.Errorf("%d, stale %v, section %s: %q\nwant %q", tc.w, tc.stale, tc.sec, got, tc.want)
		}
	}
	// A base GitHub changed has the mark too.
	rows := []readmodel.DashRow{{Stack: &readmodel.Stack{Layers: []readmodel.StackLayer{{BaseMoved: true}}}}}
	if x, ok := legendWarn(rows); !ok || x.name != tShortBaseMoved {
		t.Errorf("a base changed: %v, %v", x.name, ok)
	}
	if _, ok := legendWarn([]readmodel.DashRow{{}}); ok {
		t.Error("⚠ with nothing to say")
	}
}
