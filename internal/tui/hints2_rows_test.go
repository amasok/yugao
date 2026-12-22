package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The rows of design-screens.md 2.1・2.2・2.10 that need their own fixtures: section 4's
// results and groups, the preview's agent tab with a proposal waiting, no registration,
// the GitHub registration's list and the dashboard's filter picker.

// crossKeysLine is the keys of c's last line, and the screen.
func crossKeysLine(c *CrossModel) ([]string, string) {
	s := ansi.Strip(c.render())
	frame := strings.Split(s, "\n")
	return hintKeys(strings.TrimRight(frame[len(frame)-1], " ")), s
}

func wantCrossKeys(t *testing.T, label string, c *CrossModel, want ...string) {
	t.Helper()
	if got, s := crossKeysLine(c); !slices.Equal(got, want) {
		t.Errorf("%s: keys %q, want %q:\n%s", label, got, want, s)
	}
}

// onDashRow puts the dashboard's cursor on the first row ok takes.
func onDashRow(t *testing.T, c *CrossModel, ok func(r readmodel.DashRow) bool) readmodel.DashRow {
	t.Helper()
	for _, r := range c.dashRows() {
		if ok(r) {
			c.dash.sel[c.dash.sec] = r.ID()
			return r
		}
	}
	t.Fatalf("no such row among %d", len(c.dashRows()))
	return readmodel.DashRow{}
}

func TestDashResultRowKeys(t *testing.T) {
	t.Parallel()
	result := func(r readmodel.DashRow) bool { return r.Kind == readmodel.DashResult }
	// A reply waiting.
	hv, _ := hereResults(t, 100, 30, "user")
	hv.c.dash.preview, hv.c.dash.previewSet = false, true
	r := onDashRow(t, hv.c, func(r readmodel.DashRow) bool { return result(r) && r.Result.State == "waiting" })
	if !hv.c.dashCanSend(r) {
		t.Fatal("the reply's confirmation does not open")
	}
	wantCrossKeys(t, "a reply waiting", hv.c, "a", "e", "x", "enter", "S", "?")
	// A fix: waiting, then accepted (a would be refused as accepted already).
	for _, accepted := range []bool{false, true} {
		hf, _ := hereFix(t, accepted)
		hf.c.width, hf.c.height = 100, 30
		hf.c.dash.preview, hf.c.dash.previewSet = false, true
		r := onDashRow(t, hf.c, result)
		want := []string{"a", "e", "x", "enter"}
		if accepted {
			want = want[1:]
		}
		if hf.c.dashCanSend(r) { // (S: as dashSend, TestDashKeysFollowTheKeys)
			want = append(want, "S")
		}
		wantCrossKeys(t, fmt.Sprintf("a fix, accepted %v", accepted), hf.c, append(want, "?")...)
	}
}

func TestDashGroupRowKeys(t *testing.T) {
	t.Parallel()
	c := groupDashModel(t, 100, "まとめて")
	c.dash.preview, c.dash.previewSet = false, true
	onDashRow(t, c, func(r readmodel.DashRow) bool { return r.Kind == readmodel.DashGroup })
	wantCrossKeys(t, "a group's band", c, "enter", "?")
	r := onDashRow(t, c, func(r readmodel.DashRow) bool { return r.Kind == readmodel.DashGroupItem && c.dashCanSend(r) })
	wantCrossKeys(t, "a group's item "+r.ID(), c, "enter", "S", "?")
}

func TestDashPreviewWaitingKeys(t *testing.T) {
	t.Parallel()
	c, _, _ := peekDash(t, 120, 40)
	c.dash.tab = tabAgent
	peekPress(c, "k", "j")
	wantCrossKeys(t, "the agent tab, a proposal waiting", c, "a", "e", "x", "]p/[p", "enter", "?")
}

func TestReposNoneKeys(t *testing.T) {
	t.Parallel()
	var ran []string
	c := regModel(&fakeRepoReg{}, &ran, nil)
	c.width, c.height = 80, 24
	c.toPage(pageRepos)
	wantCrossKeys(t, "no registration", c, "a", "?")
}

// The GitHub registration's list: its line, and tab and i on the header's line at 80 and
// 100 in both languages (? does not open there).
func TestGhListKeys(t *testing.T) {
	t.Parallel()
	for _, sz := range [][2]int{{80, 24}, {100, 30}} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			f := &fakeRepoReg{repos: []readmodel.OwnerRepo{{GitHub: termsafe.VisibleText("my-org/web")}}}
			var ran []string
			c := regModel(f, &ran, nil)
			c.width, c.height = sz[0], sz[1]
			typeKeys(c, "a")
			typeText(c, "my-org")
			typeKeys(c, "enter")
			if c.ghReg == nil || !c.ghReg.list {
				t.Fatal("no list")
			}
			c.lang = l
			keys, s := crossKeysLine(c)
			if want := []string{"space", "enter", "/", ".", "g", "esc"}; !slices.Equal(keys, want) {
				t.Errorf("%dx%d %v: keys %q, want %q", sz[0], sz[1], l, keys, want)
			}
			for _, want := range []string{tGhTabsKeys.In(l), tGhChosen.F(l, 0)} {
				if !strings.Contains(s, want) {
					t.Errorf("%dx%d %v: no %q:\n%s", sz[0], sz[1], l, want, s)
				}
			}
		}
	}
}

func TestDashPickerKeys(t *testing.T) {
	t.Parallel()
	c := filterModel(t, reposOpts())
	rpress(c, "f")
	if c.dash.pick == nil {
		t.Fatal("f opened no picker")
	}
	wantCrossKeys(t, "the filter picker", c, "tab", "space", "/", "x", "enter", "esc")
}
