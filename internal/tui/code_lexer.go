package tui

// The reading of a file's code for its colours (openspec/changes/archive/2026-12-26-diff-reading design-color.md
// 2 章): codelex run with a limit of time, one file at a time. What the code is is anyone's:
// a file that takes too long is shown with no colours, never waited for, and never tried
// again.

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/codelex"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

const (
	// codeTime is how long the reading of one file is waited for.
	codeTime = time.Second
	// codeLeftMax is how many readings that did not stop in time may run at once: with as
	// many, none is started until one of them stops.
	codeLeftMax = 2
)

// codeSpans are the kinds of a file's diff's lines, by hunk and line (nil: none).
type codeSpans [][][]codelex.Span

// codeEnd is how a reading ended.
type codeEnd int

const (
	codeDone    codeEnd = iota // read to its end
	codeLate                   // it took too long: the file has no colours
	codeDropped                // the file is no longer wanted
	codeFull                   // not started: codeLeftMax others did not stop
)

// codeLexer runs the readings: one at a time, for the whole of the TUI (the repositories
// gone into from the cross-repo view share it).
type codeLexer struct {
	lines func(ctx context.Context, name, text string) ([][]codelex.Span, error)
	// timer is a timer of codeTime and what stops it.
	timer func() (<-chan time.Time, func())
	turn  chan struct{} // holds one while a reading runs that has not run out of time

	mu   sync.Mutex
	left int             // the readings out of time that did not stop yet
	late map[string]bool // the files that took too long, by their keys
}

func newCodeLexer() *codeLexer {
	return &codeLexer{lines: codelex.Lines, turn: make(chan struct{}, 1), late: map[string]bool{},
		timer: func() (<-chan time.Time, func()) {
			t := time.NewTimer(codeTime)
			return t.C, func() { t.Stop() }
		}}
}

// takes reports whether a reading of the file key may be started.
func (x *codeLexer) takes(key string) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.left < codeLeftMax && !x.late[key]
}

// run reads the file key with job, after the reading before it stopped or ran out of time.
// It waits, and so is called behind the screen. job is given a context that ends when the
// reading is not waited for any longer.
func (x *codeLexer) run(ctx context.Context, key string, job func(context.Context) codeSpans) (codeSpans, codeEnd) {
	select {
	case x.turn <- struct{}{}:
	case <-ctx.Done():
		return nil, codeDropped
	}
	defer func() { <-x.turn }()
	if ctx.Err() != nil {
		return nil, codeDropped
	}
	if !x.takes(key) {
		return nil, codeFull
	}
	jctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan codeSpans, 1)
	timeout, stop := x.timer()
	defer stop()
	go func() { done <- job(jctx) }()
	select {
	case got := <-done:
		if ctx.Err() != nil {
			return nil, codeDropped
		}
		return got, codeDone
	case <-timeout:
	}
	x.mu.Lock()
	x.left++
	x.late[key] = true
	x.mu.Unlock()
	go func() {
		<-done
		x.mu.Lock()
		x.left--
		x.mu.Unlock()
	}()
	return nil, codeLate
}

// spansOf are the kinds of the lines of f, told from the whole of its two sides, or hunk by
// hunk for a side text does not have or that is too long (a string that began above a hunk
// is then taken for code). A line removed is of the base, the others of the head. A line
// that is not in text as the diff has it has none.
func (x *codeLexer) spansOf(ctx context.Context, f *readmodel.DiffFile, text readmodel.FileText) codeSpans {
	out := make(codeSpans, len(f.Hunks))
	for i, h := range f.Hunks {
		out[i] = make([][]codelex.Span, len(h.Lines))
	}
	old := f.OldPath
	if old == "" {
		old = f.Path
	}
	x.side(ctx, out, f, old.String(), text.Base, true)
	x.side(ctx, out, f, f.Path.String(), text.Head, false)
	return out
}

// side puts in out the kinds of f's lines of one side (base or head), the file name's there.
func (x *codeLexer) side(ctx context.Context, out codeSpans, f *readmodel.DiffFile, name string, text readmodel.SideText, base bool) {
	// mine: the line is coloured from this side; has: it is in this side's text.
	mine := func(l readmodel.DiffLine) bool { return (l.Kind == "del") == base }
	has := func(l readmodel.DiffLine) bool { return mine(l) || l.Kind == "context" }
	some := false
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			some = some || mine(l)
		}
	}
	if !some || !codelex.Knows(name) {
		return
	}
	if text.Read {
		if whole := joinTexts(text.Lines); codelex.Fits(whole) {
			got, err := x.lines(ctx, name, whole)
			if err != nil {
				return
			}
			for i, h := range f.Hunks {
				for j, l := range h.Lines {
					n := l.New
					if base {
						n = l.Old
					}
					if mine(l) && n >= 1 && n <= min(len(got), len(text.Lines)) && text.Lines[n-1] == l.Text {
						out[i][j] = got[n-1]
					}
				}
			}
			return
		}
	}
	for i, h := range f.Hunks {
		var lines []termsafe.Text
		var at []int
		for j, l := range h.Lines {
			if has(l) {
				lines, at = append(lines, l.Text), append(at, j)
			}
		}
		got, err := x.lines(ctx, name, joinTexts(lines))
		if ctx.Err() != nil {
			return
		}
		if err != nil || len(got) != len(at) {
			continue
		}
		for k, j := range at {
			if mine(h.Lines[j]) {
				out[i][j] = got[k]
			}
		}
	}
}

func joinTexts(ts []termsafe.Text) string { return strings.Join(textStrings(ts), "\n") }
