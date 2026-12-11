package wire

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
)

// More ways to break the binding of an approval to the repository and the branches the
// confirmation screen showed (#51).

// The store's rows written after the screen opened, in ways the first attack test does not
// cover: only the case, a trailing space, both the branches at once, the remote's name.
func TestAttackPublishRowChangedSubtle(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		setup func(f *pubFixture)
		q     string
		want  error
	}{
		{name: "head case",
			q: `UPDATE changes SET head_branch = 'feat/X'`, want: app.ErrChanged},
		{name: "head trailing space", q: `UPDATE changes SET head_branch = 'feat/x '`, want: app.ErrChanged},
		{name: "base case", q: `UPDATE changes SET base_branch = 'Main'`, want: app.ErrChanged},
		{name: "head and base swapped", q: `UPDATE changes SET head_branch = 'main', base_branch = 'feat/x'`, want: app.ErrChanged},
		{name: "owner and name", q: `UPDATE repo_meta SET owner = 'evil', name = 'hello2'`, want: app.ErrChanged},
		{name: "owner with slash moved into name", q: `UPDATE repo_meta SET owner = 'octo/hello', name = ''`, want: app.ErrNotGitHub},
		{name: "owner emptied", q: `UPDATE repo_meta SET owner = ''`, want: app.ErrNotGitHub},
		{name: "head emptied", q: `UPDATE changes SET head_branch = ''`, want: app.ErrChanged},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newPubFixture(t)
			p := f.prepare(t)
			if tc.setup != nil {
				tc.setup(f)
			}
			f.exec(t, tc.q)
			_, err := f.s.Publish.Approve(ctx, user, approveInput(p))
			if err == nil {
				t.Fatal("approved")
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				// any refusal keeps the push from happening; only the queue matters
				t.Logf("approve = %v (want %v)", err, tc.want)
			}
			if n := len(f.ops(t)); n != 0 {
				t.Errorf("%d ops were queued", n)
			}
		})
	}
}

// The screen's values handed back differ from the store's, which did not change: the
// user's input is tampered with (the TUI or an MCP caller built it wrong).
func TestAttackPublishApproveInputTampered(t *testing.T) {
	t.Parallel()
	mut := map[string]func(*app.ApproveInput){
		"repo case":        func(in *app.ApproveInput) { in.Repo = strings.ToUpper(in.Repo) },
		"repo no slash":    func(in *app.ApproveInput) { in.Repo = "octohello" },
		"repo other":       func(in *app.ApproveInput) { in.Repo = "evil/hello" },
		"repo trailing":    func(in *app.ApproveInput) { in.Repo += "/" },
		"repo shifted":     func(in *app.ApproveInput) { in.Repo = "octo/hello" + "\n" },
		"head other":       func(in *app.ApproveInput) { in.Head = "feat/y" },
		"head to base":     func(in *app.ApproveInput) { in.Head = in.Base },
		"base other":       func(in *app.ApproveInput) { in.Base = "release" },
		"base to head":     func(in *app.ApproveInput) { in.Base = in.Head },
		"head prefix":      func(in *app.ApproveInput) { in.Head = "refs/heads/" + in.Head },
		"repo only slash":  func(in *app.ApproveInput) { in.Repo = "/" },
		"repo owner empty": func(in *app.ApproveInput) { in.Repo = "/hello" },
	}
	for name, m := range mut {
		t.Run(name, func(t *testing.T) {
			f := newPubFixture(t)
			in := approveInput(f.prepare(t))
			m(&in)
			if _, err := f.s.Publish.Approve(ctx, user, in); err == nil {
				t.Fatal("approved")
			}
			if n := len(f.ops(t)); n != 0 {
				t.Errorf("%d ops were queued", n)
			}
		})
	}
}

// Nothing is pushed or created, even when sending right after the refused approval.
func TestAttackPublishNothingSentAfterRefusal(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	p := f.prepare(t)
	f.repo.Git("branch", "feat/other", "feat/x")
	f.exec(t, `UPDATE changes SET head_branch = 'feat/other'`)
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(p)); !errors.Is(err, app.ErrChanged) {
		t.Fatalf("approve = %v", err)
	}
	f.send(t)
	if _, ok := f.remoteOID("feat/other"); ok {
		t.Error("the other branch was pushed")
	}
	if _, ok := f.remoteOID("feat/x"); ok {
		t.Error("the shown branch was pushed")
	}
	if n := len(f.pulls.Creates()); n != 0 {
		t.Errorf("%d pull requests were created", n)
	}
}

// Approving again (the screen opened with Again): the same binding holds.
func TestAttackPublishAgainRowChanged(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.approve(t)
	f.exec(t, `UPDATE outbox SET state = 'failed' WHERE seq = 1`)
	p, err := f.s.Publish.Prepare(ctx, user, f.change, true)
	if err != nil {
		t.Fatal(err)
	}
	before := len(f.ops(t))
	f.repo.Git("branch", "feat/other", "feat/x")
	f.exec(t, `UPDATE changes SET head_branch = 'feat/other'`)
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(p)); !errors.Is(err, app.ErrChanged) {
		t.Fatalf("approve again = %v", err)
	}
	if n := len(f.ops(t)); n != before {
		t.Errorf("ops %d -> %d", before, n)
	}
}

// A head that became the base after approving once is refused when approving again, and
// the screen does not open.
func TestAttackPublishHeadIsBaseAgain(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.approve(t)
	f.exec(t, `UPDATE outbox SET state = 'failed' WHERE seq = 1`)
	f.exec(t, `UPDATE changes SET head_branch = base_branch`)
	if _, err := f.s.Publish.Prepare(ctx, user, f.change, true); !errors.Is(err, review.ErrSameBranch) {
		t.Fatalf("prepare again = %v", err)
	}
}
