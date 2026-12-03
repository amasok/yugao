package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
)

// ErrDiffTooLarge is why a diff of more than 50 MiB is not read.
var ErrDiffTooLarge = errors.New("差分が大きすぎます")

// Diff is the diff of base..head, parsed. git runs no external diff and no text
// conversion whatever the repository's settings say, and the output's form is fixed on the
// command line (prefixes, no colour, plain submodule lines).
func (r *Repo) Diff(ctx context.Context, base, head string) ([]anchor.File, error) {
	if !review.ValidOID(base) || !review.ValidOID(head) {
		return nil, fmt.Errorf("oid が正しくありません")
	}
	out, err := run(ctx, r.common, maxDiffOutput,
		"--git-dir="+r.common, "diff", "--no-color", "--no-ext-diff", "--no-textconv", "-M", "--unified=3",
		"--src-prefix=a/", "--dst-prefix=b/", "--no-relative", "--submodule=short", "--ignore-submodules=none",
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
// as core.quotepath=off writes them).
func ParseDiff(out []byte) ([]anchor.File, error) {
	var files []anchor.File
	var f *anchor.File
	var h *anchor.Hunk
	var oldLine, newLine, oldLeft, newLeft int
	finish := func() {
		if f != nil {
			files = append(files, *f)
		}
		f, h = nil, nil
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
			case '\\':
				continue // "\ No newline at end of file"
			}
			return nil, fmt.Errorf("差分を読めません: hunk の中の行 %q", clip(s))
		}
		switch {
		case strings.HasPrefix(s, "diff --git "):
			finish()
			p, err := gitLinePath(s[len("diff --git "):])
			if err != nil {
				return nil, err
			}
			f = &anchor.File{Path: p, Status: anchor.Modified}
		case f == nil:
			if strings.TrimSpace(s) == "" {
				continue
			}
			return nil, fmt.Errorf("差分を読めません: %q", clip(s))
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
		case strings.HasPrefix(s, "new file mode "):
			f.Status = anchor.Added
		case strings.HasPrefix(s, "deleted file mode "):
			f.Status = anchor.Deleted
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
		case strings.HasPrefix(s, "--- "), strings.HasPrefix(s, "+++ "),
			strings.HasPrefix(s, "index "), strings.HasPrefix(s, "old mode "), strings.HasPrefix(s, "new mode "),
			strings.HasPrefix(s, "similarity index "), strings.HasPrefix(s, "dissimilarity index "):
			// The paths are known from the diff --git line and the rename lines.
		default:
			return nil, fmt.Errorf("差分を読めません: %q", clip(s))
		}
	}
	if h != nil && (oldLeft > 0 || newLeft > 0) {
		return nil, fmt.Errorf("差分を読めません: hunk が途中で終わっています")
	}
	finish()
	return files, nil
}

// gitLinePath is the path of a "diff --git a/<old> b/<new>" line's rest: the new path
// (renames are read again from their own lines). Without quotes, old and new are the
// same for anything but a rename, so the line is split in its middle.
func gitLinePath(rest string) (string, error) {
	if strings.HasPrefix(rest, `"`) || strings.HasSuffix(rest, `"`) {
		// One or both are quoted: read them in turn.
		oldP, after, err := readPath(rest)
		if err != nil {
			return "", err
		}
		newP, tail, err := readPath(strings.TrimPrefix(after, " "))
		if err != nil || tail != "" {
			return "", fmt.Errorf("差分を読めません: %q", clip(rest))
		}
		_ = oldP
		return strings.TrimPrefix(newP, "b/"), nil
	}
	n := len(rest)
	if n < 5 || (n-1)%2 != 0 {
		return "", fmt.Errorf("差分を読めません: %q", clip(rest))
	}
	half := (n - 1) / 2
	a, b := rest[:half], rest[half+1:]
	if rest[half] != ' ' || !strings.HasPrefix(a, "a/") || !strings.HasPrefix(b, "b/") || a[2:] != b[2:] {
		// A rename with unquoted paths: the rename lines that follow give the paths.
		if i := strings.Index(rest, " b/"); strings.HasPrefix(rest, "a/") && i > 0 {
			return rest[i+3:], nil
		}
		return "", fmt.Errorf("差分を読めません: %q", clip(rest))
	}
	return b[2:], nil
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
		return "", "", fmt.Errorf("差分を読めません: 閉じていない引用 %q", clip(s))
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
		return "", fmt.Errorf("差分を読めません: 引用 %q", clip(s))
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
			return "", fmt.Errorf("差分を読めません: 引用 %q", clip(s))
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
				return "", fmt.Errorf("差分を読めません: 引用 %q", clip(s))
			}
			v, err := strconv.ParseUint(body[i:i+3], 8, 8)
			if err != nil {
				return "", fmt.Errorf("差分を読めません: 引用 %q", clip(s))
			}
			b.WriteByte(byte(v))
			i += 2
		default:
			return "", fmt.Errorf("差分を読めません: 引用 %q", clip(s))
		}
	}
	return b.String(), nil
}

// parseHunkHeader reads "@@ -a[,b] +c[,d] @@ header".
func parseHunkHeader(s string) (anchor.Hunk, error) {
	bad := fmt.Errorf("差分を読めません: hunk の見出し %q", clip(s))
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
