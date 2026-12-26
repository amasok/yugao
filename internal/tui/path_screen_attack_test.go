package tui

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// A file name with a newline and a tab (git allows them) makes no fake line on the
// overview, in the diff header, in the file list or in a thread's position (#52).
func TestAttackFileNameNewlineOnScreens(t *testing.T) {
	t.Parallel()
	const name = "x.go\nFAKEROW_ADMIN +9 -9\r\t●FAKE2"
	r0 := gitfixture.New(t)
	r0.Write("a.go", "1\n2\n")
	r0.Commit("base")
	r0.Branch("feat/x")
	r0.Write("a.go", "1\n2\n3\n")
	r0.Write(name, "package x\n")
	r0.Commit("change")
	f := openFixture(t, r0)
	ctx := context.Background()
	if _, err := f.other.Review.AddComment(ctx, agent, app.CommentInput{Change: f.change, Path: "a.go", Side: "RIGHT", StartLine: 3, Line: 3, Body: "x"}); err != nil {
		t.Fatal(err)
	}
	r := startFrames(t, f.options(), 120, 30)
	r.waitFor("● あなたの番")
	check := func(where string) {
		t.Helper()
		scr := r.p.screen.Load().(string)
		for _, l := range strings.Split(scr, "\n") {
			tl := strings.TrimSpace(l)
			if strings.HasPrefix(tl, "FAKEROW_ADMIN") || strings.HasPrefix(tl, "●FAKE2") || strings.HasPrefix(tl, "+9 -9") {
				t.Errorf("%s: a fake line %q in\n%s", where, l, scr)
			}
		}
	}
	r.key("enter")
	r.waitFor("スレッド")
	r.waitFor("⟨U+000A⟩FAKEROW_ADMIN")
	check("overview")
	r.key("d")
	r.waitFor("(1/2)")
	for i := 0; i < 2; i++ {
		check("diff")
		r.key("n")
	}
	r.waitFor("⟨U+000A⟩FAKEROW_ADMIN")
	r.key("f")
	r.waitFor("▸ ファイル 2 ・ 残り 2")
	r.waitFor("⟨U+0009⟩")
	check("file list")
	r.key("q")
	r.key("q")
	r.checkAll()
}
