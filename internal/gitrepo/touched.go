package gitrepo

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

const (
	// maxTouchedCommits is the most commits LastTouched reads, the newest.
	maxTouchedCommits = 200
	// maxTouchedOutput is the most output of its diff-tree LastTouched reads.
	maxTouchedOutput = 4 << 20
)

// LastTouched is, by path as git keeps it (not made safe to show: a key only), the newest
// commit of base..head that changed the file (openspec/changes/local-canvas
// design-review.md 4.1). A merge changes no file here; a file moved is its new path. Only
// the newest maxTouchedCommits commits and maxTouchedOutput bytes are read, and callTimeout
// at most in all: a file whose commit was not reached is left out, as is one whose commit
// does not hash to its id (the subject is taken from the bytes checked, as Commits'). The
// trees are not checked, so which file a commit changed is as git says: to show only, never
// what an approval rests on.
func (r *Repo) LastTouched(ctx context.Context, base, head string) (map[string]review.Commit, error) {
	if !review.ValidOID(base) || !review.ValidOID(head) {
		return nil, errBadOID
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	list, err := r.git(ctx, "rev-list", "--topo-order", "--no-merges", "--max-count="+strconv.Itoa(maxTouchedCommits),
		"--end-of-options", base+".."+head)
	if err != nil {
		return nil, err
	}
	oids := strings.Fields(list) // a child before its parents, whatever their clocks said
	for _, oid := range oids {
		if !review.ValidOID(oid) {
			return nil, i18n.Errorf(tRevListOID)
		}
	}
	if len(oids) == 0 {
		return map[string]review.Commit{}, nil
	}
	out, err := r.diffTrees(ctx, oids, maxTouchedOutput)
	if err != nil {
		return nil, err
	}
	at, err := parseDiffTrees(out, oids)
	if err != nil {
		return nil, err
	}
	used := map[string]string{}
	for _, oid := range at {
		used[oid] = ""
	}
	subjects, err := r.verifyFound(ctx, used)
	if err != nil {
		return nil, err
	}
	touched := make(map[string]review.Commit, len(at))
	for p, oid := range at {
		if s, ok := subjects[oid]; ok {
			touched[p] = review.Commit{OID: oid, Subject: s}
		}
	}
	return touched, nil
}

// diffTrees is git diff-tree's raw output of the commits oids, in their order: what fits in
// limit bytes (the rest is cut, anywhere).
func (r *Repo) diffTrees(ctx context.Context, oids []string, limit int) (string, error) {
	// --raw and not --name-only: a file may be named as an oid is written, and only a raw
	// line (":…" and then its path) tells a path from a commit's line.
	args := append(append([]string{}, safetyArgs...), "--git-dir="+r.common, "diff-tree", "--stdin", "--root", "-r", "--raw", "-z",
		"--no-renames", "--no-ext-diff", "--no-textconv", "--ignore-submodules=none")
	c, err := gitCmd(ctx, r.env, Read, nil, args...)
	if err != nil {
		return "", err
	}
	c.Dir = r.common
	c.WaitDelay = 5 * time.Second
	c.Stdin = strings.NewReader(strings.Join(oids, "\n") + "\n")
	stdout, stderr := &limitedBuffer{max: limit}, &limitedBuffer{max: 64 << 10}
	c.Stdout, c.Stderr = stdout, stderr
	err = c.Run()
	switch {
	case stdout.over:
		return stdout.buf.String(), nil
	case ctx.Err() != nil:
		return "", ctx.Err()
	case err != nil:
		return "", &Error{Args: "diff-tree --stdin", Exit: exitCode(err),
			Msg: clip(termsafe.String(strings.TrimSpace(stderr.buf.String())))}
	}
	return stdout.buf.String(), nil
}

// parseDiffTrees reads diffTrees' output: for each commit that changed something its oid,
// then for each change ":<mode> <mode> <oid> <oid> <status>" and the path, each ended by
// NUL. It gives the first commit of each path. What comes after the last NUL was cut.
func parseDiffTrees(out string, oids []string) (map[string]string, error) {
	asked := make(map[string]bool, len(oids))
	for _, oid := range oids {
		asked[oid] = true
	}
	next := func() (string, bool) {
		s, rest, ok := strings.Cut(out, "\x00")
		if ok {
			out = rest
		}
		return s, ok
	}
	at := map[string]string{}
	commit := ""
	for {
		s, ok := next()
		if !ok {
			return at, nil
		}
		if !strings.HasPrefix(s, ":") {
			if !asked[s] {
				return nil, i18n.Errorf(tDiffTreeLine)
			}
			commit = s
			continue
		}
		if commit == "" {
			return nil, i18n.Errorf(tDiffTreeLine)
		}
		p, ok := next()
		if !ok {
			return at, nil
		}
		if _, seen := at[p]; !seen {
			at[p] = commit
		}
	}
}
