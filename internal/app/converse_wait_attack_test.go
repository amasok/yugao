package app

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// Attacks on WaitMessages (list_messages' wait_sec, #241): rows written straight in the
// store, the cursor read on, many waits at once.

// putMessage writes a row straight in the store, as a broken or foreign writer could.
func (f *sendFix) putMessage(t *testing.T, id, change, author, kind, body string) {
	t.Helper()
	if _, err := f.sqlDB(t).Exec(`INSERT INTO agent_messages (id, change_id, author, kind, body, created_at) VALUES (?,?,?,?,?,?)`,
		id, change, author, kind, body, "2031-05-05T12:00:00Z"); err != nil {
		t.Fatalf("put %s: %v", id, err)
	}
}

// Rows the agent is not shown, or that are broken, do not end the wait.
func TestWaitMessagesAttackHiddenAndBrokenRowsDoNotWake(t *testing.T) {
	t.Parallel()
	f := publishedReviewed(t, false)
	base := f.say(t, "agent", "base")
	ch := string(f.change)
	rows := []struct{ author, kind string }{
		{"agent:ask", "say"},           // the configured command's answer: not handed to the agent
		{"agent:ask", "request"},       //
		{"user:other", "say"},          // not a user writer
		{"user:", "say"},               //
		{"user:tui\n", "say"},          //
		{"", "say"},                    //
		{"user:tui", "discarded"},      // a proposal's record
		{"user:web", "accepted"},       //
		{"agent:mcp:x", "request"},     // an agent's request
		{"USER:TUI", "say"},            // case
		{"user:tui ", "say"},           // trailing space
		{"agent:cli", "say"},           //
		{"agent:mcp:a b", "say"},       //
		{"agent:mcp:", "say"},          //
		{"agent:mcp:evil", "accepted"}, //
	}
	for i, r := range rows {
		f.putMessage(t, review.PrefixMessage+pad26(900+i), ch, r.author, r.kind, "x")
	}
	// A valid id but of another change, and an id that is not a message id.
	f.putMessage(t, review.PrefixMessage+pad26(990), "pr:other", "user:tui", "say", "other change")
	f.putMessage(t, "not-a-message-id", ch, "user:tui", "say", "bad id")
	f.putMessage(t, "", ch, "user:tui", "say", "empty id")

	res, err := f.query.WaitMessages(context.Background(), pubMCP, f.change, base.ID, MinWait)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != readmodel.MessagesTimeout || len(res.Messages) != 0 || res.Cursor != base.ID {
		t.Fatalf("woken by %+v", res)
	}
	// From now with these rows the last: the cursor is the last row of a valid id (it may
	// be a row not shown), and never an invalid one.
	res, err = f.query.WaitMessages(context.Background(), pubMCP, f.change, "", MinWait)
	if err != nil || res.Status != readmodel.MessagesTimeout || len(res.Messages) != 0 || !review.ValidID(review.PrefixMessage, res.Cursor) {
		t.Fatalf("from now: %+v %v", res, err)
	}
	// A real user's say after them wakes it, with the broken rows left out.
	ch2 := f.waitAsync(t, base.ID, 10*time.Second)
	said := f.say(t, "user", "real")
	a := ch2.end(t)
	if a.err != nil || a.res.Status != readmodel.MessagesSaid || a.res.Cursor != said.ID {
		t.Fatalf("got %+v %v", a.res, a.err)
	}
	for _, m := range a.res.Messages {
		if m.AuthorKind != "user" && m.AuthorKind != "agent" {
			t.Errorf("shown %+v", m)
		}
		if strings.Contains(m.Author.String(), "ask") {
			t.Errorf("agent:ask shown to the agent: %+v", m)
		}
	}
}

// A user's say, then an unseen agent:ask row last: the cursor is the user's, and reading on
// from it does not wake again.
func TestWaitMessagesAttackCursorBeforeHiddenTail(t *testing.T) {
	t.Parallel()
	f := publishedReviewed(t, false)
	first := f.say(t, "agent", "first")
	said := f.say(t, "user", "hello")
	f.putMessage(t, review.PrefixMessage+pad26(950), string(f.change), "agent:ask", "say", "secret answer")
	res, err := f.query.WaitMessages(context.Background(), pubMCP, f.change, first.ID, MinWait)
	if err != nil || res.Status != readmodel.MessagesSaid || res.Cursor != said.ID || len(res.Messages) != 1 {
		t.Fatalf("got %+v %v", res, err)
	}
	if strings.Contains(fmt.Sprint(res), "secret answer") {
		t.Errorf("hidden text shown: %+v", res)
	}
	res, err = f.query.WaitMessages(context.Background(), pubMCP, f.change, res.Cursor, MinWait)
	if err != nil || res.Status != readmodel.MessagesTimeout || res.Cursor != said.ID {
		t.Fatalf("reading on: %+v %v", res, err)
	}
}

// The cursor of each answer, passed on and on, loses no message and repeats none, even
// where the 384 KiB limit cuts the answer (more).
func TestWaitMessagesAttackCursorChainOverBudget(t *testing.T) {
	t.Parallel()
	f := publishedReviewed(t, false)
	start := f.say(t, "agent", "start")
	ch := string(f.change)
	big := strings.Repeat("a", 60<<10)
	var want []string
	n := 0
	put := func(author, kind string) {
		id := review.PrefixMessage + pad26(2000+n)
		n++
		f.putMessage(t, id, ch, author, kind, big)
		want = append(want, id)
	}
	// 5 agent messages of 100 KiB, the user's last: the first answer is cut.
	for range 8 {
		put("agent:cli", "say")
	}
	put("user:tui", "say")
	put("agent:cli", "say")
	put("user:web", "say")

	var got []string
	after := start.ID
	sawMore := false
	for i := 0; i < 20; i++ {
		res, err := f.query.WaitMessages(context.Background(), pubMCP, f.change, after, MinWait)
		if err != nil {
			t.Fatal(err)
		}
		if res.Status == readmodel.MessagesTimeout {
			break
		}
		if len(res.Messages) == 0 {
			t.Fatalf("said with no messages: %+v", res)
		}
		if res.Cursor != res.Messages[len(res.Messages)-1].ID {
			t.Fatalf("cursor %q is not the last returned %q", res.Cursor, res.Messages[len(res.Messages)-1].ID)
		}
		sawMore = sawMore || res.More
		for _, m := range res.Messages {
			got = append(got, m.ID)
		}
		after = res.Cursor
	}
	if !sawMore {
		t.Error("the 384 KiB limit did not cut an answer")
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("read\n%v\nwant\n%v", got, want)
	}
}

// A user's say that the budget leaves to the next read is not lost: the cursor is the last
// shown, and the next wait returns at once.
func TestWaitMessagesAttackUserBeyondBudget(t *testing.T) {
	t.Parallel()
	f := publishedReviewed(t, false)
	start := f.say(t, "agent", "start")
	big := strings.Repeat("b", 60<<10)
	for i := 0; i < 8; i++ {
		f.putMessage(t, review.PrefixMessage+pad26(3001+i), string(f.change), "agent:cli", "say", big)
	}
	f.putMessage(t, review.PrefixMessage+pad26(3003+8), string(f.change), "user:tui", "say", "the question")
	first, err := f.query.WaitMessages(context.Background(), pubMCP, f.change, start.ID, MinWait)
	if err != nil {
		t.Fatal(err)
	}
	if first.Status == readmodel.MessagesSaid && (len(first.Messages) == 0 || first.Cursor != first.Messages[len(first.Messages)-1].ID) {
		t.Fatalf("first %+v", first)
	}
	start0 := time.Now()
	second, err := f.query.WaitMessages(context.Background(), pubMCP, f.change, first.Cursor, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	last := second
	if first.Status == readmodel.MessagesSaid && first.More {
		if last.Status != readmodel.MessagesSaid || last.Cursor != review.PrefixMessage+pad26(3011) {
			t.Fatalf("second %+v", second)
		}
		if time.Since(start0) > 3*time.Second {
			t.Errorf("the second wait did not return at once")
		}
	}
}

// Many waits on the one change, one say: every wait is woken and gets it.
func TestWaitMessagesAttackManyWaitersOneSay(t *testing.T) {
	t.Parallel()
	f := publishedReviewed(t, false)
	first := f.say(t, "agent", "first")
	const n = 8
	waits := make([]*waiter[readmodel.Messages], n)
	for i := range waits {
		waits[i] = f.waitAsync(t, first.ID, 20*time.Second)
	}
	said := f.say(t, "user", "one")
	for i, a := range waits {
		if a.end(t); a.err != nil || a.res.Status != readmodel.MessagesSaid || a.res.Cursor != said.ID {
			t.Errorf("waiter %d: %+v %v", i, a.res, a.err)
		}
	}
}

// Says from the user while a wait is repeated from the returned cursors, in a race: all of
// them are read once, in order.
func TestWaitMessagesAttackCursorChainWhileSaying(t *testing.T) {
	t.Parallel()
	f := publishedReviewed(t, false)
	start := f.say(t, "agent", "start")
	const total = 25
	var wg sync.WaitGroup
	var sent []string
	errs := make(chan error, total)
	var mu sync.Mutex
	seen := map[string]int{}
	times := func(id string) int { mu.Lock(); defer mu.Unlock(); return seen[id] }
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < total; i++ {
			w := pubUser
			if i%3 == 2 {
				w = pubMCP
			}
			m, err := f.review.Say(context.Background(), w, SayInput{Change: f.change, Body: fmt.Sprint("m", i)})
			if err != nil {
				errs <- err
				return
			}
			sent = append(sent, m.ID)
			// Some come one after another, some once a wait gave the last (the user's, which
			// ends it): the says and the waits are mixed however fast each is.
			if i%4 == 3 && w == pubUser && !await.Poll(func() bool { return times(m.ID) > 0 }) {
				errs <- fmt.Errorf("message %d was not read", i)
				return
			}
		}
	}()
	q := *f.query
	q.waitPoll = 5 * time.Millisecond
	after := start.ID
	deadline := time.Now().Add(40 * time.Second)
	for got := 0; got < total && time.Now().Before(deadline); {
		res, err := q.WaitMessages(context.Background(), pubMCP, f.change, after, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		for _, m := range res.Messages {
			seen[m.ID]++
		}
		got = len(seen)
		mu.Unlock()
		after = res.Cursor
	}
	wg.Wait()
	select {
	case err := <-errs:
		t.Fatal(err)
	default:
	}
	for _, id := range sent {
		if seen[id] != 1 {
			t.Errorf("message %s read %d times", id, seen[id])
		}
	}
}
