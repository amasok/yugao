// Package mdrender draws Markdown that did not come from yugao itself (comments, the
// description of a change, an agent's summary, a PR body, a Markdown file under review) as
// styled text for the terminal, and splits a Markdown file into the blocks the preview moves
// over (design.md 3.9 and 3.10 of openspec/changes/archive/2026-12-04-local-self-review,
// ADR 0107).
//
// The Markdown is not trusted, so:
//   - the text goes through termsafe before it is parsed, and what glamour writes keeps only
//     the color and bold sequences (SGR): no OSC 8 links, OSC 52 clipboard writes or cursor
//     movement reach the terminal;
//   - a link is shown as "text ⟨URL⟩" (the URL is always visible and never a terminal
//     hyperlink), an image as "[画像: alt] ⟨URL⟩" (nothing is fetched), raw HTML as text;
//   - closed HTML comments are left out and counted (Result.Hidden), and a long URL is cut in
//     its middle, never in its host, unless the theme is WithWhole;
//   - the style is fixed (no environment variables, no style files) and code is not colored;
//   - a body over 65,536 bytes, nested deeper than 20 lists or quotes, with a table of more
//     than 64 columns or 10,000 cells, with more to draw than about a second's work at its
//     width (lines of blocks × nesting × width, #53), or that once took more than 2 seconds
//     to draw is shown raw. One body is drawn at a time;
//   - a body with a table that is cut to fit the width is shown raw too: any table when the
//     theme is WithWhole, one with a comment, a link, an image or a URL otherwise. So is, when
//     the theme is WithWhole, a body with other text the drawing leaves out (dropsText).
//
// It is shared by the entry points (the TUI) and imports neither the use cases nor the
// adapters.
package mdrender

import (
	"context"
	"crypto/sha256"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/termsafe"
)

// Limits (design.md 3.9 and 8).
const (
	MaxBodyBytes = 65536 // a longer body is shown raw
	MaxNesting   = 20    // lists and quotes nested deeper are shown raw
	MaxURLRunes  = 2048  // a longer URL is cut
	// A table with more columns or cells is shown raw (#53): glamour's time grows faster
	// than the number of columns.
	MaxTableColumns = 64
	MaxTableCells   = 10000
)

// maxDrawCost bounds the output glamour would write, as block lines × (nesting + 1) ×
// width (tooMuch); a body over it is shown raw. At this cost the slowest shapes (many short
// paragraphs) take about two thirds of a second.
const maxDrawCost = 1_500_000

const (
	// costMinWidth is the narrowest width tooMuch counts with: below it, glamour's work per
	// line and per block does not shrink with the width.
	costMinWidth = 80
	// maxLinkOpeners is how many "](" a body may have: the parser takes time growing with
	// the square of the links left open ("[a](" over and over takes 2 seconds in 64 KiB).
	maxLinkOpeners = 3000
)

const (
	defaultWait = 2 * time.Second // how long Render waits for its turn and the drawing
	defaultSlow = 2 * time.Second // a body that took longer is never drawn again
	// maxTreeDepth bounds the depth of the whole syntax tree (emphasis in emphasis...), so
	// that nothing deep reaches glamour, which draws by recursion.
	maxTreeDepth  = 100
	maxQueue      = 64       // bodies waiting for their turn; more are shown raw at once
	maxCacheBytes = 32 << 20 // the cache is emptied when what it holds passes this
	maxSlowBodies = 4096
	minWidth      = 10
	maxWidth      = 500
)

// Theme is the fixed style to draw with.
type Theme int

const (
	Dark  Theme = iota // for a dark background
	Light              // for a light background
)

// asciiTheme marks a theme whose own marks and rules (the list's bullet, the table's and
// the quote's lines, the rule) are ASCII: for a terminal that draws the glyphs of ambiguous
// width two cells wide (#208). The text drawn keeps its glyphs.
const asciiTheme Theme = 2

// WithASCII is t with its marks and rules in ASCII (on) or as they are (off).
func (t Theme) WithASCII(on bool) Theme {
	if on {
		return t | asciiTheme
	}
	return t &^ asciiTheme
}

// plainTheme marks a theme for a screen with no colors (NO_COLOR): the headings, told apart
// by their colors otherwise, have their # (#313).
const plainTheme Theme = 4

// WithNoColor is t for a screen with no colors (on) or with them (off).
func (t Theme) WithNoColor(on bool) Theme {
	if on {
		return t | plainTheme
	}
	return t &^ plainTheme
}

// wholeTheme marks a theme that draws all of a body: its HTML comments as text and its URLs
// at their length, for where something is decided on the body, or the raw text is not at hand
// (#313, openspec/changes/archive/2026-12-24-overview-reading design.md 3). It is in the cache's key as every
// mark is, so that the two drawings of a body are kept apart.
const wholeTheme Theme = 8

// WithWhole is t drawing all of a body (on), or without its closed HTML comments
// (Result.Hidden counts them) and with its long URLs shortened (off).
func (t Theme) WithWhole(on bool) Theme {
	if on {
		return t | wholeTheme
	}
	return t &^ wholeTheme
}

// blockTheme are the bits of a theme for a block of a file that hold the length of the block's
// own text (WithFileBlock), in units of blockUnit. MaxBodyBytes fits in them.
const (
	blockUnit  Theme = 16
	blockTheme Theme = (1<<17 - 1) * blockUnit
)

// WithFileBlock is t for a block of a file: own bytes of its own (Doc.OwnBytes), then the
// definitions Doc.Source adds to it, which are not text of the block, so that none of them
// makes it raw (#315). What the block has itself counts, however it is read. With own 0, t is
// for any other text. Without wholeTheme it says nothing. The length is in the theme so that it is in
// the cache's key: the same text with more or less of its own may be drawn or raw.
func (t Theme) WithFileBlock(own int) Theme {
	return t&^blockTheme | Theme(min(max(own, 0), MaxBodyBytes))*blockUnit
}

// ownBytes is the length WithFileBlock was given: 0 for a text that is not a block of a file.
func (t Theme) ownBytes() int { return int(t & blockTheme / blockUnit) }

// themeMarks are the marks a theme may have beside Dark or Light.
const themeMarks = asciiTheme | plainTheme | wholeTheme | blockTheme

// Light reports whether t is for a light background, whatever its marks.
func (t Theme) Light() bool { return t&^themeMarks == Light }

// normal is t as one of the themes there are: Dark or Light, with each mark or not.
func (t Theme) normal() Theme {
	base := Dark
	if t.Light() {
		base = Light
	}
	return base | t&themeMarks
}

// Reason says why a Result is raw (Rendered when it is not).
type Reason int

const (
	Rendered Reason = iota // drawn
	TooLarge               // over MaxBodyBytes
	TooDeep                // nested deeper than MaxNesting
	TooSlow                // took longer than 2 seconds once: never drawn again
	Waiting                // not drawn within 2 seconds (still queued or drawing): ask again later
	Failed                 // glamour failed
	TooMuch                // too many table columns or cells, or too much to draw (#53)
	Dropped                // the drawing leaves text out untold: an HTML comment, a table cut (#313) or, WithWhole, any text (#315)
)

// Result is a body to print. Text is safe for the terminal: when it was drawn it holds only
// SGR sequences, and when it is raw it is the body through termsafe.
type Result struct {
	Text   string
	Reason Reason
	// Hidden is how many HTML comments of the body Text leaves out: whoever prints Text tells
	// it (0 for a raw Text and for a theme WithWhole).
	Hidden int
}

// Raw reports whether Text is the raw Markdown rather than the drawn one.
func (r Result) Raw() bool { return r.Reason != Rendered }

type cacheKey struct {
	sum   [sha256.Size]byte
	width int
	theme Theme
}

type job struct {
	key  cacheKey
	text string
	done chan struct{}
	res  Result // set before done is closed
}

// Renderer draws bodies one at a time and remembers what it drew by (body, width, theme).
// Its methods may be called from many goroutines. Make one with New.
type Renderer struct {
	wait, slow time.Duration
	draw       func(text string, width int, theme Theme) Result

	mu         sync.Mutex
	cache      map[cacheKey]Result
	cacheBytes int
	slowBodies map[[sha256.Size]byte]bool
	jobs       map[cacheKey]*job // queued or being drawn
	queue      []*job
	working    bool // the one drawing goroutine is running
}

// New returns a Renderer.
func New() *Renderer {
	return &Renderer{
		wait:       defaultWait,
		slow:       defaultSlow,
		draw:       draw,
		cache:      map[cacheKey]Result{},
		slowBodies: map[[sha256.Size]byte]bool{},
		jobs:       map[cacheKey]*job{},
	}
}

// Render returns body drawn to fit width cells. It waits at most 2 seconds (or until ctx is
// done) for its turn and the drawing; past that it returns the raw body with Reason Waiting
// and the drawing goes on, so a later call (or Cached) finds the result. It never blocks the
// caller for longer, and never starts more than one drawing goroutine.
func (r *Renderer) Render(ctx context.Context, body string, width int, theme Theme) Result {
	clean, key, res, ok := r.prepare(body, width, theme)
	if ok {
		return res
	}
	r.mu.Lock()
	if res, ok := r.lookup(key, clean); ok {
		r.mu.Unlock()
		return res
	}
	j := r.jobs[key]
	if j == nil {
		if len(r.queue) >= maxQueue {
			r.mu.Unlock()
			return Result{Text: clean, Reason: Waiting}
		}
		j = &job{key: key, text: clean, done: make(chan struct{})}
		r.jobs[key] = j
		r.queue = append(r.queue, j)
		if !r.working {
			r.working = true
			go r.work()
		}
	}
	r.mu.Unlock()

	t := time.NewTimer(r.wait)
	defer t.Stop()
	select {
	case <-j.done:
		return j.res
	case <-t.C:
	case <-ctx.Done():
	}
	return Result{Text: clean, Reason: Waiting}
}

// Cached returns what Render would return without waiting: the drawn body when it is
// remembered, or the raw body when it is not to be drawn (too large, too deep, too slow).
// ok is false when the body has not been drawn yet.
func (r *Renderer) Cached(body string, width int, theme Theme) (res Result, ok bool) {
	clean, key, res, ok := r.prepare(body, width, theme)
	if ok {
		return res, true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lookup(key, clean)
}

// prepare cleans body and makes its key; ok is true when the answer needs no drawing.
func (r *Renderer) prepare(body string, width int, theme Theme) (clean string, key cacheKey, res Result, ok bool) {
	clean = termsafe.String(body)
	if len(body) > MaxBodyBytes {
		return clean, key, Result{Text: clean, Reason: TooLarge}, true
	}
	theme = theme.normal()
	key = cacheKey{sum: sha256.Sum256([]byte(clean)), width: clampWidth(width), theme: theme}
	return clean, key, Result{}, false
}

// lookup finds a remembered answer. r.mu is held.
func (r *Renderer) lookup(key cacheKey, clean string) (Result, bool) {
	if r.slowBodies[key.sum] {
		return Result{Text: clean, Reason: TooSlow}, true
	}
	res, ok := r.cache[key]
	return res, ok
}

// work is the one drawing goroutine: it draws the queued bodies in order and ends when the
// queue is empty.
func (r *Renderer) work() {
	for {
		r.mu.Lock()
		if len(r.queue) == 0 {
			r.working = false
			r.mu.Unlock()
			return
		}
		j := r.queue[0]
		r.queue[0] = nil
		r.queue = r.queue[1:]
		slow := r.slowBodies[j.key.sum]
		r.mu.Unlock()

		var res Result
		if slow {
			res = Result{Text: j.text, Reason: TooSlow}
		} else {
			start := time.Now()
			res = r.safeDraw(j.text, j.key.width, j.key.theme)
			if time.Since(start) > r.slow {
				res, slow = Result{Text: j.text, Reason: TooSlow}, true
			}
		}

		r.mu.Lock()
		if slow {
			if len(r.slowBodies) >= maxSlowBodies {
				clear(r.slowBodies)
			}
			r.slowBodies[j.key.sum] = true
		} else {
			r.remember(j.key, res)
		}
		delete(r.jobs, j.key)
		r.mu.Unlock()
		j.res = res
		close(j.done)
	}
}

// remember keeps res for key. r.mu is held.
func (r *Renderer) remember(key cacheKey, res Result) {
	if r.cacheBytes+len(res.Text) > maxCacheBytes {
		clear(r.cache)
		r.cacheBytes = 0
	}
	if old, ok := r.cache[key]; ok {
		r.cacheBytes -= len(old.Text)
	}
	r.cache[key] = res
	r.cacheBytes += len(res.Text)
}

// safeDraw draws text, and shows it raw if glamour panics.
func (r *Renderer) safeDraw(text string, width int, theme Theme) (res Result) {
	defer func() {
		if recover() != nil {
			res = Result{Text: text, Reason: Failed}
		}
	}()
	return r.draw(text, width, theme)
}

func clampWidth(w int) int {
	switch {
	case w <= 0:
		return 80
	case w < minWidth:
		return minWidth
	case w > maxWidth:
		return maxWidth
	}
	return w
}

const (
	maxURLCells = 60 // a longer URL is shortened (shortURL)
	// minPathCells is the least of a URL kept after its host when it is shortened: with less
	// room only that there is more is told.
	minPathCells = 8
)

// plainURL is an http(s) URL whose host is only the letters a host has, to the end of its
// host and port: with a user before an "@", an escape or a letter of another script in it, it
// does not match, and is shown whole. The last byte begins what is after the host.
var plainURL = regexp.MustCompile(`^https?://[A-Za-z0-9.-]+(?::[0-9]{1,5})?[/?#]`)

// shortURL is u, a URL clipURL made, in limit cells: what is after its host cut in the middle,
// with dots there (openspec/changes/archive/2026-12-24-overview-reading design.md 7). The scheme, the host and
// the port are always whole, whatever the limit, and never touch the dots: where a link goes
// to is what tells a forged one.
func shortURL(u string, limit int, dots string) string {
	width := ansi.StringWidth(u)
	host := len(plainURL.FindString(u)) - 1
	if width <= limit || host < 0 || strings.Contains(u, `\`) {
		return u
	}
	path := u[host:]
	short := u[:host+1] + dots
	if room := limit - host; room >= minPathCells {
		tail := room / 3
		end := ansi.TruncateLeft(path, width-host-tail, "")
		if ansi.StringWidth(end) > tail { // (a glyph of two cells is across the place cut)
			end = ansi.TruncateLeft(path, width-host-tail+1, "")
		}
		short = u[:host] + ansi.Truncate(path, room-tail-ansi.StringWidth(dots), "") + dots + end
	}
	if ansi.StringWidth(short) >= width {
		return u
	}
	return short
}

// clipURL is u through termsafe, on one line and at most MaxURLRunes long.
func clipURL(u string) string {
	u = strings.Join(strings.Fields(termsafe.String(u)), "%20")
	n := 0
	for i := range u {
		if n == MaxURLRunes {
			return u[:i] + "…"
		}
		n++
	}
	return u
}
