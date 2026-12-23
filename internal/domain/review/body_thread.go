package review

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/i18n"
)

// The threads on a pull request's title and body (#253, openspec/changes/archive/2026-12-23-body-threads
// design.md 3 章): local threads of talk on one's own change, never sent to GitHub, whose
// lines follow the body as it is rewritten.

// BodyPart is which of the two texts a thread is about.
type BodyPart string

const (
	PartTitle BodyPart = "title"
	PartBody  BodyPart = "body"
)

// ValidBodyPart reports whether p is one of the parts.
func ValidBodyPart(p BodyPart) bool { return p == PartTitle || p == PartBody }

// MaxQuoteBytes is the most bytes kept of the lines a thread was made on.
const MaxQuoteBytes = 4096

// BodyTexts are a change's title and body.
type BodyTexts struct{ Title, Body string }

// BodyPlace is where a thread about the title or the body points.
type BodyPlace struct {
	Part BodyPart
	// StartLine and Line are the lines of the body, from 1. Both are 0 for the title, and
	// for a body with no line left (it is shown under the title).
	StartLine, Line int
	// Quote is the text it was made on (cut at MaxQuoteBytes).
	Quote string
	// Changed: the text it was made on was rewritten since. Once set and stored it stays.
	Changed bool
}

// ErrBodyMoved is why a line read on an older title or body is refused.
var ErrBodyMoved = i18n.Errorf(tBodyMoved)

// ErrBodyRange is why lines that are not the body's are refused.
var ErrBodyRange = i18n.Errorf(tBodyRange)

// TextsDigest is the SHA-256 (hex) of the title and the body together, a NUL between them.
func TextsDigest(t BodyTexts) string {
	sum := sha256.Sum256([]byte(NormalizeNL(t.Title) + "\x00" + NormalizeNL(t.Body)))
	return hex.EncodeToString(sum[:])
}

// BodyLines is how many lines body has (none for an empty one).
func BodyLines(body string) int {
	if body == "" {
		return 0
	}
	return strings.Count(body, "\n") + 1
}

// NewBodyPlace is the place of a new thread on part of t: the lines start..line of the body
// (start 0: line alone), no line for the title.
func NewBodyPlace(t BodyTexts, part BodyPart, start, line int) (BodyPlace, error) {
	p := BodyPlace{Part: part}
	if part == PartTitle {
		if start != 0 || line != 0 {
			return BodyPlace{}, ErrBodyRange
		}
		p.Quote, _ = cutBytes(t.Title, MaxQuoteBytes)
		return p, nil
	}
	if start == 0 {
		start = line
	}
	if part != PartBody || start < 1 || line < start || line > BodyLines(t.Body) {
		return BodyPlace{}, ErrBodyRange
	}
	p.StartLine, p.Line = start, line
	p.Quote, _ = cutBytes(strings.Join(strings.Split(t.Body, "\n")[start-1:line], "\n"), MaxQuoteBytes)
	return p, nil
}

// FollowBody is p on the texts now, hunks being the diff of the body p was on to now's
// (anchor.TextHunks). Lines not touched move by the lines added and removed above them, by
// the rule of the diff's threads (anchor.Map). Lines touched are marked Changed, and p then
// points at one line: the last of the new lines put there, or the one left before them when
// they were only removed. The lines are always the body's own.
func FollowBody(p BodyPlace, hunks []anchor.Hunk, now BodyTexts) BodyPlace {
	if p.Part == PartTitle {
		p.StartLine, p.Line = 0, 0
		if q, _ := cutBytes(now.Title, MaxQuoteBytes); q != p.Quote {
			p.Changed = true
		}
		return p
	}
	n := BodyLines(now.Body)
	if n == 0 {
		p.StartLine, p.Line, p.Changed = 0, 0, true
		return p
	}
	a := anchor.Anchor{StartLine: p.StartLine, Line: p.Line}
	if to, outdated := anchor.Map(a, hunks); !outdated {
		p.StartLine, p.Line = to.StartLine, to.Line
	} else {
		p.Changed = true
		at := p.Line
		for _, h := range hunks {
			if _, touched := anchor.Map(a, []anchor.Hunk{h}); touched {
				at = h.NewStart + max(h.NewLines-1, 0)
			}
		}
		p.StartLine, p.Line = at, at
	}
	p.Line = min(max(p.Line, 1), n)
	p.StartLine = min(max(p.StartLine, 1), p.Line)
	return p
}
