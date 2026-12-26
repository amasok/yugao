package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on ApproveAll (#419, openspec/changes/archive/2026-12-26-send-all design-approve.md 2・3・6 章).

// allSeenThree is allThree with everything of it seen.
func allSeenThree(t *testing.T) (*sendFix, string, review.SendItemName) {
	t.Helper()
	f, fix, reply := allThree(t)
	f.markSeen(t, review.SendPush)
	f.markSeen(t, review.SendEdit)
	f.markSeen(t, review.ArtifactItemName("plan"))
	return f, fix, reply
}

// heldThree is allSeenThree approved once, everything of it held after.
func heldThree(t *testing.T) *sendFix {
	t.Helper()
	f, _, _ := allSeenThree(t)
	if _, err := f.approveAll(f.all(t)...); err != nil {
		t.Fatal(err)
	}
	f.sql(t, `UPDATE outbox SET state = 'held' WHERE state = 'pending'`)
	return f
}

// Values of a screen changed behind the user's back: nothing is approved.
func TestAttackApproveAllForgedScreens(t *testing.T) {
	t.Parallel()
	respond := func(fn func(pv *readmodel.RespondPreview)) func([]readmodel.Screen) {
		return func(s []readmodel.Screen) {
			pv := s[0].(readmodel.RespondPreview)
			pv.Replies = slices.Clone(pv.Replies)
			fn(&pv)
			s[0] = pv
		}
	}
	f, _, _ := allSeenThree(t)
	screens, before := f.all(t), f.dumpDB(t)
	for name, forge := range map[string]func([]readmodel.Screen){
		"reply body by one": respond(func(pv *readmodel.RespondPreview) {
			pv.Replies[0].Body = termsafe.TextOf(pv.Replies[0].Body.String() + "!")
		}),
		"reply's thread node": respond(func(pv *readmodel.RespondPreview) { pv.Replies[0].NodeID += "x" }),
		"reply to the conversation": respond(func(pv *readmodel.RespondPreview) {
			pv.Replies[0].NodeID, pv.Replies[0].Kind = "", string(outbox.KindComment)
		}),
		"pushed oid":           respond(func(pv *readmodel.RespondPreview) { pv.LocalOID = strings.Repeat("b", 40) }),
		"github oid":           respond(func(pv *readmodel.RespondPreview) { pv.GitHubOID = strings.Repeat("b", 40) }),
		"nothing to push":      respond(func(pv *readmodel.RespondPreview) { pv.Push = false }),
		"what runs":            respond(func(pv *readmodel.RespondPreview) { pv.PushRunsOf += "0" }),
		"branch":               respond(func(pv *readmodel.RespondPreview) { pv.Head = termsafe.TextOf("main") }),
		"push url":             respond(func(pv *readmodel.RespondPreview) { pv.PushURL = termsafe.TextOf("git@example.com:o/r.git") }),
		"pull request number":  respond(func(pv *readmodel.RespondPreview) { pv.Number++ }),
		"another change's one": respond(func(pv *readmodel.RespondPreview) { pv.ChangeID = "chg_01J00000000000000000000009" }),
		"artifact's name": func(s []readmodel.Screen) {
			pv := s[2].(readmodel.ArtifactPreview)
			pv.Name = termsafe.TextOf("plan2")
			s[2] = pv
		},
		"artifact's pushed head": func(s []readmodel.Screen) {
			pv := s[2].(readmodel.ArtifactPreview)
			cf := *pv.Confirm
			cf.CommitOID, pv.Confirm = f.git.oid("feat/x"), &cf
			s[2] = pv
		},
		"artifact not read": func(s []readmodel.Screen) {
			pv := s[2].(readmodel.ArtifactPreview)
			pv.Confirm = nil
			s[2] = pv
		},
		"push off with no push": respond(func(pv *readmodel.RespondPreview) { pv.Push, pv.PushOff = false, true }),
		"push off, replies linking to it": respond(func(pv *readmodel.RespondPreview) {
			pv.PushOff = true
		}),
	} {
		forged := slices.Clone(screens)
		forge(forged)
		if ops, err := f.approveAll(forged...); err == nil {
			t.Errorf("%s: approved %d operations", name, len(ops))
		}
		if f.dumpDB(t) != before {
			t.Fatalf("%s: the store changed", name)
		}
	}
	if _, err := f.approveAll(screens...); err != nil {
		t.Errorf("as they were: %v", err)
	}
}

// The same of another person's pull request: the line, its side, its text.
func TestAttackApproveAllForgedReview(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, line := drafted(t)
	it, _ := w.itemNow(t, id, review.ThreadItemName(review.ThreadID(line)))
	if err := w.review.MarkSendSeen(ctx, pubUser, id, it.Name(), review.SeenDigest(it)); err != nil {
		t.Fatal(err)
	}
	pv := w.reviewPicked(t, id)
	before := w.dumpDB(t)
	for name, forge := range map[string]func(pv *readmodel.ReviewPreview){
		"line": func(pv *readmodel.ReviewPreview) { pv.Lines[0].Line++ },
		"side": func(pv *readmodel.ReviewPreview) { pv.Lines[0].Side = "LEFT" },
		"path": func(pv *readmodel.ReviewPreview) { pv.Lines[0].Path = "a.go" },
		"body": func(pv *readmodel.ReviewPreview) {
			pv.Lines[0].Body = termsafe.TextOf("名前が分かりにくい。")
		},
		"head":      func(pv *readmodel.ReviewPreview) { pv.HeadOID = strings.Repeat("c", 40) },
		"node":      func(pv *readmodel.ReviewPreview) { pv.PRNodeID += "x" },
		"no lines":  func(pv *readmodel.ReviewPreview) { pv.Lines, pv.Event = nil, readmodel.ReviewApprove },
		"the event": func(pv *readmodel.ReviewPreview) { pv.Event = readmodel.ReviewApprove },
	} {
		forged := pv
		forged.Lines = slices.Clone(pv.Lines)
		forge(&forged)
		if name == "no lines" {
			// an approval of the event alone, which no proposal proposes and nobody picked
			forged.EventPicked = false
		}
		if ops, err := w.approveAll(forged); err == nil {
			t.Errorf("%s: approved %d operations", name, len(ops))
		}
		if w.dumpDB(t) != before {
			t.Fatalf("%s: the store changed", name)
		}
	}
}

// The verdict is asked for whatever the screen says of the proposal.
func TestAttackApproveAllProposalHidden(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, line := drafted(t)
	w.propose(t, id, ProposeReviewInput{Event: review.EventRequestChanges, Reason: "why"})
	it, _ := w.itemNow(t, id, review.ThreadItemName(review.ThreadID(line)))
	if err := w.review.MarkSendSeen(ctx, pubUser, id, it.Name(), review.SeenDigest(it)); err != nil {
		t.Fatal(err)
	}
	pv := w.reviewPicked(t, id)
	pv.Event = readmodel.ReviewRequestChanges
	pv.EventPicked = false
	pv.Proposal = readmodel.ReviewPreview{}.Proposal
	before := w.dumpDB(t)
	_, err := w.approveAll(pv)
	if got := notSeen(t, err); got != "verdict" {
		t.Errorf("not seen %q", got)
	}
	if w.dumpDB(t) != before {
		t.Error("the store changed")
	}
}

// One character written after it was seen: that thing only is not seen.
func TestAttackApproveAllOneCharLater(t *testing.T) {
	t.Parallel()
	f, _, reply := allSeenThree(t)
	id, ok := reply.Thread()
	if !ok {
		t.Fatal("no thread")
	}
	f.sql(t, `UPDATE gh_replies SET body = body || '.' WHERE thread_id = ?`, string(id))
	screens := f.all(t)
	before := f.dumpDB(t)
	_, err := f.approveAll(screens...)
	if got := notSeen(t, err); got != string(reply) {
		t.Errorf("not seen %q, want %q", got, reply)
	}
	if f.dumpDB(t) != before {
		t.Error("the store changed")
	}
}

// Rows of send_seen written by something else: of another change, of another repository, of
// another item, or signed with the approvals' key.
func TestAttackApproveAllCopiedRecords(t *testing.T) {
	t.Parallel()
	f, _, reply := allSeenThree(t)
	it, _ := f.itemNow(t, f.change, reply)
	digest := review.SeenDigest(it)
	var repo string
	if err := (testStore{f.st}).View(context.Background(), func(tx ReadTx) error {
		m, _, err := tx.RepoMeta()
		repo = m.Repo()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	seenSig := func(repo, change string, item review.SendItemName, digest string) string {
		t.Helper()
		sig, err := fakeSeen{}.SignSeen(review.SeenMessage(repo, review.SendSeen{ChangeID: review.ChangeID(change), Item: item, Digest: digest}))
		if err != nil {
			t.Fatal(err)
		}
		return sig
	}
	approval, err := f.signer.Sign(review.SeenMessage(repo, review.SendSeen{ChangeID: review.ChangeID(f.change), Item: reply, Digest: digest}))
	if err != nil {
		t.Fatal(err)
	}
	screens := f.all(t)
	good := seenSig(repo, f.change, reply, digest)
	for name, sig := range map[string]string{
		"another change":     seenSig(repo, "chg_01J00000000000000000000009", reply, digest),
		"another repository": seenSig("someone/else", f.change, reply, digest),
		"another item":       seenSig(repo, f.change, review.SendPush, digest),
		"the approvals' key": approval,
		"nothing":            "",
		"cut":                good[:len(good)-1],
		"upper case":         strings.ToUpper(good),
	} {
		f.sql(t, `UPDATE send_seen SET mac = ? WHERE item = ?`, sig, string(reply))
		_, err := f.approveAll(screens...)
		var ns *NotSeenError
		if !errors.As(err, &ns) || len(ns.Items) != 1 || ns.Items[0].Item != reply {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The push's row under the reply's name: a right signature of another content.
	f.sql(t, `UPDATE send_seen SET (digest, mac) = (SELECT digest, mac FROM send_seen WHERE item = 'push') WHERE item = ?`, string(reply))
	_, err = f.approveAll(screens...)
	if got := notSeen(t, err); got != string(reply) {
		t.Errorf("the push's row: not seen %q", got)
	}
	f.sql(t, `UPDATE send_seen SET digest = ?, mac = ? WHERE item = ?`, digest, good, string(reply))
	if _, err := f.approveAll(screens...); err != nil {
		t.Errorf("the record itself: %v", err)
	}
}

type signsUntil struct {
	*fakeSigner
	mu   sync.Mutex
	left int
}

func (s *signsUntil) Sign(msg []byte) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.left == 0 {
		return "", errors.New("the key is gone")
	}
	s.left--
	return s.fakeSigner.Sign(msg)
}

// Whatever fails on the way in, nothing stays and nothing is revoked first.
func TestAttackApproveAllFailsWhole(t *testing.T) {
	t.Parallel()
	for name, spoil := range map[string]func(t *testing.T, f *sendFix){
		"the second signature": func(_ *testing.T, f *sendFix) { f.publish.signer = &signsUntil{fakeSigner: f.signer, left: 1} },
		"the last signature":   func(_ *testing.T, f *sendFix) { f.publish.signer = &signsUntil{fakeSigner: f.signer, left: 3} },
		"the artifact's row": func(t *testing.T, f *sendFix) {
			f.exec(t, `CREATE TRIGGER attack_fail BEFORE INSERT ON outbox WHEN NEW.approval_kind = 'artifact_pr' BEGIN SELECT RAISE(ABORT, 'attack'); END`)
		},
		"the discard": func(t *testing.T, f *sendFix) {
			f.exec(t, `CREATE TRIGGER attack_fail BEFORE UPDATE ON outbox WHEN NEW.approval_kind = 'artifact_pr' BEGIN SELECT RAISE(ABORT, 'attack'); END`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := heldThree(t)
			screens, before, revokes := f.all(t), f.dumpDB(t), f.signer.revokes
			spoil(t, f)
			// (the triggers are in the schema, not in the rows dumped)
			if _, err := f.approveAll(screens...); err == nil {
				t.Fatal("approved")
			}
			if f.dumpDB(t) != before {
				t.Error("the store changed")
			}
			if f.signer.revokes != revokes {
				t.Errorf("revoked %d times before the failure", f.signer.revokes-revokes)
			}
		})
	}
	t.Run("the revocation", func(t *testing.T) {
		t.Parallel()
		f := heldThree(t)
		screens, before := f.all(t), f.dumpDB(t)
		f.signer.revokeErr = errors.New("the record is full")
		if _, err := f.approveAll(screens...); err == nil {
			t.Fatal("approved")
		}
		if f.dumpDB(t) != before {
			t.Error("the store changed")
		}
	})
}

// kinds counts the operations in state by the kind of their approval.
func (f *sendFix) kindsIn(t *testing.T, state string) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, k := range []string{"respond_pr", "edit_pr", "artifact_pr"} {
		if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE approval_kind = ? AND state = ?`, k, state); n > 0 {
			out[k] = n
		}
	}
	return out
}

// Of three held, approving one again throws away that one only.
func TestAttackApproveAllDiscardsOnlyItsOwn(t *testing.T) {
	t.Parallel()
	for kind, screen := range map[string]string{
		"respond_pr":  readmodel.ScreenRespond,
		"edit_pr":     readmodel.ScreenEdit,
		"artifact_pr": readmodel.ScreenArtifact,
	} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			f := heldThree(t)
			held := f.kindsIn(t, "held")
			ops, err := f.approveAll(f.together(t, screen)...)
			if err != nil {
				t.Fatal(err)
			}
			gone := f.kindsIn(t, "discarded")
			if len(gone) != 1 || gone[kind] != held[kind] {
				t.Errorf("discarded %v of %v", gone, held)
			}
			for _, o := range ops {
				if string(o.ApprovalKind) != kind {
					t.Errorf("approved %s too", o.ApprovalKind)
				}
			}
		})
	}
}

// All three approved, then sent: each reaches GitHub once, the artifact on the pushed head.
func TestAttackApproveAllSends(t *testing.T) {
	t.Parallel()
	f, fix, _ := allSeenThree(t)
	if _, err := f.approveAll(f.all(t)...); err != nil {
		t.Fatal(err)
	}
	// GitHub's head follows the branch from here, as the push moves it (the fixture pins it).
	f.hub.edit(1, func(p *hubPR) { p.headOID = "" })
	f.send(t)
	f.send(t)
	if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE state != 'done'`); n != 0 {
		t.Errorf("%d not done", n)
	}
	if n := f.hub.wrote("AddThreadReply"); n != 1 {
		t.Errorf("replied %d times", n)
	}
	if got, _ := f.remote.remoteOID("feat/x"); got != fix {
		t.Errorf("GitHub's branch = %s, want %s", got, fix)
	}
	if got := f.ghTitle(); got != "new title" {
		t.Errorf("title = %q", got)
	}
}

// y in one TUI while another approves one screen of its own: one of the two goes in.
func TestAttackApproveAllAgainstAlone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, alone := range []string{readmodel.ScreenRespond, readmodel.ScreenEdit} {
		t.Run(alone, func(t *testing.T) {
			t.Parallel()
			f, _, _ := allSeenThree(t)
			screens := f.together(t, readmodel.ScreenRespond)
			var one func() error
			if alone == readmodel.ScreenRespond {
				pv := f.prepareRespond(t)
				one = func() error { _, err := f.publish.ApproveRespond(ctx, pubUser, pv); return err }
			} else {
				pv := f.prepareEdit(t)
				one = func() error { _, err := f.publish.ApproveEdit(ctx, pubUser, pv); return err }
			}
			var wg sync.WaitGroup
			var errAll, errOne error
			wg.Go(func() { _, errAll = f.approveAll(screens...) })
			wg.Go(func() { errOne = one() })
			wg.Wait()
			if (errAll == nil) == (errOne == nil) {
				t.Errorf("all = %v, alone = %v, want one refusal", errAll, errOne)
			}
			if n := f.countRows(t, `SELECT count(DISTINCT approval_id) FROM outbox WHERE state = 'pending'`); n != 1 {
				t.Errorf("%d approvals wait", n)
			}
		})
	}
}

// Two changes by one y, one of them not seen or refused: neither goes in.
func TestAttackApproveAllTwoChanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, line := drafted(t)
	w.published(t)
	w.syncPR(t)
	w.sendFix.propose(t, pubAgent, ptr("new title"), nil)
	w.markSeen(t, review.SendEdit)
	epv, rpv := w.prepareEdit(t), w.reviewPicked(t, id)
	before := w.dumpDB(t)
	_, err := w.approveAll(epv, rpv)
	var ns *NotSeenError
	if !errors.As(err, &ns) || len(ns.Items) != 1 || string(ns.Items[0].Change) != id {
		t.Fatalf("approve = %v, want the review's line not seen", err)
	}
	if w.dumpDB(t) != before {
		t.Fatal("the edit went in alone")
	}
	it, _ := w.itemNow(t, id, review.ThreadItemName(review.ThreadID(line)))
	if err := w.review.MarkSendSeen(ctx, pubUser, id, it.Name(), review.SeenDigest(it)); err != nil {
		t.Fatal(err)
	}
	before = w.dumpDB(t)
	bad := rpv
	bad.PRNodeID += "x"
	if _, err := w.approveAll(epv, bad); !errors.Is(err, ErrChanged) {
		t.Fatalf("approve = %v, want ErrChanged", err)
	}
	if w.dumpDB(t) != before {
		t.Fatal("the edit went in alone")
	}
	if _, err := w.approveAll(epv, rpv); err != nil {
		t.Fatalf("both: %v", err)
	}
}

// Replies stacked on a pending review ask for the same records as ones sent at once.
func TestAttackApproveAllPendingMode(t *testing.T) {
	t.Parallel()
	f, line, _ := fixed(t)
	f.git.setRuns()
	pv := f.together(t, readmodel.ScreenRespond)[0].(readmodel.RespondPreview)
	pv.SendMode = readmodel.SendPending
	before := f.dumpDB(t)
	_, err := f.approveAll(pv)
	want := "push " + string(review.ThreadItemName(review.ThreadID(line.ID)))
	if got := notSeen(t, err); got != want {
		t.Errorf("not seen %q, want %q", got, want)
	}
	if f.dumpDB(t) != before {
		t.Fatal("the store changed")
	}
	f.markSeen(t, review.SendPush)
	f.markSeen(t, review.ThreadItemName(review.ThreadID(line.ID)))
	if _, err := f.approveAll(pv); err != nil {
		t.Errorf("seen: %v", err)
	}
}

// A push alone asks for its own record; a resolve alone asks for none.
func TestAttackApproveAllOnlyOneKind(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, line, _ := fixed(t)
	f.git.setRuns()
	pv := f.together(t, readmodel.ScreenRespond)[0].(readmodel.RespondPreview)
	push := pv
	push.Replies = slices.Clone(pv.Replies)
	for i := range push.Replies {
		push.Replies[i].Selected, push.Replies[i].Resolve = false, false
	}
	push.Resolves = nil
	_, err := f.approveAll(push)
	if got := notSeen(t, err); got != "push" {
		t.Errorf("push alone: not seen %q", got)
	}

	g := handedOff(t, true)
	th := g.lineThread(t)
	if _, err := g.review.SetResolveOnSend(ctx, pubUser, th.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := g.review.RequestReview(ctx, respMCP, "", g.change, "見ました"); err != nil {
		t.Fatal(err)
	}
	g.git.setRuns()
	rpv := g.together(t, readmodel.ScreenRespond)[0].(readmodel.RespondPreview)
	// A push "taken out" of a screen that has none is not this screen.
	off := rpv
	off.PushOff = true
	if _, err := g.approveAll(off); !errors.Is(err, ErrChanged) {
		t.Errorf("push off with nothing to push = %v, want ErrChanged", err)
	}
	ops, err := g.approveAll(rpv)
	if err != nil {
		t.Fatalf("resolve alone: %v (line %s)", err, line.ID)
	}
	// (the reviewers picked at first go along: their request asks for none either)
	for _, o := range ops {
		if o.Kind != outbox.KindResolve && o.Kind != outbox.KindRequest {
			t.Errorf("approved %s", o.Kind)
		}
	}
}

// The push of an accepted fix taken out: nothing pushes, the fix is not used up, and no
// reply links to a commit GitHub does not have.
func TestAttackApproveAllPushOffAcceptedFix(t *testing.T) {
	t.Parallel()
	f, _, _, oid := acceptedFix(t)
	f.git.setRuns()
	if _, err := f.review.DraftReply(context.Background(), pubUser, f.lineThread(t).ID, "あとで直します"); err != nil {
		t.Fatal(err)
	}
	pv := f.together(t, readmodel.ScreenRespond)[0].(readmodel.RespondPreview)
	pv.PushOff = true
	for _, it := range pv.Replies {
		if it.Selected {
			f.markSeen(t, review.ThreadItemName(review.ThreadID(it.ThreadID)))
		}
	}
	before := f.dumpDB(t)
	ops, err := f.approveAll(pv)
	if err != nil {
		if f.dumpDB(t) != before {
			t.Fatalf("refused (%v) and written", err)
		}
		t.Logf("refused: %v", err)
		return
	}
	for _, o := range ops {
		if o.Kind == outbox.KindPush {
			t.Error("it pushes")
		}
		if r := o.Respond; r != nil && (r.Push || r.FixRequest != "" || strings.Contains(r.Body, oid[:7]) || r.HeadOID == oid) {
			t.Errorf("%s: %+v", o.Kind, r)
		}
	}
}

// link_pr of a group by ApproveAll: it has no operation and nothing to see; the item is
// marked. Without the group's id it is refused.
func TestAttackApproveAllGroupLink(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := linkable(t)
	out := f.groupOne(t, readmodel.ScreenLink, "")
	screens := []readmodel.Screen{f.prepareLink(t)}
	before := f.dumpDB(t)
	if _, err := f.approveAll(screens...); !errors.Is(err, review.ErrInGroup) {
		t.Fatalf("with no group = %v, want ErrInGroup", err)
	}
	if _, err := f.approveAll(screens[0], screens[0]); err == nil {
		t.Fatal("the link twice was approved")
	}
	if f.dumpDB(t) != before {
		t.Fatal("the store changed")
	}
	ops, err := f.publish.ApproveAll(ctx, pubUser, SendSelection{Screens: screens, GroupID: out.GroupID})
	var linked *LinkedSyncError
	if err != nil && !errors.As(err, &linked) {
		t.Fatalf("approve: %v", err)
	}
	// (link_pr has no approval of the outbox's: its item is marked by the time alone)
	marked := f.countRows(t, `SELECT count(*) FROM approval_group_items WHERE group_id = ? AND approved_at IS NOT NULL AND approved_at != ''`, out.GroupID)
	if len(ops) != 0 || marked != 1 || f.groupRev(t, out.GroupID) != "1" {
		t.Errorf("%d operations, %d marked, rev %s", len(ops), marked, f.groupRev(t, out.GroupID))
	}
}
