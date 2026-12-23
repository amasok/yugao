package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The mark of a sending (openspec/changes/chrome-ask design.md 2.5): the same words sent again
// with it are one message, another text is refused.

const (
	markA = "00112233445566778899aabbccddeeff"
	markB = "ffeeddccbbaa99887766554433221100"
)

func TestSendMarkForm(t *testing.T) {
	t.Parallel()
	id, err := markedMessageID(markA)
	if err != nil || !review.ValidID(review.PrefixMessage, id) {
		t.Fatalf("id = %q, %v", id, err)
	}
	if other, _ := markedMessageID(markB); other == id {
		t.Error("two marks, one id")
	}
	ctx := context.Background()
	f := newSendFix(t)
	for _, bad := range []string{"x", markA[1:], markA + "0", strings.ToUpper(markA), strings.Repeat("g", 32), strings.Repeat("あ", 11)[:32]} {
		if _, err := f.review.Say(ctx, pubUser, SayInput{Change: f.change, Body: "x", Mark: bad}); !errors.Is(err, ErrSendMark) {
			t.Errorf("%q: %v", bad, err)
		}
		if _, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "x", Mark: bad}); !errors.Is(err, ErrSendMark) {
			t.Errorf("start %q: %v", bad, err)
		}
	}
	if _, err := f.review.Say(ctx, pubMCP, SayInput{Change: f.change, Body: "x", Mark: markA}); !errors.Is(err, actor.ErrUserOnly) {
		t.Errorf("an agent's mark: %v", err)
	}
	if n := f.query1(t, `SELECT count(*) FROM agent_messages`); n != "0" {
		t.Errorf("%s messages", n)
	}
}

func TestStartThreadSentAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t, changedLine("b.go"))
	id := w.start(t)
	in := CommentInput{Change: id, Path: "b.go", Line: 2, Body: "なぜ?\x1b[31m", Mark: markA}
	th, m, err := w.review.StartThread(ctx, actor.UserChrome, in)
	if err != nil {
		t.Fatal(err)
	}
	// Sent again after the head moved off the line: the first one's answer all the same.
	w.push(addedFile("c.go", 1))
	if _, err := w.sync.SyncPR(ctx, pubUser, id, SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	th2, m2, err := w.review.StartThread(ctx, actor.UserChrome, in)
	if err != nil || th2.ID != th.ID || m2.ID != m.ID || !th2.Question {
		t.Errorf("again = %s %s, %v; want %s %s", th2.ID, m2.ID, err, th.ID, m.ID)
	}
	edit := func(f func(*CommentInput)) CommentInput { c := in; f(&c); return c }
	for name, tc := range map[string]struct {
		by actor.Actor
		in CommentInput
	}{
		"another text":   {actor.UserChrome, edit(func(c *CommentInput) { c.Body = "別の文" })},
		"another line":   {actor.UserChrome, edit(func(c *CommentInput) { c.Line = 3 })},
		"another side":   {actor.UserChrome, edit(func(c *CommentInput) { c.Side = "LEFT" })},
		"another path":   {actor.UserChrome, edit(func(c *CommentInput) { c.Path = "c.go" })},
		"the whole":      {actor.UserChrome, edit(func(c *CommentInput) { c.Path, c.Line = "", 0 })},
		"another change": {actor.UserChrome, edit(func(c *CommentInput) { c.Change = w.change })},
		"another writer": {pubUser, in},
	} {
		if _, _, err := w.review.StartThread(ctx, tc.by, tc.in); !errors.Is(err, ErrSendMarkUsed) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := w.review.Say(ctx, actor.UserChrome, SayInput{Change: id, Body: in.Body, Mark: markA}); !errors.Is(err, ErrSendMarkUsed) {
		t.Errorf("said on the change: %v", err)
	}
	if n := w.query1(t, `SELECT (SELECT count(*) FROM threads WHERE question = 1) || '/' || (SELECT count(*) FROM agent_messages) || '/' ||
  (SELECT count(*) FROM events WHERE kind = 'user_message')`); n != "1/1/1" {
		t.Errorf("threads/messages/events = %s", n)
	}
}

func TestSaySentAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	th, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Path: "a.go", Line: 2, Body: "はじめ"})
	if err != nil {
		t.Fatal(err)
	}
	thread := string(th.ID)
	in := SayInput{Thread: thread, Body: "続き", Mark: markA}
	first, err := f.review.Say(ctx, pubUser, in)
	if err != nil {
		t.Fatal(err)
	}
	// Resolved meanwhile: sent again it does not open the thread.
	if _, err := f.review.Resolve(ctx, pubUser, thread); err != nil {
		t.Fatal(err)
	}
	if again, err := f.review.Say(ctx, pubUser, in); err != nil || again.ID != first.ID {
		t.Errorf("again = %+v, %v", again, err)
	}
	if st := f.query1(t, `SELECT state FROM threads WHERE id = ?`, thread); st != "resolved" {
		t.Errorf("state = %s", st)
	}
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: thread, Body: "違う", Mark: markA}); !errors.Is(err, ErrSendMarkUsed) {
		t.Errorf("another text: %v", err)
	}
	// Started at that place with the same words and mark: that word made no thread.
	if _, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Path: "a.go", Line: 2, Body: "続き", Mark: markA}); !errors.Is(err, ErrSendMarkUsed) {
		t.Errorf("started with a say's mark: %v", err)
	}
	// The same words with another mark are another message.
	in.Mark = markB
	if other, err := f.review.Say(ctx, pubUser, in); err != nil || other.ID == first.ID {
		t.Errorf("another mark = %+v, %v", other, err)
	}
	// On the change, with a line.
	whole := SayInput{Change: f.change, Path: "a.go", Line: 2, Body: "行のこと", Mark: strings.Repeat("c", 32)}
	a, err1 := f.review.Say(ctx, pubUser, whole)
	b, err2 := f.review.Say(ctx, pubUser, whole)
	if err1 != nil || err2 != nil || a.ID != b.ID {
		t.Errorf("on the change: %v %v, %s %s", err1, err2, a.ID, b.ID)
	}
	whole.Line = 1
	if _, err := f.review.Say(ctx, pubUser, whole); !errors.Is(err, ErrSendMarkUsed) {
		t.Errorf("another line: %v", err)
	}
}

// Sent at once from many places: one thread, one message, and every one gets its answer.
func TestSendMarkAtOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t, changedLine("b.go"))
	id := w.start(t)
	const n = 8
	threads, says := make([]string, n), make([]string, n)
	errs := make([]error, 2*n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			th, _, err := w.review.StartThread(ctx, actor.UserChrome, CommentInput{Change: id, Path: "b.go", Line: 2, Body: "なぜ?", Mark: markA})
			threads[i], errs[i] = string(th.ID), err
			if err != nil {
				return
			}
			m, err := w.review.Say(ctx, actor.UserChrome, SayInput{Thread: string(th.ID), Body: "もう 1 つ", Mark: markB})
			says[i], errs[n+i] = m.ID, err
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	for i := range n {
		if threads[i] != threads[0] || says[i] != says[0] {
			t.Errorf("answer %d = %s %s", i, threads[i], says[i])
		}
	}
	if got := w.query1(t, `SELECT (SELECT count(*) FROM threads WHERE question = 1) || '/' || (SELECT count(*) FROM agent_messages)`); got != "1/2" {
		t.Errorf("threads/messages = %s", got)
	}
}
