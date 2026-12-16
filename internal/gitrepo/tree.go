package gitrepo

import (
	"context"
	"strings"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// TreeEntry is one entry of a tree as git ls-tree lists it (review.TreeEntry).
type TreeEntry = review.TreeEntry

// maxTreeEntries is the most entries Tree gives.
const maxTreeEntries = 4096

// Tree is what commit (or tree) oid has under dir, as git ls-tree lists it, reading git's
// objects only (never the working tree): with depth 1 the entries of dir itself (its
// subtrees too); with a larger depth every file (and submodule) at most depth levels
// under dir, without the trees. At most limit entries are given (at most maxTreeEntries);
// more is reported by more. dir is a plain path of the tree (no "..", no leading /); one
// that is not there, or is not a tree, has no entries. An oid that is not here is an
// error (ErrNotFetched in a partial clone): nothing is fetched.
func (r *Repo) Tree(ctx context.Context, oid, dir string, depth, limit int) (entries []TreeEntry, more bool, err error) {
	if !review.ValidOID(oid) {
		return nil, false, i18n.Errorf(tBadOID)
	}
	if _, err := blobSpec(oid, dir); err != nil {
		return nil, false, err
	}
	for _, n := range strings.Split(dir, "/") {
		if n == "" || n == "." || n == ".." {
			return nil, false, i18n.Errorf(tBadPath)
		}
	}
	if depth < 1 {
		depth = 1
	}
	if limit < 0 || limit > maxTreeEntries {
		limit = maxTreeEntries
	}
	args := []string{"--git-dir=" + r.common, "--literal-pathspecs", "ls-tree", "-z", "--full-tree"}
	if depth > 1 {
		args = append(args, "-r")
	}
	args = append(args, "--end-of-options", oid, "--", dir+"/")
	out, err := run(ctx, r.env, r.common, maxOutput, args...)
	if err != nil {
		return nil, false, err
	}
	prefix := dir + "/"
	for _, rec := range strings.Split(string(out), "\x00") {
		if rec == "" {
			continue
		}
		e, ok := parseTreeEntry(rec)
		if !ok {
			return nil, false, i18n.Errorf(tCatFileLine)
		}
		rel, ok := strings.CutPrefix(e.Path, prefix)
		if !ok || rel == "" || strings.Count(rel, "/") >= depth {
			continue
		}
		if len(entries) == limit {
			return entries, true, nil
		}
		entries = append(entries, e)
	}
	return entries, false, nil
}

// parseTreeEntry reads one record of git ls-tree -z: "<mode> <type> <oid>\t<path>".
func parseTreeEntry(rec string) (TreeEntry, bool) {
	head, path, ok := strings.Cut(rec, "\t")
	if !ok || path == "" {
		return TreeEntry{}, false
	}
	f := strings.Fields(head)
	if len(f) != 3 || !review.ValidOID(f[2]) {
		return TreeEntry{}, false
	}
	mode := f[0]
	if mode == "40000" {
		mode = review.ModeTree
	}
	return TreeEntry{Mode: mode, Type: f[1], OID: f[2], Path: path}, true
}
