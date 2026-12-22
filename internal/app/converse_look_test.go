package app

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// What list_messages' wait reads while it waits (#273).

// viewCountStore counts the readings of a whole change (loadView reads the comments of all
// its threads).
type viewCountStore struct {
	testStore
	views *atomic.Int64
}

type viewCountTx struct {
	ReadTx
	views *atomic.Int64
}

func (t viewCountTx) CommentsOfChange(id review.ChangeID) ([]review.Comment, error) {
	t.views.Add(1)
	return t.ReadTx.CommentsOfChange(id)
}

func (s viewCountStore) View(ctx context.Context, fn func(ReadTx) error) error {
	return s.testStore.View(ctx, func(tx ReadTx) error { return fn(viewCountTx{tx, s.views}) })
}

// The wait reads the whole change when it starts and when it ends, and not on the writes
// between that are no word to it; the word after them still ends it.
func TestWaitMessagesReadsTheChangeOnlyForAWord(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	th, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "一つ目", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "二つ目"})
	if err != nil {
		t.Fatal(err)
	}
	views := &atomic.Int64{}
	q := *f.query
	q.store, q.waitPoll = viewCountStore{testStore{f.st}, views}, 20*time.Millisecond
	ch := make(chan waitAnswer, 1)
	go func() {
		res, err := q.WaitThreadMessages(ctx, pubMCP, f.change, string(th.ID), "", 20*time.Second)
		ch <- waitAnswer{res, err}
	}()
	waitUntil := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal(what)
			}
		}
	}
	waitUntil("the wait did not start", func() bool { return views.Load() == 1 })
	for range 3 {
		f.say(t, "agent", "agent の発言")
		if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: string(other.ID), Body: "別のスレッド"}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(60 * time.Millisecond)
	}
	if n := views.Load(); n != 1 {
		t.Errorf("the whole change was read %d times before a word, want 1", n)
	}
	said, err := f.review.Say(ctx, pubUser, SayInput{Thread: string(th.ID), Body: "このスレッド"})
	if err != nil {
		t.Fatal(err)
	}
	a := <-ch
	if a.err != nil || a.res.Status != readmodel.MessagesSaid || a.res.Cursor != said.ID {
		t.Fatalf("the word: %+v %v", a.res, a.err)
	}
}

// A word on a thread the agent does not reach yet ends its wait once the thread is handed to
// it: nothing new is said then, only the thread's state moves.
func TestWaitMessagesThreadShownLater(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	first := f.say(t, "agent", "待ちます")
	f.exec(t, `INSERT INTO agent_messages (id, change_id, author, kind, body, thread_id, created_at)
		VALUES ('msg_01J00000000000000000000HX3', '`+f.change+`', 'user:tui', 'say', '見せる前の質問', '`+line.ID+`', '2031-05-05T12:00:01Z')`)
	ch := f.waitAsync(first.ID, 20*time.Second)
	time.Sleep(300 * time.Millisecond)
	select {
	case a := <-ch:
		t.Fatalf("woke before the thread was handed over: %+v %v", a.res, a.err)
	default:
	}
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	a := <-ch
	if a.err != nil || a.res.Status != readmodel.MessagesSaid {
		t.Fatalf("after the hand-off: %+v %v", a.res, a.err)
	}
	found := false
	for _, m := range a.res.Messages {
		found = found || m.Body.String() == "見せる前の質問"
	}
	if !found {
		t.Errorf("the word is not among %+v", a.res.Messages)
	}
}

// saidTo tells the same as the whole reading (scopeOf, then userSpoke), for every kind of
// thread, writer and record.
func TestSaidToAsTheWholeReading(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	if _, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "下書き", Path: "a.go", Line: 2}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "話"}); err != nil {
		t.Fatal(err)
	}
	check := func(when string) (reached, not int) {
		t.Helper()
		if err := (testStore{f.st}).View(ctx, func(tx ReadTx) error {
			id := review.ChangeID(f.change)
			ths, err := tx.Threads(id)
			if err != nil {
				return err
			}
			refs := []review.ThreadID{"", "th_01J0000000000000000000ZZZZ"}
			for _, th := range ths {
				refs = append(refs, th.ID)
			}
			for _, viewer := range []actor.Actor{pubMCP, pubAgent, pubUser} {
				sc, err := scopeOf(tx, viewer, id, "")
				if err != nil {
					return err
				}
				for _, ref := range refs {
					for _, m := range []review.Message{
						{Author: pubUser, Kind: review.MessageSay}, {Author: pubUser, Kind: review.MessageRequest},
						{Author: actor.UserAuto, Kind: review.MessageRequest}, {Author: pubMCP, Kind: review.MessageSay},
						{Author: pubMCP, Kind: review.MessageAccepted, ProposalKind: review.ProposalPlan},
						{Author: pubMCP, Kind: review.MessageAccepted, ProposalKind: review.ProposalReply},
						{Author: "agent:ask", Kind: review.MessageSay},
					} {
						m.ThreadID = ref
						mine, _ := sc.of([]review.Message{m})
						want := userSpoke(mine)
						got, err := saidTo(tx, viewer, id, "", []review.Message{m})
						if err != nil || got != want {
							t.Errorf("%s: %s, %s of %s on %q: %v %v, want %v", when, viewer, m.Kind, m.Author, ref, got, err, want)
						}
						if ref != "" && viewer == pubMCP && m.Kind == review.MessageSay && m.Author == pubUser {
							if got {
								reached++
							} else {
								not++
							}
						}
					}
					if ref == "" {
						continue
					}
					_, werr := scopeOf(tx, viewer, id, string(ref))
					_, gerr := saidTo(tx, viewer, id, ref, nil)
					if (werr == nil) != (gerr == nil) {
						t.Errorf("%s: %s waiting on %q: %v, want %v", when, viewer, ref, gerr, werr)
					}
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return reached, not
	}
	r1, n1 := check("before the hand-off")
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	r2, _ := check("handed off")
	if r1 == 0 || n1 < 2 || r2 <= r1 {
		t.Errorf("the threads tell nothing apart: reached %d, not %d, then %d", r1, n1, r2)
	}
}
