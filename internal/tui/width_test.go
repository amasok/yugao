package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// englishScreen fails when the screen s has a Japanese character or a line wider than w
// (design.md 7 章: 80x24 in English), or when its last line (the keys) is cut with "…".
func englishScreen(t *testing.T, name, s string, w int, footer bool) {
	t.Helper()
	plain := ansi.Strip(s)
	if i18n.HasJapanese(plain) {
		t.Errorf("%s has Japanese:\n%s", name, plain)
	}
	lines := strings.Split(plain, "\n")
	for i, l := range lines {
		if lw := lipgloss.Width(l); lw > w {
			t.Errorf("%s line %d is %d wide (> %d): %q", name, i, lw, w, l)
		}
	}
	if footer {
		last := strings.TrimRight(lines[len(lines)-1], " ")
		if strings.HasSuffix(last, "…") || strings.HasSuffix(last, "...") {
			t.Errorf("%s: the keys are cut: %q", name, last)
		}
	}
}

// enModel is a model in English at w x h, with ASCII data only.
func enModel(w, h int) *Model {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	m := New(context.Background(), Options{Poll: -1, Lang: i18n.En, Now: func() time.Time { return now }})
	m.width, m.height = w, h
	return m
}

// enThreads are threads of ASCII data in the states the screens tell apart.
func enThreads() []readmodel.Thread {
	at := "2026-12-04T11:00:00Z"
	return []readmodel.Thread{
		{ID: "th_open00000001", State: "open", Anchor: &readmodel.Anchor{Path: "a.go", Side: "RIGHT", StartLine: 3, Line: 3},
			Comments: []readmodel.Comment{{ID: "c1", Author: "user:tui", Body: "rename this", CreatedAt: at},
				{ID: "c2", Author: "agent:cli", Body: "done", CreatedAt: at}}},
		{ID: "th_whole0000001", State: "addressed",
			Comments: []readmodel.Comment{{ID: "c3", Author: "agent:cli", Body: "a note on the whole", CreatedAt: at}}},
		{ID: "th_resolved0001", State: "resolved", Anchor: &readmodel.Anchor{Path: "a.go", Side: "LEFT", StartLine: 3, Line: 4},
			Comments: []readmodel.Comment{{ID: "c4", Author: "user:tui", Body: "ok", CreatedAt: at}}},
	}
}

// The reading screens in English (8.2): the list, the overview, the diff, the files and
// the thread have no Japanese at 80x24 and at 120x40, and no line is wider than the screen.
func TestEnglishReadingScreens(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	for _, sz := range [][2]int{{80, 24}, {120, 40}} {
		w, h := sz[0], sz[1]
		now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

		// The list: changes on the agent's and the user's turn, none published.
		m := enModel(w, h)
		m.gotBoard([]readmodel.BoardItem{
			item("chg_a", "feat/a", "user", "open", now.Add(-3*time.Minute)),
			item("chg_b", "feat/b", "agent", "open", now.Add(-2*time.Hour)),
			item("chg_c", "feat/c", "user", "closed", now.Add(-50*time.Hour)),
		})
		englishScreen(t, "list", m.render(), w, true)
		press(m, "/")
		englishScreen(t, "list filtering", m.render(), w, true)

		// The overview.
		m = enModel(w, h)
		m.open("chg_a")
		m.ov = &readmodel.Overview{BoardItem: readmodel.BoardItem{ChangeSummary: readmodel.ChangeSummary{
			ID: "chg_a", Head: "feat/a", Base: "main", Title: "Add a", State: "open", Turn: "user"}},
			Threads: enThreads()}
		englishScreen(t, "overview", m.render(), w, true)

		// The diff with its threads, the files, then a thread.
		d := diffModel([]readmodel.DiffFile{sampleFile()}, enThreads()...)
		d.lang = i18n.En
		d.width, d.height = w, h
		englishScreen(t, "diff", d.render(), w, true)
		press(d, "h")
		englishScreen(t, "diff tree", d.render(), w, true)

		th := enModel(w, h)
		th.changeID = "chg_a"
		th.ov = &readmodel.Overview{BoardItem: readmodel.BoardItem{ChangeSummary: readmodel.ChangeSummary{
			ID: "chg_a", Head: "feat/a", Base: "main", State: "open", Turn: "user"}}, Threads: enThreads()}
		for _, x := range enThreads() {
			th.stack = nil
			th.pushView(th.oview)
			th.pushView(&threadView{thread: x.ID})
			englishScreen(t, "thread "+x.ID, th.render(), w, true)
		}
		th.stack = nil
		th.pushView(th.oview)
		th.pushView(&threadView{thread: "th_nothere0001"})
		englishScreen(t, "thread gone", th.render(), w, true)
	}
}

// The help of the reading screens in English is not wider than in Japanese (design.md 7
// 章: the English keys fit where the Japanese ones do).
func TestEnglishHelpNotWider(t *testing.T) {
	t.Parallel()
	for _, v := range []view{&listView{}, newOverviewView(), &diffView{}, &filesView{}, &threadView{thread: "th_x"}, &previewView{}} {
		ja, en := enModel(80, 24), enModel(80, 24)
		ja.lang = i18n.Ja
		jl, el := helpLines(ja, v, "A ask"), helpLines(en, v, "A ask")
		if len(jl) != len(el) {
			t.Fatalf("%T: %d Japanese lines, %d English", v, len(jl), len(el))
		}
		for i := range jl {
			if wj, we := lipgloss.Width(ansi.Strip(jl[i])), lipgloss.Width(ansi.Strip(el[i])); we > wj {
				t.Errorf("%T line %d: English %d wide, Japanese %d: %q", v, i, we, wj, el[i])
			}
		}
	}
}

// The cross-repository screens in English (10.2): the register screen, the migration, the
// confirmation of a planned PR and the place of planned PRs have no Japanese.
func TestEnglishCrossScreens(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	c := newCrossAll(context.Background(), CrossOptions{
		Lang: i18n.En, ConfigFile: "~/.config/yugao/repos.toml", Version: 9,
		Now: func() time.Time { return now }, Poll: -1, Auto: -1, PlannedPoll: -1,
	})
	t.Cleanup(c.Close)
	c.width, c.height = 80, 24
	c.regOK = true
	c.reg = app.Registration{Repos: []app.RegisteredRepo{{Key: "/work/web", Name: "web", GitHub: "acme/web", Path: "/work/web"}}}
	c.repos["/work/web"] = readmodel.CrossRepo{Key: "/work/web", Name: "web", GitHub: "acme/web", Status: readmodel.CrossNoData, ReadAt: now}
	c.clamp()
	englishScreen(t, "cross", crossScreen(c), 80, true)

	// The confirmation of a planned PR, on a repository with no store.
	c.planAsk = &planAsk{repo: "/work/web", row: readmodel.PlannedRow{Branch: termsafe.TextOf("add-cache"), Worktree: termsafe.TextOf(".worktrees/add-cache")}, create: true}
	englishScreen(t, "planned confirm", crossScreen(c), 80, true)
	c.planAsk = nil

	// The place of planned PRs.
	c.place = &placeInput{text: ".worktrees"}
	englishScreen(t, "planned place", crossScreen(c), 80, true)
	c.place = nil

	// The migration of a store.
	c.mig = &migState{name: "/work/web", have: 3}
	englishScreen(t, "migration", crossScreen(c), 80, true)
	c.mig = nil

	// The statuses.
	for _, s := range []string{
		tCrossReading.F(c.lang, "web"), tPlanOlder.F(c.lang, "web"), tPlaceOff.In(c.lang),
		tPickRegisteredN.N(c.lang, 2, 2), tPlanStarted.F(c.lang, "add-cache"), tCrossSyncing.F(c.lang, 1, 3),
	} {
		if i18n.HasJapanese(s) {
			t.Errorf("status %q", s)
		}
	}
}
