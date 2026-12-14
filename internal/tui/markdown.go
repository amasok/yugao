package tui

import (
	"os"
	"reflect"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/mdrender"
)

// Drawing Markdown (design.md 3.9). The screens never wait for glamour: they show what the
// renderer remembers (Cached) and the raw text until it is drawn. What a screen wants drawn
// is collected while it is laid out, and one command at a time draws it off the UI's
// goroutine (mdCmd); its end lays the screen out again.

// ThemeFor is the style for the setting ui.theme: "dark", "light", or (anything else)
// what the terminal's background is, asked before the TUI starts.
func ThemeFor(setting string) mdrender.Theme {
	switch setting {
	case "dark":
		return mdrender.Dark
	case "light":
		return mdrender.Light
	}
	if lipgloss.HasDarkBackground(os.Stdin, os.Stdout) {
		return mdrender.Dark
	}
	return mdrender.Light
}

// mdBatch is how many bodies one command draws.
const mdBatch = 16

// mdRetry is how long to wait before asking again when nothing could be drawn (the
// renderer is busy with a slow body, or its queue is full).
const mdRetry = 500 * time.Millisecond

type mdJob struct {
	body  string
	width int
}

type (
	// mdDoneMsg is the end of a drawing command; stalled when it drew nothing.
	mdDoneMsg struct{ stalled bool }
	// mdRetryMsg lets the next drawing command start after a stalled one.
	mdRetryMsg struct{}
)

// mdState is what the TUI keeps for drawing Markdown.
type mdState struct {
	raw     map[reflect.Type]bool // the kinds of screen (rawMD's T) showing the raw Markdown (m)
	want    []mdJob               // what the screen on show wants drawn
	wantSet map[mdJob]bool
	busy    bool // a drawing command runs (or waits to retry)
	gen     int  // counts the drawing commands ended, so that the preview lays out again
}

// rawMD reports whether the screens of type T show the raw Markdown. The choice is the
// kind of screen's, kept when a screen of that kind is closed and opened again.
func rawMD[T view](m *Model) bool { return m.md.raw[reflect.TypeFor[T]()] }

// toggleRaw switches the screens of type T between the drawn and the raw Markdown (m).
func toggleRaw[T view](m *Model) {
	if m.md.raw == nil {
		m.md.raw = map[reflect.Type]bool{}
	}
	s := reflect.TypeFor[T]()
	m.md.raw[s] = !m.md.raw[s]
	if m.md.raw[s] {
		m.setStatus("生の Markdown で出します (m で整形に戻る)")
	} else {
		m.setStatus("Markdown を整形して出します (m で生に戻る)")
	}
}

// mdWant asks for body to be drawn at width.
func (m *Model) mdWant(body string, width int) {
	j := mdJob{body: body, width: width}
	if m.md.wantSet[j] || len(m.md.want) >= mdBatch {
		return
	}
	if m.md.wantSet == nil {
		m.md.wantSet = map[mdJob]bool{}
	}
	m.md.wantSet[j] = true
	m.md.want = append(m.md.want, j)
}

// mdText is body drawn to width cells, or its raw text when raw is set, when it is not drawn
// yet (then it is asked for), or when it is not to be drawn. drawn reports which.
func mdText[S ~string](m *Model, body S, width int, raw bool) (text string, drawn bool) {
	if raw {
		return shown(body), false
	}
	res, ok := m.mdr.Cached(string(body), width, m.opt.Theme)
	if !ok {
		m.mdWant(string(body), width)
		return shown(body), false
	}
	return res.Text, !res.Raw()
}

// mdLines is body as lines of at most width cells, each after indent: drawn (without the
// blank lines around it) or raw and wrapped. body is a termsafe.Text of readmodel, or the
// app's own text.
func mdLines[S ~string](m *Model, body S, indent string, width int, raw bool) []string {
	inner := max(width-ansi.StringWidth(indent), 10)
	text, drawn := mdText(m, body, inner, raw)
	if !drawn {
		return wrap(text, indent, width)
	}
	lines := trimBlank(strings.Split(text, "\n"))
	for i, l := range lines {
		lines[i] = indent + l
	}
	return lines
}

// trimBlank is lines without the blank ones at their start and end.
func trimBlank(lines []string) []string {
	blank := func(s string) bool { return strings.TrimSpace(ansi.Strip(s)) == "" }
	for len(lines) > 0 && blank(lines[0]) {
		lines = lines[1:]
	}
	for len(lines) > 0 && blank(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// showsMD reports whether the screen on show draws Markdown.
func (m *Model) showsMD() bool {
	if m.help {
		return false
	}
	if m.input != nil {
		if m.input.preview {
			return true
		}
		// The screen kept in sight under the input (underView) draws its Markdown there.
		_, under := m.top().(underView)
		v, md := m.top().(mdView)
		return under && md && v.showsMD(m)
	}
	if v, ok := m.top().(mdView); ok {
		return v.showsMD(m)
	}
	return false
}

// mdCmd draws what the screen wants drawn, when no drawing command runs: the screen is laid
// out (without being shown) to learn what it wants.
func (m *Model) mdCmd() tea.Cmd {
	if m.md.busy || !m.showsMD() {
		return nil
	}
	m.md.want, m.md.wantSet = m.md.want[:0], nil
	m.render()
	if len(m.md.want) == 0 {
		return nil
	}
	jobs := append([]mdJob(nil), m.md.want...)
	m.md.want, m.md.wantSet = m.md.want[:0], nil
	m.md.busy = true
	r, theme, ctx := m.mdr, m.opt.Theme, m.ctx
	return func() tea.Msg {
		drew := false
		for _, j := range jobs {
			if ctx.Err() != nil {
				break
			}
			if res := r.Render(ctx, j.body, j.width, theme); res.Reason != mdrender.Waiting {
				drew = true
			}
		}
		return mdDoneMsg{stalled: !drew}
	}
}

// mdDone is the end of a drawing command.
func (m *Model) mdDone(msg mdDoneMsg) tea.Cmd {
	m.md.gen++
	if msg.stalled {
		return tea.Tick(mdRetry, func(time.Time) tea.Msg { return mdRetryMsg{} })
	}
	m.md.busy = false
	return nil
}
