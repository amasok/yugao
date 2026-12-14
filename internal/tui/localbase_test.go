package tui

import "testing"

// A bare repository without remote-tracking refs: the notice is said on the status line
// when the screen opens, and the overview marks the base as the local branch
// (openspec/changes/archive/2026-12-14-ghq-anywhere design-bare.md 4.4).
func TestLocalBaseNotice(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture() // the notice is Options' text: the list and overview from the fakes
	opt := q.options()
	opt.LocalBase = "この bare には remote-tracking の ref がありません"
	opt.LocalBaseMark = "手元のブランチ"
	r := start(t, opt)
	r.waitFor("remote-tracking の ref がありません")
	r.waitFor("● あなたの番")
	r.key("enter")
	r.waitFor("feat/x → main (手元のブランチ)")
}
