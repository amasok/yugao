package tui

import (
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/mdrender"
	"github.com/amasok/yugao/internal/termsafe"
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
	want    []mdJob // what the screen on show wants drawn
	wantSet map[mdJob]bool
	busy    bool // a drawing command runs (or waits to retry)
	gen     int  // counts the drawing commands ended, so that the preview lays out again
	// record, when set, takes every body asked for (mdWant): the diff keeps those its frames
	// drew raw for want of their drawing, asks for them again each time it is drawn, and
	// makes its rows again when a drawing ends (diffState.mdJobs).
	record *[]mdJob
}

// toggleRaw switches the screens between the drawn and the raw Markdown (m). The choice is
// one in the process (Model.raw, openspec/changes/archive/2026-12-17-tui-redesign design-review.md 8 章): every
// tab and preview shows the same. The confirmations before sending keep their own choice
// (pubView's pubRaw, the send screens' drawn; stage 6 remakes them) and do not come here.
func toggleRaw(m *Model) {
	m.raw = !m.raw
	m.setStatus(rawWord(m, m.raw))
}

// rawWord is what the status line says once m switched to raw (or back).
func rawWord(m *Model, raw bool) string {
	if raw {
		return tRawOn.In(m.lang)
	}
	return tRawOff.In(m.lang)
}

// rawMarks are the Markdown's marks the raw text shows grey (design.md 7.1).
const rawMarks = ">|-`#*"

// rawStyle is t, raw Markdown, as lines of at most width cells after indent, with its marks
// grey. It takes only a termsafe.Text: the text has no escape of its own left, so that the
// only colors in the lines are the SGR yugao puts around the marks.
func rawStyle(t termsafe.Text, indent string, width int) []string {
	lines := wrap(t, indent, width)
	for i, l := range lines {
		lines[i] = indent + greyMarks(strings.TrimPrefix(l, indent))
	}
	return lines
}

// greyMarks is s with each run of rawMarks in the dim style.
func greyMarks(s string) string {
	if !strings.ContainsAny(s, rawMarks) {
		return s
	}
	var b, run strings.Builder
	flush := func() {
		if run.Len() > 0 {
			b.WriteString(stDim.Render(run.String()))
			run.Reset()
		}
	}
	for _, r := range s {
		if strings.ContainsRune(rawMarks, r) {
			run.WriteRune(r)
			continue
		}
		flush()
		b.WriteRune(r)
	}
	flush()
	return b.String()
}

// mdWant asks for body to be drawn at width.
func (m *Model) mdWant(body string, width int) {
	j := mdJob{body: body, width: width}
	if m.md.record != nil {
		*m.md.record = append(*m.md.record, j)
	}
	if m.md.wantSet[j] || len(m.md.want) >= mdBatch {
		return
	}
	if m.md.wantSet == nil {
		m.md.wantSet = map[mdJob]bool{}
	}
	m.md.wantSet[j] = true
	m.md.want = append(m.md.want, j)
}

// mdTheme is the theme the Markdown is drawn with: the setting's, its marks and rules in
// ASCII while the ASCII set is in use (#208), its headings with their # under NO_COLOR
// (#313).
func (m *Model) mdTheme() mdrender.Theme {
	return m.opt.Theme.WithASCII(gl().ascii).WithNoColor(th().noColor)
}

// mdText is body drawn to width cells, or its raw text when raw is set, when it is not drawn
// yet (then it is asked for), or when it is not to be drawn. drawn reports which.
func mdText[S ~string](m *Model, body S, width int, raw bool) (text string, drawn bool) {
	if raw {
		return shown(body), false
	}
	res, ok := m.mdr.Cached(string(body), width, m.mdTheme())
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
	if raw {
		return rawStyle(textOf(body), indent, width)
	}
	inner := max(width-cellWidth(indent), 10)
	text, drawn := mdText(m, body, inner, raw)
	if !drawn {
		return wrap(text, indent, width)
	}
	// glamour counts a glyph of ambiguous width one cell: kept to inner as the screen
	// counts it (#208).
	lines := fitLines(trimBlank(strings.Split(text, "\n")), inner)
	for i, l := range lines {
		lines[i] = indent + l
	}
	return lines
}

// textOf is s as a termsafe.Text: a Text as it is, anything else through termsafe.
func textOf[S ~string](s S) termsafe.Text {
	if t, ok := any(s).(termsafe.Text); ok {
		return t
	}
	return termsafe.TextOf(string(s))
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
	r, theme, ctx := m.mdr, m.mdTheme(), m.ctx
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
