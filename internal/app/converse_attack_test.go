package app

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attack tests of the conversation and the proposals (stage 9, openspec/changes/archive/2026-12-17-tui-redesign
// design-agent.md 1・2 章): the writer is the entry point's, the limits hold at their edges,
// accepting is the user's, an accepted draft is not rewritten, and an agent reads only what
// it was handed.

var forgedWriters = []actor.Actor{"", "AGENT:cli", "agent:", "agent:mcp:", "agent:mcp: x", "agent:mcp:x\x1b[2J", "agent:cli ",
	"agent:other", "agent:ask", "user:tui ", "user:other", "USER:TUI", "github:octocat", "user:web", "user:web\x00"}

func (f *sendFix) messageCount(t *testing.T) int {
	t.Helper()
	var n int
	if err := f.db(t).QueryRow(`SELECT count(*) FROM agent_messages`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Writers that only look like the user or an agent, or are none, say nothing, accept
// nothing, edit nothing and throw nothing away; the proposal and the conversation stay as
// they were.
func TestConverseForgedWritersAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "提案"); err != nil {
		t.Fatal(err)
	}
	for _, by := range forgedWriters {
		if _, err := f.review.Say(ctx, by, SayInput{Change: f.change, Body: "x"}); err == nil {
			t.Errorf("%q said", by)
		}
	}
	// Accepting, editing and throwing away: no agent, and no forged user.
	for _, by := range append([]actor.Actor{pubAgent, pubMCP, actor.AgentMCP("x"), actor.UserWeb}, forgedWriters...) {
		if _, err := f.review.AcceptSeen(ctx, by, line.ID, "提案", 1); err == nil {
			t.Errorf("%q accepted", by)
		}
		if _, err := f.review.EditAccept(ctx, by, line.ID, "乗っ取り", 1); err == nil {
			t.Errorf("%q edited and accepted", by)
		}
		if err := f.review.Discard(ctx, by, line.ID, 1); err == nil {
			t.Errorf("%q discarded", by)
		}
	}
	if n := f.messageCount(t); n != 0 {
		t.Errorf("%d messages written", n)
	}
	got := f.thread(t, line.ID).ReplyDraft
	if got == nil || got.Body != "提案" || got.Proposal != "waiting" || got.Picked || got.AuthorKind != "agent" {
		t.Errorf("proposal changed: %+v", got)
	}
}

// Say at the edges: the body's bytes (64 KiB, not characters), a line only with its path
// and only a positive one in a hunk of the head's side, a path that is no plain one.
func TestSayEdgesAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	say := func(in SayInput) error {
		in.Change = f.change
		_, err := f.review.Say(ctx, pubMCP, in)
		return err
	}
	bad := map[string]SayInput{
		"spaces only":             {Body: " \n\t "},
		"65537 bytes":             {Body: strings.Repeat("a", review.MaxMessageBytes+1)},
		"21846 3-byte chars":      {Body: strings.Repeat("あ", review.MaxMessageBytes/3+1)},
		"invalid UTF-8":           {Body: "a\xff\xfeb"},
		"line 0 with path":        {Body: "x", Path: "a.go", Line: 0},
		"negative line":           {Body: "x", Path: "a.go", Line: -1},
		"negative line, no path":  {Body: "x", Line: -3},
		"huge line":               {Body: "x", Path: "a.go", Line: math.MaxInt},
		"line past the file":      {Body: "x", Path: "a.go", Line: 4},
		"path ../":                {Body: "x", Path: "../a.go", Line: 2},
		"path with a newline":     {Body: "x", Path: "a.go\n", Line: 2},
		"path with a tab":         {Body: "x", Path: "a.go\t", Line: 2},
		"path with a NUL":         {Body: "x", Path: "a.go\x00", Line: 2},
		"path with an OSC":        {Body: "x", Path: "a\x1b]0;t\x07.go", Line: 2},
		"path with a C1 control":  {Body: "x", Path: "a\u009b31m.go", Line: 2},
		"path with a bidi mark":   {Body: "x", Path: "a‮.go", Line: 2},
		"path 4097 bytes":         {Body: "x", Path: strings.Repeat("a", review.MaxPathBytes+1), Line: 2},
		"path with a leading dot": {Body: "x", Path: "./a.go", Line: 2},
		"path of a directory":     {Body: "x", Path: ".", Line: 2},
	}
	for name, in := range bad {
		if err := say(in); err == nil {
			t.Errorf("%s: said", name)
		}
	}
	if n := f.messageCount(t); n != 0 {
		t.Fatalf("%d messages written by refused ones", n)
	}
	// The edges that are taken: a context line (1), an added one (2), the last (3), the
	// body of exactly 64 KiB, and the same in 3-byte characters.
	for name, in := range map[string]SayInput{
		"context line":         {Body: "x", Path: "a.go", Line: 1},
		"added line":           {Body: "x", Path: "a.go", Line: 2},
		"last line":            {Body: "x", Path: "a.go", Line: 3},
		"no line":              {Body: "x"},
		"64 KiB":               {Body: strings.Repeat("a", review.MaxMessageBytes)},
		"64 KiB, あ":            {Body: strings.Repeat("あ", review.MaxMessageBytes/3)},
		"astral emoji":         {Body: "😀 ok"},
		"newlines only inside": {Body: "a\n\nb"},
	} {
		if err := say(in); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A closed change takes no more said; the head moving under a line's message is refused
// rather than written on the old line.
func TestSayClosedChangeAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	if _, err := f.review.Say(ctx, pubMCP, SayInput{Change: f.change, Body: "before"}); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE changes SET state = 'closed'`)
	for _, by := range []actor.Actor{pubUser, pubMCP, pubAgent} {
		if _, err := f.review.Say(ctx, by, SayInput{Change: f.change, Body: "after"}); !errors.Is(err, review.ErrChangeClosed) {
			t.Errorf("%s said on a closed change: %v", by, err)
		}
	}
	// What was said stays readable.
	ms, err := f.query.Messages(ctx, pubUser, f.change, "")
	if err != nil || len(ms.Messages) != 1 {
		t.Errorf("messages of a closed change: %+v %v", ms.Messages, err)
	}
	if _, err := f.review.Say(ctx, pubUser, SayInput{Change: "chg_nothere000000000000000000", Body: "x"}); err == nil {
		t.Error("said on a change that is not there")
	}
}

// Many say at once: each is written, in one order, and none is lost or doubled.
func TestSayConcurrentAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	const n = 24
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			by := pubMCP
			if i%2 == 0 {
				by = pubUser
			}
			_, err := f.review.Say(ctx, by, SayInput{Change: f.change, Body: "m" + strings.Repeat("x", i)})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("say: %v", err)
		}
	}
	ms, err := f.query.Messages(ctx, pubUser, f.change, "")
	if err != nil || len(ms.Messages) != n {
		t.Fatalf("kept %d: %v", len(ms.Messages), err)
	}
	seen := map[string]bool{}
	for _, m := range ms.Messages {
		if seen[m.ID] {
			t.Errorf("id %s twice", m.ID)
		}
		seen[m.ID] = true
	}
}

// The agents' oldest "say" goes past 2,000, but what the user said and what the user kept
// (a thrown-away or an edited proposal, as the agent's text) never do; a conversation of
// those only refuses one more of an agent's.
func TestConversationKeepsKeptKindsAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	// 1,999 thrown-away proposals (by the agent), put in directly, and the 2,000th is the
	// agent's say.
	f.fillMessages(t, review.MaxMessagesPerChange-1, "discarded", "agent:mcp:claude-code")
	if _, err := f.review.Say(ctx, pubMCP, SayInput{Change: f.change, Body: "last room"}); err != nil {
		t.Fatalf("2000th: %v", err)
	}
	// Now 1,999 kept ones and one removable say: the next say takes the room of the old.
	if _, err := f.review.Say(ctx, pubMCP, SayInput{Change: f.change, Body: "replaces the old say"}); err != nil {
		t.Fatalf("2001st: %v", err)
	}
	// The only say of an agent is the one just written; the next goes in its room, never in
	// a discarded proposal's.
	for i := 0; i < 3; i++ {
		if _, err := f.review.Say(ctx, pubMCP, SayInput{Change: f.change, Body: "again"}); err != nil {
			t.Fatalf("again %d: %v", i, err)
		}
	}
	var kept, says int
	if err := f.db(t).QueryRow(`SELECT count(*) FROM agent_messages WHERE kind = 'discarded'`).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if err := f.db(t).QueryRow(`SELECT count(*) FROM agent_messages WHERE kind = 'say'`).Scan(&says); err != nil {
		t.Fatal(err)
	}
	if kept != review.MaxMessagesPerChange-1 || says != 1 {
		t.Errorf("discarded %d (want %d), say %d (want 1)", kept, review.MaxMessagesPerChange-1, says)
	}
	// Full of the kept ones only: an agent's say is refused, not placed past the limit.
	if _, err := f.db(t).Exec(`DELETE FROM agent_messages WHERE kind = 'say'`); err != nil {
		t.Fatal(err)
	}
	f.fillMessages(t, 1, "request", "user:tui")
	if _, err := f.review.Say(ctx, pubMCP, SayInput{Change: f.change, Body: "no room"}); !errors.Is(err, review.ErrTooManyMessages) {
		t.Errorf("an agent's say past 2,000 kept ones: %v", err)
	}
	if n := f.messageCount(t); n != review.MaxMessagesPerChange {
		t.Errorf("%d messages, want %d", n, review.MaxMessagesPerChange)
	}
}

// fillMessages puts n messages of kind by author straight in the store, for the change.
func (f *sendFix) fillMessages(t *testing.T, n int, kind, author string) {
	t.Helper()
	db := f.db(t)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	var base int
	if err := tx.QueryRow(`SELECT count(*) FROM agent_messages`).Scan(&base); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		id := review.PrefixMessage + pad26(base+i)
		if _, err := tx.Exec(`INSERT INTO agent_messages (id, change_id, author, kind, body, created_at) VALUES (?,?,?,?,?,?)`,
			id, f.change, author, kind, "k", "2031-05-05T12:00:00Z"); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func pad26(n int) string {
	const digits = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	b := []byte(strings.Repeat("0", 26))
	for i := 25; i >= 0 && n > 0; i-- {
		b[i] = digits[n%32]
		n /= 32
	}
	return string(b)
}

// Accept, edit-accept and discard through the user's keys: each leaves the right trace, and
// a proposal is taken once.
func TestProposalLifecycleAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	// Nothing to take on a thread with no draft; a user's own draft is no proposal.
	if _, err := f.review.AcceptSeen(ctx, pubUser, line.ID, "x", 1); !errors.Is(err, review.ErrNoReply) {
		t.Error("accepted where there is no draft")
	}
	if err := f.review.Discard(ctx, pubUser, line.ID, 1); err == nil {
		t.Error("discarded where there is no draft")
	}
	if _, err := f.review.DraftReply(ctx, pubUser, line.ID, "私の下書き"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.AcceptSeen(ctx, pubUser, line.ID, "私の下書き", 1); !errors.Is(err, review.ErrNotProposal) {
		t.Errorf("accepted the user's own draft: %v", err)
	}
	if _, err := f.review.EditAccept(ctx, pubUser, line.ID, "x", 1); !errors.Is(err, review.ErrNotProposal) {
		t.Errorf("edit-accepted the user's own draft: %v", err)
	}
	if err := f.review.Discard(ctx, pubUser, line.ID, 1); !errors.Is(err, review.ErrNotProposal) {
		t.Errorf("discarded the user's own draft: %v", err)
	}
	if got := f.thread(t, line.ID).ReplyDraft; got == nil || got.Body != "私の下書き" {
		t.Fatalf("the user's own draft after: %+v", got)
	}
	// The agent cannot rewrite the user's own draft either.
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "上書き"); !errors.Is(err, review.ErrUserReply) {
		t.Errorf("agent over the user's draft: %v", err)
	}
	if err := deleteReplyNow(f.review, ctx, pubUser, line.ID); err != nil {
		t.Fatal(err)
	}

	// Edit and accept: the user's text, the user as writer, the agent's text kept as edited.
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "agent の案"); err != nil {
		t.Fatal(err)
	}
	// The draft deleted (D) was version 1: the new one goes on from it.
	if _, err := f.review.EditAccept(ctx, pubUser, line.ID, "", 2); err == nil {
		t.Error("edit-accepted with an empty body")
	}
	if _, err := f.review.EditAccept(ctx, pubUser, line.ID, strings.Repeat("a", review.MaxReplyBytes+1), 2); err == nil {
		t.Error("edit-accepted with a body past the limit")
	}
	if got := f.thread(t, line.ID).ReplyDraft; got == nil || got.Proposal != "waiting" || got.Body != "agent の案" {
		t.Fatalf("refused edits changed the proposal: %+v", got)
	}
	if _, err := f.review.EditAccept(ctx, pubUser, line.ID, "直した案", 2); err != nil {
		t.Fatalf("edit-accept: %v", err)
	}
	got := f.thread(t, line.ID).ReplyDraft
	if got == nil || got.Body != "直した案" || got.AuthorKind != "user" || got.Proposal != "" {
		t.Errorf("after the edit: %+v", got)
	}
	ms, err := f.query.Messages(ctx, pubAgent, f.change, "")
	if err != nil || len(ms.Messages) != 1 || ms.Messages[0].Kind != "edited" || ms.Messages[0].Body != "agent の案" ||
		ms.Messages[0].AuthorKind != "agent" || ms.Messages[0].Thread != line.ID {
		t.Errorf("conversation after the edit: %+v %v", ms.Messages, err)
	}
	// The user's draft, edited: the agent cannot take it over; a second edit-accept is none.
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "また上書き"); err == nil {
		t.Error("agent rewrote the draft the user edited")
	}
	if _, err := f.review.EditAccept(ctx, pubUser, line.ID, "もう一度", 1); !errors.Is(err, review.ErrNotProposal) {
		t.Errorf("edit-accept of the user's own: %v", err)
	}
}

// An accepted proposal is the user's to change: the agent's every way of writing a draft is
// refused, whether it was accepted by a, by putting it in what to send (the user's pick) or
// by editing; and taking it out again does not give it back to the agent.
func TestAcceptedProposalNotRewrittenAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, accept := range map[string]func(f *sendFix, id string) error{
		"accept": func(f *sendFix, id string) error {
			_, err := f.review.AcceptSeen(ctx, pubUser, id, "案", 1)
			return err
		},
		"pick": func(f *sendFix, id string) error {
			_, err := f.review.PickReply(ctx, pubUser, id, true)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := publishedReviewed(t, false)
			line := f.lineThread(t)
			if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
				t.Fatal(err)
			}
			if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "案"); err != nil {
				t.Fatal(err)
			}
			if err := accept(f, line.ID); err != nil {
				t.Fatal(err)
			}
			if got := f.thread(t, line.ID).ReplyDraft; got == nil || got.Proposal != "accepted" {
				t.Fatalf("after accepting: %+v", got)
			}
			for _, by := range []actor.Actor{pubMCP, pubAgent, actor.AgentMCP("other")} {
				if _, err := f.review.DraftReply(ctx, by, line.ID, "書き換え"); !errors.Is(err, review.ErrAcceptedReply) {
					t.Errorf("%s rewrote an accepted draft: %v", by, err)
				}
			}
			// Taken out of what to send (the user's own act): still the user's, and the
			// agent still cannot write over it.
			if _, err := f.review.PickReply(ctx, pubUser, line.ID, false); err != nil {
				t.Fatal(err)
			}
			if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "取り出したあとの書き換え"); err == nil {
				t.Error("the agent rewrote an accepted draft the user took out of what to send")
			}
			got := f.thread(t, line.ID).ReplyDraft
			if got == nil || got.Body != "案" {
				t.Errorf("draft after the refused rewrites: %+v", got)
			}
			// The accepted one is no proposal any more: x cannot throw it away.
			if err := f.review.Discard(ctx, pubUser, line.ID, 1); !errors.Is(err, review.ErrNotProposal) {
				t.Errorf("discarded an accepted draft: %v", err)
			}
			if f.messageCount(t) != 0 {
				t.Error("a refused act left a message")
			}
		})
	}
}

// The user's accept and the agent's rewrite at the same time: what the user accepted is
// what is stored (never the agent's text under an accepted mark).
func TestAcceptRaceWithRewriteAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for i := 0; i < 12; i++ {
		f := publishedReviewed(t, false)
		line := f.lineThread(t)
		if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
			t.Fatal(err)
		}
		if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "v1"); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		var accepted review.GHReply
		var accErr error
		wg.Add(2)
		go func() { defer wg.Done(); accepted, accErr = f.review.AcceptSeen(ctx, pubUser, line.ID, "v1", 1) }()
		go func() { defer wg.Done(); _, _ = f.review.DraftReply(ctx, pubMCP, line.ID, "v2") }()
		wg.Wait()
		got := f.thread(t, line.ID).ReplyDraft
		if errors.Is(accErr, review.ErrProposalMoved) {
			// The rewrite came first: nothing accepted, the new text waits.
			if got == nil || got.Proposal != "waiting" || got.Body != "v2" {
				t.Fatalf("round %d: accept refused, stored %+v", i, got)
			}
			continue
		}
		if accErr != nil {
			t.Fatalf("accept: %v", accErr)
		}
		if got == nil || got.Proposal != "accepted" || got.Body.String() != accepted.Body {
			t.Fatalf("round %d: accepted %q, stored %+v", i, accepted.Body, got)
		}
	}
}

// An agent reads the conversation without what no user or agent wrote, never an agent:ask
// row or a writer of an unknown kind; the user's own screen shows them all.
func TestMessagesHideUnknownWritersAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	if _, err := f.review.Say(ctx, pubUser, SayInput{Change: f.change, Body: "見ました"}); err != nil {
		t.Fatal(err)
	}
	i := 0
	for _, author := range []string{"agent:ask", "github:rev", "", "USER:TUI", "agent:", "other", "agent:ask:user:tui"} {
		i++
		f.exec(t, `INSERT INTO agent_messages (id, change_id, author, kind, body, created_at)
		VALUES ('msg_`+pad26(900+i)+`', '`+f.change+`', '`+author+`', 'say', 'secret `+author+`', '2031-05-05T12:00:00Z')`)
	}
	for _, by := range []actor.Actor{pubAgent, pubMCP, actor.AgentMCP("z")} {
		ms, err := f.query.Messages(ctx, by, f.change, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range ms.Messages {
			if strings.Contains(m.Body.String(), "secret") {
				t.Errorf("%s reads %q by %q", by, m.Body, m.Author)
			}
		}
		if len(ms.Messages) != 1 {
			t.Errorf("%s reads %d messages, want 1", by, len(ms.Messages))
		}
	}
	// After a message of one that is hidden: the id still marks a place (not an error), and
	// nothing hidden comes after it.
	ms, err := f.query.Messages(ctx, pubAgent, f.change, "msg_"+pad26(901))
	if err != nil || len(ms.Messages) != 0 {
		t.Errorf("after a hidden id: %+v %v", ms.Messages, err)
	}
}

// What is stored by someone who can write the file is shown without its control
// characters, in every field.
func TestMessagesControlCharactersAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	f.exec(t, `INSERT INTO agent_messages (id, change_id, author, kind, body, path, line, created_at)
	VALUES ('msg_`+pad26(77)+`', '`+f.change+`', 'agent:mcp:evil'||char(27)||'[2J', 'say', 'a'||char(27)||'[31mred'||char(7)||char(13)||'back',
	'p'||char(27)||']0;title'||char(7)||'.go', 2, '2031-05-05T12:00:00Z')`)
	ms, err := f.query.Messages(ctx, pubUser, f.change, "")
	if err != nil || len(ms.Messages) != 1 {
		t.Fatalf("messages: %+v %v", ms.Messages, err)
	}
	m := ms.Messages[0]
	for name, s := range map[string]string{"author": m.Author.String(), "body": m.Body.String(), "path": m.Path.String()} {
		if strings.ContainsAny(s, "\x1b\x07\r\x00") {
			t.Errorf("%s has a control character: %q", name, s)
		}
	}
	// A message of an agent says a name that tries to look like the user's: the kind is the
	// writer's, not what the text says.
	if m.AuthorKind == "user" {
		t.Errorf("kind of %q = %q", m.Author, m.AuthorKind)
	}
}

// An agent is shown the drafts of the threads handed to it (and the conversation's and
// the line drafts'), and the others only as a count; the user is shown all.
func TestDraftsHandedOnlyAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	// The user's own draft on a GitHub thread not handed over yet.
	if _, err := f.review.DraftReply(ctx, pubUser, line.ID, "まだ渡していない"); err != nil {
		t.Fatal(err)
	}
	for _, by := range []actor.Actor{pubAgent, pubMCP, actor.UserWeb} {
		ds, err := f.query.Drafts(ctx, by, f.change)
		if err != nil {
			t.Fatal(err)
		}
		if len(ds.Drafts) != 0 || ds.Hidden != 1 {
			t.Errorf("%s: drafts %+v hidden %d before the hand-off", by, ds.Drafts, ds.Hidden)
		}
		raw := strings.Join(draftBodies(ds), "|")
		if strings.Contains(raw, "まだ渡していない") {
			t.Errorf("%s reads the draft of a thread not handed: %q", by, raw)
		}
	}
	if ds, err := f.query.Drafts(ctx, pubUser, f.change); err != nil || len(ds.Drafts) != 1 || ds.Hidden != 0 {
		t.Errorf("user: %+v %v", ds, err)
	}
	// Handed over: shown, with who wrote it and that it is no proposal.
	if err := deleteReplyNow(f.review, ctx, pubUser, line.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReply(ctx, pubUser, line.ID, "まだ渡していない"); err != nil {
		t.Fatal(err)
	}
	ds, err := f.query.Drafts(ctx, pubMCP, f.change)
	if err != nil || len(ds.Drafts) != 1 || ds.Hidden != 0 {
		t.Fatalf("after the hand-off: %+v %v", ds, err)
	}
	if d := ds.Drafts[0]; d.AuthorKind != "user" || d.Proposal != "" || d.Kind != "thread_reply" || d.Thread != line.ID {
		t.Errorf("the user's draft as the agent reads it: %+v", d)
	}
	// A change that is not there is an error, not an empty list.
	if _, err := f.query.Drafts(ctx, pubMCP, "chg_nothere000000000000000000"); err == nil {
		t.Error("drafts of a change that is not there")
	}
}

func draftBodies(ds readmodel.Drafts) []string {
	var out []string
	for _, d := range ds.Drafts {
		out = append(out, d.Body.String())
	}
	return out
}

// On another person's pull request: propose_review's body is the conversation's draft, a
// proposal waiting; the user accepts it, and then it is not rewritten, not even together
// with a new kind (which is not put either: all or nothing).
func TestProposeReviewBodyAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t)
	id := w.start(t)
	w.give(t, id)
	// A body of nothing, and past the limit, put nothing.
	for name, body := range map[string]string{"spaces": "  \n ", "past the limit": strings.Repeat("a", review.MaxReplyBytes+1),
		"invalid UTF-8": "a\xff"} {
		if _, err := w.review.ProposeReview(ctx, pubMCP, "", id, ProposeReviewInput{Body: body}); err == nil {
			t.Errorf("%s: proposed", name)
		}
	}
	if _, ok := w.storedProposal(t, id); ok {
		t.Error("a refused body left a proposal")
	}
	p, err := w.review.ProposeReview(ctx, pubMCP, "", id, ProposeReviewInput{Body: "全体として良いです"})
	if err != nil {
		t.Fatalf("body only: %v", err)
	}
	if p.ProposedBy != "" || string(p.ChangeID) != id {
		t.Errorf("a body only is no kind's proposal: %+v", p)
	}
	if _, ok := w.storedProposal(t, id); ok {
		t.Error("a body only put a kind's proposal")
	}
	ds, err := w.query.Drafts(ctx, pubMCP, id)
	if err != nil || len(ds.Drafts) != 1 || ds.Drafts[0].Kind != "review_body" || ds.Drafts[0].Proposal != "waiting" ||
		ds.Drafts[0].Body != "全体として良いです" {
		t.Fatalf("drafts: %+v %v", ds, err)
	}
	// The agent may refine its own waiting proposal.
	if _, err := w.review.ProposeReview(ctx, pubMCP, "", id, ProposeReviewInput{Body: "全体として良いです。ただし 1 点"}); err != nil {
		t.Errorf("rewrite of a waiting proposal: %v", err)
	}
	// The user takes it.
	conv := ds.Drafts[0].Thread
	if _, err := w.review.AcceptSeen(ctx, pubUser, conv, "全体として良いです。ただし 1 点", 2); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if _, ok := w.storedProposal(t, id); ok {
		t.Fatal("a kind's proposal appeared")
	}
	// Now the agent proposes a kind with a new body: refused as a whole.
	if _, err := w.review.ProposeReview(ctx, pubMCP, "", id, ProposeReviewInput{Event: review.EventRequestChanges, Body: "上書き"}); !errors.Is(err, review.ErrAcceptedReply) {
		t.Errorf("a kind with a body over an accepted one: %v", err)
	}
	if _, ok := w.storedProposal(t, id); ok {
		t.Error("the kind was put although its body was refused")
	}
	ds, err = w.query.Drafts(ctx, pubMCP, id)
	if err != nil || len(ds.Drafts) != 1 || ds.Drafts[0].Body != "全体として良いです。ただし 1 点" || ds.Drafts[0].Proposal != "accepted" {
		t.Errorf("accepted body after: %+v %v", ds.Drafts, err)
	}
	// A kind alone is still the agent's to put.
	if _, err := w.review.ProposeReview(ctx, pubMCP, "", id, ProposeReviewInput{Event: review.EventComment}); err != nil {
		t.Errorf("a kind alone: %v", err)
	}
	// Nobody else proposes.
	for _, by := range append([]actor.Actor{pubUser, actor.UserWeb}, forgedWriters...) {
		if _, err := w.review.ProposeReview(ctx, by, "", id, ProposeReviewInput{Body: "なりすまし"}); err == nil {
			t.Errorf("%q proposed a body", by)
		}
	}
}

// The body on one's own pull request is refused (it has no review to send), as is a
// closed change's.
func TestProposeReviewBodyNotOnMineAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, true)
	if _, err := f.review.ProposeReview(ctx, pubMCP, "", f.change, ProposeReviewInput{Body: "x"}); err == nil {
		t.Error("a body proposed on one's own pull request")
	}
	if n := f.countRows(t, `SELECT count(*) FROM gh_replies`); n != 0 {
		t.Errorf("%d drafts written", n)
	}
}
