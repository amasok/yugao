package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// A published change whose base GitHub changed (#367, openspec/changes/archive/2026-12-25-stacked-prs
// design-base.md 3 章): the overview says so and how to go on, X closes it with the pull
// request open, after saying that the pull request stays.
func TestBaseMovedOnTheOverview(t *testing.T) {
	t.Parallel()
	var opened []string
	m := publishedModel(t, "", &opened)
	if s := screenOf(m); strings.Contains(s, "base が") || strings.Contains(m.overviewKeys(), "X 閉じる") {
		t.Fatalf("a change whose base did not move:\n%s\nkeys %q", s, m.overviewKeys())
	}
	m.ov.BaseMoved = &readmodel.BaseMoved{From: "feat/lower", To: "main"}
	s := screenOf(m)
	for _, want := range []string{"⚠ base が main に変わった (記録は feat/lower)", "base が変わったので送れません。b で合わせます", "(閉じて始め直すなら"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in\n%s", want, s)
		}
	}
	if !strings.Contains(m.overviewKeys(), "b base を合わせる  X 閉じる") {
		t.Errorf("keys = %q", m.overviewKeys())
	}
	m.key(keyMsg("X"))
	if m.confirm == nil || !strings.Contains(m.confirm.text, "GitHub の PR は開いたまま残ります") {
		t.Fatalf("confirm = %+v, status %q", m.confirm, m.status)
	}
	// A closed pull request is said as before, whatever its base.
	m = publishedModel(t, "", &opened)
	m.ov.BaseMoved = &readmodel.BaseMoved{From: "feat/lower", To: "main"}
	m.ov.GH.State = "CLOSED"
	m.key(keyMsg("X"))
	if m.confirm == nil || !strings.Contains(m.confirm.text, "PR は閉じられています") {
		t.Errorf("confirm = %+v, status %q", m.confirm, m.status)
	}
}

// The sync the user asked for says the base moved in one line, and goes on.
func TestBaseMovedSyncSaysSo(t *testing.T) {
	t.Parallel()
	var opened []string
	m := publishedModel(t, "", &opened)
	m.gotSync(syncMsg{id: "chg_1", manual: true, res: readmodel.SyncResult{Fresh: true,
		BaseMoved: &readmodel.BaseMoved{From: "feat/lower", To: "main"}}})
	if m.isErr || !strings.Contains(m.status, "取り込みました。GitHub で base が main に変わっています") {
		t.Errorf("status = %q (error %v)", m.status, m.isErr)
	}
	// One the user did not ask for stays quiet.
	m = publishedModel(t, "", &opened)
	m.gotSync(syncMsg{id: "chg_1", res: readmodel.SyncResult{Fresh: true, BaseMoved: &readmodel.BaseMoved{From: "a", To: "b"}}})
	if m.status != "" {
		t.Errorf("status = %q", m.status)
	}
}

// The rows: the change's list and the dashboard (after the title on one line, on the second
// line of two); a row whose base did not move is as it was.
func TestBaseMovedOnTheRows(t *testing.T) {
	t.Parallel()
	it := readmodel.BoardItem{PRNumber: 12, GH: &readmodel.GHBoard{State: "OPEN"}}
	it.State = "published"
	same := listGH(i18n.Ja, it)
	it.BaseMoved = &readmodel.BaseMoved{From: "feat/lower", To: "main"}
	if got := listGH(i18n.Ja, it); !strings.Contains(got, "⚠ base が変わった") || strings.Contains(same, "base") {
		t.Errorf("list = %q (not moved %q)", got, same)
	}
	if got := listGH(i18n.En, it); !strings.Contains(got, "⚠ base changed") || i18n.HasJapanese(got) {
		t.Errorf("list in English = %q", got)
	}

	on := false
	c := autoModel(t, 120, 34, &on)
	row := readmodel.DashRow{Section: readmodel.DashMine, Kind: readmodel.DashChange, Number: 368, Title: "Add the limiter",
		ChangeID: "chg_1", Change: &readmodel.CrossRow{ChangeID: "chg_1"}}
	k := c.dashColumns([]readmodel.DashRow{row}, 100)
	line, tall := ansi.Strip(k.line(c, row, reposNow)), k.tallLines(c, row, reposNow, 100)
	if strings.Contains(line, "base") || strings.Contains(strings.Join(tall, "\n"), "base") {
		t.Fatalf("not moved: %q / %q", line, tall)
	}
	row.Change.BaseMoved = &readmodel.BaseMoved{From: "feat/lower", To: "main"}
	line, tall = ansi.Strip(k.line(c, row, reposNow)), k.tallLines(c, row, reposNow, 100)
	if i, j := strings.Index(line, "Add the limiter"), strings.Index(line, "⚠ base が変わった"); i < 0 || j < i {
		t.Errorf("one line: %q", line)
	}
	if len(tall) != 2 || strings.Contains(tall[0], "base") || !strings.Contains(ansi.Strip(tall[1]), "⚠ base が変わった") {
		t.Errorf("two lines: %q", tall)
	}
}
