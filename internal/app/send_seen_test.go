package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// What the user saw of what is to be sent (#419, openspec/changes/archive/2026-12-26-send-all
// design-approve.md 1・6 章「見た記録」「権限」) on the real store and the hub's fake GitHub.

// itemNow is item name of change id as the store has it.
func (f *sendFix) itemNow(t *testing.T, id string, name review.SendItemName) (it review.SendItem, ok bool) {
	t.Helper()
	err := testStore{f.st}.View(context.Background(), func(tx ReadTx) error {
		var err error
		it, ok, err = sendItemNow(context.Background(), tx, f.hgit, review.ChangeID(id), name)
		return err
	})
	if err != nil {
		t.Fatalf("item %s: %v", name, err)
	}
	return it, ok
}

// saw says whether item name of change id is there and seen.
func (f *sendFix) saw(t *testing.T, id string, name review.SendItemName) bool {
	t.Helper()
	it, ok := f.itemNow(t, id, name)
	if !ok {
		t.Fatalf("no item %s", name)
	}
	var seen map[review.SendItemName]bool
	err := testStore{f.st}.View(context.Background(), func(tx ReadTx) error {
		var err error
		seen, err = sendSeenOf(tx, fakeSeen{}, review.ChangeID(id), it)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return seen[name]
}

// wantSaw fails unless item name of the fixture's change is seen as want says.
func (f *sendFix) wantSaw(t *testing.T, step string, name review.SendItemName, want bool) {
	t.Helper()
	if got := f.saw(t, f.change, name); got != want {
		t.Errorf("%s: %s seen = %v", step, name, got)
	}
}

func (f *sendFix) markSeen(t *testing.T, name review.SendItemName) {
	t.Helper()
	it, _ := f.itemNow(t, f.change, name)
	if err := f.review.MarkSendSeen(context.Background(), pubUser, f.change, name, review.SeenDigest(it)); err != nil {
		t.Fatalf("mark %s: %v", name, err)
	}
}

func (f *sendFix) sql(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := f.db(t).Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// Only the user in the TUI marks, and only what is there as it was shown.
func TestMarkSendSeen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	it, ok := f.itemNow(t, f.change, review.SendPublish)
	if !ok {
		t.Fatal("nothing to publish")
	}
	for _, by := range []actor.Actor{pubAgent, pubMCP, actor.UserWeb, actor.UserChrome, actor.UserAuto, "github:me", ""} {
		if err := f.review.MarkSendSeen(ctx, by, f.change, review.SendPublish, review.SeenDigest(it)); err == nil {
			t.Errorf("%q marked", by)
		}
	}
	if err := f.review.MarkSendSeen(ctx, pubUser, f.change, review.SendPublish, "another"); !errors.Is(err, ErrChanged) {
		t.Errorf("another content: %v", err)
	}
	for _, name := range []review.SendItemName{review.SendEdit, review.SendVerdict, review.SendReview, "thread:x", "artifact:none", "", "nothing"} {
		if err := f.review.MarkSendSeen(ctx, pubUser, f.change, name, ""); !errors.Is(err, ErrChanged) {
			t.Errorf("%q: %v", name, err)
		}
	}
	if n := f.countRows(t, `SELECT count(*) FROM send_seen`); n != 0 {
		t.Fatalf("%d records", n)
	}
	for _, name := range []review.SendItemName{review.SendPublish, review.SendPush, review.SendPushRuns} {
		f.wantSaw(t, "before", name, false)
		f.markSeen(t, name)
		f.wantSaw(t, "marked", name, true)
	}
	// One letter more is another text; put back, it is the one seen.
	body := f.query1(t, `SELECT body FROM changes`)
	f.setBody(t, pubAgent, body+"!")
	f.wantSaw(t, "rewritten", review.SendPublish, false)
	f.setBody(t, pubAgent, body)
	f.wantSaw(t, "put back", review.SendPublish, true)
	f.sql(t, `UPDATE changes SET base_branch = 'release'`)
	f.wantSaw(t, "into another branch", review.SendPublish, false)
	f.wantSaw(t, "into another branch", review.SendPush, true)
	f.sql(t, `UPDATE changes SET head_oid = ?`, f.git.commit("feat/x", "more"))
	f.wantSaw(t, "another commit", review.SendPush, false)
}

// The store is not trusted: a record counts only with the records' signature over this
// repository, change, item and content.
func TestSendSeenForged(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	f.markSeen(t, review.SendPublish)
	good := f.query1(t, `SELECT mac FROM send_seen`)
	repo := f.query1(t, `SELECT owner || '/' || name FROM repo_meta`)
	it, _ := f.itemNow(t, f.change, review.SendPublish)
	push, _ := f.itemNow(t, f.change, review.SendPush)
	s := review.SendSeen{ChangeID: review.ChangeID(f.change), Item: review.SendPublish, Digest: review.SeenDigest(it)}
	other := s
	other.ChangeID = "chg_other"
	for name, sig := range map[string]string{
		"none":                "",
		"not hex":             "zz",
		"the approvals' key":  mac(testApprovalKey, review.SeenMessage(repo, s)),
		"the links' key":      mac(testLinkKey, review.SeenMessage(repo, s)),
		"another repository":  mac(testSeenKey, review.SeenMessage("octo/other", s)),
		"another change's":    mac(testSeenKey, review.SeenMessage(repo, other)),
		"the digest's itself": mac(testSeenKey, []byte(s.Digest)),
	} {
		f.sql(t, `UPDATE send_seen SET mac = ?`, sig)
		f.wantSaw(t, name, review.SendPublish, false)
	}
	f.sql(t, `UPDATE send_seen SET mac = ?`, good)
	f.wantSaw(t, "the good one", review.SendPublish, true)
	// Copied to another item, with its digest or that item's.
	for _, d := range []string{s.Digest, review.SeenDigest(push)} {
		f.sql(t, `INSERT OR REPLACE INTO send_seen SELECT change_id, 'push', ?, seen_at, mac FROM send_seen WHERE item = 'publish'`, d)
		f.wantSaw(t, "copied", review.SendPush, false)
	}
	// An agent's text put in the store with the digest changed to match.
	f.sql(t, `UPDATE changes SET body = 'forged'`)
	forged, _ := f.itemNow(t, f.change, review.SendPublish)
	f.sql(t, `UPDATE send_seen SET digest = ? WHERE item = 'publish'`, review.SeenDigest(forged))
	f.wantSaw(t, "forged", review.SendPublish, false)
	// The same record in the store of another repository.
	f.sql(t, `UPDATE changes SET body = ?`, "a.go の 2 行目")
	f.sql(t, `UPDATE send_seen SET digest = ? WHERE item = 'publish'`, s.Digest)
	f.wantSaw(t, "as it was", review.SendPublish, true)
	f.sql(t, `UPDATE repo_meta SET name = 'other'`)
	f.wantSaw(t, "in another repository", review.SendPublish, false)
}

// A reply is seen when the user accepts it as shown or writes it, not when an agent says
// the user wrote it; sent, its record goes.
func TestSendSeenReplies(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	name := review.ThreadItemName(review.ThreadID(line.ID))
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "提案です"); err != nil {
		t.Fatal(err)
	}
	f.wantSaw(t, "proposed", name, false)
	f.sql(t, `UPDATE gh_replies SET written_by = 'user:tui', accepted_at = updated_at`)
	f.wantSaw(t, "said to be the user's", name, false)
	f.sql(t, `UPDATE gh_replies SET written_by = ?, accepted_at = NULL`, string(pubMCP))
	if _, err := f.review.AcceptSeen(ctx, pubUser, line.ID, "提案です", 1); err != nil {
		t.Fatal(err)
	}
	f.wantSaw(t, "accepted", name, true)
	f.sql(t, `UPDATE gh_replies SET body = '提案です。'`)
	f.wantSaw(t, "rewritten in the store", name, false)
	if _, err := f.review.DraftReply(ctx, pubUser, line.ID, "自分で書いた"); err != nil {
		t.Fatal(err)
	}
	f.wantSaw(t, "written", name, true)
	node := f.query1(t, `SELECT gh_node_id FROM threads WHERE id = ?`, line.ID)
	f.sql(t, `UPDATE threads SET gh_node_id = 'PRRT_else' WHERE id = ?`, line.ID)
	f.wantSaw(t, "to another thread", name, false)
	f.sql(t, `UPDATE threads SET gh_node_id = ? WHERE id = ?`, node, line.ID)
	f.wantSaw(t, "to its own again", name, true)
}

// Without a key the write goes through, and nothing counts as seen.
func TestSendSeenNoKey(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	f.review.seen = fakeSeen{err: errors.New("no key")}
	title, body := "t", "b"
	if _, err := f.review.UpdateDescription(context.Background(), pubUser, "", f.change, &title, &body); err != nil {
		t.Fatal(err)
	}
	f.wantSaw(t, "no key", review.SendPublish, false)
	it, _ := f.itemNow(t, f.change, review.SendPublish)
	if err := f.review.MarkSendSeen(context.Background(), pubUser, f.change, review.SendPublish, review.SeenDigest(it)); err == nil {
		t.Error("marked without a key")
	}
	f.review.seen = nil
	if _, err := f.review.UpdateDescription(context.Background(), pubUser, "", f.change, &title, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.review.MarkSendSeen(context.Background(), pubUser, f.change, review.SendPublish, review.SeenDigest(it)); !errors.Is(err, errNoSeenSigner) {
		t.Errorf("no signer: %v", err)
	}
}

// The title and body are one thing to send: the user's writing of one does not say that an
// agent's other one was read.
func TestSendSeenTexts(t *testing.T) {
	t.Parallel()
	title, title2, body, theirs := "題", "題 2", "本文", "agent の本文"
	put := func(f *sendFix, by actor.Actor, title, body *string) {
		t.Helper()
		var err error
		if by == pubUser {
			_, err = f.review.SaveDescription(context.Background(), by, "", f.change, title, body, f.textsShown(t))
		} else {
			_, err = f.review.UpdateDescription(context.Background(), by, "", f.change, title, body)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	for name, f := range map[review.SendItemName]*sendFix{review.SendPublish: newSendFix(t), review.SendEdit: editable(t)} {
		put(f, pubAgent, nil, &theirs)
		f.wantSaw(t, "the agent's", name, false)
		put(f, pubUser, &title, nil)
		f.wantSaw(t, "the title alone", name, false)
		put(f, pubUser, &title, &body)
		f.wantSaw(t, "both", name, true)
		put(f, pubUser, &title2, nil)
		f.wantSaw(t, "the title of what was seen", name, true)
		if name == review.SendPublish { // (an agent replaces no rewrite of the user's)
			put(f, pubAgent, nil, &theirs)
			f.wantSaw(t, "the agent's again", name, false)
		}
	}
	// A title alone, where nothing else is changed.
	f := editable(t)
	put(f, pubUser, &title, nil)
	f.wantSaw(t, "a title alone", review.SendEdit, true)
	f.setGH("GitHub の題", f.ghBody())
	f.syncPR(t)
	f.wantSaw(t, "GitHub's title moved", review.SendEdit, false)
}

// textsShown is what the input of the change's title and body opens on now.
func (f *sendFix) textsShown(t *testing.T) (s TextsShown) {
	t.Helper()
	if err := (testStore{f.st}).View(context.Background(), func(tx ReadTx) error {
		c, err := tx.Change(review.ChangeID(f.change))
		if err != nil {
			return err
		}
		snap, _, err := tx.PRSnapshot(c.ID)
		s = TextsShown{Base: c.BaseBranch, Head: c.HeadBranch, Title: snap.Title, Body: review.CanonBody(snap.Body)}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return s
}

// What changed under the input while it was open was not shown: the texts are written, and
// not recorded as seen.
func TestSendSeenMovedUnderTheInput(t *testing.T) {
	t.Parallel()
	title, body := "題", "本文"
	for name, c := range map[review.SendItemName]struct {
		f    *sendFix
		move func(f *sendFix)
	}{
		review.SendPublish: {newSendFix(t), func(f *sendFix) { f.sql(t, `UPDATE changes SET base_branch = 'release'`) }},
		review.SendEdit: {editable(t), func(f *sendFix) {
			f.setGH(f.ghTitle(), "ほかの人が直した本文")
			f.syncPR(t)
		}},
	} {
		shown := c.f.textsShown(t)
		c.move(c.f)
		if _, err := c.f.review.SaveDescription(context.Background(), pubUser, "", c.f.change, &title, &body, shown); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		c.f.wantSaw(t, "moved under the input", name, false)
		if _, err := c.f.review.SaveDescription(context.Background(), pubUser, "", c.f.change, &title, &body, c.f.textsShown(t)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		c.f.wantSaw(t, "saved on what is there", name, true)
	}
}

// A rewrite seen of one of the title and body does not stand for the other, moved on GitHub
// under the input.
func TestSendSeenOtherTextMoved(t *testing.T) {
	t.Parallel()
	title, body := "題", "本文"
	for _, titleFirst := range []bool{true, false} {
		f := editable(t)
		first, move := [2]*string{&title, nil}, func() { f.setGH(f.ghTitle(), "ほかの人が直した本文") }
		if !titleFirst {
			first, move = [2]*string{nil, &body}, func() { f.setGH("ほかの人が直した題", f.ghBody()) }
		}
		save := func(title, body *string, shown TextsShown) {
			t.Helper()
			if _, err := f.review.SaveDescription(context.Background(), pubUser, "", f.change, title, body, shown); err != nil {
				t.Fatal(err)
			}
		}
		save(first[0], first[1], f.textsShown(t))
		f.wantSaw(t, "the first", review.SendEdit, true)
		shown := f.textsShown(t)
		move()
		f.syncPR(t)
		f.wantSaw(t, "the other moved", review.SendEdit, true) // it is no part of what is sent
		save(&title, &body, shown)
		f.wantSaw(t, "both, on the old one", review.SendEdit, false)
	}
}

// A draft accepted while its line had moved is left to be seen again.
func TestSendSeenLineMoved(t *testing.T) {
	t.Parallel()
	w, id, th := drafted(t)
	w.sql(t, `UPDATE threads SET cur_line = 2, cur_start_line = 2 WHERE id = ?`, th)
	if _, err := w.review.AcceptSeen(context.Background(), pubUser, th, "名前が分かりにくい", 1); err != nil {
		t.Fatal(err)
	}
	if w.saw(t, id, review.ThreadItemName(review.ThreadID(th))) {
		t.Error("a line that moved is seen")
	}
}

// A rewrite accepted from its difference says nothing of an agent's proposal under it; over
// GitHub's own texts, the difference is all that is sent.
func TestSendSeenRewriteOfPR(t *testing.T) {
	t.Parallel()
	for _, under := range []bool{true, false} {
		f := editable(t)
		text := strings.Repeat("行\n", 40)
		f.setGH(f.ghTitle(), text)
		f.syncPR(t)
		if under {
			b := strings.Repeat("行\n", 20) + "agent の文\n" + strings.Repeat("行\n", 19)
			f.propose(t, pubAgent, nil, &b)
		}
		id := f.aboutBody(t, 0, 1)
		_, now, _ := f.texts(t)
		f.draftBody(t, id, "1 行目だけ", "一"+strings.TrimPrefix(now, "行"))
		if _, err := f.review.AcceptRewrite(context.Background(), pubUser, "", id, f.seenRewrite(t, id)); err != nil {
			t.Fatal(err)
		}
		f.wantSaw(t, "a proposal under it", review.SendEdit, !under)
	}
}

// Accepting the agent's rewrite as shown is seeing it.
func TestSendSeenRewrite(t *testing.T) {
	t.Parallel()
	f, id := rewriteFix(t)
	f.markSeen(t, review.SendPublish)
	f.draftBody(t, id, "短くした", "一\n三")
	f.wantSaw(t, "drafted", review.SendPublish, true) // the body is not written yet
	if _, err := f.review.AcceptRewrite(context.Background(), pubUser, "", id, f.seenRewrite(t, id)); err != nil {
		t.Fatal(err)
	}
	f.wantSaw(t, "accepted", review.SendPublish, true)

	f, id = rewriteFix(t)
	f.draftBody(t, id, "短くした", "一\n三")
	if _, err := f.review.AcceptRewrite(context.Background(), pubUser, "", id, f.seenRewrite(t, id)); err != nil {
		t.Fatal(err)
	}
	f.wantSaw(t, "the title not read", review.SendPublish, false)
}

// An artifact the user saves is seen, an agent's is not; what it replaces is a part of it.
// Once put, the record goes.
func TestSendSeenArtifact(t *testing.T) {
	t.Parallel()
	f := artable(t)
	name := review.ArtifactItemName("report")
	f.proposeArt(t, pubAgent, "report", artBody)
	f.wantSaw(t, "the agent's", name, false)
	f.proposeArt(t, pubUser, "report", artBody)
	f.wantSaw(t, "the user's", name, true)
	f.approveArt(t, "report")
	f.send(t)
	if n := f.countRows(t, `SELECT count(*) FROM send_seen WHERE item = ?`, string(name)); n != 0 {
		t.Errorf("%d records after it was put", n)
	}
	f.proposeArt(t, pubUser, "report", artBody+"more\n")
	f.wantSaw(t, "the next, over one the input does not show", name, false)
	f.markSeen(t, name)
	f.proposeArt(t, pubUser, "report", artBody+"more and more\n")
	f.wantSaw(t, "over the one seen", name, true)
	f.sql(t, `UPDATE pr_artifacts SET body_sha = ?`, strings.Repeat("0", 64))
	f.wantSaw(t, "over another", name, false)
}

// The records of what was sent go with it.
func TestSendSeenDropped(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	for _, n := range []review.SendItemName{review.SendPublish, review.SendPush, review.SendPushRuns} {
		f.markSeen(t, n)
	}
	f.published(t)
	if n := f.countRows(t, `SELECT count(*) FROM send_seen`); n != 0 {
		t.Errorf("%d records after publishing", n)
	}
	f.syncPR(t)
	title := "次の題"
	f.propose(t, pubUser, &title, nil)
	f.approveEdit(t)
	f.send(t)
	if n := f.countRows(t, `SELECT count(*) FROM send_seen`); n != 0 {
		t.Errorf("%d records after the rewrite", n)
	}
}

// The review of another person's pull request: its lines, body and kind.
func TestSendSeenReview(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, th := drafted(t)
	line := review.ThreadItemName(review.ThreadID(th))
	if w.saw(t, id, line) {
		t.Error("the agent's line is seen")
	}
	if _, err := w.review.AcceptSeen(ctx, pubUser, th, "名前が分かりにくい", 1); err != nil {
		t.Fatal(err)
	}
	mine, _, err := w.review.DraftReplyAt(ctx, pubUser, DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: "自分の"})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []review.SendItemName{line, review.ThreadItemName(mine.ID)} {
		if !w.saw(t, id, n) {
			t.Errorf("%s is not seen", n)
		}
	}
	w.approveLine(t, id, "")
	w.send(t)
	if n := w.countRows(t, `SELECT count(*) FROM send_seen WHERE item = ?`, string(line)); n != 0 {
		t.Errorf("%d records of the line sent", n)
	}
	if _, ok := w.itemNow(t, id, review.SendPush); ok {
		t.Error("a push of another person's pull request")
	}
}
