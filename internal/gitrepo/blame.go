package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// maxBlameLines is the most lines of a file Blame tells the commits of (as a diff's,
// maxDiffLines): each takes a place in what it returns.
const maxBlameLines = maxDiffLines

// Blame is, for each line of path as head has it (the first line at 0), the commit that
// put it there, as far back as base: a line older than that is told as a commit not of
// base..head (git's boundary), which a caller that knows the range's commits leaves out.
// It is to show only (openspec/changes/stacked-prs design-local.md 1 章): the objects are
// read as git reads them, not hashed again, so nothing an approval rests on is taken from
// it.
//
// git runs on a git directory of yugao's own, made for this call outside the repository,
// with the repository's objects (ADR 0118: no setting of the repository's is read, and
// none of the user's: blame.ignoreRevsFile, a textconv, an attribute's diff driver have no
// say). path is a plain path of a tree (blobSpec), given after "--" and read literally.
// The output is --incremental's, which has no line of the file's own text; more of it
// than maxOutput is ErrTooLarge, and a file of more than maxBlameLines lines too.
func (r *Repo) Blame(ctx context.Context, base, head, path string) ([]string, error) {
	if !review.ValidOID(base) || !review.ValidOID(head) || len(base) != len(head) {
		return nil, errBadOID
	}
	if _, err := blobSpec(head, path); err != nil {
		return nil, err
	}
	if base == head {
		return nil, nil
	}
	root, err := os.MkdirTemp("", "yugao-blame-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(root) }()
	sha256 := len(head) == 64
	gitDir, empty := filepath.Join(root, "git"), filepath.Join(root, "no-config")
	if err := os.Mkdir(gitDir, 0o700); err != nil {
		return nil, err
	}
	if err := checkedGitDir(gitDir, sha256); err != nil {
		return nil, err
	}
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		return nil, err
	}
	extra := append(onlyItsConfig(filepath.Join(r.common, "objects"), empty), noAttributes(sha256)...)
	extra = append(extra, "GIT_LITERAL_PATHSPECS=1")
	out, err := runWith(ctx, r.env, gitDir, maxOutput, extra,
		"--git-dir="+gitDir, "-c", "core.attributesFile="+os.DevNull,
		"blame", "--incremental", "--no-textconv", base+".."+head, "--", path)
	if err != nil {
		return nil, err
	}
	return parseBlame(string(out))
}

// parseBlame reads git blame --incremental: for each group of lines "<oid> <line in the
// commit> <line in the file> <how many>", then lines that start with a word (author,
// summary, previous, filename…), which are not read. The groups come in any order.
func parseBlame(out string) ([]string, error) {
	type group struct {
		oid      string
		at, many int
	}
	var groups []group
	lines := 0
	for len(out) > 0 {
		var line string
		line, out, _ = strings.Cut(out, "\n")
		f := strings.Split(line, " ")
		if len(f) != 4 || !review.ValidOID(f[0]) {
			continue
		}
		at, err1 := strconv.Atoi(f[2])
		many, err2 := strconv.Atoi(f[3])
		if _, err := strconv.Atoi(f[1]); err != nil || err1 != nil || err2 != nil || at < 1 || many < 1 ||
			at > maxBlameLines || many > maxBlameLines || at+many-1 > maxBlameLines {
			return nil, i18n.Errorf(tBlameLine)
		}
		groups = append(groups, group{f[0], at, many})
		lines = max(lines, at+many-1)
	}
	oids := make([]string, lines)
	for _, g := range groups {
		for i := g.at - 1; i < g.at-1+g.many; i++ {
			oids[i] = g.oid
		}
	}
	return oids, nil
}
