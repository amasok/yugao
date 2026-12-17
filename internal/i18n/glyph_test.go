package i18n

import (
	"strings"
	"testing"
)

// The glyph filter (#208) rewrites the texts written here, never the arguments put in them.
func TestGlyphFilter(t *testing.T) {
	ascii := strings.NewReplacer("…", "...", "→", ">").Replace
	SetGlyphFilter(ascii)
	t.Cleanup(func() { SetGlyphFilter(nil) })

	x := newText("読み込み中… %s", "loading… %s")
	n := newTextN("%d 件 → %s", "%d item → %s", "%d items → %s")
	for _, c := range []struct{ got, want string }{
		{x.In(Ja), "読み込み中... %s"},
		{x.F(En, "a…→b"), "loading... a…→b"},
		{n.N(En, 1, 1, "…"), "1 item > …"},
		{n.N(En, 2, 2, "…"), "2 items > …"},
		{n.N(Ja, 1, 1, "→"), "1 件 > →"},
		{Message(En, Errorf(x, "c…")), "loading... c…"},
		{Message(En, ErrorfN(n, 1, 1, "→")), "1 item > →"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}

	SetGlyphFilter(nil)
	if got := x.F(En, "…"); got != "loading… …" {
		t.Errorf("without the filter: %q", got)
	}
}
