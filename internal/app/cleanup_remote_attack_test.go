package app

import (
	"context"
	"testing"
)

// Attacks through the store on GitHub's branch and the base after a merge (#258, openspec/
// changes/archive/2026-12-23-pr-followup design-merge.md 4 章).

// A merge thrown away deletes nothing, even when the pull request is merged outside yugao
// later and the store is written to say the deletion is still to be sent.
func TestDeleteBranchOfADiscardedMerge(t *testing.T) {
	t.Parallel()
	f := cleanableAll(t)
	id := f.approveClean(t)
	f.hub.edit(1, func(p *hubPR) { p.mergeRefusal = "protected" })
	f.send(t)
	if err := f.publish.Discard(context.Background(), pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.hub.edit(1, func(p *hubPR) { p.state, p.mergeRefusal = "MERGED", "" })
	f.exec(t, `UPDATE outbox SET state='done' WHERE kind='merge_pr' AND approval_id='`+id+`'`)
	f.exec(t, `UPDATE outbox SET state='pending' WHERE kind='delete_branch' AND approval_id='`+id+`'`)
	f.send(t)
	f.run(t, f.c)
	if n := f.hub.wrote("DeleteBranch"); n != 0 || f.g.gone() != "" {
		t.Errorf("%d deletions, removed %q", n, f.g.gone())
	}
}

// A deletion done is not sent again when the store says it is to be.
func TestDeleteBranchNotAgain(t *testing.T) {
	t.Parallel()
	f := cleanableAll(t)
	id := f.approveClean(t)
	f.send(t)
	f.exec(t, `UPDATE outbox SET state='pending' WHERE kind='delete_branch' AND approval_id='`+id+`'`)
	f.send(t)
	if n := f.hub.wrote("DeleteBranch"); n != 1 {
		t.Errorf("%d deletions", n)
	}
}

// What the store's row of the deletion says of the branch or the head is not sent: the
// payload is signed.
func TestDeleteBranchOfARewrittenRow(t *testing.T) {
	t.Parallel()
	for name, sql := range map[string]string{
		"another branch": `UPDATE outbox SET payload=replace(payload,'"feat/x"','"release"') WHERE kind='delete_branch'`,
		"another kind":   `UPDATE outbox SET kind='delete_branch', seq=1 WHERE kind='merge_pr'`,
	} {
		f := cleanableAll(t)
		f.approveClean(t)
		switch name {
		case "another branch":
			f.exec(t, sql)
		default:
			f.exec(t, `DELETE FROM outbox WHERE kind='delete_branch'`)
			f.exec(t, sql)
		}
		f.hub.edit(1, func(p *hubPR) { p.state = "MERGED" })
		_, _ = f.publish.Send(context.Background())
		f.run(t, f.c)
		if n := f.hub.wrote("DeleteBranch"); n != 0 || f.g.gone() != "" {
			t.Errorf("%s: %d deletions, removed %q, %s", name, n, f.g.gone(), f.opStates(t))
		}
	}
}

// The base does not move without a commit of the merge's in its form.
func TestBaseNotWithoutACommit(t *testing.T) {
	t.Parallel()
	for _, commit := range []string{"main", "-x", "abc", ""} {
		f := cleanableAll(t)
		f.hub.edit(1, func(p *hubPR) { p.mergeCommit = commit })
		f.approveClean(t)
		f.send(t)
		f.run(t, f.c)
		if len(f.g.ff) != 0 {
			t.Errorf("%q: moved %+v", commit, f.g.ff)
		}
	}
}
