package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/i18n"
)

// The key list (R7) is laid out as the note on the keys' line, the screen's keys and
// marks, anywhere, then the vim motions (openspec key-hints design.md 3 章), in that
// order, on a repository's screens and on both pages of the cross view.
func TestHelpSectionsInOrder(t *testing.T) {
	t.Parallel()
	order := func(t *testing.T, s string, want ...string) {
		t.Helper()
		s = ansi.Strip(s) // the keys' line is styled (#209)
		at := -1
		for _, w := range want {
			i := strings.Index(s, w)
			if i < 0 || i < at {
				t.Fatalf("%q missing or out of order in:\n%s", w, s)
			}
			at = i
		}
	}
	m := boardModel(1)
	note := tHelpHintNote.In(i18n.Ja)
	order(t, strings.Join(helpLines(m, m.theList(), "A 相談"), "\n"), note,
		"── この画面 (キーと印)", " 一覧",
		"── どこでも", "H 戻る  L 進む  gh 移動の履歴  ctrl+o 届いた先へ", "── vim の動き", "]u/[u", ":42")

	c := NewCross(context.Background(), CrossOptions{Poll: -1, Auto: -1, PlannedPoll: -1})
	c.width, c.height = 160, 60
	c.help = true
	c.toPage(pageDash)
	order(t, crossScreen(c), note, "── この画面 (キーと印)", "ロの列の印", "── どこでも", "── vim の動き", "h/l 前・次のセクション")
	c.toPage(pageRepos)
	c.help = true
	order(t, crossScreen(c), note, "── この画面 (キーと印)", "\n リポジトリの管理", "a 登録", "── どこでも", "── vim の動き")

	m.lang = i18n.En
	m.help = true
	order(t, m.render(), "yugao ─ keys", tHelpHintNote.In(i18n.En), "── This screen",
		" List       enter open", "── Anywhere", "── Vim keys", "]u/[u", "press any key to go back")
}

// Each screen's own part of the key list is in both languages, has no vim motion (those
// are in their own section), and the comments' tab says what its marks mean.
func TestHelpScreensOwnKeysOnly(t *testing.T) {
	t.Parallel()
	views := map[string]view{
		"list": (*listView)(nil), "diff": (*diffView)(nil), "files": (*filesView)(nil), "overview": (*overviewView)(nil),
		"thread": (*threadView)(nil), "preview": (*previewView)(nil), "edit": (*editView)(nil), "ff": (*ffView)(nil),
		"link": (*linkView)(nil), "merge": (*mergeView)(nil), "publish": (*pubView)(nil), "response": (*responseView)(nil),
		"sendall": (*sendAllView)(nil), "comments": (*commentsTab)(nil),
		"link pick": (*linkPickView)(nil), "linked": (*linkedView)(nil),
	}
	vim := []string{"j/k", "gg/G", "ctrl+d", "ctrl+f", ":42", "n/N", "}/{", "]u/[u", "]r/[r"}
	for name, v := range views {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			m := &Model{lang: l}
			s := strings.Join(v.help(m), "\n")
			if s == "" {
				t.Errorf("%s (%v): no keys", name, l)
			}
			for _, k := range vim {
				if strings.Contains(s, k) {
					t.Errorf("%s (%v): the vim motion %q is in the screen's keys:\n%s", name, l, k, s)
				}
			}
			if l == i18n.En && strings.ContainsFunc(s, func(r rune) bool { return r >= 0x3040 && r <= 0x9fff }) {
				t.Errorf("%s: Japanese in the English keys:\n%s", name, s)
			}
		}
	}
	m := &Model{lang: i18n.Ja}
	if s := strings.Join((*commentsTab)(nil).help(m), "\n"); !strings.Contains(s, "●新しい返事") || !strings.Contains(s, "!自分の返事待ち") {
		t.Errorf("the comments' marks are not explained:\n%s", s)
	}
}
