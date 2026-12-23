package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The openspec tab (openspec/changes/archive/2026-12-17-tui-redesign design-review.md 7.2, tasks.md 5.3), on
// the fakes at the three sizes.

// specFixture is fakeFixture with one openspec change found: tasks.md in the diff (read
// from the head, one box ticked here), design.md from main, a symbolic link.
func specFixture() (*fakeQuery, *fakeChange) {
	q, c := fakeFixture()
	tasks := "openspec/changes/add-x/tasks.md"
	c.diff.Files = append(c.diff.Files, readmodel.DiffFile{Path: termsafe.Text(tasks), Status: "modified",
		Hunks: []readmodel.DiffHunk{{OldStart: 1, OldLines: 1, NewStart: 1, NewLines: 1,
			Lines: []readmodel.DiffLine{{Kind: "del", Old: 1, Text: "- [ ] 1.1 a"}, {Kind: "add", New: 1, Text: "- [x] 1.1 a"}}}}})
	head, main := strings.Repeat("a", 40), strings.Repeat("b", 40)
	c.spec = readmodel.Openspec{ChangeID: c.ov.ID, HeadOID: head, DefaultBranch: "main", DefaultOID: main,
		Changes: []readmodel.OpenspecEntry{{
			Name: "add-x", Dir: "openspec/changes/add-x", Found: true,
			Files: []readmodel.OpenspecFile{
				{Path: "design.md", From: readmodel.SpecFromDefault, OID: main, Kind: readmodel.SpecFile},
				{Path: "link.md", From: readmodel.SpecFromDefault, OID: main, Kind: readmodel.SpecSymlink},
				{Path: "tasks.md", From: readmodel.SpecFromHead, OID: head, Diff: "modified", Kind: readmodel.SpecFile,
					Tasks: &readmodel.OpenspecTasks{Done: 2, Total: 3}},
			},
			Places: []readmodel.OpenspecPlace{{Kind: readmodel.SpecPlaceDescription, Line: 9},
				{Kind: readmodel.SpecPlaceComment, Line: 2, Author: "bob", At: "2026-12-15T09:00:00Z"}},
			Hidden: 0,
		}}}
	tf := c.spec.Changes[0].Files[2]
	tf.Tasks = &readmodel.OpenspecTasks{Done: 2, Total: 3, Ticked: []termsafe.Text{"1.1 a"}}
	c.specFiles = map[string]readmodel.OpenspecContent{
		"add-x/tasks.md": {Change: "add-x", OpenspecFile: tf,
			Text: termsafe.TextOf("# Tasks\n- [x] 1.1 a\n- [ ] 1.2 b\n- [x] 1.3 c\n")},
		"add-x/design.md": {Change: "add-x", OpenspecFile: c.spec.Changes[0].Files[0],
			Text: termsafe.TextOf("# Design\n● あなた: \x1b[31mred\x1b[0m\n")},
	}
	return q, c
}

// specModel opens the review screen of specFixture's change at w x h and goes to tab 4.
func specModel(t *testing.T, w, h int) (*Model, *fakeQuery) {
	t.Helper()
	q, _ := specFixture()
	m, _ := navModel(t, q)
	m.width, m.height = w, h
	typ(m, "enter", "4")
	if tabs, ok := m.top().(*tabsView); !ok || tabs.cur != tabSpec {
		t.Fatalf("4: top %T", m.top())
	}
	return m, q
}

func checkWidth(t *testing.T, s string, w int) {
	t.Helper()
	for _, l := range strings.Split(s, "\n") {
		if got := ansi.StringWidth(l); got > w {
			t.Errorf("a line of %d cells at width %d: %q", got, w, ansi.Strip(l))
		}
	}
}

func TestOpenspecTab(t *testing.T) {
	t.Parallel()
	for _, sz := range comSizes {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			m, _ := specModel(t, sz[0], sz[1])
			s := comScreen(m)
			heading := "4 openspec 1"
			if sz[0] < navWide {
				heading = "4spec1"
			}
			for _, want := range []string{heading, "changes/add-x/", "design.md", "tasks.md", "2/3", "見つけた所", "PR の説明 の 9 行目", "bob のコメントの 2 行目"} {
				if !strings.Contains(s, want) {
					t.Errorf("no %q:\n%s", want, s)
				}
			}
			checkWidth(t, m.render(), sz[0])
			// The cursor is on the first file; j goes past the link to tasks.md.
			v := viewOf[*openspecTab](m)
			if r, _ := v.selected(m); r.file == nil || r.file.Path != "design.md" {
				t.Fatalf("first row: %+v", r.file)
			}
			typ(m, "j", "j", "enter")
			s = comScreen(m)
			for _, want := range []string{"この PR で直している", "進み具合 ■■■■■□□□ 2/3 ・ この PR で 1 つ付けた", "+ 1.1 a", "1.2 b"} {
				if !strings.Contains(s, want) {
					t.Errorf("tasks.md opened: no %q:\n%s", want, s)
				}
			}
			checkWidth(t, m.render(), sz[0])
			if sz[0] < navWide && strings.Contains(s, "見つけた所") {
				t.Errorf("under a width of 100 the file is shown alone:\n%s", s)
			}
			// tab goes back to the tree; k to design.md, opened from main.
			typ(m, "tab", "k", "k", "enter")
			s = comScreen(m)
			if !strings.Contains(s, "差分になし ・ main bbbbbbb") || !strings.Contains(s, "red") {
				t.Errorf("design.md:\n%s", s)
			}
			// What looks like a mark (「● あなた:」) is the file's text; no escape of the file
			// comes through, drawn or raw.
			for _, raw := range []bool{false, true} {
				m.raw = raw
				if r := m.render(); strings.Contains(r, "\x1b[31m") || strings.Contains(r, "\x1b]") {
					t.Errorf("raw %v: the file's escape is on the screen", raw)
				}
			}
		})
	}
}

// A symbolic link is listed, never read; d goes to the diff's tab only for a file in it.
func TestOpenspecTabLinkAndDiff(t *testing.T) {
	t.Parallel()
	m, _ := specModel(t, 160, 44)
	typ(m, "j", "enter")
	if s := comScreen(m); !strings.Contains(s, tSpecNotRead.In(m.lang)) {
		t.Errorf("link.md opened:\n%s", s)
	}
	if m.spec.fileKey == "add-x/link.md" {
		t.Error("the link was read")
	}
	typ(m, "tab", "k", "d")
	if tabs := m.top().(*tabsView); tabs.cur != tabSpec || m.status != tSpecNotInDiffStatus.In(m.lang) {
		t.Errorf("d on design.md: tab %d status %q", tabs.cur, m.status)
	}
	typ(m, "j", "j", "d")
	tabs := m.top().(*tabsView)
	if tabs.cur != tabDiff {
		t.Fatalf("d on tasks.md: tab %d", tabs.cur)
	}
	if f := m.diffFile(); f == nil || f.Path != "openspec/changes/add-x/tasks.md" {
		t.Errorf("the diff's file: %+v", f)
	}
	// H goes back to the openspec tab, on tasks.md.
	typ(m, "H")
	tabs = m.top().(*tabsView)
	if tabs.cur != tabSpec {
		t.Fatalf("H: tab %d", tabs.cur)
	}
	if r, _ := tabs.spec.selected(m); r.file == nil || r.file.Path != "tasks.md" {
		t.Errorf("H: on %+v", r.file)
	}
}

// An edited description or comment (the same number of threads and comments) names other
// changes: the changes found are read again, and the old ones are not shown as the new.
func TestOpenspecTabReadAgainOnEditedText(t *testing.T) {
	t.Parallel()
	m, _ := specModel(t, 160, 44)
	m.ov.Threads = []readmodel.Thread{fakeWholeThread("th_1", readmodel.Comment{ID: "cm_1", Body: "see openspec/changes/add-x/"})}
	settle := func(step string) {
		t.Helper()
		cmd := m.loadSpec()
		if cmd == nil {
			t.Fatalf("%s: not read again", step)
		}
		m.gotSpec(cmd().(specMsg))
		if m.specFound() != 1 {
			t.Fatalf("%s: found %d after reading", step, m.specFound())
		}
		if m.loadSpec() != nil {
			t.Fatalf("%s: read again with nothing changed", step)
		}
	}
	settle("a thread added")
	for _, c := range []struct {
		step string
		edit func()
	}{
		{"the description edited", func() { m.ov.Body = "see openspec/changes/add-y/" }},
		{"a comment edited", func() { m.ov.Threads[0].Comments[0].Body = "see openspec/changes/add-z/" }},
		// The same text moved between the description and a comment is another key.
		{"text moved", func() {
			m.ov.Body, m.ov.Threads[0].Comments[0].Body = m.ov.Threads[0].Comments[0].Body, m.ov.Body
		}},
	} {
		c.edit()
		if m.specFound() != -1 {
			t.Errorf("%s: the changes read before are shown as the new text's", c.step)
		}
		settle(c.step)
	}
}

// A change found by the diff says so where the places are (#300); with the head's commit
// gone and nothing found, the tab says the head is missing too.
func TestOpenspecTabDiffPlace(t *testing.T) {
	t.Parallel()
	for _, sz := range comSizes {
		q, c := specFixture()
		c.spec.Changes[0].Places = []readmodel.OpenspecPlace{{Kind: readmodel.SpecPlaceDiff}}
		m, _ := navModel(t, q)
		m.width, m.height = sz[0], sz[1]
		typ(m, "enter", "4")
		if s := comScreen(m); !strings.Contains(s, "  PR の差分") || strings.Contains(s, "0 行目") {
			t.Errorf("%v: the diff is not a place:\n%s", sz, s)
		}
		checkWidth(t, m.render(), sz[0])

		q, c = specFixture()
		c.spec.Changes, c.spec.HeadMissing, c.spec.DiffUnread = nil, true, true
		m, _ = navModel(t, q)
		m.width, m.height = sz[0], sz[1]
		typ(m, "enter", "4")
		if s := comScreen(m); !strings.Contains(s, "openspec の変更は見つかりません") || !strings.Contains(s, "head のコミットが手元にありません") ||
			!strings.Contains(s, "差分を読めません") {
			t.Errorf("%v: head missing, nothing found:\n%s", sz, s)
		}
	}
}

// With no change found the tab is grey, says so, and gt passes it over.
func TestOpenspecTabNone(t *testing.T) {
	t.Parallel()
	for _, sz := range comSizes {
		q, _ := fakeFixture()
		m, _ := navModel(t, q)
		m.width, m.height = sz[0], sz[1]
		typ(m, "enter", "4")
		s := comScreen(m)
		if !strings.Contains(s, "openspec の変更は見つかりません") || m.specFound() != 0 || !m.tabGrey(tabSpec) {
			t.Errorf("%v: no change found (found %d):\n%s", sz, m.specFound(), s)
		}
		checkWidth(t, m.render(), sz[0])
		typ(m, "3", "g", "t")
		if tabs := m.top().(*tabsView); tabs.cur == tabSpec {
			t.Errorf("%v: gt went to the grey openspec tab", sz)
		}
	}
}
