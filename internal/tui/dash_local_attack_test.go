package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// Section 3 of the dashboard with hostile and late input (openspec/changes/local-canvas
// design-dash.md).

// localHostile is a text with controls, direction marks, wide and combining characters.
const localHostile = "a\x1b[2J\x1b]0;x\x07\n\r\t\u202e\u2066e\u0301e\u0301漢字ｱ👨‍👩‍👧 " // (ends in a space)

func hostileModel(t *testing.T, w int) *CrossModel {
	t.Helper()
	long := strings.Repeat(localHostile+"長いパス/", 30)
	mk := func(i string, head, title, path string) readmodel.CrossRow {
		r := readmodel.CrossRowOf("tasknote", review.CrossChange{
			ID: "chg_01J0000000000000000000000" + i, Head: head, Base: head, Title: title, Turn: "user", State: "open",
			UpdatedAt: reposNow, Lane: review.Lane(head), Drafts: 1 << 40, Proposals: 1 << 40, Plans: 1 << 40, AgentThreads: 1 << 40,
			Marks:      review.ConversationMarks{Unread: 1 << 40},
			Wait:       review.AgentWait{Since: reposNow.AddDate(-50, 0, 0)},
			UnreadAt:   review.ThreadPlace{Kind: review.PlaceLine, Path: path, Line: 1<<63 - 1},
			AwaitingAt: review.ThreadPlace{Kind: review.PlaceLine, Path: path, Line: -1},
		})
		return r
	}
	c := reposModel(t, reposOpts(), w, 24, regOf("tasknote"), map[string]readmodel.CrossRepo{
		"tasknote": okRepo("tasknote", mk("11", long, long, long), mk("12", "漢字漢字漢字漢字漢字漢字漢字", strings.Repeat("é", 80), "a"))})
	c.watches = []app.Watch{{Scope: "acme/tasknote", Writer: "agent:mcp:" + long, Lane: review.Lane(long),
		Since: reposNow.AddDate(1, 0, 0), Until: reposNow.AddDate(2, 0, 0)}}
	rpress(c, "d")
	rpress(c, "3")
	return c
}

// At every width from 20 to 200, in both languages and sets of glyphs: no line wider than
// the screen, none of what was injected on it, the table's rows as wide as their heading.
func TestAttackLocalHostileWidths(t *testing.T) {
	defer useASCIIGlyphs(false)
	for _, ascii := range []bool{false, true} {
		useASCIIGlyphs(ascii)
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			for w := 20; w <= 200; w++ {
				c := hostileModel(t, w)
				c.lang = l
				s := crossScreen(c)
				for _, bad := range []string{"\x1b", "\x07", "\u202e", "\u2066", "\r", "\t"} {
					if strings.Contains(s, bad) {
						t.Fatalf("w=%d %v: %q on the screen", w, l, bad)
					}
				}
				lines := strings.Split(s, "\n")
				if len(lines) > 24 {
					t.Errorf("w=%d %v ascii=%v: %d lines", w, l, ascii, len(lines))
				}
				for i, line := range lines {
					if cellWidth(line) > w {
						t.Fatalf("w=%d %v ascii=%v: line %d is %d wide: %q", w, l, ascii, i, cellWidth(line), line)
					}
				}
				rows := c.dashRows()
				k := c.localColumns(rows, panelInner(w))
				for _, r := range rows {
					if got, want := cellWidth(k.line(c, r, reposNow)), cellWidth(k.header(l)); got != want {
						t.Fatalf("w=%d %v ascii=%v: row %d wide, heading %d", w, l, ascii, got, want)
					}
					for _, p := range c.previewAgentLines(r, max(w/2, 20), reposNow) {
						if strings.ContainsAny(p, "\n\r\t\x07") || strings.Contains(p, "\u202e") || cellWidth(p) > max(w/2, 20) {
							t.Fatalf("w=%d %v: preview line %q", w, l, p)
						}
					}
				}
			}
		}
	}
}

// localPeek is section 3 on a repository with two changes the preview reads from the fake.
func localPeek(t *testing.T, edit func(*CrossModel)) *CrossModel {
	t.Helper()
	c := localModel(t, 120, 30)
	q, a := fakeFixture()
	a.ov.ID = localDue
	b := newFakeChange(localEmpty, "fix/empty-title", "空の題を断る", "b", []readmodel.Commit{
		{OID: fakeHeadOID, Subject: "one"}, {OID: fakeBaseOID, Subject: "two"}, {OID: fakeHeadOID, Subject: "three"}},
		[]readmodel.DiffFile{{Path: "b.go", Status: "modified"}, {Path: "c.go", Status: "modified"}}, nil)
	q.changes = append(q.changes, b)
	c.opt.Peek = func(context.Context, string) (Options, func() error, error) {
		return Options{Review: noWrites{}, Query: q}, func() error { return nil }, nil
	}
	if edit != nil {
		edit(c)
	}
	return c
}

// The numbers of the change left behind are never shown for the next one, nor is a late
// message of the first one.
func TestAttackLocalPreviewStaleNumbers(t *testing.T) {
	t.Parallel()
	c := localPeek(t, nil)
	_, first := c.Update(keyMsg("k"))
	peekPump(c, first, 0)
	peekPress(c, "k")
	if s := crossScreen(c); !strings.Contains(s, "コミット 1") {
		t.Fatalf("first:\n%s", s)
	}
	_, cmd := c.Update(keyMsg("j"))
	if s := crossScreen(c); strings.Contains(s, "コミット 1") || strings.Contains(s, "差分 1") {
		t.Fatalf("the first change's numbers on the second:\n%s", s)
	}
	peekPump(c, cmd, 0)
	if s := crossScreen(c); !strings.Contains(s, "コミット 3") || !strings.Contains(s, "差分 2") {
		t.Fatalf("second:\n%s", s)
	}
	// Back, the second's read not yet replaced.
	_, back := c.Update(keyMsg("k"))
	if s := crossScreen(c); strings.Contains(s, "コミット 3") {
		t.Fatalf("the second's numbers on the first:\n%s", s)
	}
	peekPump(c, back, 0)
	if s := crossScreen(c); !strings.Contains(s, "コミット 1") {
		t.Fatalf("back:\n%s", s)
	}
}

// The tab is changed before anything came back: the tab's reading is not lost.
func TestAttackLocalPreviewTabBeforeRead(t *testing.T) {
	t.Parallel()
	c := localPeek(t, nil)
	var cmds []tea.Cmd
	_, cmd := c.Update(keyMsg("k"))
	cmds = append(cmds, cmd)
	for _, k := range []string{"g", "t"} {
		_, cmd := c.Update(keyMsg(k))
		cmds = append(cmds, cmd)
	}
	for _, cmd := range cmds {
		peekPump(c, cmd, 0)
	}
	if c.peek.m == nil {
		t.Fatal("nothing read")
	}
	peekPress(c, "k")
	if c.peek.m.conv.key == "" || c.peek.m.spec.key == "" {
		t.Errorf("another tab: conversation %q, openspec %q\n%s", c.peek.m.conv.key, c.peek.m.spec.key, crossScreen(c))
	}
}

// After the overview was read for the second row too (the preview's screen reused), another
// tab reads its conversation and openspec changes.
func TestAttackLocalPreviewTabAfterAnotherRow(t *testing.T) {
	t.Parallel()
	c := localPeek(t, nil)
	_, cmd := c.Update(keyMsg("k"))
	peekPump(c, cmd, 0)
	peekPress(c, "j", "g", "t")
	if pm := c.peek.m; pm == nil || pm.changeID != localEmpty || !strings.HasPrefix(pm.conv.key, localEmpty) || pm.spec.key == "" {
		t.Errorf("not read for the second row:\n%s", crossScreen(c))
	}
}

// A store that cannot be opened leaves the overview, without numbers.
func TestAttackLocalPreviewOpenFails(t *testing.T) {
	t.Parallel()
	c := localPeek(t, func(c *CrossModel) {
		c.opt.Peek = func(context.Context, string) (Options, func() error, error) {
			return Options{}, nil, errors.New("locked \x1b[2J")
		}
	})
	_, cmd := c.Update(keyMsg("k"))
	peekPump(c, cmd, 0)
	peekPress(c, "k", "j", "k")
	s := crossScreen(c)
	if !strings.Contains(s, "PR の前") || strings.Contains(s, "コミット ") || strings.Contains(s, "\x1b[2J") {
		t.Errorf("open failed:\n%s", s)
	}
}

// driveDiff runs a key and what comes of it on m.
func driveDiff(m *Model, k string) {
	_, cmd := m.Update(keyMsg(k))
	var run func(tea.Cmd, int)
	run = func(cmd tea.Cmd, depth int) {
		if cmd == nil || depth > 10 {
			return
		}
		if b, ok := cmd().(tea.BatchMsg); ok {
			for _, x := range b {
				run(x, depth+1)
			}
		}
	}
	run(cmd, 0)
}

// Moving with the keys over an agent's open thread on the diff tab of the review screen
// marks it seen once; going on moving writes no more.
func TestAttackDiffTabSeesByKeys(t *testing.T) {
	t.Parallel()
	const id = "th_agent"
	q, ch := fakeFixture()
	ch.ov.Threads = []readmodel.Thread{fakeLineThread(id, "a.go", "RIGHT", 3, 3, fakeComment("cm_1", actor.Actor("agent:mcp:claude"), "直す"))}
	m := fakeModel(q, ch)
	of := &m.ov.Threads[0]
	of.Role, of.Unseen, of.Talk = "agent", true, &readmodel.ThreadTalk{State: "open"}
	m.stack = []view{&listView{}, m.newTabs(tabDiff)}
	seen := &fakeSeen{q: q}
	m.opt.Seen = seen
	m.dview.build(m)
	m.dview.treeFocus, m.dview.cursor = false, 0
	for range 30 {
		driveDiff(m, "j")
	}
	for range 30 {
		driveDiff(m, "k")
	}
	if len(seen.seen) != 1 || seen.seen[0] != id {
		t.Errorf("seen = %v", seen.seen)
	}
}

// The diff tab before its diff or overview is read does not fall over.
func TestAttackDiffTabSeesNothingRead(t *testing.T) {
	t.Parallel()
	q, ch := fakeFixture()
	m := fakeModel(q, ch)
	m.opt.Seen = &fakeSeen{q: q}
	m.stack = []view{&listView{}, m.newTabs(tabDiff)}
	m.diff = nil
	m.dview.cursor = 99
	if m.seeCard() != nil {
		t.Error("written")
	}
	m.ov = nil
	if m.seeCard() != nil {
		t.Error("written")
	}
}
