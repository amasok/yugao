package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// ErrDiffTooLarge is why a diff of more than 16 MiB or 200,000 lines is not read.
var ErrDiffTooLarge = anchor.ErrDiffTooLarge

// Diff is the diff of base..head, parsed. git runs no external diff and no text
// conversion whatever the repository's settings say, and the output's form is fixed on the
// command line (prefixes, no colour, plain submodule lines). Every object the diff reads
// (both commits, their trees, both sides of each path that differs) is first read and
// hashed again and copied to an objects folder of yugao's own (checkedStore, ADR 0100),
// and git diff reads only that folder: one whose content is not its id's is
// ErrObjectMismatch, and no diff; a check past its limits is ErrDiffTooLarge (as a diff
// too large to read).
func (r *Repo) Diff(ctx context.Context, base, head string) ([]anchor.File, error) {
	if !review.ValidOID(base) || !review.ValidOID(head) {
		return nil, i18n.Errorf(tBadOID)
	}
	gitDir, done, err := r.checkedStore(ctx, base, head)
	if errors.Is(err, ErrCheckTooLarge) {
		return nil, diffCheckTooLarge{}
	}
	if err != nil {
		return nil, err
	}
	defer done()
	// The repository is not read (its objects folder and alternates, its settings, its
	// info/attributes, index and working tree): only the checked copies, in a repository
	// of yugao's own. No attributes are read at all (noAttributes, core.attributesFile):
	// one that says "-diff", "binary" or "diff=<driver>" would show a text file's change as
	// "Binary files differ", so that it would be approved unseen.
	out, err := runWith(ctx, r.env, gitDir, maxDiffOutput, noAttributes(len(base) == 64),
		// A file over core.bigFileThreshold is shown as binary unread: the threshold is
		// above what the check reads (1 GiB), so a large text file's change is too large to
		// show (ErrDiffTooLarge), never hidden.
		"--git-dir="+gitDir, "-c", "core.attributesFile="+os.DevNull, "-c", "core.bigFileThreshold=2g",
		"diff", "--no-color", "--no-ext-diff", "--no-textconv", "-M", "--unified=3",
		"--src-prefix=a/", "--dst-prefix=b/", "--no-relative", "--submodule=short", "--ignore-submodules=none",
		// The hunks as GitHub cuts them (two with one line between them are joined), whatever
		// diff.interHunkContext, diff.algorithm and diff.indentHeuristic say; no order file
		// (diff.orderFile could name a missing file or a FIFO).
		"--inter-hunk-context=1", "--diff-algorithm=myers", "--indent-heuristic", "-O"+os.DevNull,
		// The whole ids of the files: of a binary file, they alone tell what it changed to
		// (anchor.FileDigest).
		"--full-index",
		base, head, "--")
	if errors.Is(err, ErrTooLarge) {
		return nil, ErrDiffTooLarge
	}
	if err != nil {
		return nil, err
	}
	return ParseDiff(out)
}

// ParseDiff parses the output of git diff (unified, with a/ and b/ prefixes, quoted paths
// as core.quotepath=off writes them). A diff of more than maxDiffLines lines is
// ErrDiffTooLarge, counted before anything is parsed.
func ParseDiff(out []byte) ([]anchor.File, error) {
	lines := bytes.Count(out, []byte{'\n'})
	if len(out) > 0 && out[len(out)-1] != '\n' {
		lines++ // the last line has no line break
	}
	if lines > maxDiffLines {
		return nil, ErrDiffTooLarge
	}
	var files []anchor.File
	var f *anchor.File
	var h *anchor.Hunk
	var oldLine, newLine, oldLeft, newLeft int
	var minusPath string // the path of the last "--- a/…" line
	// noEOL marks the line just read as one no line break ends.
	noEOL := func() {
		if n := len(h.Lines); n > 0 {
			h.Lines[n-1].NoEOL = true
		}
	}
	finish := func() error {
		if f != nil {
			if f.Path == "" {
				return i18n.Errorf(tDiffNoPath)
			}
			files = append(files, *f)
		}
		f, h, minusPath = nil, nil, ""
		return nil
	}
	for len(out) > 0 {
		var line []byte
		if i := bytes.IndexByte(out, '\n'); i >= 0 {
			line, out = out[:i], out[i+1:]
		} else {
			line, out = out, nil
		}
		s := string(line)
		if h != nil && (oldLeft > 0 || newLeft > 0) {
			// Inside a hunk, until its counts are used up.
			kind, text := byte(' '), ""
			if len(s) > 0 {
				kind, text = s[0], s[1:]
			} // an empty line is a context line written without its space (diff.suppressBlankEmpty)
			switch kind {
			case ' ':
				oldLine++
				newLine++
				oldLeft--
				newLeft--
				h.Lines = append(h.Lines, anchor.Line{Kind: anchor.Context, Old: oldLine, New: newLine, Text: text})
				continue
			case '-':
				oldLine++
				oldLeft--
				f.Deletions++
				h.Lines = append(h.Lines, anchor.Line{Kind: anchor.Del, Old: oldLine, Text: text})
				continue
			case '+':
				newLine++
				newLeft--
				f.Additions++
				h.Lines = append(h.Lines, anchor.Line{Kind: anchor.Add, New: newLine, Text: text})
				continue
			case '\\': // "\ No newline at end of file"
				noEOL()
				continue
			}
			return nil, unreadDiff(tDiffHunkLine, s)
		}
		switch {
		case strings.HasPrefix(s, "diff --git "):
			if err := finish(); err != nil {
				return nil, err
			}
			f = &anchor.File{Path: gitLinePath(s[len("diff --git "):]), Status: anchor.Modified}
		case f == nil:
			if strings.TrimSpace(s) == "" {
				continue
			}
			return nil, unreadDiff(tDiffLine, s)
		case strings.HasPrefix(s, "@@ "):
			nh, err := parseHunkHeader(s)
			if err != nil {
				return nil, err
			}
			f.Hunks = append(f.Hunks, nh)
			h = &f.Hunks[len(f.Hunks)-1]
			oldLine, newLine = nh.OldStart-1, nh.NewStart-1
			if nh.OldLines == 0 {
				oldLine = nh.OldStart // "-0,0" or "-n,0": no old lines
			}
			if nh.NewLines == 0 {
				newLine = nh.NewStart
			}
			oldLeft, newLeft = nh.OldLines, nh.NewLines
		case h != nil && s == `\ No newline at end of file`:
			noEOL()
		case strings.HasPrefix(s, "new file mode "):
			f.Status, f.NewMode = anchor.Added, s[len("new file mode "):]
		case strings.HasPrefix(s, "deleted file mode "):
			f.Status, f.OldMode = anchor.Deleted, s[len("deleted file mode "):]
		case strings.HasPrefix(s, "rename from "):
			p, err := unquote(s[len("rename from "):])
			if err != nil {
				return nil, err
			}
			f.OldPath, f.Status = p, anchor.Renamed
		case strings.HasPrefix(s, "rename to "):
			p, err := unquote(s[len("rename to "):])
			if err != nil {
				return nil, err
			}
			f.Path, f.Status = p, anchor.Renamed
		case strings.HasPrefix(s, "copy from "):
			p, err := unquote(s[len("copy from "):])
			if err != nil {
				return nil, err
			}
			f.OldPath, f.Status = p, anchor.Copied
		case strings.HasPrefix(s, "copy to "):
			p, err := unquote(s[len("copy to "):])
			if err != nil {
				return nil, err
			}
			f.Path, f.Status = p, anchor.Copied
		case strings.HasPrefix(s, "Binary files ") || s == "GIT binary patch":
			f.Binary = true
		case strings.HasPrefix(s, "--- "):
			p, err := headerPath(s[len("--- "):], "a/")
			if err != nil {
				return nil, err
			}
			minusPath = p
		case strings.HasPrefix(s, "+++ "):
			p, err := headerPath(s[len("+++ "):], "b/")
			if err != nil {
				return nil, err
			}
			if p == "" {
				p = minusPath // a deleted file: the base's path
			}
			if p == "" {
				return nil, unreadDiff(tDiffLine, s)
			}
			f.Path = p
		case strings.HasPrefix(s, "old mode "):
			f.OldMode = s[len("old mode "):]
		case strings.HasPrefix(s, "new mode "):
			f.NewMode = s[len("new mode "):]
		case strings.HasPrefix(s, "index "):
			// "index <old>..<new>", with the mode after it when it is the same on both sides.
			oids, mode, same := strings.Cut(s[len("index "):], " ")
			f.OldOID, f.NewOID, _ = strings.Cut(oids, "..")
			if same {
				f.OldMode, f.NewMode = mode, mode
			}
		case strings.HasPrefix(s, "similarity index "), strings.HasPrefix(s, "dissimilarity index "):
			// The paths are known from the diff --git line and the rename lines.
		default:
			return nil, unreadDiff(tDiffLine, s)
		}
	}
	if h != nil && (oldLeft > 0 || newLeft > 0) {
		return nil, i18n.Errorf(tDiffHunkEnded)
	}
	if err := finish(); err != nil {
		return nil, err
	}
	return files, nil
}

// unreadDiff is t with s, the part of a diff that does not read.
func unreadDiff(t i18n.Text, s string) error {
	return &quietError{i18n.Errorf(t, clip(s)), "git diff: its output does not read"}
}

// gitLinePath is the path of a "diff --git a/<old> b/<new>" line's rest when the line
// alone says it, else "": the line is ambiguous for a rename or copy (whose own lines
// follow) and with unquoted paths that hold " b/". The path is then read from the lines
// that follow (rename to, copy to, +++, ---). Only a file whose old and new paths are the
// same needs this line (a binary file, a change of mode, an empty file), and then the
// two halves are equal: both quoted, or the line split in its middle.
func gitLinePath(rest string) string {
	if strings.HasPrefix(rest, `"`) {
		oldP, after, err := readPath(rest)
		if err != nil || !strings.HasPrefix(after, ` "`) {
			return ""
		}
		newP, tail, err := readPath(after[1:])
		if err != nil || tail != "" || !strings.HasPrefix(oldP, "a/") || !strings.HasPrefix(newP, "b/") || oldP[2:] != newP[2:] {
			return ""
		}
		return newP[2:]
	}
	n := len(rest)
	if n < 5 || (n-1)%2 != 0 {
		return ""
	}
	half := (n - 1) / 2
	a, b := rest[:half], rest[half+1:]
	if rest[half] != ' ' || !strings.HasPrefix(a, "a/") || !strings.HasPrefix(b, "b/") || a[2:] != b[2:] {
		return ""
	}
	return b[2:]
}

// headerPath reads the path of a "--- a/x" or "+++ b/x" line's rest (prefix "a/" or
// "b/"): "" for /dev/null. git ends an unquoted name that holds a space with a tab.
func headerPath(rest, prefix string) (string, error) {
	if rest == "/dev/null" {
		return "", nil
	}
	if strings.HasPrefix(rest, `"`) {
		// The tab comes after the closing quote too (a tab inside a name is quoted as \t).
		p, err := unquote(strings.TrimSuffix(rest, "\t"))
		if err != nil {
			return "", err
		}
		rest = p
	} else if strings.Contains(rest, " ") {
		rest = strings.TrimSuffix(rest, "\t")
	}
	p, ok := strings.CutPrefix(rest, prefix)
	if !ok {
		return "", unreadDiff(tDiffLine, rest)
	}
	return p, nil
}

// readPath reads one path from the start of s: a quoted one ("a/x\ty") or one up to the
// next space. It returns the path (with its a/ or b/ prefix) and the rest of s.
func readPath(s string) (path, rest string, err error) {
	if strings.HasPrefix(s, `"`) {
		for i := 1; i < len(s); i++ {
			switch s[i] {
			case '\\':
				i++
			case '"':
				p, err := unquote(s[:i+1])
				return p, s[i+1:], err
			}
		}
		return "", "", unreadDiff(tDiffOpenQuote, s)
	}
	if i := strings.IndexByte(s, ' '); i >= 0 {
		return s[:i], s[i:], nil
	}
	return s, "", nil
}

// unquote reads a path as git writes it: as it is, or in double quotes with C escapes
// (\t, \n, \", \\, \ooo octal bytes, …).
func unquote(s string) (string, error) {
	if !strings.HasPrefix(s, `"`) {
		return s, nil
	}
	if len(s) < 2 || !strings.HasSuffix(s, `"`) {
		return "", unreadDiff(tDiffQuote, s)
	}
	body := s[1 : len(s)-1]
	var b strings.Builder
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		i++
		if i >= len(body) {
			return "", unreadDiff(tDiffQuote, s)
		}
		switch e := body[i]; e {
		case 'a':
			b.WriteByte('\a')
		case 'b':
			b.WriteByte('\b')
		case 't':
			b.WriteByte('\t')
		case 'n':
			b.WriteByte('\n')
		case 'v':
			b.WriteByte('\v')
		case 'f':
			b.WriteByte('\f')
		case 'r':
			b.WriteByte('\r')
		case '"', '\\':
			b.WriteByte(e)
		case '0', '1', '2', '3':
			if i+2 >= len(body) {
				return "", unreadDiff(tDiffQuote, s)
			}
			v, err := strconv.ParseUint(body[i:i+3], 8, 8)
			if err != nil {
				return "", unreadDiff(tDiffQuote, s)
			}
			b.WriteByte(byte(v))
			i += 2
		default:
			return "", unreadDiff(tDiffQuote, s)
		}
	}
	return b.String(), nil
}

// parseHunkHeader reads "@@ -a[,b] +c[,d] @@ header".
func parseHunkHeader(s string) (anchor.Hunk, error) {
	bad := unreadDiff(tDiffHunkHeader, s)
	rest := strings.TrimPrefix(s, "@@ ")
	end := strings.Index(rest, " @@")
	if end < 0 {
		return anchor.Hunk{}, bad
	}
	ranges := strings.Fields(rest[:end])
	if len(ranges) != 2 || !strings.HasPrefix(ranges[0], "-") || !strings.HasPrefix(ranges[1], "+") {
		return anchor.Hunk{}, bad
	}
	os, ol, err1 := parseRange(ranges[0][1:])
	ns, nl, err2 := parseRange(ranges[1][1:])
	if err1 != nil || err2 != nil {
		return anchor.Hunk{}, bad
	}
	return anchor.Hunk{OldStart: os, OldLines: ol, NewStart: ns, NewLines: nl, Header: strings.TrimPrefix(rest[end+3:], " ")}, nil
}

func parseRange(s string) (start, n int, err error) {
	a, b, has := strings.Cut(s, ",")
	if start, err = strconv.Atoi(a); err != nil || start < 0 {
		return 0, 0, fmt.Errorf("bad range")
	}
	n = 1
	if has {
		if n, err = strconv.Atoi(b); err != nil || n < 0 {
			return 0, 0, fmt.Errorf("bad range")
		}
	}
	return start, n, nil
}
