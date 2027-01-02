package tui

// The colours the screens draw with (#209): one table for a dark background and one for a
// light one, chosen when the TUI starts (ui.theme, or what the terminal's background is).
// The look is "rounded frames on a pale panel" (Charm's Glow and gum): a screen's parts are
// framed by panels (panel.go) whose ground is a little lighter than the terminal's, the
// frame of the part the keys are on in the accent.
//
// NO_COLOR is kept as before: the program's output drops every colour (Bubble Tea's colour
// profile), and what was shown by a colour alone is shown otherwise (the tab on show
// reversed, as before).

import (
	"image/color"
	"strings"
	"sync/atomic"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/mdrender"
)

// The colours of the marks, the counts and the names (#363) go by what they mean, never by
// the glyph (● is a new reply, you, and a thread not resolved): something new is Mark, the
// user's turn Warn, what the user wrote Add, what an agent wrote Agent, what another person
// wrote Author. What asks nothing of the user now (awaiting the other side, resolved, watched,
// a count of 0) has none, so that the user's turn stands out. The words and the glyphs say
// the same without a colour.

// palette is one table of the colours.
type palette struct {
	Panel  color.Color // the ground in a frame
	Stripe color.Color // the ground of every second item of a list, between Panel and Select
	Fg     color.Color // the text
	Muted  color.Color // what goes with the text: a key's words, a panel's title
	Border color.Color // a frame not focused
	Accent color.Color // the frame focused, the tab on show, a heading
	Mark   color.Color // the bar of the item under the cursor, something new
	Key    color.Color // a key in the line of keys
	Select color.Color // the ground of the item under the cursor, of the tab on show
	Add    color.Color // a line added, what the user wrote
	Del    color.Color // a line deleted, an error
	Warn   color.Color // a warning, the user's turn
	Hunk   color.Color // a hunk's heading
	Author color.Color // what another person wrote
	Agent  color.Color // what an agent wrote, its proposal
	Line   color.Color // the ground of a diff's line an agent pointed at
	Sent   color.Color // the ground of a comment the screen to send had selected

	// The diff's code, on a terminal of 24 bits of colour (diff_color.go): the grounds of the
	// lines added and removed, and the letters by what they are, read on every ground a line
	// may have (a contrast of 4.5 or more).
	AddBg, DelBg                           color.Color
	AddWord, DelWord                       color.Color // the grounds of the words that changed in them, under Fg alone
	Keyword, String, Number, Comment, Name color.Color
}

// The tables (the dark one is the sample's, issue #209's plan A).
var (
	darkPalette = palette{
		Panel: lipgloss.Color("#1D1B25"), Fg: lipgloss.Color("#E4E0EA"), Muted: lipgloss.Color("#8D88A0"),
		Border: lipgloss.Color("#3D3852"), Accent: lipgloss.Color("#A48FFF"), Mark: lipgloss.Color("#F48FC9"),
		Key: lipgloss.Color("#CFC8E6"), Select: lipgloss.Color("#2B2741"),
		Add: lipgloss.Color("#7BD8A5"), Del: lipgloss.Color("#FF8C98"), Warn: lipgloss.Color("#F5C26B"),
		Hunk: lipgloss.Color("#7FB4FF"), Author: lipgloss.Color("#C79BFF"), Agent: lipgloss.Color("#6FD3E0"),
		Line: lipgloss.Color("#3A2A4A"), Sent: lipgloss.Color("#1F2F4F"),
		Stripe: lipgloss.Color("#282535"),
		AddBg:  lipgloss.Color("#1A3328"), DelBg: lipgloss.Color("#40222C"),
		AddWord: lipgloss.Color("#2C6A4A"), DelWord: lipgloss.Color("#7A3347"),
		Keyword: lipgloss.Color("#C4A7FF"), String: lipgloss.Color("#E6C08A"), Number: lipgloss.Color("#F0A8C8"),
		Comment: lipgloss.Color("#A29DB5"), Name: lipgloss.Color("#8FBCFF"),
	}
	// The light one's text colours are read on Select too (a contrast of 4.5 or more, #363).
	lightPalette = palette{
		Panel: lipgloss.Color("#F4F2F9"), Fg: lipgloss.Color("#2A2733"), Muted: lipgloss.Color("#6E6880"),
		Border: lipgloss.Color("#C8C1DC"), Accent: lipgloss.Color("#6A4FD6"), Mark: lipgloss.Color("#AA3475"),
		Key: lipgloss.Color("#3A3450"), Select: lipgloss.Color("#E4DEF7"),
		Add: lipgloss.Color("#1A7142"), Del: lipgloss.Color("#B23343"), Warn: lipgloss.Color("#8A5800"),
		Hunk: lipgloss.Color("#2961B7"), Author: lipgloss.Color("#7C47BB"), Agent: lipgloss.Color("#126C78"),
		Line: lipgloss.Color("#EBDDF7"), Sent: lipgloss.Color("#DCE8FA"),
		Stripe: lipgloss.Color("#EAE6F2"),
		AddBg:  lipgloss.Color("#D9F0E1"), DelBg: lipgloss.Color("#FADFE2"),
		AddWord: lipgloss.Color("#9FDBB6"), DelWord: lipgloss.Color("#F0AAB4"),
		Keyword: lipgloss.Color("#6A3FC0"), String: lipgloss.Color("#7A4A00"), Number: lipgloss.Color("#9A2A68"),
		Comment: lipgloss.Color("#5F5972"), Name: lipgloss.Color("#1F55A8"),
	}
	// The light one's Add and Del with 24 bits of colour: a little darker, to be read on the
	// grounds of the lines. Fewer colours would make the Del a grey.
	lightAdd, lightDel = lipgloss.Color("#17683C"), lipgloss.Color("#A92C3C")
)

// Colors is how the TUI colours its screens: for a light background or a dark one, and
// whether NO_COLOR asks for none.
type Colors struct {
	Light   bool
	NoColor bool
	// TrueColor: the terminal is known to draw 24 bits of colour (useColorDepth).
	TrueColor bool
}

// ColorsFor is the colours for the Markdown's theme (ThemeFor) and the environment's
// NO_COLOR (set and not empty: no colours, https://no-color.org).
func ColorsFor(t mdrender.Theme, e env.Env) Colors {
	c := Colors{Light: t.Light()}
	if e != nil {
		if v, ok := e.Lookup("NO_COLOR"); ok && v != "" {
			c.NoColor = true
		}
	}
	return c
}

// theme is the styles made from one table.
type theme struct {
	from    Colors // what it was made for
	noColor bool
	pal     palette
	code    *codeLook // the diff's code's colours (nil: a terminal of fewer colours)

	// panelOn is the escape sequence that sets a panel's ground ("" with no colours).
	panelOn string
	// stripeOn is the same for every second item of a list.
	stripeOn string
	// inks are the text colours a line drawn again keeps (inkRuns, rowlist.go), by their
	// parameters in the escape sequence ("r;g;b").
	inks map[string]color.Color

	border      lipgloss.Style // a frame not focused
	borderFocus lipgloss.Style // the frame focused
	title       lipgloss.Style // a frame's title
	titleFocus  lipgloss.Style // the focused frame's title
	pillOn      lipgloss.Style // the tab (or the section) on show
	pillOff     lipgloss.Style // a tab not on show
	key         lipgloss.Style // a key in the line of keys
	keyText     lipgloss.Style // what the key does
}

// makeTheme is the styles for c.
func makeTheme(c Colors) *theme {
	p := darkPalette
	if c.Light {
		p = lightPalette
	}
	deep := c.TrueColor && !c.NoColor
	if deep && c.Light {
		p.Add, p.Del = lightAdd, lightDel
	}
	t := &theme{from: c, noColor: c.NoColor, pal: p, inks: map[string]color.Color{}}
	if deep {
		t.code = newCodeLook(p)
	}
	for _, c := range []color.Color{p.Accent, p.Mark, p.Add, p.Del, p.Warn, p.Hunk, p.Author, p.Agent} {
		r, g, b, _ := c.RGBA()
		t.inks[itoa(int(r>>8))+";"+itoa(int(g>>8))+";"+itoa(int(b>>8))] = c
	}
	t.border = lipgloss.NewStyle().Foreground(p.Border)
	t.borderFocus = lipgloss.NewStyle().Foreground(p.Accent)
	t.title = lipgloss.NewStyle().Foreground(p.Muted).Bold(true)
	t.titleFocus = lipgloss.NewStyle().Foreground(p.Accent).Bold(true)
	t.pillOn = lipgloss.NewStyle().Foreground(p.Accent).Background(p.Select).Bold(true)
	t.pillOff = lipgloss.NewStyle().Faint(true)
	t.key = lipgloss.NewStyle().Foreground(p.Key).Bold(true)
	t.keyText = lipgloss.NewStyle().Faint(true)
	if c.NoColor {
		// What a colour alone showed is shown by an attribute, as before #209.
		t.pillOn = lipgloss.NewStyle().Reverse(true)
		t.borderFocus = t.borderFocus.Bold(true)
		return t
	}
	// The panel's text colour with its ground: text with no style of its own is not left
	// in the terminal's colour (unreadable when the table is not the terminal's, as with
	// ui.theme set the other way).
	t.panelOn = ansi.Style{}.BackgroundColor(p.Panel).ForegroundColor(p.Fg).String()
	t.stripeOn = ansi.Style{}.BackgroundColor(p.Stripe).ForegroundColor(p.Fg).String()
	t.border = t.border.Background(p.Panel)
	t.borderFocus = t.borderFocus.Background(p.Panel)
	t.title = t.title.Background(p.Panel)
	t.titleFocus = t.titleFocus.Background(p.Panel)
	return t
}

// themeNow is the theme in use: the dark one until the TUI starts with another. It is the
// process's, as the glyphs are (gl).
var themeNow atomic.Pointer[theme]

func init() {
	t := makeTheme(Colors{})
	themeNow.Store(t)
	setStyles(t)
}

// th is the theme in use.
func th() *theme { return themeNow.Load() }

// useColors puts the colours of c in use: the theme and the styles of the screens made
// from it. It is called before the program runs (Run, RunCross) and when the terminal tells
// its number of colours (useColorDepth), never while a screen is drawn: it writes package
// variables, so a test that calls it is in archtest's serialTests.
func useColors(c Colors) {
	t := makeTheme(c)
	themeNow.Store(t)
	setStyles(t)
}

// foundStyles are a search's match and the one gone to (stFound, stFoundOn), in p's colours.
func foundStyles(p palette) (found, on lipgloss.Style) {
	return lipgloss.NewStyle().Foreground(p.Warn).Background(p.Select).Underline(true),
		lipgloss.NewStyle().Foreground(p.Warn).Background(p.Panel).Bold(true).Reverse(true)
}

// setStyles makes the screens' styles (render.go, rowlist.go) from t.
func setStyles(t *theme) {
	p := t.pal
	stTitle = lipgloss.NewStyle().Foreground(p.Accent).Bold(true)
	stAuthor = lipgloss.NewStyle().Foreground(p.Author)
	stAdd = lipgloss.NewStyle().Foreground(p.Add)
	stDel = lipgloss.NewStyle().Foreground(p.Del)
	stHunk = lipgloss.NewStyle().Foreground(p.Hunk)
	stThread = lipgloss.NewStyle().Foreground(p.Warn)
	stNew, stYou = lipgloss.NewStyle().Foreground(p.Mark), stAdd
	stSelect = lipgloss.NewStyle().Background(p.Select)
	stFound, stFoundOn = foundStyles(p)
	stWarn = lipgloss.NewStyle().Foreground(p.Warn).Bold(true)
	stErr = lipgloss.NewStyle().Foreground(p.Del).Bold(true)
	stRowBar = lipgloss.NewStyle().Foreground(p.Mark).Bold(true)
	stRowSel = lipgloss.NewStyle().Background(p.Select)
	stRowSelHead = stRowSel.Bold(true)
	stSectionOn = t.pillOn
	stSendMark = lipgloss.NewStyle().Background(p.Sent)
	// The diff's tab (diff_tree.go).
	stProposal = lipgloss.NewStyle().Foreground(p.Agent)
	stTreeFocus = lipgloss.NewStyle().Foreground(p.Accent).Bold(true)
	stAgentLine = lipgloss.NewStyle().Background(p.Line).Foreground(p.Fg)
	// The comments' frames (commentbox.go), by who wrote them, on the panel's ground.
	tone := func(c color.Color) lipgloss.Style {
		s := lipgloss.NewStyle().Foreground(c)
		if !t.noColor {
			s = s.Background(p.Panel)
		}
		return s
	}
	toneYou, toneOther, toneAgent = tone(p.Add), tone(p.Author), tone(p.Agent)
	toneWarn = tone(p.Warn)
	toneBot = tone(p.Border)
	if t.noColor {
		toneBot = toneBot.Faint(true) // as before #209: a bot's frame is dim
	}
}

// onPanel is s (styled) on the panel's ground: the ground set again after each reset in s.
func (t *theme) onPanel(s string) string { return onGround(t.panelOn, s) }

// onStripe is s (styled) on the ground of every second item of a list, w cells of it at
// least; on a panel too, whose ground set after a reset is set over by this one.
func (t *theme) onStripe(s string, w int) string {
	if t.stripeOn == "" {
		return s
	}
	return onGround(t.stripeOn, s+strings.Repeat(" ", max(w-cellWidth(s), 0)))
}

// onGround is s (styled) on the ground the sequence on sets ("" none).
func onGround(on, s string) string {
	if on == "" {
		return s
	}
	s = strings.ReplaceAll(s, "\x1b[m", "\x1b[m"+on)
	s = strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m"+on)
	return on + s + "\x1b[m"
}

// keyStyled is a line of keys ("j/k 行  V 範囲  …": a key, a space, what it does, two
// spaces between) with its keys in the key's style and their words dim. A part with no
// space is a key alone.
func keyStyled(keys string) string {
	t := th()
	// The line is the same from frame to frame: the last one is kept.
	if k := lastKeys.Load(); k != nil && k.t == t && k.keys == keys {
		return k.out
	}
	out := t.styleKeys(keys)
	lastKeys.Store(&styledKeys{t: t, keys: keys, out: out})
	return out
}

// styledKeys is a line of keys styled by keyStyled.
type styledKeys struct {
	t         *theme
	keys, out string
}

var lastKeys atomic.Pointer[styledKeys]

func (t *theme) styleKeys(keys string) string {
	lines := strings.Split(keys, "\n")
	for i, line := range lines {
		var b strings.Builder
		for j, part := range strings.Split(line, "  ") {
			if j > 0 {
				b.WriteString("  ")
			}
			if part == "" {
				continue
			}
			lead := len(part) - len(strings.TrimLeft(part, " "))
			b.WriteString(part[:lead])
			part = part[lead:]
			k, rest, ok := strings.Cut(part, " ")
			b.WriteString(t.key.Render(k))
			if ok {
				b.WriteString(t.keyText.Render(" " + rest))
			}
		}
		lines[i] = b.String()
	}
	return strings.Join(lines, "\n")
}
