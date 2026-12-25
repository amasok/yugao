package app

import (
	"context"
	"database/sql"
	"reflect"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// Stacking layers again (openspec/changes/archive/2026-12-25-stacked-prs design-tui.md 7 章, tasks 6.1・6.6)
// on stackFix's stack: what Query.Restack tells, and the commands it makes. It only
// reads.

func (f *stackFix) restack(t *testing.T, id review.ChangeID) readmodel.Restack {
	t.Helper()
	r, err := f.query.Restack(context.Background(), pubAgent, string(id))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// lowerAdded puts a commit into feat/x after feat/y sat on it: feat/y is to be stacked
// again. It returns feat/x's head before and now.
func (f *stackFix) lowerAdded(t *testing.T) (string, string) {
	t.Helper()
	x := f.git.oid("feat/x")
	f.refreshOf(t, f.y.ID)
	x2 := f.git.commit("feat/x", "x 2")
	f.refreshOf(t, f.c.ID)
	f.refreshOf(t, f.y.ID)
	return x, x2
}

// pullOf makes change id a published one with pull request n, whose head on GitHub is oid.
func (f *stackFix) pullOf(t *testing.T, id review.ChangeID, n int, state, oid string) {
	t.Helper()
	if err := f.st.Update(context.Background(), func(tx *store.Tx) error {
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		c.PRNumber = n
		if err := tx.UpdateChange(c); err != nil {
			return err
		}
		return tx.PutPRSnapshot(review.PRSnapshot{ChangeID: id, Number: n, State: state, HeadOID: oid, BaseBranch: c.BaseBranch})
	}); err != nil {
		t.Fatal(err)
	}
}

// rawExec writes the store's rows as whoever can write the file would (not through the
// use cases).
func (f *stackFix) rawExec(t *testing.T, q string, args ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+f.st.Path()+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(context.Background(), q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// shWords are the words a POSIX shell reads cmd as, when cmd is made of words in single
// quotes and bare words of letters only (ok false otherwise: something would be expanded).
func shWords(cmd string) (words []string, ok bool) {
	var cur strings.Builder
	in, quoted := false, false
	for i := 0; i < len(cmd); i++ {
		c := cmd[i]
		switch {
		case quoted && c == '\'':
			quoted = false
		case quoted:
			cur.WriteByte(c)
		case c == '\'':
			quoted, in = true, true
		case c == '\\' && i+1 < len(cmd) && cmd[i+1] == '\'':
			cur.WriteByte('\'')
			in = true
			i++
		case c == ' ':
			if in {
				words = append(words, cur.String())
				cur.Reset()
				in = false
			}
		case c >= 'a' && c <= 'z', c == '-':
			cur.WriteByte(c)
			in = true
		default:
			return nil, false
		}
	}
	if quoted {
		return nil, false
	}
	if in {
		words = append(words, cur.String())
	}
	return words, true
}

// Commits were added to the lower layer: the reason, the lower layer's head before and
// now, the commits that came in, the files both change, and one rebase on the lower
// layer's branch here from the head it sat on. Nothing is pushed without a pull request.
func TestRestackLowerAdded(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	x, x2 := f.lowerAdded(t)
	y := f.git.oid("feat/y")
	f.git.setDiff(x, x2, changedLine("a.go"), changedLine("only_lower.go"), anchor.File{Path: "new.go", OldPath: "old.go", Status: anchor.Renamed})
	f.git.setDiff(x, y, changedLine("a.go"), changedLine("only_upper.go"), changedLine("old.go"))
	r := f.restack(t, f.y.ID)
	if r.Reason != review.StaleLowerAdded || r.ChangeID != string(f.y.ID) || r.Head != "feat/y" || r.Base != "feat/x" || r.GitHub != 0 {
		t.Fatalf("%+v", r)
	}
	if want := (&readmodel.RestackLower{Position: 1, Head: "feat/x", From: x, To: x2}); !reflect.DeepEqual(r.Lower, want) {
		t.Errorf("lower = %+v, want %+v", r.Lower, want)
	}
	if len(r.Commits) != 1 || r.Commits[0].OID != x2 || r.Commits[0].Subject != "x 2" || r.MoreCommits != 0 {
		t.Errorf("commits = %+v (+%d)", r.Commits, r.MoreCommits)
	}
	if want := []readmodel.RestackConflict{{Path: "a.go", Layers: []int{2}}, {Path: "old.go", Layers: []int{2}}}; !reflect.DeepEqual(r.Conflicts, want) {
		t.Errorf("conflicts = %+v, want %+v", r.Conflicts, want)
	}
	cmd := "git rebase --onto 'feat/x' '" + x + "' 'feat/y'"
	if !reflect.DeepEqual(r.Commands, []string{cmd}) || r.Fetch || r.Push != "" || r.Remote != "origin" {
		t.Errorf("commands = %q (fetch %v, push %q, remote %q), want %q", r.Commands, r.Fetch, r.Push, r.Remote, cmd)
	}
	if len(r.Steps) != 1 || r.Steps[0].Command != cmd || r.Steps[0].Onto != "feat/x" || r.Steps[0].UnderOID != x || r.Steps[0].Position != 2 || r.Steps[0].GitHubOID != "" {
		t.Errorf("steps = %+v", r.Steps)
	}
	// Seen from the lower layer, and from a change that is in no stack to stack again:
	// nothing, and no command.
	if lo := f.restack(t, f.c.ID); lo.Reason != "" || len(lo.Commands) != 0 || len(lo.Steps) != 0 || lo.Lower != nil {
		t.Errorf("from the lower layer: %+v", lo)
	}
}

// More commits than the screen lists: the newest are kept, the rest counted.
func TestRestackManyCommits(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	f.refreshOf(t, f.y.ID)
	var last string
	for i := 0; i < readmodel.MaxRestackCommits+3; i++ {
		last = f.git.commit("feat/x", "more")
	}
	f.refreshOf(t, f.c.ID)
	r := f.restack(t, f.y.ID)
	if len(r.Commits) != readmodel.MaxRestackCommits || r.MoreCommits != 3 || r.Commits[len(r.Commits)-1].OID != last {
		t.Errorf("%d commits (+%d), the last %+v, want it %s", len(r.Commits), r.MoreCommits, r.Commits[len(r.Commits)-1], last)
	}
}

// The layers with a pull request open on GitHub are pushed with a lease on GitHub's head
// as last synced, one command for all; a closed one's is not pushed. The layer over the
// one that changed goes on the branch rebased the step before.
func TestRestackPushExpectsGitHubsHead(t *testing.T) {
	t.Parallel()
	f := newMarksFix(t)
	x := f.git.oid("feat/x")
	f.refreshOf(t, f.y.ID)
	f.refreshOf(t, f.z.ID)
	f.git.commit("feat/x", "x 2")
	f.refreshOf(t, f.c.ID)
	ghY := f.yOID
	f.pullOf(t, f.y.ID, 12, review.PROpen, ghY)
	for _, id := range []review.ChangeID{f.y.ID, f.z.ID} {
		r := f.restack(t, id)
		want := []string{
			"git rebase --onto 'feat/x' '" + x + "' 'feat/y'",
			"git rebase --onto 'feat/y' '" + f.yOID + "' 'feat/z'",
		}
		// (The push is told apart: who runs the commands in turn does not push.)
		push := "git push '--force-with-lease=refs/heads/feat/y:" + ghY + "' 'origin' 'refs/heads/feat/y:refs/heads/feat/y'"
		if !reflect.DeepEqual(r.Commands, want) || r.Push != push || len(r.Steps) != 2 || r.Steps[0].GitHubOID != ghY || r.Steps[1].GitHubOID != "" {
			t.Errorf("seen from %s:\n got %q\nwant %q\nsteps %+v", id, r.Commands, want, r.Steps)
		}
	}
	ghZ := f.git.oid("feat/z")
	f.pullOf(t, f.z.ID, 13, review.PROpen, ghZ)
	r := f.restack(t, f.y.ID)
	if want := "git push '--force-with-lease=refs/heads/feat/y:" + ghY + "' '--force-with-lease=refs/heads/feat/z:" + ghZ + "' 'origin' 'refs/heads/feat/y:refs/heads/feat/y' 'refs/heads/feat/z:refs/heads/feat/z'"; r.Push != want || len(r.GitHubAhead) != 0 {
		t.Errorf("push = %q (ahead %v), want %q", r.Push, r.GitHubAhead, want)
	}
	// A head on GitHub that is no object id is not pushed, and is in no command.
	f.pullOf(t, f.z.ID, 13, review.PROpen, "$(reboot)")
	if r := f.restack(t, f.y.ID); r.Push != "git push '--force-with-lease=refs/heads/feat/y:"+ghY+"' 'origin' 'refs/heads/feat/y:refs/heads/feat/y'" || len(r.Commands) != 2 ||
		strings.Contains(strings.Join(r.Commands, "\n"), "reboot") {
		t.Errorf("a bad head: push %q, commands %q", r.Push, r.Commands)
	}
	// A layer whose pull request is closed is not stacked again, nor the layer over it.
	f.pullOf(t, f.y.ID, 12, review.PRClosed, ghY)
	if r := f.restack(t, f.y.ID); r.Push != "" || len(r.Commands) != 0 {
		t.Errorf("closed: push %q, commands %q", r.Push, r.Commands)
	}
}

// The lower layer's branch here is not at the head the store has (it was fetched, not
// pulled): the layer goes on the remote's branch, after a fetch.
func TestRestackOnTheRemotesBranch(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	x, x2 := f.lowerAdded(t)
	f.git.setBranch("feat/x", x) // (the store still has x2)
	r := f.restack(t, f.y.ID)
	want := []string{"git fetch 'origin'", "git rebase --onto 'origin/feat/x' '" + x + "' 'feat/y'"}
	if !reflect.DeepEqual(r.Commands, want) || !r.Fetch || r.Steps[0].Onto != "origin/feat/x" || r.Lower.To != x2 {
		t.Errorf("got %q (fetch %v, steps %+v), want %q", r.Commands, r.Fetch, r.Steps, want)
	}
}

// The lower head was never recorded: the rebase has no object id to start from (git puts
// again every commit since the merge-base), and the lower layer's head before is not told.
func TestRestackUnknownLower(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	f.forget(t, f.y.ID)
	x2 := f.git.commit("feat/x", "x 2")
	f.refreshOf(t, f.c.ID)
	r := f.restack(t, f.y.ID)
	if r.Reason != review.StaleUnknownLower || r.Lower == nil || r.Lower.From != "" || r.Lower.To != x2 || len(r.Commits) != 0 || len(r.Conflicts) != 0 {
		t.Fatalf("%+v (lower %+v)", r, r.Lower)
	}
	if want := []string{"git rebase 'feat/x' 'feat/y'"}; !reflect.DeepEqual(r.Commands, want) || r.Steps[0].UnderOID != "" {
		t.Errorf("got %q, want %q", r.Commands, want)
	}
}

// The lower layer was rewritten: the commits that came in are not listed (they are not
// "added"), and the rebase starts from the head it sat on.
func TestRestackLowerRewritten(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	x := f.git.oid("feat/x")
	f.refreshOf(t, f.y.ID)
	f.git.setBranch("feat/x", f.git.base)
	x2 := f.git.commit("feat/x", "change 42, again")
	f.refreshOf(t, f.c.ID)
	r := f.restack(t, f.y.ID)
	if r.Reason != review.StaleLowerRewritten || len(r.Commits) != 0 || r.Lower == nil || r.Lower.From != x || r.Lower.To != x2 {
		t.Fatalf("%+v (lower %+v)", r, r.Lower)
	}
	if want := []string{"git rebase --onto 'feat/x' '" + x + "' 'feat/y'"}; !reflect.DeepEqual(r.Commands, want) {
		t.Errorf("got %q, want %q", r.Commands, want)
	}
}

// The lower layer went into the trunk squashed: no lower layer is left, and the bottom
// layer goes on the remote's trunk from the lower head it still carries.
func TestRestackLowerLanded(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	x := f.git.oid("feat/x")
	f.refreshOf(t, f.y.ID)
	if err := f.review.Close(context.Background(), pubUser, string(f.c.ID)); err != nil {
		t.Fatal(err)
	}
	f.onTrunk(t, f.y.ID)
	f.git.mainMoves("squash of feat/x")
	f.git.commit("feat/y", "y 2")
	f.refreshOf(t, f.y.ID)
	r := f.restack(t, f.y.ID)
	if r.Reason != review.StaleLowerLanded || r.Lower != nil || len(r.Commits) != 0 {
		t.Fatalf("%+v (lower %+v)", r, r.Lower)
	}
	if want := []string{"git fetch 'origin'", "git rebase --onto 'origin/main' '" + x + "' 'feat/y'"}; !reflect.DeepEqual(r.Commands, want) {
		t.Errorf("got %q, want %q", r.Commands, want)
	}
	// The closed change has nothing to stack again.
	if c := f.restack(t, f.c.ID); c.Reason != "" || c.Stack != nil || len(c.Commands) != 0 {
		t.Errorf("the closed change: %+v", c)
	}
}

// GitHub's head of a layer is not in the branch's history here (someone pushed to the
// pull request, it was synced, and the branch here was not moved): stacking again and
// pushing with the lease on that head would lose the commits, so no command is made, for
// any layer, and the layers are told. A head behind the branch here (commits not pushed
// yet) loses nothing and is stacked again.
func TestRestackGitHubAheadHasNoCommand(t *testing.T) {
	t.Parallel()
	f := newMarksFix(t)
	f.refreshOf(t, f.y.ID)
	f.refreshOf(t, f.z.ID)
	f.git.commit("feat/x", "x 2")
	f.refreshOf(t, f.c.ID)
	// Behind: the branch here has one more commit than GitHub.
	f.pullOf(t, f.z.ID, 13, review.PROpen, f.git.oid("feat/z"))
	f.git.commit("feat/z", "z 2")
	if r := f.restack(t, f.y.ID); len(r.GitHubAhead) != 0 || r.Push == "" {
		t.Fatalf("behind: ahead %v, push %q", r.GitHubAhead, r.Push)
	}
	// A commit GitHub has and this repository does not.
	f.pullOf(t, f.y.ID, 12, review.PROpen, strings.Repeat("7", 40))
	for _, id := range []review.ChangeID{f.y.ID, f.z.ID} {
		r := f.restack(t, id)
		if !reflect.DeepEqual(r.GitHubAhead, []int{2}) || len(r.Commands) != 0 || r.Push != "" || len(r.Steps) != 2 || r.Steps[0].Command != "" || r.Steps[1].Command != "" {
			t.Errorf("not here, seen from %s: ahead %v, commands %q, push %q, steps %+v", id, r.GitHubAhead, r.Commands, r.Push, r.Steps)
		}
	}
	// A commit that is here (fetched) and not in the branch: the same.
	f.git.setBranch("theirs", f.yOID)
	theirs := f.git.commit("theirs", "a suggestion applied on GitHub")
	f.pullOf(t, f.y.ID, 12, review.PROpen, theirs)
	if r := f.restack(t, f.y.ID); !reflect.DeepEqual(r.GitHubAhead, []int{2}) || len(r.Commands) != 0 || r.Push != "" {
		t.Errorf("fetched: ahead %v, commands %q, push %q", r.GitHubAhead, r.Commands, r.Push)
	}
}

// A branch's name is not trusted: one git and the store keep (; $() ' & and a backquote
// are a branch's characters) is one word of the shell in the command, and one that does
// not pass the check (a space) leaves no command at all, not half of them.
func TestRestackQuotesBranchNames(t *testing.T) {
	t.Parallel()
	const odd = "y;$(touch${IFS}pwned)'&`id`|z"
	f := &stackFix{refFix: newRefStart(t)}
	f.git.setBranch(odd, f.git.oid("feat/x"))
	f.git.commit(odd, "y 1")
	f.y = f.start(t, odd, "feat/x")
	x, _ := f.lowerAdded(t)
	gh := f.git.oid(odd)
	f.pullOf(t, f.y.ID, 12, review.PROpen, gh)
	r := f.restack(t, f.y.ID)
	cmds := append(r.Commands, r.Push)
	if len(cmds) != 2 {
		t.Fatalf("commands = %q", cmds)
	}
	for i, want := range [][]string{
		{"git", "rebase", "--onto", "feat/x", x, odd},
		{"git", "push", "--force-with-lease=refs/heads/" + odd + ":" + gh, "origin", "refs/heads/" + odd + ":refs/heads/" + odd},
	} {
		if got, ok := shWords(cmds[i]); !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("command %d: %q\n is read as %q (all quoted: %v)\nwant %q", i, cmds[i], got, ok, want)
		}
	}
	// A name with a space, as a store someone else wrote may have: no command.
	for _, bad := range []string{"feat/y z", "-rf", "feat/y\nrm", "feat/..y", "feat/y\x1b[2J"} {
		f.rawExec(t, `UPDATE changes SET head_branch = ? WHERE id = ?`, bad, string(f.y.ID))
		r, err := f.query.Restack(context.Background(), pubAgent, string(f.y.ID))
		if err != nil {
			continue // (the change is not read at all)
		}
		// (Such a name joins no stack: nothing is told to stack again at all.)
		if len(r.Commands) != 0 || r.Push != "" || len(r.Steps) != 0 {
			t.Errorf("head %q: reason %q, commands %q, push %q, steps %+v", bad, r.Reason, r.Commands, r.Push, r.Steps)
		}
		if strings.ContainsAny(string(r.Head), "\n\x1b") {
			t.Errorf("head %q is shown with its control characters: %q", bad, r.Head)
		}
	}
	// The remote's name the store has is not trusted either: no push with it, and no
	// rebase on its branch.
	f.rawExec(t, `UPDATE changes SET head_branch = ? WHERE id = ?`, odd, string(f.y.ID))
	f.git.setBranch("feat/x", x) // (the lower layer is not here at its head: the remote's branch is the one to go on)
	f.rawExec(t, `UPDATE repo_meta SET remote = ?`, "origin; touch pwned")
	if r := f.restack(t, f.y.ID); len(r.Commands) != 0 || r.Push != "" || r.Remote != "" {
		t.Errorf("a remote's name with a command in it: remote %q, commands %q", r.Remote, r.Commands)
	}
}

// A branch git itself refuses leaves no command, for any layer.
func TestRestackBranchGitRefuses(t *testing.T) {
	t.Parallel()
	f := newMarksFix(t)
	f.refreshOf(t, f.y.ID)
	f.refreshOf(t, f.z.ID)
	f.git.commit("feat/x", "x 2")
	f.refreshOf(t, f.c.ID)
	f.git.mu.Lock()
	f.git.branchErr = map[string]error{"feat/z": context.Canceled}
	f.git.mu.Unlock()
	r := f.restack(t, f.y.ID)
	if len(r.Commands) != 0 || len(r.Steps) != 2 || r.Steps[0].Command != "" || r.Steps[1].Command != "" || r.Reason != review.StaleLowerAdded {
		t.Errorf("commands %q, steps %+v", r.Commands, r.Steps)
	}
}

// Another person's layer is not stacked again: over one's own that changed, it ends the
// layers there; seen from it, nothing is told.
func TestRestackLeavesOthersLayers(t *testing.T) {
	t.Parallel()
	f := newMarksFix(t)
	f.refreshOf(t, f.y.ID)
	f.refreshOf(t, f.z.ID)
	f.git.commit("feat/x", "x 2")
	f.refreshOf(t, f.c.ID)
	f.rawExec(t, `UPDATE changes SET role = 'theirs' WHERE id = ?`, string(f.z.ID))
	r := f.restack(t, f.y.ID)
	if len(r.Steps) != 1 || r.Steps[0].Head != "feat/y" || len(r.Commands) != 1 || strings.Contains(strings.Join(r.Commands, "\n"), "feat/z") {
		t.Errorf("over one's own: steps %+v, commands %q", r.Steps, r.Commands)
	}
	if z := f.restack(t, f.z.ID); z.Reason != "" || len(z.Steps) != 0 || len(z.Commands) != 0 {
		t.Errorf("seen from their layer: %+v", z)
	}
}

// Reading it writes nothing and moves nothing: the store's version, the changes and every
// branch are as they were, and git was only read (no method of the port that writes ran:
// the fake's branches and tracking refs are compared).
func TestRestackOnlyReads(t *testing.T) {
	t.Parallel()
	f := newMarksFix(t)
	f.refreshOf(t, f.y.ID)
	f.refreshOf(t, f.z.ID)
	f.git.commit("feat/x", "x 2")
	f.refreshOf(t, f.c.ID)
	f.pullOf(t, f.y.ID, 12, review.PROpen, f.yOID)
	branches := func() map[string]string {
		f.git.mu.Lock()
		defer f.git.mu.Unlock()
		out := map[string]string{}
		for k, v := range f.git.branches {
			out[k] = v
		}
		return out
	}
	version := func() int64 {
		v, err := f.st.DataVersion(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	before, v0, y0 := branches(), version(), f.change(t, f.y.ID)
	for _, id := range []review.ChangeID{f.c.ID, f.y.ID, f.z.ID} {
		if r := f.restack(t, id); id != f.c.ID && (len(r.Commands) != 2 || r.Push == "") {
			t.Errorf("%s: commands %q", id, r.Commands)
		}
	}
	if after := branches(); !reflect.DeepEqual(before, after) {
		t.Errorf("a branch moved:\n before %v\n after  %v", before, after)
	}
	if v := version(); v != v0 {
		t.Errorf("the store was written: version %d, was %d", v, v0)
	}
	if y := f.change(t, f.y.ID); !reflect.DeepEqual(y, y0) {
		t.Errorf("the change was written:\n%+v\n%+v", y, y0)
	}
}
