package gitrepo

import (
	"context"
	"strings"

	"github.com/amasok/yugao/internal/domain/review"
)

// Tips are the heads of the branches headOID's history has (headOID's own commit too): the
// local ones and, where a base is read from them (MergeBase), remote's as last fetched. A
// branch may be there twice, once of each. What a change may be stacked on is looked for
// among them (openspec/changes/archive/2026-12-25-stacked-prs design-local.md 2 章).
//
// It only lists refs: no working tree, hook or attribute has a say (ADR 0118). The names
// are git's as they are: a caller checks one (CheckBranch) before it uses or shows it.
func (r *Repo) Tips(ctx context.Context, remote, headOID string) ([]review.BranchTip, error) {
	if !review.ValidOID(headOID) {
		return nil, errBadOID
	}
	localBase, err := r.LocalBase(ctx, remote)
	if err != nil {
		return nil, err
	}
	const local = "refs/heads/"
	args := []string{"for-each-ref", "--merged=" + headOID,
		"--format=%(objectname) %(if)%(worktreepath)%(then)w%(else)-%(end) %(refname)", "--", local}
	tracking := ""
	if remote != "" && remoteRE.MatchString(remote) && !localBase {
		tracking = "refs/remotes/" + remote + "/"
		args = append(args, tracking)
	}
	out, err := r.git(ctx, args...)
	if err != nil {
		return nil, err
	}
	var tips []review.BranchTip
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(line, " ", 3)
		if len(f) != 3 || !review.ValidOID(f[0]) {
			continue
		}
		t := review.BranchTip{OID: f[0]}
		if name, ok := strings.CutPrefix(f[2], local); ok {
			t.Name, t.Worktree = name, f[1] == "w"
		} else if name, ok := strings.CutPrefix(f[2], tracking); ok && tracking != "" && name != "HEAD" {
			t.Name = name
		}
		if t.Name != "" {
			tips = append(tips, t)
		}
	}
	return tips, nil
}
