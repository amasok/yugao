package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/mdrender"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

// The preview screen as a view (#153 h).

// The view alone: before a file, reading, failed, and read.
func TestPreviewViewLines(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{{Path: "a.md", Status: "modified"}})
	var none previewView
	var sv view = &none
	var uv underView = &none
	var mv mdView = &none
	if got := sv.title(m); got != "プレビュー" {
		t.Errorf("title before a file = %q", got)
	}
	if ls := sv.lines(m, 80, 5); ls != nil {
		t.Errorf("lines before a file = %q", ls)
	}
	if ls := uv.under(m, 80, 5); ls != nil {
		t.Errorf("under before a file = %q", ls)
	}
	if !mv.showsMD(m) {
		t.Error("the preview draws Markdown")
	}
	if got := sv.keys(m); got != "c コメント  }/{ スレッド  enter スレッド  p 差分に戻る  m 整形/生" { // (design-screens.md 1.3)
		t.Errorf("keys = %q", got)
	}
	help := strings.Join(helpLines(m, &none, "A 相談"), "\n")
	if !strings.Contains(help, " プレビュー enter スレッド") || !strings.Contains(help, "┃+ 足した行がある") || strings.Contains(help, " 相談 ") {
		t.Errorf("help:\n%s", help)
	}

	loading := &previewView{path: "a.md", loading: true}
	if got := loading.title(m); !strings.Contains(got, "a.md  プレビュー") || !strings.Contains(got, "feat/x → main") {
		t.Errorf("title = %q", got)
	}
	if ls := loading.lines(m, 80, 5); len(ls) != 1 || ls[0] != " 読み込み中…" {
		t.Errorf("loading lines = %q", ls)
	}
	if ls := loading.under(m, 80, 5); ls != nil {
		t.Errorf("loading under = %q", ls)
	}
	failed := &previewView{path: "a.md", err: "ファイルを読めません: x", headOID: strings.Repeat("a", 40)}
	if ls := failed.lines(m, 80, 5); len(ls) != 1 || ls[0] != " ファイルを読めません: x" {
		t.Errorf("failed lines = %q", ls)
	}
	if got := failed.title(m); !strings.Contains(got, "(head "+shortOID(strings.Repeat("a", 40))+")") {
		t.Errorf("title with a head = %q", got)
	}

	doc, err := mdrender.NewDoc([]byte("one\n\ntwo\n\nthree\n"))
	if err != nil {
		t.Fatal(err)
	}
	read := &previewView{path: "a.md", doc: doc}
	m.pview = read
	ls := read.lines(m, 80, 3)
	if len(ls) != 3 || !strings.Contains(ansi.Strip(ls[0]), "one") {
		t.Errorf("lines = %q", ls)
	}
	if u := read.under(m, 80, 3); len(u) != 3 || ansi.Strip(u[0]) != ansi.Strip(ls[0]) {
		t.Errorf("under = %q, lines %q", u, ls)
	}
}

// p on the diff puts the Model's preview on top; going back and opening the same file again
// puts the same one, where it was, without reading the file again.
func TestPreviewViewKeepsItsPlace(t *testing.T) {
	t.Parallel()
	m := fakePreview(t, "base\n", "one\n\ntwo\n\nthree\n")
	p, ok := m.top().(*previewView)
	if !ok || p != m.pview || p.doc == nil {
		t.Fatalf("top = %#v", m.top())
	}
	screenOf(m)
	press(m, "j", "j")
	if p.block != 2 {
		t.Fatalf("block = %d", p.block)
	}
	press(m, "q")
	if _, ok := m.top().(*diffView); !ok {
		t.Fatalf("q left %#v on top", m.top())
	}
	if cmd := m.openPreview(); cmd != nil {
		t.Error("the same file was read again")
	}
	if m.top() != view(p) || p.doc == nil {
		t.Fatalf("top = %#v", m.top())
	}
	// q put the diff's cursor on the block's line, which puts the preview back on the block.
	if p.block != 2 {
		t.Errorf("block after reopening = %d", p.block)
	}
}

// Another change clears the preview in place: a read still on its way for the old one is
// dropped, even for the same path.
func TestPreviewViewClearedByAnotherChange(t *testing.T) {
	t.Parallel()
	m := fakePreview(t, "base\n", "one\n")
	p := m.pview
	path, seq := p.path, p.seq
	m.open("chg_other")
	if m.pview != p || p.path != "" || p.doc != nil || p.seq != seq {
		t.Fatalf("after another change: %+v", *p)
	}
	doc, err := mdrender.NewDoc([]byte("old\n"))
	if err != nil {
		t.Fatal(err)
	}
	m.Update(late.Of(previewTicket{seq: seq, path: path}, previewRead{doc: doc}))
	if p.doc != nil || p.path != "" {
		t.Errorf("a read for the change before was kept: %+v", *p)
	}
	if got := p.title(m); got != "プレビュー" {
		t.Errorf("title = %q", got)
	}
}

// An input opened on the preview keeps its blocks in sight, and the Markdown is drawn.
func TestPreviewViewUnderInput(t *testing.T) {
	t.Parallel()
	m := fakePreview(t, "base\n", "one\n\ntwo\n")
	screenOf(m)
	press(m, "C")
	if m.input == nil {
		t.Fatalf("no input: %q", m.status)
	}
	if !m.showsMD() {
		t.Error("the preview under an input draws no Markdown")
	}
	scr := screenOf(m)
	if !strings.Contains(scr, "one") || !strings.Contains(scr, "two") {
		t.Errorf("the blocks are not under the input:\n%s", scr)
	}
}
