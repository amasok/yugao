package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// The head of another person's pull request from a fork is shown as owner:branch, as
// GitHub shows it (#42 の 5); a pull request from the repository's own branch shows the
// branch. The head branch itself (signed in the link, compared with GitHub) is unchanged.
// A head_repo written outside yugao is shown only when it is of GitHub's form.

// heads is what the TUI's overview (Detail), the list (Changes) and the MCP server show
// of pr:2's head.
func (f *othersFix) heads(t *testing.T) []string {
	t.Helper()
	ctx := context.Background()
	d, err := f.query.Detail(ctx, pubAgent, "pr:2")
	if err != nil {
		t.Fatal(err)
	}
	out := []string{string(d.Head)}
	list, err := f.query.Changes(ctx, pubAgent)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.PRNumber == 2 {
			out = append(out, string(c.Head))
		}
	}
	md, err := f.mcpQuery().Detail(ctx, syncMCP, "pr:2")
	if err != nil {
		t.Fatal(err)
	}
	return append(out, string(md.Head))
}

func wantHeads(t *testing.T, got []string, want string) {
	t.Helper()
	if len(got) != 3 {
		t.Fatalf("heads = %q", got)
	}
	for _, h := range got {
		if h != want {
			t.Errorf("head = %q, want %q (all: %q)", h, want, got)
		}
	}
}

// setHeadRepo makes GitHub say the pull request's head is of repo.
func (f *othersFix) setHeadRepo(repo string) {
	f.hub.edit(2, func(p *hubPR) { p.headRepo = repo })
}

func TestTheirsFromAForkShowsOwnerColonBranch(t *testing.T) {
	t.Parallel()
	f := newOthersFix(t) // headRepository octocat/hello
	c := f.startC(t)
	if c.HeadBranch != "fix" || c.HeadRepo != "octocat/hello" {
		t.Fatalf("change head %q repo %q", c.HeadBranch, c.HeadRepo)
	}
	wantHeads(t, f.heads(t), "octocat:fix")
	// A sync keeps the branch the link signs: still syncable, still shown the same.
	f.syncTheirs(t, string(c.ID))
	wantHeads(t, f.heads(t), "octocat:fix")
}

func TestTheirsFromTheSameRepositoryShowsTheBranch(t *testing.T) {
	t.Parallel()
	for _, repo := range []string{"octo/hello", "OCTO/Hello"} {
		t.Run(repo, func(t *testing.T) {
			t.Parallel()
			f := newOthersFix(t)
			f.setHeadRepo(repo)
			if c := f.startC(t); c.HeadRepo != "" {
				t.Errorf("head repo = %q", c.HeadRepo)
			}
			wantHeads(t, f.heads(t), "fix")
		})
	}
}

// A head repository not of GitHub's form (control characters, no owner, a fork gone) is
// not shown: the branch is.
func TestTheirsHeadRepoNotOfTheFormIsNotShown(t *testing.T) {
	t.Parallel()
	for _, repo := range []string{"ev\x1b[31mil/hello", "evil", "/hello", "a/b/c", "-x/hello", "x/..", ""} {
		t.Run(repo, func(t *testing.T) {
			t.Parallel()
			f := newOthersFix(t)
			f.setHeadRepo(repo)
			if c := f.startC(t); c.HeadRepo != "" {
				t.Errorf("head repo = %q", c.HeadRepo)
			}
			wantHeads(t, f.heads(t), "fix")
		})
	}
}

// A change taken in before the column (an empty head_repo) takes the fork at its next sync; a
// fork's name not of the form later leaves what was kept.
func TestTheirsSyncFillsTheHeadRepo(t *testing.T) {
	t.Parallel()
	f := newOthersFix(t)
	c := f.startC(t)
	if err := f.exec(t, `UPDATE changes SET head_repo = '' WHERE id = ?`, c.ID); err != nil {
		t.Fatal(err)
	}
	wantHeads(t, f.heads(t), "fix")
	f.syncTheirs(t, string(c.ID))
	wantHeads(t, f.heads(t), "octocat:fix")

	f.setHeadRepo("-") // not of the form
	f.syncTheirs(t, string(c.ID))
	wantHeads(t, f.heads(t), "octocat:fix")
}

// A head_repo written outside yugao on a pull request from the repository's own branch
// is put right by the next sync.
func TestTheirsSyncClearsAHeadRepoOfTheSameRepository(t *testing.T) {
	t.Parallel()
	f := newOthersFix(t)
	f.setHeadRepo("octo/hello")
	c := f.startC(t)
	if err := f.exec(t, `UPDATE changes SET head_repo = 'evil/hello' WHERE id = ?`, c.ID); err != nil {
		t.Fatal(err)
	}
	wantHeads(t, f.heads(t), "evil:fix")
	f.syncTheirs(t, string(c.ID))
	wantHeads(t, f.heads(t), "fix")
}

// The store's driver strips control, bidi and zero-width characters on read, so a head_repo
// that is "owner/name" once stripped shows the clean owner only.
func TestAttackTamperedHeadRepoStrippedShowsCleanOwner(t *testing.T) {
	t.Parallel()
	for _, repo := range []string{"evil/hel\x07lo", "‮evil/hello", "evil​/hello"} {
		t.Run(repo, func(t *testing.T) {
			t.Parallel()
			f := newOthersFix(t)
			c := f.startC(t)
			if err := f.exec(t, `UPDATE changes SET head_repo = ? WHERE id = ?`, repo, c.ID); err != nil {
				t.Fatal(err)
			}
			for _, h := range f.heads(t) {
				if strings.ContainsAny(h, "\x1b\x07‮​[") || !strings.HasSuffix(h, ":fix") {
					t.Errorf("%q shows %q", repo, h)
				}
			}
		})
	}
}

// A head_repo written outside yugao that is not "owner/name" never reaches the screens or
// the JSON.
func TestAttackTamperedHeadRepoIsNotShown(t *testing.T) {
	t.Parallel()
	for _, repo := range []string{
		"a/b/c", "evil", "/hello", "evil/", "evil/hel lo",
		"evil/hello\n", "eé/hello",
		strings.Repeat("a", 100) + "/hello", "evil/" + strings.Repeat("n", 101), "evil/..", "evil:x/hello",
	} {
		t.Run(repo, func(t *testing.T) {
			t.Parallel()
			f := newOthersFix(t)
			c := f.startC(t)
			if err := f.exec(t, `UPDATE changes SET head_repo = ? WHERE id = ?`, repo, c.ID); err != nil {
				t.Skipf("the store refuses it: %v", err) // length > 200 etc.
			}
			wantHeads(t, f.heads(t), "fix")
			d, err := f.query.Detail(context.Background(), pubAgent, "pr:2")
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(d)
			if err != nil {
				t.Fatal(err)
			}
			if strings.ContainsAny(string(raw), "\x1b\x07‮​") || strings.Contains(string(raw), "evil") {
				t.Errorf("detail JSON shows the head repo: %s", raw)
			}
		})
	}
}

// The store refuses a head_repo over 200 characters, however it is written.
func TestAttackHeadRepoOver200IsRefused(t *testing.T) {
	t.Parallel()
	f := newOthersFix(t)
	c := f.startC(t)
	long := "evil/" + strings.Repeat("n", 196)
	if err := f.exec(t, `UPDATE changes SET head_repo = ? WHERE id = ?`, long, c.ID); err == nil {
		t.Error("201 characters were written")
	}
	if err := f.exec(t, `UPDATE changes SET head_repo = ? WHERE id = ?`, strings.Repeat("x", 200), c.ID); err != nil {
		t.Errorf("200 characters refused: %v", err)
	}
	wantHeads(t, f.heads(t), "fix")
}

// A change of mine (role mine) shows its branch, whatever head_repo was written to it:
// "owner:branch" is for another person's pull request.
func TestAttackMineWithHeadRepoShowsTheBranch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.published(t)
	if _, err := f.db(t).ExecContext(ctx, `UPDATE changes SET head_repo = 'evil/hello' WHERE id = ?`, f.change); err != nil {
		t.Fatal(err)
	}
	d, err := f.query.Detail(ctx, pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if d.Head != "feat/x" {
		t.Errorf("my change's head = %q, want feat/x", d.Head)
	}
	list, err := f.query.Changes(ctx, pubUser)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) == 0 {
		t.Fatal("no change listed")
	}
	for _, c := range list {
		if c.Head != "feat/x" {
			t.Errorf("listed head = %q, want feat/x", c.Head)
		}
	}
}

// The fork's owner renamed: the sync still verifies the signed link, and the label follows.
// The same fork in other letters is the same value written again, not an error.
func TestAttackSyncFollowsAForkRenameAndKeepsTheLink(t *testing.T) {
	t.Parallel()
	f := newOthersFix(t)
	c := f.startC(t)
	for _, repo := range []string{"newowner/hello", "NewOwner/Hello", "octocat/other-name"} {
		f.setHeadRepo(repo)
		f.syncTheirs(t, string(c.ID))
		owner, _, _ := strings.Cut(repo, "/")
		wantHeads(t, f.heads(t), owner+":fix")
	}
	// The fork's name becomes garbage: what was kept stays, and the sync still passes.
	for _, repo := range []string{"a/b/c", "x/y/z", "-"} {
		f.setHeadRepo(repo)
		f.syncTheirs(t, string(c.ID))
		wantHeads(t, f.heads(t), "octocat:fix")
	}
}

// The head repository's owner in other letters than the base's is the same repository: the
// sync clears what was kept, and the branch alone is shown.
func TestAttackSameRepositoryInOtherLettersAtSync(t *testing.T) {
	t.Parallel()
	f := newOthersFix(t)
	c := f.startC(t)
	f.setHeadRepo("OCTO/HELLO")
	f.syncTheirs(t, string(c.ID))
	wantHeads(t, f.heads(t), "fix")
}
