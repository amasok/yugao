package gitrepo

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// ErrFileTooLarge is why File does not read a file over its limit.
var ErrFileTooLarge = i18n.Errorf(tFileTooLarge)

// blobSpec is "<oid>:<path>" for cat-file, or an error when path is not a plain path of a
// tree: git reads a path that starts with ./ or ../ against the current directory, and a
// newline or NUL has no place in it.
func blobSpec(oid, path string) (string, error) {
	if !review.ValidOID(oid) {
		return "", i18n.Errorf(tBadOID)
	}
	if path == "" || strings.ContainsAny(path, "\x00\n\r") || strings.HasPrefix(path, "/") ||
		path == "." || path == ".." || strings.HasPrefix(path, "./") || strings.HasPrefix(path, "../") {
		return "", i18n.Errorf(tBadPath)
	}
	return oid + ":" + path, nil
}

// FileSize is the size in bytes of path in commit oid (git cat-file -s).
func (r *Repo) FileSize(ctx context.Context, oid, path string) (int64, error) {
	spec, err := blobSpec(oid, path)
	if err != nil {
		return 0, err
	}
	out, err := run(ctx, r.env, r.common, maxOutput, "--git-dir="+r.common, "cat-file", "-s", spec)
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil || n < 0 {
		return 0, i18n.Errorf(tCatFileSize)
	}
	return n, nil
}

// File is path in commit oid as git keeps it (git cat-file blob: no text conversion, no
// filters), at most limit bytes: a longer one is ErrFileTooLarge. Something that is not a
// file (a directory, a submodule) is an error.
func (r *Repo) File(ctx context.Context, oid, path string, limit int) ([]byte, error) {
	spec, err := blobSpec(oid, path)
	if err != nil {
		return nil, err
	}
	out, err := run(ctx, r.env, r.common, limit, "--git-dir="+r.common, "cat-file", "blob", spec)
	if errors.Is(err, ErrTooLarge) {
		return nil, ErrFileTooLarge
	}
	return out, err
}
