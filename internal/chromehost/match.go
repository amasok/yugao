package chromehost

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/termsafe"
)

// The comparison of a line of GitHub's page with the local diff (design-page.md 2.3).

// place is a line as the page's reader sent it: the SHA-256 of the file's path (the 64
// digits of GitHub's own mark), the side (L or R), the line, and the lines on the page: that
// line and those next to it on the same side.
type place struct {
	Hash string `json:"hash"`
	Side string `json:"side"`
	Line int    `json:"line"`
	Rows []row  `json:"rows"`
}

// row is one line on the page. Cut: its text is only the first maxRowText bytes.
type row struct {
	Side string `json:"side"`
	Line int    `json:"line"`
	Text string `json:"text"`
	Cut  bool   `json:"cut"`
}

const (
	maxRows    = 3
	maxRowText = 4 << 10
	// minCutText is the least a row said to be cut holds: maxRowText less a character cut
	// away whole. A shorter one would match the start of any line.
	minCutText = maxRowText - 3
	maxLine    = 1 << 30
)

// validHash reports whether s is of the form of a path's mark: 64 lower case hexadecimal
// digits.
func validHash(s string) bool {
	return len(s) == 2*sha256.Size && strings.Trim(s, "0123456789abcdef") == ""
}

// validSpot reports whether p's file, side and line are of their form: all the panel's ask
// sends, which holds no rows.
func (p place) validSpot() bool {
	return validHash(p.Hash) && p.side() != "" && p.Line >= 1 && p.Line <= maxLine
}

// valid reports whether p is of the form the page's reader sends (check, and the flower's
// ask): a spot and its rows.
func (p place) valid() bool {
	if !p.validSpot() || len(p.Rows) < 1 || len(p.Rows) > maxRows {
		return false
	}
	seen := map[int]bool{}
	for _, r := range p.Rows {
		if r.Side != p.Side || r.Line < 1 || r.Line < p.Line-1 || r.Line > p.Line+1 || seen[r.Line] {
			return false
		}
		if len(r.Text) > maxRowText || r.Cut && len(r.Text) < minCutText {
			return false
		}
		seen[r.Line] = true
	}
	return true
}

// side is p's side in the diff's words ("" when it is neither).
func (p place) side() anchor.Side {
	switch p.Side {
	case "L":
		return anchor.Left
	case "R":
		return anchor.Right
	}
	return ""
}

// sideMark is side in the page's words.
func sideMark(side string) string {
	if side == string(anchor.Left) {
		return "L"
	}
	return "R"
}

// pathHash is GitHub's mark of the file at path.
func pathHash(path string) string {
	sum := sha256.Sum256([]byte(path))
	return hex.EncodeToString(sum[:])
}

// diffIndex is a change's local diff, to look lines up in.
type diffIndex struct {
	base, head string
	files      map[string]*diffFile // by pathHash
	order      []*diffFile          // as the diff has them
}

type diffFile struct {
	hash        string
	path        string
	left, right map[int]string // the lines in the hunks, by number
	// What files and lines give back (difflist.go): the file as the diff has it. Its lines'
	// texts are the ones left and right hold, not copies.
	file anchor.File
}

func indexOf(d app.RawDiff) *diffIndex {
	x := &diffIndex{base: d.BaseOID, head: d.HeadOID, files: make(map[string]*diffFile, len(d.Files))}
	for _, f := range d.Files {
		h := pathHash(f.Path)
		df := x.files[h]
		if df == nil {
			df = &diffFile{hash: h, path: f.Path, left: map[int]string{}, right: map[int]string{}, file: f}
			df.file.Hunks = nil
			x.files[h] = df
			x.order = append(x.order, df)
		} else {
			// The same path twice: git gives a file that became of another type (a link, …) as
			// one removed and one added. Listed as one file, with the lines of both.
			df.file.Status = anchor.TypeChanged
			df.file.Additions += f.Additions
			df.file.Deletions += f.Deletions
			df.file.Binary = df.file.Binary || f.Binary
		}
		df.file.Hunks = append(df.file.Hunks, f.Hunks...)
		for _, hk := range f.Hunks {
			for _, l := range hk.Lines {
				if l.Kind != anchor.Add {
					df.left[l.Old] = l.Text
				}
				if l.Kind != anchor.Del {
					df.right[l.New] = l.Text
				}
			}
		}
	}
	return x
}

// match is the path of the file p points in, once every line it holds is the local one's;
// else the Refusal of the first rule broken: path, outside, text, near (in this order). A
// line next to p's that the local hunks do not have is not compared (GitHub joins hunks a line
// apart and shows lines unfolded), and one they have must have been sent, so that a lone "}"
// does not match by chance. A path no thread may be on (termsafe) is refused as no file.
func (x *diffIndex) match(p place) (string, error) {
	f, lines, err := x.spot(p)
	if err != nil {
		return "", err
	}
	sent := map[int]bool{}
	for _, r := range p.Rows {
		sent[r.Line] = true
		if local, ok := lines[r.Line]; ok && !sameLine(r, local) {
			return "", refuse(KindText)
		}
	}
	if !sent[p.Line] {
		return "", refuse(KindNear)
	}
	for _, n := range []int{p.Line - 1, p.Line + 1} {
		if _, ok := lines[n]; ok && !sent[n] {
			return "", refuse(KindNear)
		}
	}
	return f.path, nil
}

// askable reports whether a thread may be on a line of the file at path: termsafe takes it,
// and it is one line. files leaves the others out, and no command finds them.
func askable(path string) bool {
	return termsafe.Safe(path) && !strings.ContainsAny(path, "\n\t")
}

// file is the file of hash that a thread may be on, else the Refusal path.
func (x *diffIndex) file(hash string) (*diffFile, error) {
	f := x.files[hash]
	if f == nil || !askable(f.path) {
		return nil, refuse(KindPath)
	}
	return f, nil
}

// spot is the file p points in and the lines of p's side, once p's line is in its hunks; else
// the Refusal path or outside. No text is compared: it is the whole check of a line chosen
// in the panel, among the lines this host gave of this same diff (the caller compares the
// diff's base and head first), and the first half of match.
func (x *diffIndex) spot(p place) (*diffFile, map[int]string, error) {
	f, err := x.file(p.Hash)
	if err != nil {
		return nil, nil, err
	}
	lines := f.right
	if p.side() == anchor.Left {
		lines = f.left
	}
	if _, ok := lines[p.Line]; !ok {
		return nil, nil, refuse(KindOutside)
	}
	return f, lines, nil
}

// sameLine reports whether r is the local line, but for what GitHub's page does not show as
// it is (asShown). Of a row cut only the start is compared.
func sameLine(r row, local string) bool {
	if r.Cut {
		return strings.HasPrefix(readable(local), readable(r.Text))
	}
	return asShown(r.Text) == asShown(local)
}

// asShown is s without one newline and then one CR at its end, "" when only blanks are left,
// and readable.
func asShown(s string) string {
	s = strings.TrimSuffix(strings.TrimSuffix(s, "\n"), "\r")
	if strings.Trim(s, " \t\r\v\f") == "" {
		return ""
	}
	return readable(s)
}

// readable is s with each run of what is not UTF-8, or is U+FFFD already, as one U+FFFD: a
// browser and Go do not put the same number of them for the same bytes.
func readable(s string) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	for strings.Contains(s, "\uFFFD\uFFFD") {
		s = strings.ReplaceAll(s, "\uFFFD\uFFFD", "\uFFFD")
	}
	return s
}
