package tui

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/mdrender"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

// Attacks on the preview as a view (#153 h): the stack with two previews, reads that come
// late, and the keys and lines under an input.

// twoFilePreview is a model on the diff of docs/a.md and docs/b.md, the diff's cursor on a.md.
func twoFilePreview(t *testing.T) *Model {
	t.Helper()
	c := newFakeChange("chg_fake0000001", "feat/x", "t", "b",
		[]readmodel.Commit{{OID: fakeHeadOID, Subject: "docs"}},
		[]readmodel.DiffFile{replaced("docs/a.md", "base\n", "one\n\ntwo\n"), replaced("docs/b.md", "base\n", "uno\n\ndos\n")},
		map[string]string{"docs/a.md": "one\n\ntwo\n", "docs/b.md": "uno\n\ndos\n"})
	m := fakeModel(&fakeQuery{changes: []*fakeChange{c}}, c)
	return m
}

func loadPreview(t *testing.T, m *Model) {
	t.Helper()
	cmd := m.openPreview()
	if cmd == nil {
		t.Fatalf("no read: %q", m.status)
	}
	m.Update(cmd())
}

// Two previews on the stack are one pointer: going back through them shows the same file,
// and no screen breaks.
func TestPreviewViewTwoOnTheStack(t *testing.T) {
	t.Parallel()
	m := twoFilePreview(t)
	loadPreview(t, m)
	p := m.pview
	if p.path != "docs/a.md" {
		t.Fatalf("path = %q", p.path)
	}
	// On to the diff again (as thread -> F would), to the other file, and p.
	m.pushView(m.dview)
	press(m, "n")
	loadPreview(t, m)
	if m.pview != p || p.path != "docs/b.md" {
		t.Fatalf("pview = %p %q", m.pview, p.path)
	}
	n := 0
	for _, v := range m.stack {
		if v == view(p) {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("%d previews on the stack", n)
	}
	for _, k := range []string{"j", "k", "m", "m", "C", "esc", "?", "?"} {
		press(m, k)
		_ = screenOf(m)
	}
	press(m, "q") // to the diff
	if _, ok := m.top().(*diffView); !ok {
		t.Fatalf("q left %#v", m.top())
	}
	_ = screenOf(m)
	press(m, "q") // to the lower preview: the same pointer shows the file now open
	if m.top() != view(p) {
		t.Fatalf("top = %#v", m.top())
	}
	scr := screenOf(m)
	if !strings.Contains(scr, "docs/b.md") || !strings.Contains(scr, "uno") {
		t.Errorf("the lower preview does not show the file now open:\n%s", scr)
	}
	press(m, "q", "q", "q", "q")
	_ = screenOf(m)
}

// A read for the change before is not kept, and none is asked for while no preview is open.
func TestPreviewViewReadsWhenNotOpen(t *testing.T) {
	t.Parallel()
	m := twoFilePreview(t)
	p := m.pview
	if cmd := m.previewHeadMoved(); cmd != nil {
		t.Error("head moved with no preview open read a file")
	}
	if p.loading || p.seq != 0 {
		t.Errorf("state touched: %+v", *p)
	}
	doc, err := mdrender.NewDoc([]byte("x\n"))
	if err != nil {
		t.Fatal(err)
	}
	// A message with an empty path and seq 0 matches a view that was never opened.
	m.Update(late.Of(previewTicket{seq: 0, path: ""}, previewRead{doc: doc}))
	if p.doc != nil {
		t.Error("a read was kept by a view that is not open")
	}
	// A new diff for another head, while not open.
	m.diff.HeadOID = strings.Repeat("c", 40)
	if cmd := m.previewHeadMoved(); cmd != nil || p.loading {
		t.Error("head moved read with no path")
	}

	// Open, then another change: the late read is dropped though its seq matches the count.
	loadPreview(t, m)
	seq, path := p.seq, p.path
	m.open("chg_other")
	if p.path != "" || p.seq != seq {
		t.Fatalf("after open: %+v", *p)
	}
	m.Update(late.Of(previewTicket{seq: seq, path: path}, previewRead{doc: doc}))
	if p.doc != nil || p.path != "" {
		t.Errorf("late read kept: %+v", *p)
	}
	if cmd := m.previewHeadMoved(); cmd != nil {
		t.Error("head moved read after clear")
	}
	// The next preview in another change counts on from seq, so the old read stays old.
	if m.pview.seq != seq {
		t.Errorf("seq = %d", m.pview.seq)
	}
}

// Opening the same change again (open on the same id) keeps the place; another id clears it.
func TestPreviewViewSameChangeKeepsOnOpen(t *testing.T) {
	t.Parallel()
	m := twoFilePreview(t)
	loadPreview(t, m)
	p := m.pview
	press(m, "j")
	block := p.block
	press(m, "q")
	press(m, "p")
	if m.pview != p || p.path != "docs/a.md" || p.block != block {
		t.Errorf("place lost: path %q block %d, want %d", p.path, p.block, block)
	}
}

// The other file in the diff clears the preview in place, keeping the seq, and a read for
// the first file that comes after is dropped.
func TestPreviewViewOtherFileDropsLateRead(t *testing.T) {
	t.Parallel()
	m := twoFilePreview(t)
	cmd := m.openPreview() // a.md is read, not yet kept
	if cmd == nil {
		t.Fatal("no read")
	}
	p := m.pview
	stale := cmd()
	press(m, "q")
	press(m, "n")
	cmd2 := m.openPreview()
	if cmd2 == nil || p.path != "docs/b.md" || m.pview != p {
		t.Fatalf("b.md: %+v", *p)
	}
	m.Update(stale)
	if p.doc != nil || !p.loading {
		t.Errorf("the stale read of a.md was kept: path %q loading %v", p.path, p.loading)
	}
	m.Update(cmd2())
	if p.doc == nil || p.path != "docs/b.md" {
		t.Errorf("b.md not kept: %+v", *p)
	}
}

// Under an input: the bottom line is the input's keys, the blocks are drawn, and the help
// replaces the screen with the preview's lines.
func TestPreviewViewInputAndHelp(t *testing.T) {
	t.Parallel()
	m := fakePreview(t, "base\n", "one\n\ntwo\n")
	screenOf(m)
	for _, k := range []string{"c", "C"} {
		press(m, k)
		if m.input == nil {
			t.Fatalf("%s: no input: %q", k, m.status)
		}
		scr := screenOf(m)
		lines := strings.Split(strings.TrimRight(scr, "\n"), "\n")
		last := lines[len(lines)-1]
		if strings.Contains(last, "j/k ブロック") {
			t.Errorf("%s: the preview's keys under the input: %q", k, last)
		}
		if !strings.Contains(scr, "one") {
			t.Errorf("%s: no blocks under the input:\n%s", k, scr)
		}
		if !m.showsMD() {
			t.Errorf("%s: showsMD false under the input", k)
		}
		press(m, "esc")
		if m.input != nil {
			press(m, "esc")
		}
		if m.top() != view(m.pview) {
			t.Fatalf("%s: top = %#v", k, m.top())
		}
	}
	press(m, "?")
	if m.showsMD() {
		t.Error("help draws Markdown")
	}
	scr := screenOf(m)
	if !strings.Contains(scr, "プレビュー enter スレッド") || !strings.Contains(scr, "┃+ 足した行がある") {
		t.Errorf("help:\n%s", scr)
	}
	press(m, "esc")
	if m.help {
		t.Error("esc left help on")
	}
	if !m.showsMD() {
		t.Error("the preview draws no Markdown")
	}
}

// m switches the preview between drawn and raw, and back: one choice in the process
// (design-review.md 8 章), the PR's confirmation's apart.
func TestPreviewViewRawToggle(t *testing.T) {
	t.Parallel()
	m := fakePreview(t, "base\n", "# Title\n\n**bold**\n")
	drawn := screenOf(m)
	press(m, "m")
	if !m.raw || m.pubRaw {
		t.Fatal("m did not switch the process's choice alone")
	}
	raw := screenOf(m)
	if raw == drawn || !strings.Contains(raw, "**bold**") {
		t.Errorf("raw screen:\n%s", raw)
	}
	press(m, "m")
	if m.raw {
		t.Errorf("m twice left the preview raw (first drawing:\n%s)", drawn)
	}
}

// q, esc and p all go back to the diff, on the block's line; and from a preview that never
// loaded (failed) they go back too.
func TestPreviewViewBackKeys(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"q", "esc", "p"} {
		m := fakePreview(t, "base\n", "one\n\ntwo\n\nthree\n")
		screenOf(m)
		press(m, "j", "j")
		press(m, k)
		d, ok := m.top().(*diffView)
		if !ok {
			t.Fatalf("%s left %#v", k, m.top())
		}
		row := d.rows[d.cursor]
		if row.line.New != 5 {
			t.Errorf("%s: the diff's cursor is on new line %d, want 5", k, row.line.New)
		}
	}
	// Failed read: the screen is the error, and q still goes back.
	m := twoFilePreview(t)
	cmd := m.openPreview()
	if _, ok := cmd().(previewMsg); !ok {
		t.Fatal("no read of the file")
	}
	m.Update(late.Of(m.pview.ticket(), previewRead{err: errTest("boom")}))
	if m.pview.err == "" {
		t.Fatal("no error kept")
	}
	if !strings.Contains(screenOf(m), m.pview.err) {
		t.Error("the error is not on the screen")
	}
	press(m, "j", "enter", "c", "C", "esc", "m", "m")
	_ = screenOf(m)
	press(m, "q")
	if _, ok := m.top().(*diffView); !ok {
		t.Errorf("q left %#v", m.top())
	}
}

type errTest string

func (e errTest) Error() string { return string(e) }
