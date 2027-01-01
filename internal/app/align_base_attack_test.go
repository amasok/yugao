package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on align_base (#367): the store or GitHub changed while the approval runs, a
// screen whose shown values are not those approved, another person's pull request, and the
// commands of the local branch.

// hookReads is alignReads whose reading of one's own pull request can be changed, and after
// which something else writes (during): between the approval's first look at the store and
// its transaction.
type hookReads struct {
	alignReads
	edit   func(*review.LinkRead)
	during func()
}

func (r hookReads) ReadLinkPR(ctx context.Context, owner, name string, number int) (review.LinkRead, review.GitHubRate, error) {
	read, rate, err := r.alignReads.ReadLinkPR(ctx, owner, name, number)
	if r.edit != nil {
		r.edit(&read)
	}
	if r.during != nil {
		r.during()
	}
	return read, rate, err
}

func (f *alignFix) hooked(t *testing.T, edit func(*review.LinkRead), during func()) *alignFix {
	t.Helper()
	f.reopen(t)
	links := fakeLinks{}
	reads := hookReads{alignReads: alignReads{hubReader{h: f.hub}}, edit: edit, during: during}
	f.sync = NewSync(testStore{f.st}, f.hgit, f.clock, reads, links).WithSigner(links).WithTheirs(f.hgit, reads, links, f.lock).
		WithRegisteredRepo(f.reg)
	f.publish.WithResponding(f.sync)
	return f
}

func (f *alignFix) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := f.db(t).Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// The store written while GitHub is read: nothing is aligned, signed or revoked. (A sender
// claiming an operation at that moment is the case the transaction's own look is for.)
func TestAttackAlignStoreWrittenWhileGitHubIsRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		name, q string
		want    error
	}{
		{"an operation claimed by a sender", `UPDATE outbox SET state = 'sending' WHERE seq = (SELECT min(seq) FROM outbox WHERE state = 'pending')`, ErrUnfinished},
		{"an operation held", `UPDATE outbox SET state = 'held' WHERE state = 'pending'`, ErrUnfinished},
		{"the base rewritten", `UPDATE changes SET base_branch = 'dev'`, ErrChanged},
		{"the link's signature broken", `UPDATE changes SET pr_link_sig = 'bad'`, ErrAlignUnverified},
		{"the pull request rewritten", `UPDATE changes SET pr_number = 2, pr_node_id = 'PR_2'`, ErrChanged},
		{"the repository rewritten", `UPDATE repo_meta SET name = 'other'`, ErrChanged},
	} {
		f := alignable(t)
		f.approveRespondOnMain(t)
		approval := f.query1(t, `SELECT approval_id FROM outbox WHERE state = 'pending' LIMIT 1`)
		pv := f.prepare(t)
		var was string
		f.hooked(t, nil, func() {
			f.exec(t, tc.q)
			was = f.stored(t)
		})
		if _, err := f.publish.ApproveAlignBase(ctx, pubUser, pv); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
		if got := f.stored(t); got != was {
			t.Errorf("%s: wrote %q, was %q", tc.name, got, was)
		}
		if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE state = 'discarded'`); n != 0 {
			t.Errorf("%s: %d operations thrown away", tc.name, n)
		}
		if ok, err := f.signer.Revoked(approval); err != nil || ok {
			t.Errorf("%s: the waiting approval revoked: %v, %v", tc.name, ok, err)
		}
	}
}

// An operation still waiting but tried before (it may be on GitHub) is not thrown away.
func TestAttackAlignTriedPendingOperation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, set := range []string{`attempts = 1`, `verify = 1`, `first_sent_at = '2026-01-01T00:00:00Z'`} {
		f := alignable(t)
		f.approveRespondOnMain(t)
		pv := f.prepare(t)
		f.exec(t, `UPDATE outbox SET `+set+` WHERE seq = (SELECT max(seq) FROM outbox WHERE state = 'pending')`)
		was := f.stored(t)
		if _, err := f.wired(t).publish.PrepareAlignBase(ctx, pubUser, f.id); !errors.Is(err, ErrAlignUnfinished) {
			t.Errorf("%s: the screen: %v", set, err)
		}
		if _, err := f.wired(t).publish.ApproveAlignBase(ctx, pubUser, pv); !errors.Is(err, ErrAlignUnfinished) {
			t.Errorf("%s: approved: %v", set, err)
		}
		if got := f.stored(t); got != was {
			t.Errorf("%s: wrote %q, was %q", set, got, was)
		}
		if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE state = 'discarded'`); n != 0 {
			t.Errorf("%s: %d operations thrown away", set, n)
		}
	}
}

// What aligning threw away is revoked too: a store written to say it waits again does not
// get it sent.
func TestAttackAlignDroppedStaysRevoked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := alignable(t)
	f.approveRespondOnMain(t)
	approval := f.query1(t, `SELECT approval_id FROM outbox WHERE state = 'pending' LIMIT 1`)
	pv := f.prepare(t)
	if _, err := f.publish.ApproveAlignBase(ctx, pubUser, pv); err != nil {
		t.Fatalf("approve align: %v", err)
	}
	if ok, err := f.signer.Revoked(approval); err != nil || !ok {
		t.Fatalf("approval %s not revoked: %v", approval, err)
	}
	f.exec(t, `UPDATE outbox SET state = 'pending', result = NULL WHERE approval_id = ?`, approval)
	f.send(t)
	if len(f.hub.writesOf()) != 0 {
		t.Errorf("GitHub got %s", f.hub.opsOf())
	}
}

// The values the screen shows are those approved: a preview showing others under the same
// fingerprint approves nothing.
func TestAttackAlignShownValuesAreCompared(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := alignable(t)
	pv := f.prepare(t)
	was := f.stored(t)
	for name, edit := range map[string]func(*readmodel.AlignBasePreview){
		"to":          func(p *readmodel.AlignBasePreview) { p.To = "dev" },
		"from":        func(p *readmodel.AlignBasePreview) { p.From = "dev" },
		"local head":  func(p *readmodel.AlignBasePreview) { p.LocalOID = strings.Repeat("a", 40) },
		"GitHub head": func(p *readmodel.AlignBasePreview) { p.GitHubOID = strings.Repeat("a", 40) },
	} {
		p := pv
		edit(&p)
		if _, err := f.wired(t).publish.ApproveAlignBase(ctx, pubUser, p); !errors.Is(err, ErrChanged) {
			t.Errorf("%s: %v, want ErrChanged", name, err)
		}
		if got := f.stored(t); got != was {
			t.Fatalf("%s: wrote %q, was %q", name, got, was)
		}
	}
}

// GitHub gives another number, or a head in a fork, under the linked node id: not aligned.
func TestAttackAlignOtherPullRequestShapes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := alignable(t)
	pv := f.prepare(t)
	was := f.stored(t)
	for name, edit := range map[string]func(*review.LinkRead){
		"another number": func(r *review.LinkRead) { r.Number = 9 },
		"a fork's head":  func(r *review.LinkRead) { r.CrossRepository = true },
	} {
		f.hooked(t, edit, nil)
		if _, err := f.publish.PrepareAlignBase(ctx, pubUser, f.id); !errors.Is(err, ErrAlignOtherPR) {
			t.Errorf("%s: the screen: %v", name, err)
		}
		if _, err := f.publish.ApproveAlignBase(ctx, pubUser, pv); !errors.Is(err, ErrAlignOtherPR) {
			t.Errorf("%s: approved: %v", name, err)
		}
		if got := f.stored(t); got != was {
			t.Errorf("%s: wrote %q, was %q", name, got, was)
		}
	}
	f.hooked(t, func(r *review.LinkRead) { r.ViewerID = "U_other" }, nil)
	if _, err := f.publish.ApproveAlignBase(ctx, pubUser, pv); !errors.Is(err, ErrChanged) {
		t.Errorf("another viewer: %v", err)
	}
	if got := f.stored(t); got != was {
		t.Errorf("wrote %q, was %q", got, was)
	}
}

// numberedTheirs reads another person's pull request under another number.
type numberedTheirs struct{ hubReader }

func (r numberedTheirs) ReadTheirs(ctx context.Context, owner, name string, number int) (review.PRRead, review.GitHubRate, error) {
	read, rate, err := r.hubReader.ReadTheirs(ctx, owner, name, number)
	read.Snapshot.Number = number + 7
	return read, rate, err
}

// commitOnMergeBase commits to the change's branch as git is first asked for a merge-base:
// after the head was read for the screen, before what would be written is computed.
type commitOnMergeBase struct {
	Git
	commit func()
}

func (g *commitOnMergeBase) MergeBase(ctx context.Context, remote, base, head string) (string, error) {
	if commit := g.commit; commit != nil {
		g.commit = nil
		commit()
	}
	return g.Git.MergeBase(ctx, remote, base, head)
}

// A commit made while the approval reads git: the head written would not be the one the
// user saw, so nothing is.
func TestAttackAlignCommittedWhileRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := alignable(t)
	pv := f.prepare(t)
	was := f.stored(t)
	f.wired(t)
	f.sync.git = &commitOnMergeBase{Git: f.sync.git, commit: func() { f.git.commit("feat/x", "meanwhile") }}
	if _, err := f.publish.ApproveAlignBase(ctx, pubUser, pv); !errors.Is(err, ErrChanged) {
		t.Errorf("approve: %v, want ErrChanged", err)
	}
	if got := f.stored(t); got != was {
		t.Errorf("wrote %q, was %q", got, was)
	}
}

// failingMergeBase is git failing as it is asked for a merge-base.
type failingMergeBase struct {
	Git
	err error
}

func (g failingMergeBase) MergeBase(context.Context, string, string, string) (string, error) {
	return "", g.err
}

// A git that failed is not a base that is not here, which a fetch would mend.
func TestAlignFailedGitIsNotAMissingBase(t *testing.T) {
	t.Parallel()
	f := alignable(t)
	f.wired(t)
	failed := errors.New("git merge-base: failed")
	f.sync.git = failingMergeBase{f.sync.git, failed}
	if _, err := f.publish.PrepareAlignBase(context.Background(), pubUser, f.id); !errors.Is(err, failed) || errors.Is(err, ErrAlignNoBase) {
		t.Errorf("prepare = %v, want git's failure", err)
	}
	f.sync.git = failingMergeBase{f.sync.git, &review.NoMergeBaseError{Why: failed}}
	if _, err := f.publish.PrepareAlignBase(context.Background(), pubUser, f.id); !errors.Is(err, ErrAlignNoBase) {
		t.Errorf("prepare = %v, want ErrAlignNoBase", err)
	}
}

// mergeBasesOf answers MergeBaseOf with each of errs in turn, then as git.
type mergeBasesOf struct {
	*hubGit
	errs  []error
	asked int
}

func (g *mergeBasesOf) MergeBaseOf(ctx context.Context, a, b string) (string, error) {
	g.asked++
	if len(g.errs) > 0 {
		err := g.errs[0]
		g.errs = g.errs[1:]
		return "", err
	}
	return g.hubGit.MergeBaseOf(ctx, a, b)
}

// Another person's pull request: whatever git says first, the base is fetched and git asked
// again; only then is it told apart whether there is no merge-base or git failed, with the
// send lock let go of. The screen, which fetches nothing, opens all the same.
func TestAlignTheirsFailedGitIsNotAMissingBase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t)
	f := &alignFix{sendFix: w.sendFix, reg: &regBox{}, id: w.start(t)}
	f.reg.set("octo/hello")
	f.git.setBranch("release", f.git.oid("main"))
	f.hub.edit(2, func(p *hubPR) { p.base, p.baseOID = "release", f.git.oid("main") })
	pv := f.prepare(t)
	failed := errors.New("git merge-base: failed")
	none := &review.NoMergeBaseError{Why: errors.New("no common ancestor")}
	g := &mergeBasesOf{hubGit: f.hgit}
	f.sync.theirs.git = g

	g.errs = []error{failed}
	if _, err := f.publish.PrepareAlignBase(ctx, pubUser, f.id); err != nil || g.asked != 1 {
		t.Errorf("the screen = %v, git asked %d times", err, g.asked)
	}
	was := f.stored(t)
	for _, tc := range []struct {
		errs  []error
		noOne bool
	}{{[]error{failed, failed}, false}, {[]error{none, failed}, false}, {[]error{failed, none}, true}} {
		g.errs = tc.errs
		_, err := f.publish.ApproveAlignBase(ctx, pubUser, pv)
		if errors.Is(err, ErrAlignNoBase) != tc.noOne || errors.Is(err, failed) == tc.noOne {
			t.Errorf("%v: approve = %v", tc.errs, err)
		}
		if got := f.stored(t); got != was {
			t.Errorf("%v: wrote %q, was %q", tc.errs, got, was)
		}
		unlock, err := f.lock.LockSend(ctx)
		if err != nil {
			t.Fatalf("%v: the send lock is still held: %v", tc.errs, err)
		}
		unlock()
	}
	// Not here yet, then fetched: aligned.
	g.errs = []error{failed}
	if _, err := f.publish.ApproveAlignBase(ctx, pubUser, pv); err != nil {
		t.Errorf("approve once fetched = %v", err)
	}
}

// Another person's pull request read under another number is not the one linked.
func TestAttackAlignTheirsAnotherNumber(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, f := theirsAlignable(t, mainAsRelease)
	pv := f.prepare(t)
	was := f.stored(t)
	f.wired(t)
	f.sync.theirs.reader = numberedTheirs{hubReader{h: f.hub}}
	if _, err := f.publish.ApproveAlignBase(ctx, pubUser, pv); !errors.Is(err, ErrAlignOtherPR) {
		t.Errorf("approve: %v, want ErrAlignOtherPR", err)
	}
	if got := f.stored(t); got != was {
		t.Errorf("wrote %q, was %q", got, was)
	}
}

// theirsAlignable is another person's pull request #2 whose base GitHub changed to release,
// at baseOID there.
func theirsAlignable(t *testing.T, baseOID func(w *theirsFix) string) (*theirsFix, *alignFix) {
	t.Helper()
	w := newTheirsFix(t)
	id := w.start(t)
	f := &alignFix{sendFix: w.sendFix, reg: &regBox{}, id: id}
	f.reg.set("octo/hello")
	oid := baseOID(w)
	w.hub.edit(2, func(p *hubPR) { p.base, p.baseOID = "release", oid })
	f.reopen(t)
	if res, err := f.sync.SyncPR(context.Background(), pubUser, id, SyncOptions{Force: true}); err != nil || res.BaseMoved == nil {
		t.Fatalf("sync = %+v, %v", res, err)
	}
	return w, f
}

func mainAsRelease(w *theirsFix) string {
	oid := w.git.oid("main")
	w.git.setBranch("release", oid)
	return oid
}

// Another person's pull request: closed, another one, pushed to since the screen, or its
// link forged, is not aligned.
func TestAttackAlignTheirsRefusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		move func(w *theirsFix, f *alignFix)
		want error
	}{
		{"closed", func(w *theirsFix, _ *alignFix) { w.hub.edit(2, func(p *hubPR) { p.state = review.PRClosed }) }, ErrPRClosed},
		{"merged", func(w *theirsFix, _ *alignFix) { w.hub.edit(2, func(p *hubPR) { p.state = review.PRMerged }) }, ErrPRClosed},
		{"another pull request", func(w *theirsFix, _ *alignFix) { w.hub.edit(2, func(p *hubPR) { p.id = "PR_other" }) }, ErrAlignOtherPR},
		{"pushed to", func(w *theirsFix, _ *alignFix) { w.push(addedFile("c.go", 1)) }, ErrChanged},
		{"the link forged", func(_ *theirsFix, f *alignFix) { f.exec(t, `UPDATE changes SET pr_link_sig = 'bad'`) }, ErrAlignUnverified},
	} {
		w, f := theirsAlignable(t, mainAsRelease)
		pv := f.prepare(t)
		tc.move(w, f)
		was := f.stored(t)
		if _, err := f.wired(t).publish.ApproveAlignBase(ctx, pubUser, pv); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
		if got := f.stored(t); got != was {
			t.Errorf("%s: wrote %q, was %q", tc.name, got, was)
		}
	}
}

// Another person's pull request whose author pushed before the screen: the screen says the
// heads differ and offers no command, and aligning keeps the head reviewed here.
func TestAttackAlignTheirsHeadAhead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, f := theirsAlignable(t, mainAsRelease)
	reviewed := w.head
	pushed := w.push(addedFile("c.go", 1))
	pv := f.prepare(t)
	if !pv.HeadMoved || pv.LocalOID != reviewed || pv.GitHubOID != pushed || len(pv.Commands) != 0 {
		t.Fatalf("screen = %+v", pv)
	}
	if _, err := f.publish.ApproveAlignBase(ctx, pubUser, pv); err != nil {
		t.Fatalf("approve align: %v", err)
	}
	// (The sync after it follows the push.)
	if got := f.stored(t); !strings.HasPrefix(got, "release ") {
		t.Errorf("stored = %q", got)
	}
}

// Another person's new base whose commit does not come with the fetch: the screen says the
// size is not known, the approval writes nothing and lets go of the send lock.
func TestAttackAlignTheirsBaseNotFetched(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, f := theirsAlignable(t, func(*theirsFix) string { return strings.Repeat("c", 40) })
	pv := f.prepare(t)
	if pv.Sized() {
		t.Fatalf("screen = %+v", pv)
	}
	was := f.stored(t)
	if _, err := f.wired(t).publish.ApproveAlignBase(ctx, pubUser, pv); !errors.Is(err, ErrAlignNoBase) {
		t.Errorf("approve: %v", err)
	}
	if got := f.stored(t); got != was {
		t.Errorf("wrote %q, was %q", got, was)
	}
	unlock, err := f.lock.LockSend(ctx)
	if err != nil {
		t.Fatalf("the send lock is still held: %v", err)
	}
	// Another process sending: the fetch does not run, and nothing is written.
	if _, err := f.wired(t).publish.ApproveAlignBase(ctx, pubUser, pv); !errors.Is(err, ErrSendBusy) {
		t.Errorf("approve while sending: %v", err)
	}
	unlock()
	if got := f.stored(t); got != was {
		t.Errorf("wrote %q, was %q", got, was)
	}
}

// The browser: agents do not approve with a proof, a screen whose base is not the change's
// gets no challenge, and GitHub moved after the passkey writes no record.
func TestAttackAlignBrowserRefusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := alignable(t)
	pv, err := f.publish.PrepareAlignBase(ctx, actor.UserWeb, f.id)
	if err != nil {
		t.Fatal(err)
	}
	item, err := f.publish.ApprovalDigests(ctx, actor.UserWeb, pv)
	if err != nil {
		t.Fatal(err)
	}
	stale := pv
	stale.From = "dev"
	if _, err := f.publish.ApprovalDigests(ctx, actor.UserWeb, stale); !errors.Is(err, ErrChanged) {
		t.Errorf("a challenge for another base: %v", err)
	}
	for _, by := range []actor.Actor{pubAgent, actor.AgentCLI, actor.UserChrome} {
		if _, err := f.publish.ApprovalDigests(ctx, by, pv); err == nil {
			t.Errorf("%s got a challenge", by)
		}
	}
	key := newSoftKey(t)
	was := f.stored(t)
	for _, by := range []actor.Actor{pubAgent, actor.AgentCLI, actor.UserChrome} {
		if _, err := f.publish.ApproveVerified(ctx, by, pv, key.proof(t, item)); err == nil {
			t.Errorf("%s approved with a proof", by)
		}
	}
	link := item
	link.Kind = readmodel.ScreenLink
	if _, err := f.publish.ApproveVerified(ctx, actor.UserWeb, pv, key.proof(t, link)); err == nil {
		t.Error("a proof of a link approved")
	}
	f.git.setBranch("dev", f.git.oid("main"))
	f.moveBase(1, "dev")
	if _, err := f.publish.ApproveVerified(ctx, actor.UserWeb, pv, key.proof(t, item)); !errors.Is(err, ErrChangedSinceProof) && !errors.Is(err, ErrChanged) {
		t.Errorf("GitHub moved after the passkey: %v", err)
	}
	if got := f.stored(t); got != was {
		t.Errorf("wrote %q, was %q", got, was)
	}
	if n := f.countRows(t, `SELECT count(*) FROM web_approvals`); n != 0 {
		t.Errorf("%d web approvals", n)
	}
}

// The commands of the local branch: offered only when the two went apart and what was last
// pushed is known and in the local branch, and every name quoted as one word.
func TestAttackAlignCommands(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := alignable(t)
	const branch = "feat/a';b$(c)`d`"
	pushed := f.git.commit("apart", "pushed")
	local := f.git.commit("apart", "local")
	f.git.setBranch("gh", f.git.oid("main"))
	gh := f.git.commit("gh", "restacked on GitHub")
	c := review.Change{HeadBranch: branch}
	cmds := func(localOID, ghOID string) []string {
		return f.sync.alignCommands(ctx, c, localOID, ghOID, "ma'in")
	}
	if got := cmds(local, gh); got != nil {
		t.Errorf("nothing tracked: %q", got)
	}
	f.git.setTracking("origin/"+branch, pushed)
	const q = `'feat/a'\'';b$(c)` + "`d`'"
	// The commits since the last push are put on GitHub's oid itself (fetched by the
	// branch's name), not on <remote>/<branch>: a fetch does not move that in every clone.
	wantOn := func(ghOID string) []string {
		return []string{"git fetch 'origin' " + q + ` 'ma'\''in'`, "git rebase --onto '" + ghOID + "' '" + pushed + "' " + q}
	}
	if got := cmds(local, gh); !slices.Equal(got, wantOn(gh)) {
		t.Errorf("commands = %q, want %q", got, wantOn(gh))
	}
	// GitHub's commit not fetched yet: still offered.
	notHere := strings.Repeat("d", 40)
	if got := cmds(local, notHere); !slices.Equal(got, wantOn(notHere)) {
		t.Errorf("head not here: %q", got)
	}
	if got := f.sync.alignCommands(ctx, c, local, gh, "--upload-pack=x"); got != nil {
		t.Errorf("a base that is no branch: %q", got)
	}
	if got := cmds(local, "--exec=x"); got != nil {
		t.Errorf("GitHub's head that is no oid: %q", got)
	}
	// A bare repository with no remote-tracking refs: what TrackingOID reads there is the
	// local branch, and a rebase from it would drop every commit not pushed. No commands.
	f.git.setTracking("origin/"+branch, local)
	f.git.mu.Lock()
	f.git.localBase = true
	f.git.mu.Unlock()
	if got := cmds(local, gh); got != nil {
		t.Errorf("remote's branches read from the local ones: %q", got)
	}
	f.git.mu.Lock()
	f.git.localBase = false
	f.git.localBaseErr = errors.New("git config failed")
	f.git.mu.Unlock()
	f.git.setTracking("origin/"+branch, pushed)
	// A git that failed to say so: no commands either.
	if got := cmds(local, gh); got != nil {
		t.Errorf("a git that failed to say: %q", got)
	}
	f.git.mu.Lock()
	f.git.localBaseErr = nil
	f.git.mu.Unlock()
	// A git that cannot tell (none here): no commands.
	real := f.sync.git
	f.sync.git = NoGit{}
	if got := cmds(local, gh); got != nil {
		t.Errorf("a git that cannot tell: %q", got)
	}
	f.sync.git = real
	if got := cmds(local, pushed); got != nil {
		t.Errorf("only ahead: %q", got)
	}
	if got := cmds(pushed, local); got != nil {
		t.Errorf("only behind: %q", got)
	}
	f.git.setTracking("origin/"+branch, gh)
	if got := cmds(local, gh); got != nil {
		t.Errorf("fetched already (tracking is GitHub's head): %q", got)
	}
	f.git.setTracking("origin/"+branch, f.git.commit("gh", "another"))
	if got := cmds(local, gh); got != nil {
		t.Errorf("tracked commit not in the local branch: %q", got)
	}
	f.git.setTracking("origin/"+branch, "--exec=x")
	if got := cmds(local, gh); got != nil {
		t.Errorf("tracked value that is no oid: %q", got)
	}
}
