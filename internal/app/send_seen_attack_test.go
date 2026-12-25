package app

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
)

// Attacks on the records of what the user saw (#419): who writes them, that they are
// written with the thing they are of, and when they go.

func (f *sendFix) seenRows(t *testing.T, name review.SendItemName) int {
	t.Helper()
	return f.countRows(t, `SELECT count(*) FROM send_seen WHERE item = ?`, string(name))
}

func (f *sendFix) allSeenRows(t *testing.T) int {
	t.Helper()
	return f.countRows(t, `SELECT count(*) FROM send_seen`)
}

// seenStore fails the writes of the records, as a full disk would.
type seenStore struct {
	testStore
	put, del bool
}

func (a seenStore) Update(ctx context.Context, fn func(Tx) error) error {
	return a.s.Update(ctx, func(t *store.Tx) error { return fn(&seenTx{Tx: t, put: a.put, del: a.del}) })
}

type seenTx struct {
	Tx
	put, del bool
}

var errSeenWrite = errors.New("the record cannot be written")

func (x *seenTx) PutSendSeen(s review.SendSeen) error {
	if x.put {
		return errSeenWrite
	}
	return x.Tx.PutSendSeen(s)
}

func (x *seenTx) DeleteSendSeen(id review.ChangeID, item review.SendItemName) error {
	if x.del {
		return errSeenWrite
	}
	return x.Tx.DeleteSendSeen(id, item)
}

// The agents' face has no way to the records.
func TestAttackSendSeenNotOnAgentFace(t *testing.T) {
	t.Parallel()
	for _, face := range []reflect.Type{
		reflect.TypeFor[AgentReview](), reflect.TypeFor[AgentQuery](), reflect.TypeFor[AgentSync](),
	} {
		for i := range face.NumMethod() {
			if n := face.Method(i).Name; strings.Contains(n, "SendSeen") {
				t.Errorf("%s has %s", face, n)
			}
		}
	}
}

// Nothing an agent writes of what is to be sent makes a record.
func TestAttackSendSeenAgentWrites(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	before := f.allSeenRows(t)
	title, body := "agent の題", "agent の本文"
	for _, by := range []actor.Actor{pubAgent, pubMCP} {
		if _, err := f.review.DraftReply(ctx, by, line.ID, "案 "+string(by)); err != nil {
			t.Fatal(err)
		}
		if _, err := f.review.UpdateDescription(ctx, by, "", f.change, &title, &body); err != nil {
			t.Fatal(err)
		}
		f.proposeArt(t, by, "report", artBody)
	}
	if n := f.allSeenRows(t); n != before {
		t.Errorf("agents made %d records", n-before)
	}

	w, id, _ := drafted(t)
	if _, err := w.review.ProposeReview(ctx, pubAgent, "", id, ProposeReviewInput{Event: "APPROVE", Reason: "r", Body: "総評"}); err != nil {
		t.Fatal(err)
	}
	if n := w.allSeenRows(t); n != 0 {
		t.Errorf("agent's review made %d records", n)
	}
}

// The user's editing of an agent's proposal, its own line draft and the body of the review
// are seen; a verdict rewritten by the agent is not.
func TestAttackSendSeenTheirsWrites(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, th := drafted(t)
	line := review.ThreadItemName(review.ThreadID(th))
	if _, err := w.review.EditAccept(ctx, pubUser, th, "直した指摘", 1); err != nil {
		t.Fatal(err)
	}
	if !w.saw(t, id, line) {
		t.Error("the edited line draft is not seen")
	}
	if _, err := w.review.ProposeReview(ctx, pubAgent, "", id, ProposeReviewInput{Event: "APPROVE", Reason: "r", Body: "総評"}); err != nil {
		t.Fatal(err)
	}
	if w.saw(t, id, review.SendReview) || w.saw(t, id, review.SendVerdict) {
		t.Error("the agent's review is seen")
	}
	it, _ := w.itemNow(t, id, review.SendVerdict)
	if err := w.review.MarkSendSeen(ctx, pubUser, id, review.SendVerdict, review.SeenDigest(it)); err != nil {
		t.Fatal(err)
	}
	conv := w.query1(t, `SELECT id FROM threads WHERE gh_subject = 'conversation'`)
	if _, err := w.review.DraftReply(ctx, pubUser, conv, "自分の総評"); err != nil {
		t.Fatal(err)
	}
	if !w.saw(t, id, review.SendReview) {
		t.Error("the user's review body is not seen")
	}
	if n := w.seenRows(t, review.ThreadItemName(review.ThreadID(conv))); n != 0 {
		t.Errorf("the review's body is recorded as a thread's: %d", n)
	}
	if _, err := w.review.ProposeReview(ctx, pubAgent, "", id, ProposeReviewInput{Event: "REQUEST_CHANGES", Reason: "r"}); err != nil {
		t.Fatal(err)
	}
	if w.saw(t, id, review.SendVerdict) {
		t.Error("another verdict is seen")
	}
	if err := w.review.MarkSendSeen(ctx, pubUser, id, review.SendVerdict, review.SeenDigest(it)); !errors.Is(err, ErrChanged) {
		t.Errorf("marking the verdict shown before: %v", err)
	}
}

// The user's editing of a rewrite is seen when both texts were the user's to read.
func TestAttackSendSeenEditRewrite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := rewriteFix(t)
	f.markSeen(t, review.SendPublish)
	f.draftBody(t, id, "短くした", "一\n三")
	if _, err := f.review.EditRewrite(ctx, pubUser, "", id, f.seenRewrite(t, id), "題", "利用者の本文"); err != nil {
		t.Fatal(err)
	}
	f.wantSaw(t, "edited", review.SendPublish, true)
}

// What runs on a push changing takes the record away.
func TestAttackSendSeenPushRuns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.git.runs = aPushRun()
	it, _ := f.itemNow(t, f.change, review.SendPushRuns)
	f.markSeen(t, review.SendPushRuns)
	more := aPushRun()
	more = append(more, more...)
	f.git.runs = more
	f.wantSaw(t, "another hook", review.SendPushRuns, false)
	if err := f.review.MarkSendSeen(ctx, pubUser, f.change, review.SendPushRuns, review.SeenDigest(it)); !errors.Is(err, ErrChanged) {
		t.Errorf("marking what was shown before: %v", err)
	}
	// Not readable: nothing is recorded, and the writing of texts does not need it.
	f.git.runsErr = errors.New("unreadable")
	if err := f.review.MarkSendSeen(ctx, pubUser, f.change, review.SendPushRuns, review.SeenDigest(it)); err == nil {
		t.Error("marked what cannot be read")
	}
	title, body := "t", "b"
	if _, err := f.review.SaveDescription(ctx, pubUser, "", f.change, &title, &body, f.textsShown(t)); err != nil {
		t.Fatal(err)
	}
	f.wantSaw(t, "texts", review.SendPublish, true)
}

// A record and the write it is of go in together or not at all.
func TestAttackSendSeenSameTx(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "案"); err != nil {
		t.Fatal(err)
	}
	real := f.review.store
	f.review.store = seenStore{testStore: testStore{f.st}, put: true}
	dump := func() string {
		return f.query1(t, `SELECT group_concat(body || '|' || written_by || '|' || coalesce(accepted_at, '-'), ';') FROM gh_replies`)
	}
	was := dump()
	if _, err := f.review.AcceptSeen(ctx, pubUser, line.ID, "案", 1); !errors.Is(err, errSeenWrite) {
		t.Errorf("accept: %v", err)
	}
	if _, err := f.review.EditAccept(ctx, pubUser, line.ID, "直した", 1); !errors.Is(err, errSeenWrite) {
		t.Errorf("edit: %v", err)
	}
	if _, err := f.review.DraftReply(ctx, pubUser, line.ID, "自分の"); !errors.Is(err, errSeenWrite) {
		t.Errorf("draft: %v", err)
	}
	if got := dump(); got != was {
		t.Errorf("the draft was written without its record: %q, was %q", got, was)
	}
	title, body := "次の題", "次の本文"
	edits := f.countRows(t, `SELECT count(*) FROM pr_edits`)
	if _, err := f.review.SaveDescription(ctx, pubUser, "", f.change, &title, &body, f.textsShown(t)); !errors.Is(err, errSeenWrite) {
		t.Errorf("texts: %v", err)
	}
	if n := f.countRows(t, `SELECT count(*) FROM pr_edits`); n != edits {
		t.Errorf("the rewrite was written without its record")
	}
	f.review.store = real
}

// A record that cannot be taken away stops the operation being recorded done.
func TestAttackSendSeenDropSameTx(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.markSeen(t, review.SendPublish)
	f.markSeen(t, review.SendPush)
	f.approve(t)
	f.reopen(t)
	f.publish.out.store = seenStore{testStore: testStore{f.st}, del: true}
	if _, err := f.publish.Send(ctx); !errors.Is(err, errSeenWrite) {
		t.Errorf("send: %v (%s)", err, f.states(t))
	}
	if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE kind = 'push' AND state = 'done'`); n != 0 {
		t.Error("done with its record left")
	}
}

// Sent, a reply's record goes; refused or unsure, it stays.
func TestAttackSendSeenReplySent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, c := range map[string]struct {
		hurt func(f *sendFix)
		left int
	}{
		"sent":    {func(*sendFix) {}, 0},
		"refused": {func(f *sendFix) { r := refused("no"); f.hub.fail("AddThreadReply", &r) }, 1},
		"lost":    {func(f *sendFix) { f.hub.cutAfter("AddThreadReply", 1) }, 1},
	} {
		f, line, _ := fixed(t)
		item := review.ThreadItemName(review.ThreadID(line.ID))
		if _, err := f.review.DraftReply(ctx, pubUser, line.ID, "自分で"); err != nil {
			t.Fatal(err)
		}
		f.approveRespond(t, false)
		c.hurt(f)
		f.send(t)
		if n := f.seenRows(t, item); n != c.left {
			t.Errorf("%s: %d records (%s)", name, n, f.states(t))
		}
	}
}

// A push refused keeps its record.
func TestAttackSendSeenPushRefused(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	f.markSeen(t, review.SendPush)
	f.approve(t)
	f.remote.on("Push", func(outbox.Op) (outbox.Report, bool) { return refused("no"), true })
	f.send(t)
	if n := f.seenRows(t, review.SendPush); n != 1 {
		t.Errorf("%d records of a push refused (%s)", n, f.states(t))
	}
}

// A comment on one's own conversation, sent, and one stacked on the pending review.
func TestAttackSendSeenCommentAndPending(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, pending := range map[string]bool{"at once": false, "pending": true} {
		f, line, _ := fixed(t)
		conv := f.convThread(t)
		items := []review.SendItemName{review.ThreadItemName(review.ThreadID(line.ID)), review.ThreadItemName(review.ThreadID(conv.ID))}
		for i, id := range []string{line.ID, conv.ID} {
			if _, err := f.review.DraftReply(ctx, pubUser, id, "返事"); err != nil {
				t.Fatal(err)
			}
			f.wantSaw(t, name, items[i], true)
		}
		if pending {
			f.approvePending(t, false)
		} else {
			f.approveRespond(t, false)
		}
		f.send(t)
		for _, it := range items {
			if n := f.seenRows(t, it); n != 0 {
				t.Errorf("%s: %s left %d (%s)", name, it, n, f.states(t))
			}
		}
	}
}

// The review submitted takes the records of its lines, body and kind.
func TestAttackSendSeenReviewSubmitted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, th := drafted(t)
	if _, err := w.review.AcceptSeen(ctx, pubUser, th, "名前が分かりにくい", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := w.review.ProposeReview(ctx, pubAgent, "", id, ProposeReviewInput{Event: "COMMENT", Reason: "r", Body: "総評"}); err != nil {
		t.Fatal(err)
	}
	conv := w.query1(t, `SELECT id FROM threads WHERE gh_subject = 'conversation'`)
	if _, err := w.review.EditAccept(ctx, pubUser, conv, "総評 2", 1); err != nil {
		t.Fatal(err)
	}
	it, _ := w.itemNow(t, id, review.SendVerdict)
	if err := w.review.MarkSendSeen(ctx, pubUser, id, review.SendVerdict, review.SeenDigest(it)); err != nil {
		t.Fatal(err)
	}
	if n := w.allSeenRows(t); n != 3 {
		t.Fatalf("%d records before", n)
	}
	w.approveLine(t, id, "")
	w.send(t)
	if n := w.allSeenRows(t); n != 0 {
		t.Errorf("%d records after the review", n)
	}
}

// A stack done takes the records of every layer's push and pull request.
func TestAttackSendSeenStackDropped(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	ids := []string{f.change}
	f.git.setBranch("feat/y", f.git.oid("feat/x"))
	f.git.commit("feat/y", "add y")
	c, err := f.review.StartReview(ctx, pubAgent, StartInput{Head: "feat/y", Base: "feat/x", Title: "変更 y"})
	if err != nil {
		t.Fatal(err)
	}
	ids = append(ids, string(c.ID))
	o := outbox.Op{Kind: outbox.KindPublishStack, PublishStack: &outbox.PublishStackPayload{}}
	for _, id := range ids {
		f.change = id
		f.markSeen(t, review.SendPublish)
		f.markSeen(t, review.SendPush)
		o.PublishStack.Layers = append(o.PublishStack.Layers, outbox.PublishLayer{ChangeID: id})
	}
	f.sql(t, `UPDATE changes SET state = 'published'`)
	if err := (testStore{f.st}).Update(ctx, func(tx Tx) error { return dropSendSeen(ctx, tx, o) }); err != nil {
		t.Fatal(err)
	}
	if n := f.allSeenRows(t); n != 0 {
		t.Errorf("%d records after the stack", n)
	}
}

// What is put while another of the name is being sent keeps its record.
func TestAttackSendSeenPutMeanwhile(t *testing.T) {
	t.Parallel()
	f := artable(t)
	name := review.ArtifactItemName("report")
	f.proposeArt(t, pubUser, "report", artBody)
	f.approveArt(t, "report")
	f.proposeArt(t, pubUser, "report", artBody+"next\n")
	f.send(t)
	if n := f.seenRows(t, name); n != 1 {
		t.Errorf("artifact: %d records (%s)", n, f.states(t))
	}
}

// Two processes mark while an agent rewrites: a record never stands for what was not shown.
func TestAttackSendSeenConcurrent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	first := f.review
	f.reopen(t)
	second := f.review
	it, _ := f.itemNow(t, f.change, review.SendPublish)
	shown := review.SeenDigest(it)
	rewritten := "agent が後から書いた本文"
	var wg sync.WaitGroup
	for _, rv := range []*Review{first, second, first, second} {
		wg.Go(func() {
			err := rv.MarkSendSeen(ctx, pubUser, f.change, review.SendPublish, shown)
			if err != nil && !errors.Is(err, ErrChanged) {
				t.Errorf("mark: %v", err)
			}
		})
	}
	wg.Go(func() {
		if _, err := second.UpdateDescription(ctx, pubAgent, "", f.change, nil, &rewritten); err != nil {
			t.Errorf("rewrite: %v", err)
		}
	})
	wg.Wait()
	if n := f.allSeenRows(t); n > 1 {
		t.Errorf("%d records", n)
	}
	f.wantSaw(t, "after the rewrite", review.SendPublish, false)
}

// The longest reply, with control characters, is recorded as it is read back; one too long
// writes nothing.
func TestAttackSendSeenLongBody(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	name := review.ThreadItemName(review.ThreadID(line.ID))
	if _, err := f.review.DraftReply(ctx, pubUser, line.ID, strings.Repeat("a", review.MaxReplyBytes+1)); err == nil {
		t.Fatal("too long a reply was taken")
	}
	if n := f.allSeenRows(t); n != 0 {
		t.Errorf("%d records of a refused reply", n)
	}
	head := "\x1b[2J‮"
	body := head + strings.Repeat("a", review.MaxReplyBytes-len(head))
	if _, err := f.review.DraftReply(ctx, pubUser, line.ID, body); err == nil {
		f.wantSaw(t, "longest", name, true)
	} else if n := f.allSeenRows(t); n != 0 {
		t.Errorf("%d records of a refused reply: %v", n, err)
	}
}
