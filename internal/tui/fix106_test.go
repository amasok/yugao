package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// #106: while typing the / filter, space still chooses the cursor's row and ↑/↓ still move,
// on the screen to register repositories; ↑/↓ move on the list and the cross-repo view too.

var (
	keyDown = tea.KeyPressMsg{Code: tea.KeyDown}
	keyUp   = tea.KeyPressMsg{Code: tea.KeyUp}
)

func newPickModel(names ...string) *CrossModel {
	var list []app.Candidate
	for _, n := range names {
		list = append(list, app.Candidate{Name: n, GitHub: "o/" + n})
	}
	return &CrossModel{width: 120, height: 30, pick: &regPickState{list: list, chosen: map[string]bool{}}}
}

func TestPickSpaceChoosesWhileFiltering(t *testing.T) {
	t.Parallel()
	c := newPickModel("api", "web", "webapp", "website")
	p := c.pick
	c.pickKey(keyMsg("/"))
	for _, r := range "web" {
		c.pickKey(keyMsg(string(r)))
	}
	c.pickKey(keyMsg(" "))
	if p.filter != "web" || !p.filtering {
		t.Fatalf("filter = %q (filtering %v), want %q still typing", p.filter, p.filtering, "web")
	}
	if !p.chosen["web"] || len(p.chosen) != 1 {
		t.Fatalf("chosen = %v, want web", p.chosen)
	}
	// ↓ moves while typing; space chooses that row; ↑ back and space takes web out.
	c.pickKey(keyDown)
	if p.cursor != 1 {
		t.Fatalf("cursor after down = %d, want 1", p.cursor)
	}
	c.pickKey(keyMsg(" "))
	if !p.chosen["webapp"] {
		t.Fatalf("chosen = %v, want webapp too", p.chosen)
	}
	c.pickKey(keyDown)
	c.pickKey(keyDown) // stops at the last row
	if p.cursor != 2 {
		t.Fatalf("cursor at the end = %d, want 2", p.cursor)
	}
	c.pickKey(keyUp)
	c.pickKey(keyUp)
	c.pickKey(keyUp)
	if p.cursor != 0 {
		t.Fatalf("cursor at the top = %d, want 0", p.cursor)
	}
	c.pickKey(keyMsg(" "))
	if p.chosen["web"] || !p.chosen["webapp"] {
		t.Fatalf("chosen = %v, want only webapp", p.chosen)
	}
	// Typing a letter still filters and puts the cursor at the top.
	c.pickKey(keyDown)
	c.pickKey(keyMsg("s"))
	if p.filter != "webs" || p.cursor != 0 {
		t.Fatalf("filter %q cursor %d, want webs at 0", p.filter, p.cursor)
	}
	// enter ends typing, keeping the filter and what was chosen.
	c.pickKey(keyMsg("enter"))
	if p.filtering || p.filter != "webs" || !p.chosen["webapp"] {
		t.Fatalf("after enter: filtering %v filter %q chosen %v", p.filtering, p.filter, p.chosen)
	}
}

func TestPickKeysWhileFiltering(t *testing.T) {
	t.Parallel()
	c := newPickModel("web")
	if k := c.pick.pickKeys(c.lang); !strings.Contains(k, "enter 登録する") {
		t.Errorf("keys = %q", k)
	}
	c.pickKey(keyMsg("/"))
	k := c.pick.pickKeys(c.lang)
	for _, want := range []string{"space 選ぶ", "↑/↓ 動く", "enter 絞り込みを決める", "esc 絞り込みを消す"} {
		if !strings.Contains(k, want) {
			t.Errorf("keys while filtering = %q, want %q", k, want)
		}
	}
	if strings.Contains(k, "enter 登録する") {
		t.Errorf("keys while filtering = %q: enter does not register there", k)
	}
}

func boardModel(n int) *Model {
	now := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	m := &Model{width: 120, height: 30, boardOK: true, stack: []view{&listView{}}}
	for i := range n {
		m.board = append(m.board, readmodel.BoardItem{
			ChangeSummary: readmodel.ChangeSummary{ID: "c" + itoa(i), Head: termsafe.Text("feat/" + itoa(i)), Base: "main", Title: "t", State: "open", Turn: "user"},
			UpdatedAt:     now.Add(-time.Duration(i) * time.Minute),
		})
	}
	return m
}

func TestListArrowsMoveWhileFiltering(t *testing.T) {
	t.Parallel()
	m := boardModel(5)
	m.key(keyMsg("/"))
	m.key(keyMsg("f"))
	m.key(keyDown)
	m.key(keyDown)
	if !m.theList().filtering || m.theList().filter != "f" {
		t.Fatalf("filtering %v filter %q", m.theList().filtering, m.theList().filter)
	}
	if m.theList().cursor != 2 {
		t.Fatalf("cursor = %d, want 2", m.theList().cursor)
	}
	rows := m.theList().rows(m)
	if m.theList().sel != rows[2].item.ID {
		t.Fatalf("sel = %q, want %q", m.theList().sel, rows[2].item.ID)
	}
	m.key(keyUp)
	if m.theList().cursor != 1 {
		t.Fatalf("cursor after up = %d, want 1", m.theList().cursor)
	}
	// (the list's line while filtering: openspec key-hints design-screens.md 2.3)
	if k := m.theList().keys(m); k != "文字 絞り込む  enter 決める  esc 消す" {
		t.Errorf("keys while filtering = %q", k)
	}
}

func TestCrossArrowsMoveWhileFiltering(t *testing.T) {
	t.Parallel()
	cf := newCrossFolder(t)
	r := startCross(t, cf.options())
	r.waitFor("まだ登録したリポジトリがありません")
	r.key("a")
	r.waitFor("web")
	r.key(" ", "j", " ")
	r.waitFor("選んだもの 2")
	r.key("enter")
	r.waitFor("データなし")
	r.key("home", "/")
	r.waitFor("enter 決める  esc 消す") // (openspec key-hints design-screens.md 2.2)
	cursorLine := func(s string) string {
		for _, l := range strings.Split(s, "\n") {
			if l = unframed(l); strings.HasPrefix(l, "▌") { // (in a panel, #209)
				return l
			}
		}
		return ""
	}
	first := cursorLine(r.screen())
	r.tm.Send(keyDown)
	r.waitUntil("the cursor to move", screenWait, func(s string) bool {
		l := cursorLine(s)
		return l != "" && l != first
	})
	if s := r.screen(); !strings.Contains(s, " / ▏") {
		t.Fatalf("↓ ended the filter:\n%s", s)
	}
}
