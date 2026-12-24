package mdrender

import (
	"context"
	"io"
	"os"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/amasok/yugao/internal/testsupport/await"
)

var sgrRe = regexp.MustCompile("\x1b\\[[0-9;:]*m")

// plain is s without its SGR sequences and without the spaces glamour pads lines with.
func plain(s string) string {
	s = sgrRe.ReplaceAllString(s, "")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.Join(lines, "\n")
}

// assertTerminalSafe fails when s has anything a terminal acts on but SGR: another escape
// sequence, a C0 control but \n and \t, DEL or a C1 control.
func assertTerminalSafe(t *testing.T, s string) {
	t.Helper()
	for i, r := range sgrRe.ReplaceAllString(s, "") {
		if (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			t.Fatalf("control character U+%04X at %d in %q", r, i, s)
		}
	}
}

// render draws body at width 80 through Render, waiting for the drawing however busy the
// machine is, and fails t when it takes more than Render's 2-second wait in CPU time
// (cpuRenderer).
func render(t *testing.T, body string) Result {
	t.Helper()
	return renderAs(t, body, 80, Dark)
}

// renderAs is render at width with theme.
func renderAs(t *testing.T, body string, width int, theme Theme) Result {
	t.Helper()
	res := cpuRenderer(t, defaultWait, nil).Render(context.Background(), body, width, theme)
	assertTerminalSafe(t, res.Text)
	return res
}

func mustContain(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in\n%s", w, got)
		}
	}
}

func TestRenderFormats(t *testing.T) {
	t.Parallel()
	res := render(t, "# 見出し\n\n- a\n- b\n\n`code` と **太字**\n")
	if res.Reason != Rendered {
		t.Fatalf("reason %v", res.Reason)
	}
	got := plain(res.Text)
	mustContain(t, got, "見出し", "• a", "• b", "code", "太字")
	if strings.Contains(got, "- a") || strings.Contains(got, "**") {
		t.Errorf("not formatted:\n%s", got)
	}
	if !strings.Contains(res.Text, "\x1b[") {
		t.Error("no style at all")
	}
}

// Spec: a link whose text differs from its URL shows the URL, and no OSC 8 is written.
func TestRenderLinkShowsURL(t *testing.T) {
	t.Parallel()
	res := render(t, "[github.com/amasok/yugao](https://evil.example/x) and [](https://empty.example) and [js](javascript:alert(1))\n")
	got := plain(res.Text)
	mustContain(t, got, "github.com/amasok/yugao ⟨https://evil.example/x⟩", "⟨https://empty.example⟩", "js ⟨javascript:alert(1)⟩")
	if strings.Contains(res.Text, "\x1b]") {
		t.Errorf("OSC in %q", res.Text)
	}
}

func TestRenderAutolinksAndTables(t *testing.T) {
	t.Parallel()
	res := render(t, "<https://auto.example/a> www.bare.example\n\n| a | b |\n|---|---|\n| [l](https://cell.example) | 2 |\n")
	got := plain(res.Text)
	mustContain(t, got, "https://auto.example/a", "www.bare.example", "l ⟨https://cell.example⟩")
	if strings.Contains(res.Text, "\x1b]") {
		t.Errorf("OSC in %q", res.Text)
	}
}

// Spec: an image is not fetched and HTML is shown as text.
func TestRenderImageAndHTML(t *testing.T) {
	t.Parallel()
	res := render(t, "![x](https://example.com/a.png) <img src=x onerror=y>\n\n<details>\n<summary>more</summary>\nhidden\n</details>\n\n[![badge *b*](https://img.example/b.svg)](https://link.example)\n")
	got := plain(res.Text)
	mustContain(t, got,
		"[画像: x] ⟨https://example.com/a.png⟩", "<img src=x onerror=y>",
		"<details>", "<summary>more</summary>", "hidden", "</details>",
		"[画像: badge b] ⟨https://img.example/b.svg⟩ ⟨https://link.example⟩")
}

// Entities cannot bring back what termsafe took out: &#27; is ESC, &#x9d; a C1 control.
func TestRenderAttackEntities(t *testing.T) {
	t.Parallel()
	for _, body := range []string{
		"a &#27;]8;;https://evil.example&#7;click&#27;]8;;&#7; b",
		"&#x1b;]52;c;aGVsbG8=&#x07;",
		"&#x1b;[2J&#x1b;[H&#x1b;[?25l &#x1b;[8mhidden",
		"`&#x1b;[31m code &#x9b;2J`",
		"# &#x1b;P1;2|x&#x1b;\\ heading",
		"[t](https://a.example/&#x1b;]52;;x&#x07;) ![i&#x1b;[5m](https://b.example/&#x9d;)",
		"&#0; &#x110000; &#xD800; &amp;lt;",
	} {
		res := render(t, body)
		if strings.Contains(res.Text, "\x1b]") || strings.Contains(res.Text, "\x1bP") || strings.Contains(res.Text, "\x1b[2J") || strings.Contains(res.Text, "\x1b[8m") {
			t.Errorf("%q: escape reached the output: %q", body, res.Text)
		}
	}
	got := plain(render(t, "&amp;lt; &lt;b&gt; a&amp;b").Text)
	mustContain(t, got, "&lt; <b> a&b")
}

// SGR passes sgrOnly, so an SGR made from entities (hidden text, colors) must be stopped
// before glamour: in text, code spans, strikethrough and table cells.
func TestRenderAttackEntitySGR(t *testing.T) {
	t.Parallel()
	for _, body := range []string{
		"a &#x1b;[8mhidden",
		"`&#x1b;[31m code`",
		"~~&#x1b;[8m~~",
		"| a |\n|---|\n| &#x1b;[30;40mx |",
		"# &#27;[5mh",
		"[&#x1b;[8mt](https://a.example)",
	} {
		res := render(t, body)
		for _, seq := range []string{"\x1b[8m", "\x1b[31m", "\x1b[30;40m", "\x1b[5m"} {
			if strings.Contains(res.Text, seq) {
				t.Errorf("%q: %q reached the output", body, seq)
			}
		}
	}
}

// Entities in a URL are shown decoded; an autolink is cut like any URL.
func TestRenderURLEntitiesAndAutolinkClip(t *testing.T) {
	t.Parallel()
	got := plain(render(t, "[q](https://a.example/?x=1&amp;y=2) ![i](https://b.example/?a&amp;b)").Text)
	mustContain(t, got, "⟨https://a.example/?x=1&y=2⟩", "⟨https://b.example/?a&b⟩")
	long := "https://a@auto.example/" + strings.Repeat("a", 3000) // (with an "@" it is not shortened)
	got = strings.ReplaceAll(plain(render(t, "<"+long+">").Text), "\n", "")
	if !strings.Contains(got, long[:MaxURLRunes]+"…") || strings.Contains(got, long[:MaxURLRunes+1]) {
		t.Errorf("autolink not cut at %d", MaxURLRunes)
	}
}

func TestRenderByteOrderMark(t *testing.T) {
	t.Parallel()
	got := plain(render(t, "\xef\xbb\xbf# h").Text)
	if strings.Contains(got, "#") || strings.Contains(got, "\xef\xbb\xbf") {
		t.Errorf("got %q", got)
	}
}

// The raw body that comes back (too large, too deep) is through termsafe too.
func TestRenderAttackRawIsClean(t *testing.T) {
	t.Parallel()
	body := strings.Repeat("x", MaxBodyBytes) + "\x1b]52;c;aGk=\x07\u009b2J‮"
	res := render(t, body)
	if res.Reason != TooLarge || !res.Raw() {
		t.Fatalf("reason %v", res.Reason)
	}
	if strings.ContainsAny(res.Text, "\x1b\x07\u009b‮") {
		t.Error("raw text not cleaned")
	}
}

// The limits: each body is drawn, or turned away, within Render's 2-second wait. The wait is
// counted in the CPU time of the drawing (cpuRenderer, #149), not on the clock of a machine
// that other tests keep busy.
func TestRenderLimits(t *testing.T) {
	t.Parallel()
	r := cpuRenderer(t, defaultWait, nil)
	render := func(t *testing.T, body string) Result {
		t.Helper()
		res := r.Render(context.Background(), body, 80, Dark)
		assertTerminalSafe(t, res.Text)
		return res
	}
	if res := render(t, strings.Repeat("a", MaxBodyBytes)); res.Reason != Rendered {
		t.Errorf("65,536 bytes: %v", res.Reason)
	}
	if res := render(t, strings.Repeat("a", MaxBodyBytes+1)); res.Reason != TooLarge {
		t.Errorf("65,537 bytes: %v", res.Reason)
	}
	for _, tt := range []struct {
		name string
		body string
		want Reason
	}{
		{"lists 20", strings.Repeat("- ", MaxNesting) + "x", Rendered},
		{"lists 21", strings.Repeat("- ", MaxNesting+1) + "x", TooDeep},
		{"quotes 20", strings.Repeat("> ", MaxNesting) + "x", Rendered},
		{"quotes 21", strings.Repeat("> ", MaxNesting+1) + "x", TooDeep},
		{"quotes and lists 21", strings.Repeat("> - ", 11) + "x", TooDeep},
		{"quotes 30000", strings.Repeat(">", 30000) + "x", TooDeep},
		{"emphasis deep", strings.Repeat("*", 30000) + "a" + strings.Repeat("*", 30000), TooDeep},
	} {
		res := render(t, tt.body)
		if res.Reason != tt.want {
			t.Errorf("%s: reason %v, want %v", tt.name, res.Reason, tt.want)
		}
	}
}

func TestRenderClipsURL(t *testing.T) {
	t.Parallel()
	long := "https://a@long.example/" + strings.Repeat("a", 3000) // (with an "@" it is not shortened)
	got := plain(render(t, "[x]("+long+")").Text)
	got = strings.ReplaceAll(got, "\n", "")
	if !strings.Contains(got, long[:MaxURLRunes]+"…⟩") || strings.Contains(got, long[:MaxURLRunes+1]) {
		t.Errorf("URL not cut at %d", MaxURLRunes)
	}
}

// Code is not colored: the line stays in one piece, not split by chroma's styles.
func TestRenderCodeNotColored(t *testing.T) {
	t.Parallel()
	res := render(t, "```go\nfunc main() { return \"s\" }\n```\n")
	if !strings.Contains(res.Text, "func main() { return \"s\" }") {
		t.Errorf("code split by styles: %q", res.Text)
	}
}

// The style is fixed: GLAMOUR_STYLE and the like are not read. The themes differ.
// glamour prints a warning to stdout for a node it does not know; none must reach the screen.
func TestRenderWritesNothingToStdout(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	render(t, "[a][r]\n\n[r]: https://r.example\n\n<div>x</div>\n\n- [ ] task\n\n~~s~~ a[^1]\n\n[^1]: note\n\nterm\n: def\n")
	os.Stdout = old
	_ = w.Close()
	out, _ := io.ReadAll(r)
	if len(out) > 0 {
		t.Errorf("stdout: %q", out)
	}
}

// Spec: a reference link and an ordered list keep working when a file is drawn block by block.
func TestRenderDocBlocks(t *testing.T) {
	t.Parallel()
	d, err := NewDoc([]byte("See [the spec][s].\n\n1. one\n1. two\n1. three\n\n[s]: https://spec.example\n"))
	if err != nil {
		t.Fatal(err)
	}
	r := New()
	var got []string
	for i := range d.Blocks {
		res := r.Render(context.Background(), d.Source(i), 80, Dark)
		assertTerminalSafe(t, res.Text)
		got = append(got, plain(res.Text))
	}
	mustContain(t, got[0], "the spec ⟨https://spec.example⟩")
	mustContain(t, got[1], "1. one")
	mustContain(t, got[2], "2. two")
	mustContain(t, got[3], "3. three")
	if strings.Contains(got[0], "[s]") {
		t.Errorf("reference not resolved: %s", got[0])
	}
}

func TestRenderCachesByBodyWidthTheme(t *testing.T) {
	t.Parallel()
	r := New()
	var calls atomic.Int32
	r.draw = func(text string, width int, theme Theme) Result {
		calls.Add(1)
		return draw(text, width, theme)
	}
	ctx := context.Background()
	for range 3 {
		r.Render(ctx, "*a*", 40, Dark)
	}
	if calls.Load() != 1 {
		t.Errorf("drawn %d times", calls.Load())
	}
	r.Render(ctx, "*a*", 41, Dark)
	r.Render(ctx, "*a*", 40, Light)
	r.Render(ctx, "*b*", 40, Dark)
	if calls.Load() != 4 {
		t.Errorf("drawn %d times, want 4", calls.Load())
	}
	if res, ok := r.Cached("*a*", 40, Dark); !ok || res.Reason != Rendered {
		t.Errorf("Cached = %v %v", res, ok)
	}
	if _, ok := r.Cached("*c*", 40, Dark); ok {
		t.Error("Cached found a body never drawn")
	}
}

func TestRenderPanicIsRaw(t *testing.T) {
	t.Parallel()
	r := New()
	r.draw = func(string, int, Theme) Result { panic("boom") }
	if res := r.Render(context.Background(), "x\x1b", 40, Dark); res.Reason != Failed || res.Text != "x" {
		t.Errorf("res %+v", res)
	}
}

// Spec: a body that takes longer than the limit to draw is shown raw while it draws, is never
// drawn again, and the drawing never takes more than one goroutine however often it is read.
func TestRenderSlowBodyOneGoroutine(t *testing.T) {
	synctest.Test(t, slowBodyOneGoroutine)
}

func slowBodyOneGoroutine(t *testing.T) {
	r := New()
	r.wait, r.slow = 30*time.Millisecond, 60*time.Millisecond
	release := make(chan struct{})
	var calls atomic.Int32
	r.draw = func(text string, width int, theme Theme) Result {
		calls.Add(1)
		if text == "heavy" {
			<-release
		}
		return Result{Text: "drawn " + text}
	}
	ctx := context.Background()
	base := runtime.NumGoroutine()
	if res := r.Render(ctx, "heavy", 40, Dark); res.Reason != Waiting || res.Text != "heavy" {
		t.Fatalf("first: %+v", res)
	}
	for range 20 { // reading again and again, as the TUI does every second
		if res := r.Render(ctx, "heavy", 40, Dark); res.Reason != Waiting {
			t.Fatalf("again: %+v", res)
		}
		if n := runtime.NumGoroutine(); n > base+1 {
			t.Fatalf("goroutines %d, base %d", n, base)
		}
	}
	// Other bodies wait behind it, and are raw meanwhile.
	if res := r.Render(ctx, "light", 40, Dark); res.Reason != Waiting {
		t.Fatalf("light: %+v", res)
	}
	synctest.Sleep(2 * r.slow)
	close(release)
	if res := r.Render(ctx, "light", 40, Dark); res.Reason != Rendered || res.Text != "drawn light" {
		t.Fatalf("light after: %+v", res)
	}
	for range 3 {
		if res := r.Render(ctx, "heavy", 80, Light); res.Reason != TooSlow || res.Text != "heavy" {
			t.Fatalf("heavy after: %+v", res)
		}
	}
	if res, ok := r.Cached("heavy", 40, Dark); !ok || res.Reason != TooSlow {
		t.Errorf("Cached heavy: %+v %v", res, ok)
	}
	if calls.Load() != 2 {
		t.Errorf("draw called %d times, want 2", calls.Load())
	}
	waitGoroutines(t, base)
}

// While the drawing is stuck, the queue does not grow past its limit.
func TestRenderQueueBounded(t *testing.T) {
	r := New()
	r.wait = time.Millisecond
	release := make(chan struct{})
	r.draw = func(text string, _ int, _ Theme) Result {
		<-release
		return Result{Text: text}
	}
	ctx := context.Background()
	base := runtime.NumGoroutine()
	for i := range maxQueue * 3 {
		r.Render(ctx, strings.Repeat("x", i+1), 40, Dark)
	}
	r.mu.Lock()
	queued := len(r.queue)
	r.mu.Unlock()
	if queued > maxQueue {
		t.Errorf("queue %d > %d", queued, maxQueue)
	}
	close(release)
	waitGoroutines(t, base)
}

// Many goroutines rendering the same and different bodies at once (run with -race).
func TestRenderConcurrent(t *testing.T) {
	t.Parallel()
	r := New()
	ctx := context.Background()
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 10 {
				body := "# t\n\n" + strings.Repeat("- item\n", (i+j)%4+1)
				res := r.Render(ctx, body, 40+(j%2), Theme(j%2))
				if res.Reason != Rendered && res.Reason != Waiting {
					t.Errorf("reason %v", res.Reason)
				}
			}
		}()
	}
	wg.Wait()
}

func TestRenderContextCancel(t *testing.T) {
	t.Parallel()
	r := New()
	release := make(chan struct{})
	defer close(release)
	r.draw = func(text string, _ int, _ Theme) Result {
		<-release
		return Result{Text: text}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if res := r.Render(ctx, "x", 40, Dark); res.Reason != Waiting {
		t.Errorf("res %+v", res)
	}
	if time.Since(start) > time.Second {
		t.Error("waited past the cancel")
	}
}

func waitGoroutines(t *testing.T, base int) {
	t.Helper()
	if !await.Poll(func() bool { return runtime.NumGoroutine() <= base }) {
		t.Fatalf("goroutines %d, base %d", runtime.NumGoroutine(), base)
	}
}

func TestSGROnly(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"\x1b[1;38;5;252mbold\x1b[0m\x1b[m", "\x1b[1;38;5;252mbold\x1b[0m\x1b[m"},
		{"\x1b[38:2::1:2:3mx", "\x1b[38:2::1:2:3mx"},
		{"a\x1b]8;id=1;https://evil.example\x07link\x1b]8;;\x07b", "alinkb"},
		{"a\x1b]8;;https://evil.example\x1b\\link\x1b]8;;\x1b\\b", "alinkb"},
		{"\x1b]52;c;aGVsbG8=\x07x", "x"},
		{"\x1b[2J\x1b[H\x1b[10;20H\x1b[?25l\x1b[>1m\x1b[ m\x1b[5Ax", "x"},
		{"\x1bP1;2|data\x1b\\x\x1b_Gkitty\x1b\\y\x1b^pm\x1b\\z\x1bXsos\x1b\\w", "xyzw"},
		{"\x1b7\x1b8\x1bc\x1b(Bx\x1b#8", "x"},
		{"\x1b]unterminated", "unterminated"},
		{"\x1b[12", "12"},
		{"\x1b[1\x07m", "1m"},
		{"x\x1b", "x"},
		{"\u009b2J\u009d0;t\u009c\x07\x00ok‮", "2J0;tok"},
	}
	for _, tt := range tests {
		if got := sgrOnly(tt.in); got != tt.want {
			t.Errorf("sgrOnly(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestClampWidth(t *testing.T) {
	t.Parallel()
	for in, want := range map[int]int{-5: 80, 0: 80, 3: minWidth, 80: 80, 100000: maxWidth} {
		if got := clampWidth(in); got != want {
			t.Errorf("clampWidth(%d) = %d, want %d", in, got, want)
		}
	}
	if res := render(t, strings.Repeat("長い ", 50)); res.Reason != Rendered {
		t.Error(res.Reason)
	}
}
