package mcpserver

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

const (
	// maxDiffOutput is the most one get_diff result may be, as JSON.
	maxDiffOutput = 256 << 10
	// diffBudget is what the files of one page may take: the rest is for the envelope
	// (oids, truncated, cursor).
	diffBudget = maxDiffOutput - 2048
	// maxLineText is the most of one line's text a page gives, when the line alone does
	// not fit in a page (escaped in JSON it is at most 6 times as long).
	maxLineText = 32 << 10
	// maxCursor is the longest cursor taken.
	maxCursor = 512
)

// pathKey is what a cursor keeps of get_diff's path: its hash, so that the cursor stays
// short whatever the path ("" for none).
func pathKey(path string) string {
	if path == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(path))
	return hex.EncodeToString(sum[:16])
}

var (
	// tCutMark ends a line cut because it is too long for any page.
	tCutMark = i18n.New(" ⟨…長すぎるので切りました⟩", " ⟨…cut: too long⟩")

	tBadCursor = i18n.New("cursor が正しくありません。cursor なしで呼び直してください",
		"The cursor is not right. Call again without cursor")
	tDiffChanged = i18n.New("差分が変わりました。cursor なしで呼び直してください",
		"The diff changed. Call again without cursor")
	errBadCursor   = i18n.Errorf(tBadCursor)
	errDiffChanged = i18n.Errorf(tDiffChanged)
)

// pos is where a page starts: the file, the hunk in it and the line in the hunk.
type pos struct {
	F int `json:"f"`
	H int `json:"h"`
	L int `json:"l"`
}

// cursor is get_diff's cursor: the position, bound to the diff it was made on.
type cursor struct {
	V     int    `json:"v"`
	Range string `json:"r"`
	Key   string `json:"k,omitempty"`
	// Repo is the repo the cursor was made on, hashed ("" for the server's own).
	Repo string `json:"s,omitempty"`
	Base string `json:"b"`
	Head string `json:"o"`
	Path string `json:"p"`
	pos
}

func (c cursor) encode() string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(s string) (cursor, error) {
	var c cursor
	if len(s) > maxCursor {
		return c, errBadCursor
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return c, errBadCursor
	}
	if err := json.Unmarshal(b, &c); err != nil || c.V != 1 || c.F < 0 || c.H < 0 || c.L < 0 {
		return cursor{}, errBadCursor
	}
	return c, nil
}

// valid reports whether p is a place in files where a page may start.
func (p pos) valid(files []readmodel.DiffFile) bool {
	if p.F >= len(files) {
		return false
	}
	hunks := files[p.F].Hunks
	if len(hunks) == 0 {
		return p.H == 0 && p.L == 0
	}
	// A page may start at a hunk with no lines (page cuts between hunks).
	return p.H < len(hunks) && (p.L < len(hunks[p.H].Lines) || p.L == 0)
}

// diffKey is what a cursor keeps of what else makes the diff it was made on: the range and
// the thread (hashed, so that the cursor stays short). The fix commits shown are the
// diff's base and head, which the cursor keeps itself. The repository's scope is in it
// too (openspec/changes/archive/2026-12-15-mcp-repos design.md 5 章): a cursor of one repo is refused in
// another.
func diffKey(in GetDiffInput, d readmodel.Diff) string {
	k := d.Range + "\x00" + in.Thread
	if in.Repo != "" {
		k += "\x00" + strings.ToLower(in.Repo)
	}
	return pathKey(k)
}

// repoKey is what a cursor keeps of repo: its scope (GitHub's names do not tell the case
// apart) hashed, "" for the server's own repository.
func repoKey(repo string) string { return pathKey(strings.ToLower(repo)) }

func (s *Server) getDiff(ctx context.Context, by actor.Actor, in GetDiffInput) (repoCall[readmodel.Diff], error) {
	leave, ok := s.busy.enter("get_diff", maxDiffs)
	if !ok {
		return repoCall[readmodel.Diff]{}, errTooManyDiffs
	}
	cur, err := cursorOf(in)
	if err != nil {
		leave()
		return repoCall[readmodel.Diff]{}, err
	}
	// The branch of a bare repository: the change, or the thread of range: thread.
	t := Target{Change: in.Change}
	if in.Range == "thread" {
		t.Thread = in.Thread
	}
	return repoCall[readmodel.Diff]{at: t, leave: leave, run: func(f Face) (readmodel.Diff, error) {
		return s.diffPage(ctx, by, f, in, cur)
	}}, nil
}

// cursorOf is in's cursor (the zero value without one), of the repository in names.
func cursorOf(in GetDiffInput) (cursor, error) {
	if in.Cursor == "" {
		return cursor{}, nil
	}
	cur, err := decodeCursor(in.Cursor)
	if err != nil {
		return cursor{}, &app.InputError{Field: "cursor", Err: err}
	}
	// A cursor made on another repository is not this one's (design.md 5 章).
	if cur.Repo != repoKey(in.Repo) {
		return cursor{}, &app.InputError{Field: "cursor", Err: errBadCursor}
	}
	return cur, nil
}

// diffPage is the page of the diff in asks for that begins at cur, in's cursor.
func (s *Server) diffPage(ctx context.Context, by actor.Actor, f Face, in GetDiffInput, cur cursor) (readmodel.Diff, error) {
	var start pos
	d, err := f.Agent.Query.DiffRange(ctx, by, app.DiffInput{Change: in.Change, Range: in.Range, Thread: in.Thread, Path: in.Path})
	if err != nil {
		return readmodel.Diff{}, err
	}
	key := diffKey(in, d)
	if in.Cursor != "" {
		if cur.Range != d.Range || cur.Key != key || cur.Base != d.BaseOID || cur.Head != d.HeadOID || cur.Path != pathKey(in.Path) ||
			!cur.pos.valid(d.Files) {
			return readmodel.Diff{}, &app.InputError{Field: "cursor", Err: errDiffChanged}
		}
		start = cur.pos
	}
	files, next := pageIn(s.Lang, d.Files, start, diffBudget)
	out := readmodel.Diff{BaseOID: d.BaseOID, HeadOID: d.HeadOID, Range: d.Range, Note: d.Note, Files: files}
	if next != nil {
		out.Truncated = true
		out.Cursor = cursor{V: 1, Range: d.Range, Key: key, Repo: repoKey(in.Repo), Base: d.BaseOID, Head: d.HeadOID, Path: pathKey(in.Path),
			pos: *next}.encode()
	}
	return out, nil
}

// jsonLen is how long v is as JSON, with a comma.
func jsonLen(v any) int {
	b, _ := json.Marshal(v)
	return len(b) + 1
}

// hunkLen is jsonLen(h), counted from its lines so that each line is marshaled once, and
// the jsonLen of the lines it counted. It stops counting once the length is over limit:
// then the length it gives is more than limit but may be less than jsonLen(h).
//
// h with lines [a, b] is h with no lines and a, b and the comma between them put in its
// "[]": jsonLen(h) = jsonLen(h with []) + jsonLen(a) + jsonLen(b) - 1.
//
// A hunk that may fit (by minLineLen, which is never more than a line's jsonLen) is
// marshaled whole, once, as before; the lengths of its lines are not given then.
func hunkLen(h readmodel.DiffHunk, limit int) (int, []int) {
	if len(h.Lines) == 0 {
		return jsonLen(h), nil // nil lines are "null", not "[]"
	}
	least := 0
	for _, l := range h.Lines {
		if least += minLineLen(l); least > limit {
			break
		}
	}
	if least <= limit {
		return jsonLen(h), nil
	}
	empty := h
	empty.Lines = []readmodel.DiffLine{}
	n := jsonLen(empty) - 1
	lens := make([]int, 0, min(len(h.Lines), 1024))
	for _, l := range h.Lines {
		ls := jsonLen(l)
		lens = append(lens, ls)
		n += ls
		if n > limit {
			break
		}
	}
	return n, lens
}

// minLineJSON is l's JSON with no kind, no text and no numbers (omitempty), with a comma.
const minLineJSON = len(`{"kind":"","text":""},`)

// minLineLen is at most jsonLen(l), without marshaling: JSON writes each byte of a
// string as at least one byte.
func minLineLen(l readmodel.DiffLine) int {
	return minLineJSON + len(l.Kind) + len(l.Text)
}

// pageIn is the part of files from start that fits in budget bytes of JSON, cut between
// hunks, or between the lines of a hunk that alone does not fit; and where the next page
// starts (nil after the last). A page always has something, so that the cursor moves on:
// a line too long for any page is given cut (tCutMark, in lang).
func pageIn(lang i18n.Lang, files []readmodel.DiffFile, start pos, budget int) ([]readmodel.DiffFile, *pos) {
	out := []readmodel.DiffFile{}
	size := 0
	empty := func() bool { return len(out) == 0 }
	for fi := start.F; fi < len(files); fi++ {
		f := files[fi]
		hi0, li0 := 0, 0
		if fi == start.F {
			hi0, li0 = start.H, start.L
		}
		shell := f
		shell.Hunks = []readmodel.DiffHunk{}
		fsize := jsonLen(shell)
		if !empty() && size+fsize > budget {
			return out, &pos{F: fi, H: hi0, L: li0}
		}
		size += fsize
		cur := shell
		for hi := hi0; hi < len(f.Hunks); hi++ {
			h := f.Hunks[hi]
			li := 0
			if hi == hi0 {
				li = li0
			}
			part := h
			part.Lines = h.Lines[li:]
			hs, lens := hunkLen(part, budget-fsize)
			if size+hs <= budget {
				cur.Hunks = append(cur.Hunks, part)
				size += hs
				continue
			} else if li == 0 && hs <= budget-fsize && (len(cur.Hunks) > 0 || !empty()) {
				// The whole hunk fits in the next page: cut between hunks.
				return withHunks(out, cur), &pos{F: fi, H: hi}
			}
			// The hunk alone does not fit in a page (or what is left of it, after a cut
			// between its lines): give as many of its lines as fit.
			part.Lines = []readmodel.DiffLine{}
			size += jsonLen(part)
			n := 0
			for k, l := range h.Lines[li:] {
				var ls int
				if k < len(lens) {
					ls = lens[k]
				} else {
					ls = jsonLen(l)
				}
				if size+ls > budget {
					break
				}
				part.Lines = append(part.Lines, l)
				size += ls
				n++
			}
			if n == 0 {
				if len(cur.Hunks) > 0 || !empty() {
					return withHunks(out, cur), &pos{F: fi, H: hi, L: li}
				}
				// Alone on the page: a line is given cut; a hunk with no line left is
				// given as it is.
				if li < len(h.Lines) {
					part.Lines = append(part.Lines, cutLineIn(lang, h.Lines[li]))
					n = 1
				}
			}
			cur.Hunks = append(cur.Hunks, part)
			out = append(out, cur)
			return out, nextPos(files, pos{F: fi, H: hi, L: li + n})
		}
		out = append(out, cur)
	}
	return out, nil
}

// withHunks is out with cur when a page is cut in the middle of cur's file: cur is left
// out when none of its hunks made it, so that a file with hunks never shows as one without
// (it starts the next page instead).
func withHunks(out []readmodel.DiffFile, cur readmodel.DiffFile) []readmodel.DiffFile {
	if len(cur.Hunks) == 0 {
		return out
	}
	return append(out, cur)
}

// nextPos is p, or the start of what follows when p is past the end of its hunk (nil at
// the end of the diff).
func nextPos(files []readmodel.DiffFile, p pos) *pos {
	if p.L < len(files[p.F].Hunks[p.H].Lines) {
		return &p
	}
	if p.H+1 < len(files[p.F].Hunks) {
		return &pos{F: p.F, H: p.H + 1}
	}
	if p.F+1 < len(files) {
		return &pos{F: p.F + 1}
	}
	return nil
}

// cutLineIn is l with its text cut to maxLineText bytes (at a character's edge) and
// tCutMark in lang.
func cutLineIn(lang i18n.Lang, l readmodel.DiffLine) readmodel.DiffLine {
	if len(l.Text) <= maxLineText {
		return l
	}
	t := string(l.Text)[:maxLineText]
	for len(t) > 0 && !utf8.ValidString(t) {
		t = t[:len(t)-1]
	}
	// The head of a Text, cut at a character's edge, is still safe: TextOf changes nothing.
	l.Text = termsafe.TextOf(t + tCutMark.In(lang))
	return l
}
