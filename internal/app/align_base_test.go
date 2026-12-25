package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// Taking the base GitHub changed as the change's (#367, openspec/changes/archive/2026-12-25-stacked-prs
// design-base.md 4・5 章、6 章の残り): the screen align_base and its approval.

// alignReads is the hub read as link_pr and align_base read one's own pull request.
type alignReads struct{ hubReader }

func (r alignReads) ReadLinkPR(_ context.Context, _, _ string, number int) (review.LinkRead, review.GitHubRate, error) {
	h := r.h
	h.hmu.Lock()
	defer h.hmu.Unlock()
	pr := h.byNumber(number)
	if pr == nil {
		return review.LinkRead{}, review.GitHubRate{}, errors.New("no pull request")
	}
	v := h.viewerNow()
	repo := pr.baseRepo
	if repo == "" {
		repo = "octo/hello"
	}
	baseOID := pr.baseOID
	if baseOID == "" {
		baseOID, _ = h.remoteOID(pr.base)
	}
	return review.LinkRead{ViewerID: v.ID, ViewerLogin: v.Login, Repo: repo, Number: pr.number, NodeID: pr.id, State: pr.state,
		BaseOID: baseOID, HeadBranch: pr.head, BaseBranch: pr.base, HeadOID: h.headOf(pr), ViewerDidAuthor: true, Commits: 1}, review.GitHubRate{}, nil
}

// alignFix is a change whose pull request GitHub moved to another base, synced; the
// repository is registered as octo/hello.
type alignFix struct {
	*sendFix
	reg *regBox
	id  string // the change aligned
}

// wired makes the use cases again (another process), with the registration and a reader of
// one's own pull request.
func (f *alignFix) wired(t *testing.T) *alignFix {
	t.Helper()
	f.reopen(t)
	links := fakeLinks{}
	reads := alignReads{hubReader{h: f.hub}}
	f.sync = NewSync(testStore{f.st}, f.hgit, f.clock, reads, links).WithSigner(links).WithTheirs(f.hgit, reads, links, f.lock).
		WithRegisteredRepo(f.reg)
	f.publish.WithResponding(f.sync)
	return f
}

// alignable is fixed's change (pull request #1 of feat/x into main, a reply to send) once
// GitHub changed its base to release, which is here at main's commit.
func alignable(t *testing.T) *alignFix {
	t.Helper()
	s, _, _ := fixed(t)
	f := &alignFix{sendFix: s, reg: &regBox{}, id: s.change}
	f.reg.set("octo/hello")
	f.git.setBranch("release", f.git.oid("main"))
	f.moveBase(1, "release")
	if res := f.syncPR(t); res.BaseMoved == nil {
		t.Fatalf("sync = %+v", res)
	}
	return f.wired(t)
}

func (f *alignFix) prepare(t *testing.T) readmodel.AlignBasePreview {
	t.Helper()
	pv, err := f.wired(t).publish.PrepareAlignBase(context.Background(), pubUser, f.id)
	if err != nil {
		t.Fatalf("prepare align: %v", err)
	}
	return pv
}

// stored is the change's base, its merge-base and its link's signature in the store.
func (f *alignFix) stored(t *testing.T) string {
	t.Helper()
	return f.query1(t, `SELECT base_branch || ' ' || base_oid || ' ' || head_oid || ' ' || coalesce(pr_link_sig, '-') FROM changes WHERE id = ?`, f.id)
}

// The way through: the screen says what aligning does, y writes the base and signs the link
// again, the approval made on the earlier base is thrown away with why, and afterwards the
// sync finds nothing moved and the reply is approved and sent again.
func TestAlignBaseAligns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := alignable(t)
	f.approveRespondOnMain(t)
	pv := f.prepare(t)
	// (The head here is ahead of GitHub's, by the fix not pushed: a push does, no command.)
	if pv.From != "main" || pv.To != "release" || pv.Number != 1 || pv.Repo != "octo/hello" || pv.Theirs || !pv.HeadMoved || pv.HeadRel != readmodel.AlignAhead ||
		!review.ValidFingerprint(pv.Fingerprint) || !slices.Equal(pv.Dropped, []string{readmodel.ScreenRespond}) || len(pv.Commands) != 0 ||
		!pv.Sized() || pv.Mixed {
		t.Fatalf("screen = %+v", pv)
	}
	was := f.stored(t)
	if got := f.stored(t); got != was || !strings.HasPrefix(got, "main ") {
		t.Fatalf("the screen wrote: %q, was %q", got, was)
	}
	res, err := f.publish.ApproveAlignBase(ctx, pubUser, pv)
	if err != nil {
		t.Fatalf("approve align: %v", err)
	}
	if res.BaseMoved != nil || res.PR == nil {
		t.Errorf("the sync after it = %+v", res)
	}
	now := f.stored(t)
	if !strings.HasPrefix(now, "release ") || now == was {
		t.Fatalf("stored = %q, was %q", now, was)
	}
	// The link signed again is the one of the store's values with the new base.
	if err := (testStore{f.st}).View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(review.ChangeID(f.id))
		if err != nil {
			return err
		}
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		if c.BaseBranch != "release" || !linkVerified(fakeLinks{}, c, m) {
			t.Errorf("the link of %+v does not check out", review.LinkOf(c, m))
		}
		c.BaseBranch = "main"
		if linkVerified(fakeLinks{}, c, m) {
			t.Error("the signature is still the earlier base's")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.allDiscardedForBaseAligned(t)
	if n := f.countRows(t, `SELECT count(*) FROM events WHERE kind = 'approval_failed' AND approval = 'respond_pr'`); n != 1 {
		t.Errorf("%d events of the approval thrown away, want 1", n)
	}
	if n := f.countRows(t, `SELECT count(*) FROM web_approvals`); n != 0 {
		t.Errorf("%d web approvals of an approval in the TUI", n)
	}
	if len(f.hub.writesOf()) != 0 {
		t.Fatalf("GitHub got %s", f.hub.opsOf())
	}
	// Afterwards: nothing moved, and the reply is approved again and sent.
	if bm := f.baseMoved(t, f.id); bm != nil {
		t.Fatalf("base moved = %+v", bm)
	}
	f.approveRespond(t, false)
	if res := f.send(t); len(res.Responded) == 0 || res.Stopped != "" {
		t.Fatalf("send = %+v", res)
	}
	if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE state IN ('pending', 'sending', 'held', 'failed')`); n != 0 {
		t.Errorf("%d operations left: %s", n, f.rows(t))
	}
	// Aligned already: the screen does not open.
	if _, err := f.wired(t).publish.PrepareAlignBase(ctx, pubUser, f.id); !errors.Is(err, ErrAlignSame) {
		t.Errorf("prepare once aligned: %v", err)
	}
}

// approveRespondOnMain approves the reply while the store still says main (as before the
// sync found the base moved): written by SQL, as the screens no longer open.
func (f *alignFix) approveRespondOnMain(t *testing.T) {
	t.Helper()
	f.moveBase(1, "main")
	f.syncPR(t)
	f.approveRespond(t, false)
	f.moveBase(1, "release")
	if res := f.syncPR(t); res.BaseMoved == nil {
		t.Fatalf("sync = %+v", res)
	}
	if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE state = 'pending'`); n == 0 {
		t.Fatalf("nothing waits: %s", f.rows(t))
	}
}

// allDiscardedForBaseAligned checks every operation that waited was thrown away, with why.
func (f *alignFix) allDiscardedForBaseAligned(t *testing.T) {
	t.Helper()
	if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE state IN ('pending', 'sending', 'held', 'failed')`); n != 0 {
		t.Errorf("%d operations left unfinished: %s", n, f.rows(t))
	}
	n := f.countRows(t, `SELECT count(*) FROM outbox WHERE state = 'discarded'`)
	why := f.countRows(t, `SELECT count(*) FROM outbox WHERE state = 'discarded' AND json_extract(result, '$.message') LIKE '%base を合わせたので%'`)
	if n == 0 || why != n {
		t.Errorf("%d discarded, %d of them with why: %s", n, why, f.rows(t))
	}
}

// GitHub read again by the approval: a base or a head that moved since the screen, a pull
// request closed or another one, another viewer: nothing is written, nor signed.
func TestAlignBaseRefusesWhatMovedOnGitHub(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := alignable(t)
	pv := f.prepare(t)
	was := f.stored(t)
	f.git.setBranch("dev", f.git.oid("main"))
	for _, tc := range []struct {
		name string
		move func() (undo func())
		want error
	}{
		{"the base moved again", func() func() { f.moveBase(1, "dev"); return func() { f.moveBase(1, "release") } }, ErrChanged},
		{"the base put back", func() func() { f.moveBase(1, "main"); return func() { f.moveBase(1, "release") } }, ErrAlignSame},
		{"the head pushed on GitHub", func() func() {
			f.hub.edit(1, func(p *hubPR) { p.headOID = f.git.oid("main") })
			return func() { f.hub.edit(1, func(p *hubPR) { p.headOID = "" }) }
		}, ErrChanged},
		{"closed", func() func() {
			f.hub.edit(1, func(p *hubPR) { p.state = review.PRClosed })
			return func() { f.hub.edit(1, func(p *hubPR) { p.state = review.PROpen }) }
		}, ErrPRClosed},
		{"another pull request", func() func() {
			f.hub.edit(1, func(p *hubPR) { p.id = "PR_other" })
			return func() { f.hub.edit(1, func(p *hubPR) { p.id = "PR_1" }) }
		}, ErrAlignOtherPR},
		{"another head branch", func() func() {
			f.hub.edit(1, func(p *hubPR) { p.head = "feat/y" })
			return func() { f.hub.edit(1, func(p *hubPR) { p.head = "feat/x" }) }
		}, ErrAlignOtherPR},
		{"another repository", func() func() {
			f.hub.edit(1, func(p *hubPR) { p.baseRepo = "octo/other" })
			return func() { f.hub.edit(1, func(p *hubPR) { p.baseRepo = "" }) }
		}, ErrAlignOtherPR},
		{"a base that is no branch's name", func() func() { f.moveBase(1, "-x"); return func() { f.moveBase(1, "release") } }, ErrAlignBadBase},
		{"a base not here", func() func() { f.moveBase(1, "nowhere"); return func() { f.moveBase(1, "release") } }, ErrAlignNoBase},
	} {
		undo := tc.move()
		if _, err := f.wired(t).publish.ApproveAlignBase(ctx, pubUser, pv); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
		if got := f.stored(t); got != was {
			t.Errorf("%s: wrote %q, was %q", tc.name, got, was)
		}
		undo()
	}
	// A commit here since the screen: the head approved is not the one written.
	f.git.commit("feat/x", "one more")
	if _, err := f.wired(t).publish.ApproveAlignBase(ctx, pubUser, pv); !errors.Is(err, ErrChanged) {
		t.Errorf("committed to since the screen: %v", err)
	}
	if got := f.stored(t); got != was {
		t.Errorf("wrote %q, was %q", got, was)
	}
	// A fingerprint that is none, or another's.
	other := pv
	other.Fingerprint = strings.Repeat("0", 64)
	bad := pv
	bad.Fingerprint = "x"
	for name, p := range map[string]readmodel.AlignBasePreview{"another fingerprint": other, "no fingerprint": bad} {
		if _, err := f.wired(t).publish.ApproveAlignBase(ctx, pubUser, p); !errors.Is(err, ErrChanged) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(f.hub.writesOf()) != 0 {
		t.Errorf("GitHub got %s", f.hub.opsOf())
	}
}

// The link signed before does not check out: no screen, and nothing is signed with the
// user's key on values a sandbox wrote in the store (the signature broken, the pull
// request's number, node id or head rewritten, the base rewritten to GitHub's).
func TestAlignBaseDoesNotSignABrokenLink(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, q := range map[string]string{
		"the signature broken":  `UPDATE changes SET pr_link_sig = 'bad'`,
		"no signature":          `UPDATE changes SET pr_link_sig = NULL`,
		"the number rewritten":  `UPDATE changes SET pr_number = 2`,
		"the node id rewritten": `UPDATE changes SET pr_node_id = 'PR_2'`,
		"the head rewritten":    `UPDATE changes SET head_branch = 'main'`,
		"the base rewritten":    `UPDATE changes SET base_branch = 'dev'`,
		"the repository":        `UPDATE repo_meta SET name = 'other'`,
	} {
		f := alignable(t)
		pv := f.prepare(t)
		// Pull request #2 is another one, of the same branches, on the base GitHub moved to.
		f.hub.add(&hubPR{number: 2, head: "feat/x", base: "release"})
		if _, err := f.db(t).Exec(q); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		was := f.stored(t)
		_, err := f.wired(t).publish.PrepareAlignBase(ctx, pubUser, f.id)
		if !errors.Is(err, ErrAlignUnverified) {
			t.Errorf("%s: the screen: %v", name, err)
		}
		if _, err := f.wired(t).publish.ApproveAlignBase(ctx, pubUser, pv); !errors.Is(err, ErrAlignUnverified) {
			t.Errorf("%s: approved: %v", name, err)
		}
		if got := f.stored(t); got != was {
			t.Errorf("%s: wrote %q, was %q", name, got, was)
		}
	}
}

// The store written between GitHub's reading and the approval's transaction: the change,
// the repository and the link signed before are compared again there.
func TestAlignBaseStoreMovedLate(t *testing.T) {
	t.Parallel()
	f := alignable(t)
	pv := f.prepare(t)
	f.wired(t)
	f.clock.tick = 0
	st := &trialStore{Store: testStore{f.st}, change: review.ChangeID(f.id), late: true}
	f.sync.store = st
	// (Not approving.refuses: aligning queues no operation, whose fingerprint that compares.)
	try := func(rows movedRows) error {
		st.moved = rows
		return f.sync.approveAlign(context.Background(), pubUser, pv, pv.Fingerprint, f.signer.Revoke, nil)
	}
	if err := try(movedRows{}); !errors.Is(err, errTrial) {
		t.Fatalf("the screen itself is refused: %v", err)
	}
	change := func(move func(c *review.Change)) movedRows { return movedRows{change: move} }
	for _, tc := range []movedCase{
		{"the base", change(func(c *review.Change) { c.BaseBranch = "dev" }), ErrChanged},
		{"the base, GitHub's already", change(func(c *review.Change) { c.BaseBranch = "release" }), ErrChanged},
		{"the head's name", change(func(c *review.Change) { c.HeadBranch = "feat/y" }), ErrChanged},
		{"the number", change(func(c *review.Change) { c.PRNumber = 2 }), ErrChanged},
		{"the node id", change(func(c *review.Change) { c.PRNodeID = "PR_2" }), ErrChanged},
		{"the head", change(func(c *review.Change) { c.HeadOID = f.git.oid("main") }), ErrChanged},
		{"the merge-base", change(func(c *review.Change) { c.BaseOID = c.HeadOID }), ErrChanged},
		{"another person's", change(func(c *review.Change) { c.Role = review.RoleTheirs }), ErrChanged},
		{"closed", change(func(c *review.Change) { c.State = review.StateClosed }), ErrChanged},
		{"the repository", movedRows{meta: func(m *review.RepoMeta) { m.Name = "other" }}, ErrChanged},
		{"the link's signature", movedRows{unsigned: true}, ErrAlignUnverified},
	} {
		if err := try(tc.rows); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
	}
	if err := try(movedRows{}); !errors.Is(err, errTrial) {
		t.Errorf("as it was: %v", err)
	}
}

// Who may: the user in the TUI only. An agent opens no screen and approves nothing, and the
// browser's user does not approve by the TUI's way (it has no passkey's proof there).
func TestAlignBaseWriters(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := alignable(t)
	pv := f.prepare(t)
	was := f.stored(t)
	for _, by := range []actor.Actor{pubAgent, actor.AgentCLI, actor.AgentMCP("claude-code"), actor.UserChrome} {
		if _, err := f.publish.PrepareAlignBase(ctx, by, f.id); err == nil {
			t.Errorf("%s opened the screen", by)
		}
		if _, err := f.publish.ApproveAlignBase(ctx, by, pv); err == nil {
			t.Errorf("%s approved", by)
		}
		if err := f.sync.approveAlign(ctx, by, pv, pv.Fingerprint, f.signer.Revoke, nil); err == nil {
			t.Errorf("%s approved by the core", by)
		}
	}
	if _, err := f.publish.ApproveAlignBase(ctx, actor.UserWeb, pv); !errors.Is(err, actor.ErrWebApproveNeedsProof) {
		t.Errorf("user:web by the TUI's way: %v", err)
	}
	if got := f.stored(t); got != was {
		t.Errorf("wrote %q, was %q", got, was)
	}
}

// The repository is the one the user registered: another, none, or no registry at all
// opens no screen and approves nothing.
func TestAlignBaseRegisteredRepoOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := alignable(t)
	pv := f.prepare(t)
	was := f.stored(t)
	for _, reg := range []string{"octo/other", ""} {
		f.reg.set(reg)
		_, err := f.wired(t).publish.PrepareAlignBase(ctx, pubUser, f.id)
		if !errors.Is(err, ErrAlignUnregistered) {
			t.Errorf("registered %q: the screen: %v", reg, err)
		}
		// Not registered, the way on is to register it, not to close the change.
		if says := i18n.Message(i18n.En, err); strings.Contains(says, "register it with a") != (reg == "") {
			t.Errorf("registered %q: says %q", reg, says)
		}
		if _, err := f.wired(t).publish.ApproveAlignBase(ctx, pubUser, pv); !errors.Is(err, ErrAlignUnregistered) {
			t.Errorf("registered %q: approved: %v", reg, err)
		}
	}
	f.reg.set("OCTO/Hello") // (the case does not matter)
	if _, err := f.wired(t).publish.PrepareAlignBase(ctx, pubUser, f.id); err != nil {
		t.Errorf("registered in another case: %v", err)
	}
	// No registry (as a sync made without one).
	f.reopen(t)
	if _, err := f.publish.PrepareAlignBase(ctx, pubUser, f.id); !errors.Is(err, ErrAlignUnregistered) {
		t.Errorf("no registry: %v", err)
	}
	if got := f.stored(t); got != was {
		t.Errorf("wrote %q, was %q", got, was)
	}
}

// An operation that may have reached GitHub, or is held or failed, is not thrown away by
// aligning: it is finished or discarded first.
func TestAlignBaseUnfinishedOperations(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, state := range []string{"sending", "held", "failed"} {
		f := alignable(t)
		f.approveRespondOnMain(t)
		if _, err := f.db(t).Exec(`UPDATE outbox SET state = ? WHERE seq = (SELECT min(seq) FROM outbox WHERE state = 'pending')`, state); err != nil {
			t.Fatal(err)
		}
		was := f.stored(t)
		if _, err := f.wired(t).publish.PrepareAlignBase(ctx, pubUser, f.id); !errors.Is(err, ErrUnfinished) {
			t.Errorf("%s: the screen: %v", state, err)
		}
		if got := f.stored(t); got != was {
			t.Errorf("%s: wrote %q, was %q", state, got, was)
		}
	}
}

// The new base starts the diff elsewhere: the merge-base is read again from it, and the
// screen says the size before and after.
func TestAlignBaseReadsTheMergeBaseAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := alignable(t)
	// release holds the branch's commit before its last: the diff starts there now.
	var parent string
	if err := (testStore{f.st}).View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(review.ChangeID(f.id))
		if err != nil {
			return err
		}
		log, err := f.git.Log(ctx, c.BaseOID, c.HeadOID)
		if err != nil || len(log) < 2 {
			t.Fatalf("%d commits, %v", len(log), err)
		}
		for _, cm := range log {
			if cm.OID != c.HeadOID {
				parent = cm.OID
				break
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.git.setBranch("release", parent)
	pv := f.prepare(t)
	if _, err := f.publish.ApproveAlignBase(ctx, pubUser, pv); err != nil {
		t.Fatalf("approve align: %v", err)
	}
	if got := f.query1(t, `SELECT base_branch || ' ' || base_oid FROM changes WHERE id = ?`, f.id); got != "release "+parent {
		t.Errorf("stored = %q, want the merge-base %s", got, parent)
	}
	if bm := f.baseMoved(t, f.id); bm != nil {
		t.Errorf("base moved = %+v", bm)
	}
}

// The browser's list: a change whose base moved has the screen align_base and no other,
// whoever's turn it is; one whose base did not move has none of it.
func TestAlignBaseInTheBrowsersScreens(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := alignable(t)
	kinds := func() []string {
		t.Helper()
		set, err := f.wired(t).publish.WebScreens(ctx, actor.UserWeb)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, s := range set.Screens {
			out = append(out, s.Kind)
			if s.Kind == readmodel.ScreenAlignBase && (s.Screen.Align == nil || s.Screen.Align.From != "main" || s.Screen.Align.To != "release" || !s.Screen.Opens) {
				t.Errorf("the screen = %+v (align %+v)", s.Screen, s.Screen.Align)
			}
		}
		return out
	}
	if got := kinds(); !slices.Equal(got, []string{readmodel.ScreenAlignBase}) {
		t.Fatalf("kinds = %q", got)
	}
	f.moveBase(1, "main")
	f.syncPR(t)
	if got := kinds(); slices.Contains(got, readmodel.ScreenAlignBase) || len(got) == 0 {
		t.Fatalf("kinds once the base is back = %q", got)
	}
}

// Another person's pull request: the base's commit is fetched by the approval, the
// merge-base read again from it, and the link signed again with the key of other people's.
func TestAlignBaseOfAnotherPersonsPR(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t)
	id := w.start(t)
	f := &alignFix{sendFix: w.sendFix, reg: &regBox{}, id: id}
	f.reg.set("octo/hello")
	base0 := f.git.oid("main")
	f.git.setBranch("release", base0)
	f.hub.edit(2, func(p *hubPR) { p.base, p.baseOID = "release", base0 })
	f.reopen(t)
	if res, err := f.sync.SyncPR(ctx, pubUser, id, SyncOptions{Force: true}); err != nil || res.BaseMoved == nil {
		t.Fatalf("sync = %+v, %v", res, err)
	}
	pv := f.prepare(t)
	if !pv.Theirs || pv.From != "main" || pv.To != "release" || len(pv.Commands) != 0 || pv.HeadMoved {
		t.Fatalf("screen = %+v", pv)
	}
	if _, err := f.publish.ApproveAlignBase(ctx, pubUser, pv); err != nil {
		t.Fatalf("approve align: %v", err)
	}
	if err := (testStore{f.st}).View(ctx, func(tx ReadTx) error {
		c, err := tx.Change(review.ChangeID(id))
		if err != nil {
			return err
		}
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		if c.BaseBranch != "release" || c.BaseOID != base0 || !c.IsTheirs() || !f.sync.linkOK(c, m) {
			t.Errorf("the change = %+v", c)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if bm := f.baseMoved(t, id); bm != nil {
		t.Errorf("base moved = %+v", bm)
	}
	if len(f.hub.writesOf()) != 0 {
		t.Errorf("GitHub got %s", f.hub.opsOf())
	}
}

// The browser's way: the passkey's proof is of this very screen, and what is recorded is a
// web approval of the kind align_base with the screen's fingerprint. A proof of another
// screen, or the same proof again, aligns nothing.
func TestAlignBaseInTheBrowser(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := alignable(t)
	pv, err := f.publish.PrepareAlignBase(ctx, actor.UserWeb, f.id)
	if err != nil {
		t.Fatalf("prepare align: %v", err)
	}
	item, err := f.publish.ApprovalDigests(ctx, actor.UserWeb, pv)
	if err != nil || item.Kind != readmodel.ScreenAlignBase || item.Change != f.id || item.Fingerprint != pv.Fingerprint {
		t.Fatalf("the browser's challenge is of %+v, %v (screen %s)", item, err, pv.Fingerprint)
	}
	key := newSoftKey(t)
	was := f.stored(t)
	other := item
	other.Fingerprint = strings.Repeat("0", 64)
	if _, err := f.publish.ApproveVerified(ctx, actor.UserWeb, pv, key.proof(t, other)); err == nil {
		t.Errorf("a proof of another screen: %v", err)
	}
	if _, err := f.publish.ApproveVerified(ctx, pubUser, pv, key.proof(t, item)); err == nil {
		t.Error("the TUI's user approved by the browser's way")
	}
	if got := f.stored(t); got != was {
		t.Fatalf("wrote %q, was %q", got, was)
	}
	proof := key.proof(t, item)
	if _, err := f.publish.ApproveVerified(ctx, actor.UserWeb, pv, proof); err != nil {
		t.Fatalf("approve in the browser: %v", err)
	}
	if got := f.stored(t); !strings.HasPrefix(got, "release ") {
		t.Fatalf("stored = %q", got)
	}
	if got := f.query1(t, `SELECT kind || ' ' || fingerprint FROM web_approvals`); got != "align_base "+pv.Fingerprint {
		t.Errorf("web approval = %q", got)
	}
	// Again with the same proof: the base is aligned already, and nothing more is recorded.
	if _, err := f.publish.ApproveVerified(ctx, actor.UserWeb, pv, proof); err == nil {
		t.Error("the same proof approved again")
	}
	if n := f.countRows(t, `SELECT count(*) FROM web_approvals`); n != 1 {
		t.Errorf("%d web approvals, want 1", n)
	}
}
