package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// atkSpecModel is the review screen's openspec tab with the given entries.
func atkSpecModel(t *testing.T, w, h int, spec readmodel.Openspec, files map[string]readmodel.OpenspecContent) *Model {
	t.Helper()
	q, c := fakeFixture()
	spec.ChangeID = c.ov.ID
	c.spec = spec
	c.specFiles = files
	m, _ := navModel(t, q)
	m.width, m.height = w, h
	typ(m, "enter", "4")
	if tabs, ok := m.top().(*tabsView); !ok || tabs.cur != tabSpec {
		t.Fatalf("4: top %T", m.top())
	}
	return m
}

func atkWide() (readmodel.Openspec, map[string]readmodel.OpenspecContent) {
	oid := strings.Repeat("c", 40)
	long := strings.Repeat("とても長い名前", 12)
	var entries []readmodel.OpenspecEntry
	files := map[string]readmodel.OpenspecContent{}
	for i := range 8 {
		name := fmt.Sprintf("change-%d-%s", i, strings.Repeat("x", 80))
		e := readmodel.OpenspecEntry{Name: name, Dir: "openspec/changes/" + name, Found: i != 3, Truncated: i == 1,
			Hidden: i, Places: []readmodel.OpenspecPlace{
				{Kind: readmodel.SpecPlaceDescription, Line: 1 << 20},
				{Kind: readmodel.SpecPlaceComment, Line: 99999, Author: termsafe.TextOf("日本語のユーザー" + strings.Repeat("u", 80)), At: "2026-12-15T09:00:00Z"},
				{Kind: readmodel.SpecPlaceComment, Line: 1, Author: termsafe.TextOf("e\x1b[31mvil\x1b]0;x\x07"), At: "2026-12-15T09:00:00Z"},
			}}
		if e.Found {
			for j := range 64 {
				p := fmt.Sprintf("specs/%s/%02d.md", long, j)
				if j == 0 {
					p = "tasks.md"
				}
				f := readmodel.OpenspecFile{Path: p, From: readmodel.SpecFromDefault, OID: oid, Kind: readmodel.SpecFile}
				if j == 0 {
					f.Tasks = &readmodel.OpenspecTasks{Done: 7, Total: 3}
				}
				if j == 1 {
					f.Tasks = &readmodel.OpenspecTasks{}
				}
				if j == 2 {
					f.Kind, f.Diff = readmodel.SpecSymlink, "added"
					f.From = readmodel.SpecFromHead
				}
				if j == 3 {
					f.Kind = readmodel.SpecSubmodule
				}
				e.Files = append(e.Files, f)
				files[name+"/"+p] = readmodel.OpenspecContent{Change: name, OpenspecFile: f,
					Text: termsafe.TextOf(strings.Repeat("日本語の長い行 and a long long line without any break ", 30) + "\n\x1b[31mred\x1b[0m\x1b]0;t\x07\n" + strings.Repeat("l\n", 200))}
			}
		}
		entries = append(entries, e)
	}
	return readmodel.Openspec{HeadOID: oid, DefaultBranch: strings.Repeat("b", 80), DefaultOID: oid, Changes: entries, More: 5, HeadMissing: true}, files
}

// With the widest names, 8 changes of 64 files, odd counts and a missing head, no line of the
// tab passes the width, the screen is not taller than the height, and no escape comes out;
// every key leaves it in the same state.
func TestAttackOpenspecTabWidthsAndHeights(t *testing.T) {
	t.Parallel()
	for _, sz := range [][2]int{{80, 24}, {100, 30}, {160, 44}, {40, 12}, {20, 6}, {1, 1}} {
		t.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(t *testing.T) {
			spec, files := atkWide()
			m := atkSpecModel(t, sz[0], sz[1], spec, files)
			check := func(when string) {
				t.Helper()
				r := m.render()
				if strings.Contains(r, "\x1b]") || strings.Contains(r, "\x07") || strings.Contains(r, "\x1b[31m") {
					t.Errorf("%s: an escape of the data on screen: %q", when, r)
				}
				if sz[0] >= 20 {
					checkWidth(t, r, sz[0])
				}
				if n := strings.Count(r, "\n") + 1; sz[1] >= 6 && n > sz[1] {
					t.Errorf("%s: %d lines at height %d", when, n, sz[1])
				}
			}
			check("tab")
			if sz[0] >= 80 && !strings.Contains(comScreen(m), "change-0") {
				t.Errorf("the changes are not on screen:\n%s", comScreen(m))
			}
			for _, keys := range [][]string{
				{"j", "j", "j", "j", "enter"}, {"tab"}, {"G"}, {"enter"}, {"k", "k", "enter"}, {"m"}, {"m"}, {"tab", "g", "g", "enter"},
				{"d"}, {"esc"}, {"4"}, {"j", "enter"}, {"J"}, {"K"}, {"ctrl+d"}, {"ctrl+u"}, {"pgdown"}, {"pgup"}, {"?"}, {"?"},
			} {
				typ(m, keys...)
				check(strings.Join(keys, " "))
			}
		})
	}
}

// No change found, a change not in any tree, an error reading a file: each is a short line,
// no panic, and nothing but the grey tab.
func TestAttackOpenspecTabEmptyAndMissing(t *testing.T) {
	t.Parallel()
	for _, sz := range comSizes {
		spec := readmodel.Openspec{NoDefault: true, Changes: []readmodel.OpenspecEntry{
			{Name: "ghost", Dir: "openspec/changes/ghost", Found: false},
			{Name: "empty", Dir: "openspec/changes/empty", Found: true},
			{Name: "gone", Dir: "openspec/changes/gone", Found: true, Files: []readmodel.OpenspecFile{
				{Path: "a.md", From: readmodel.SpecFromHead, OID: strings.Repeat("a", 40), Kind: readmodel.SpecFile}}},
		}}
		// The file is not in the fake: reading it fails.
		m := atkSpecModel(t, sz[0], sz[1], spec, map[string]readmodel.OpenspecContent{})
		checkWidth(t, m.render(), sz[0])
		typ(m, "j", "j", "j", "enter")
		checkWidth(t, m.render(), sz[0])
		typ(m, "j", "k", "tab", "tab", "d", "H")
		r := m.render()
		checkWidth(t, r, sz[0])
		if strings.Contains(ansi.Strip(r), "panic") {
			t.Errorf("%v: %s", sz, ansi.Strip(r))
		}
	}
}
