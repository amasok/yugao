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

// valid reports whether p is of its form.
func (p place) valid() bool {
	if len(p.Hash) != 2*sha256.Size || strings.Trim(p.Hash, "0123456789abcdef") != "" {
		return false
	}
	if p.side() == "" || p.Line < 1 || p.Line > maxLine || len(p.Rows) < 1 || len(p.Rows) > maxRows {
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
	head  string
	files map[string]*diffFile // by pathHash
}

type diffFile struct {
	path        string
	left, right map[int]string // the lines in the hunks, by number
}

func indexOf(d app.RawDiff) *diffIndex {
	x := &diffIndex{head: d.HeadOID, files: make(map[string]*diffFile, len(d.Files))}
	for _, f := range d.Files {
		h := pathHash(f.Path)
		df := x.files[h]
		if df == nil {
			df = &diffFile{path: f.Path, left: map[int]string{}, right: map[int]string{}}
			x.files[h] = df
		}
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
	f := x.files[p.Hash]
	if f == nil || !termsafe.Safe(f.path) || strings.ContainsAny(f.path, "\n\t") {
		return "", refuse(KindPath)
	}
	lines := f.right
	if p.side() == anchor.Left {
		lines = f.left
	}
	if _, ok := lines[p.Line]; !ok {
		return "", refuse(KindOutside)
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
