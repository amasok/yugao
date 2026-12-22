package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// mdBody is a comment with a list, code and a link.
const mdBody = "- a\n- b\n\n`code` と [見える文字](https://evil.example/x)"

// spec: 箇条書きのコメント. The thread screen draws the agent's Markdown, and m shows the
// raw text; the overview's description switches the same way, on its own.
func TestThreadMarkdownToggle(t *testing.T) {
	t.Parallel()
	// The agent's comment as the store gives it back (TestFakeMatchesWire).
	q, c := fakeFixture()
	c.ov.Threads = []readmodel.Thread{fakeWholeThread("th_1", fakeComment("cm_1", agent, mdBody))}
	r := start(t, q.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("─ 説明 (下書き") // the title shows on the list's rows too (#206)
	r.key("t")
	r.waitFor("スレッド (1)")
	r.key("enter")
	r.waitFor("r 書く") // the thread screen (the comments' tab draws the comments too)
	r.waitFor("◆ agent:mcp:claude-code")
	r.waitFor("• a")
	r.waitFor("見える文字 ⟨https://evil.example/x⟩")
	if strings.Contains(r.screen(), "- a") {
		t.Fatalf("the list is raw:\n%s", r.screen())
	}
	if strings.Contains(r.raw(), "\x1b]8;") {
		t.Fatal("a terminal hyperlink reached the screen")
	}
	r.key("m")
	r.waitFor("- a")
	r.waitFor("`code`")
	if strings.Contains(r.screen(), "• a") {
		t.Fatalf("still drawn after m:\n%s", r.screen())
	}
	// One choice in the process (design-review.md 8 章): the overview is raw too, and m there
	// draws the thread again.
	r.key("q", "1") // the comments' tab, then the overview's
	r.waitFor("d 差分")
	r.waitFor("─ 説明 (下書き") // (no room there for the words of m: what m says tells it was raw)
	r.key("m")
	r.waitFor("Markdown を整えて出します")
	r.key("t", "enter")
	r.waitFor("• a")
	r.key("m")
	r.waitFor("- a")
}

// The input's ctrl+p shows the body drawn, and again goes back to writing it; keys do not
// write into the hidden textarea.
func TestInputPreviewCtrlP(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	r := start(t, q.writeOptions())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("─ 説明 (下書き") // the title shows on the list's rows too (#206)
	r.key("C")
	r.waitFor("全体のコメント")
	r.typeText("- x")
	r.key("ctrl+p")
	r.waitFor("整形の確認 (ctrl+p で入力に戻る)")
	r.waitFor("• x")
	r.typeText("zz")
	r.key("ctrl+p")
	r.waitFor("ctrl+p 整形の確認")
	if tuiInputBody(r) != "- x" {
		t.Fatalf("body = %q", tuiInputBody(r))
	}
}

func tuiInputBody(r *run) string {
	if r.p.m.input == nil {
		return ""
	}
	return r.p.m.input.body()
}
