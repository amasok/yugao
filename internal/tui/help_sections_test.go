package tui

import (
	"context"
	"strings"
	"testing"
)

// The key list (R7) is laid out as anywhere, the vim motions, then the screen's keys and
// marks, in that order, on a repository's screens and on both pages of the cross view.
func TestHelpSectionsInOrder(t *testing.T) {
	t.Parallel()
	order := func(t *testing.T, s string, want ...string) {
		t.Helper()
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
	order(t, strings.Join(helpLines(m, m.theList(), "A 相談"), "\n"),
		"── どこでも", "H・ctrl+o 戻る  L 進む  gh 移動の履歴", "── vim の動き", "]u/[u", ":42",
		"── この画面 (キーと印)", " 一覧")

	c := NewCross(context.Background(), CrossOptions{Poll: -1, Auto: -1, PlannedPoll: -1})
	c.width, c.height = 160, 60
	c.help = true
	c.toPage(pageDash)
	order(t, crossScreen(c), "── どこでも", "── vim の動き", "h/l 前・次のセクション", "── この画面 (キーと印)", "ロの列の印")
	c.toPage(pageRepos)
	c.help = true
	order(t, crossScreen(c), "── どこでも", "── vim の動き", "── この画面 (キーと印)", "\n リポジトリの管理", "a 登録")
}
