package chromehost

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/termsafe"
)

// The local diff as the panel shows it, to choose a line in
// (openspec/changes/archive/2026-12-25-chrome-ask-panel-lines design.md 3 章, design-safety.md): files and
// lines. Both only read, and what they give is kept nowhere and never written to the log.
// The paths and the texts are another person's on their pull request: they pass termsafe,
// with what it would drop shown as a mark.

// maxListed is how many headings and lines one answer of lines holds.
const maxListed = 2000

// filesResult is the answer of files: the diff's version, which lines and the panel's ask
// must give back, and its files in the diff's order.
type filesResult struct {
	BaseOID string       `json:"base_oid"`
	HeadOID string       `json:"head_oid"`
	Files   []listedFile `json:"files"`
	// Unnamed is how many files are not listed, as no thread may be on a path like theirs.
	Unnamed int  `json:"unnamed,omitempty"`
	More    bool `json:"more,omitempty"` // the last files were left out to fit in one message
}

// listedFile is one file of the diff. Hash names it to lines and ask: the path is never
// sent back.
type listedFile struct {
	Hash      string        `json:"hash"`
	Path      termsafe.Text `json:"path"`
	OldPath   termsafe.Text `json:"old_path,omitempty"` // of a renamed or copied file
	Status    string        `json:"status"`
	Additions int           `json:"additions"`
	Deletions int           `json:"deletions"`
	Lines     bool          `json:"lines"`            // it has lines to choose
	Binary    bool          `json:"binary,omitempty"` // why it has none, when it is this
}

// listFiles is x's files, as many of the first as fit in room bytes.
func (x *diffIndex) listFiles(room int) (filesResult, error) {
	out := filesResult{BaseOID: x.base, HeadOID: x.head, Files: []listedFile{}}
	for _, f := range x.order {
		if !askable(f.path) {
			out.Unnamed++
		}
	}
	b, err := encode(out)
	if err != nil {
		return out, err
	}
	room -= len(b) + len(`,"more":true`)
	for _, f := range x.order {
		if !askable(f.path) {
			continue
		}
		lf := listedFile{
			Hash:      f.hash,
			Path:      termsafe.PathText(f.path),
			OldPath:   termsafe.PathText(f.file.OldPath),
			Status:    string(f.file.Status),
			Additions: f.file.Additions,
			Deletions: f.file.Deletions,
			Lines:     len(f.file.Hunks) > 0,
			Binary:    f.file.Binary,
		}
		b, err := encode(lf)
		if err != nil {
			return out, err
		}
		if room -= len(b) + 1; room < 0 {
			out.More = true
			break
		}
		out.Files = append(out.Files, lf)
	}
	return out, nil
}

// linesResult is the answer of lines: the headings and lines of one file from the item From
// on (counted from 0 through the file), and where the next ones start (Next; 0: these are
// the last).
type linesResult struct {
	BaseOID string `json:"base_oid"`
	HeadOID string `json:"head_oid"`
	Hash    string `json:"hash"`
	From    int    `json:"from"`
	Next    int    `json:"next,omitempty"`
	Lines   []any  `json:"lines"` // listedHunk or listedLine
}

// listedHunk is a hunk's heading, as git writes it.
type listedHunk struct {
	Hunk termsafe.Text `json:"hunk"`
}

// listedLine is a line of a hunk: Old alone is a removed line, New alone an added one, both
// one that stays. Cut: Text is only its start.
type listedLine struct {
	Old  int           `json:"old,omitempty"`
	New  int           `json:"new,omitempty"`
	Text termsafe.Text `json:"text"`
	Cut  bool          `json:"cut,omitempty"`
}

// listLines is the file f of x from the item from on: at most maxListed items, and as many
// as fit in room bytes (one always does).
func (x *diffIndex) listLines(f *diffFile, from, room int) (linesResult, error) {
	out := linesResult{BaseOID: x.base, HeadOID: x.head, Hash: f.hash, From: from, Lines: []any{}}
	b, err := encode(out)
	if err != nil {
		return out, err
	}
	room -= len(b) + len(`,"next":`) + 8 // maxFrom has 7 digits
	i := 0                               // the item's number
	// add puts the item i in, false when it is the first that does not fit.
	add := func(item any) (bool, error) {
		if len(out.Lines) >= maxListed {
			return false, nil
		}
		b, err := encode(item)
		if err != nil {
			return false, err
		}
		if room -= len(b) + 1; room < 0 && len(out.Lines) > 0 {
			return false, nil
		}
		out.Lines = append(out.Lines, item)
		return true, nil
	}
	for _, hk := range f.file.Hunks {
		if i+1+len(hk.Lines) <= from { // the whole hunk is before
			i += 1 + len(hk.Lines)
			continue
		}
		if i >= from {
			ok, err := add(listedHunk{Hunk: heading(hk)})
			if err != nil {
				return out, err
			}
			if !ok {
				out.Next = i
				return out, nil
			}
		}
		i++
		for _, l := range hk.Lines {
			if i >= from {
				ok, err := add(lineOf(l))
				if err != nil {
					return out, err
				}
				if !ok {
					out.Next = i
					return out, nil
				}
			}
			i++
		}
	}
	return out, nil
}

// heading is hk's heading: "@@ -38,7 +38,9 @@ func …".
func heading(hk anchor.Hunk) termsafe.Text {
	s := fmt.Sprintf("@@ -%d,%d +%d,%d @@", hk.OldStart, hk.OldLines, hk.NewStart, hk.NewLines)
	if hk.Header != "" {
		s += " " + hk.Header
	}
	t, _ := shown(s)
	return t
}

func lineOf(l anchor.Line) listedLine {
	out := listedLine{}
	if l.Kind != anchor.Add {
		out.Old = l.Old
	}
	if l.Kind != anchor.Del {
		out.New = l.New
	}
	out.Text, out.Cut = shown(l.Text)
	return out
}

// shown is a line's text to show: at most maxRowText bytes of it, never cut inside a
// character, with what hides or turns text as a mark (termsafe.Visible), and whether it was
// cut. A mark is whole or not there.
func shown(s string) (termsafe.Text, bool) {
	s = strings.TrimSuffix(s, "\n")
	cut := false
	if len(s) > maxRowText {
		n := maxRowText
		for back := 0; back < utf8.UTFMax-1 && n > 0 && !utf8.RuneStart(s[n]); back++ {
			n--
		}
		if !utf8.RuneStart(s[n]) { // not UTF-8: nothing to keep whole
			n = maxRowText
		}
		s, cut = s[:n], true
	}
	t := termsafe.VisibleText(s)
	// The marks made it longer.
	short, was := t.CutBytes(maxRowText)
	if !was {
		return t, cut
	}
	v := short.String()
	const longest = len("⟨U+10FFFF⟩")
	if i := strings.LastIndex(v, "⟨"); i >= 0 && len(v)-i < longest && !strings.Contains(v[i:], "⟩") {
		v = v[:i]
	}
	// Safe already: Visible leaves it as it is.
	return termsafe.VisibleText(v), true
}
