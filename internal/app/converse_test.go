package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Say keeps what is said within its limits: a body of 1 to 64 KiB, a line of the head's side
// in a hunk with its path (never one without the other, nor a path that is not plain), and
// only the user and the agents say anything. Control characters never come back out.
func TestSayLimitsAndLines(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	say := func(by actor.Actor, in SayInput) error {
		in.Change = f.change
		_, err := f.review.Say(ctx, by, in)
		return err
	}
	for name, in := range map[string]SayInput{
		"empty":           {Body: ""},
		"too long":        {Body: strings.Repeat("a", review.MaxMessageBytes+1)},
		"path only":       {Body: "x", Path: "a.go"},
		"line only":       {Body: "x", Line: 2},
		"line not in it":  {Body: "x", Path: "a.go", Line: 99},
		"file not in it":  {Body: "x", Path: "b.go", Line: 2},
		"a path with ESC": {Body: "x", Path: "a\x1b.go", Line: 2},
	} {
		if err := say(pubMCP, in); err == nil {
			t.Errorf("%s: said", name)
		}
	}
	if err := say(actor.Actor("github:someone"), SayInput{Body: "x"}); err == nil {
		t.Error("a GitHub writer said something")
	}
	if err := say(pubMCP, SayInput{Body: strings.Repeat("a", review.MaxMessageBytes)}); err != nil {
		t.Errorf("64 KiB: %v", err)
	}
	if err := say(pubMCP, SayInput{Body: "ここ\x1b[31m赤\x07", Path: "a.go", Line: 2}); err != nil {
		t.Fatalf("on line 2: %v", err)
	}
	if err := say(pubUser, SayInput{Body: "見ました"}); err != nil {
		t.Fatalf("the user: %v", err)
	}
	ms, err := f.query.Messages(ctx, pubUser, f.change, "")
	if err != nil || len(ms.Messages) != 3 {
		t.Fatalf("messages: %d %v", len(ms.Messages), err)
	}
	m := ms.Messages[1]
	if m.Author.String() != string(pubMCP) || m.Path != "a.go" || m.Line != 2 || strings.ContainsAny(m.Body.String(), "\x1b\x07") {
		t.Errorf("the line's message = %+v", m)
	}
	if ms.Messages[2].AuthorKind != "user" {
		t.Errorf("the user's message = %+v", ms.Messages[2])
	}
	// after: only what came after the id; an id that is not there is refused.
	after, err := f.query.Messages(ctx, pubAgent, f.change, ms.Messages[1].ID)
	if err != nil || len(after.Messages) != 1 || after.Messages[0].ID != ms.Messages[2].ID {
		t.Fatalf("after: %+v %v", after.Messages, err)
	}
	if _, err := f.query.Messages(ctx, pubAgent, f.change, "msg_nothere00000000000000000"); err == nil {
		t.Error("an unknown after was taken")
	}
	// A configured command's answer (agent:ask) may carry text not handed over: it is never
	// written (only the user and the agents say), and a row of it put in the store is shown
	// to the user only, not to the agents.
	if _, err := review.NewMessage("msg_01J0000000000000000000ASK", review.ChangeID(f.change), actor.Actor("agent:ask"),
		review.MessageSay, "渡していない文", f.clock.Now()); err == nil {
		t.Error("agent:ask made a message")
	}
	f.exec(t, `INSERT INTO agent_messages (id, change_id, author, kind, body, created_at)
		VALUES ('msg_01J00000000000000000000ASK', '`+f.change+`', 'agent:ask', 'say', '渡していない文', '2031-05-05T12:00:00Z')`)
	for by, want := range map[actor.Actor]int{pubUser: 4, pubAgent: 3, pubMCP: 3} {
		ms, err := f.query.Messages(ctx, by, f.change, "")
		if err != nil || len(ms.Messages) != want {
			t.Errorf("%s reads %d messages, want %d: %v", by, len(ms.Messages), want, err)
		}
	}
}

// A change keeps 2,000 messages: past it the agents' oldest go, never the user's; with
// none of the agents' left, more is refused.
func TestSayKeeps2000(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	say := func(by actor.Actor, body string) error {
		_, err := f.review.Say(ctx, by, SayInput{Change: f.change, Body: body})
		return err
	}
	if err := say(pubMCP, "agent first"); err != nil {
		t.Fatal(err)
	}
	for i := 1; i < review.MaxMessagesPerChange; i++ {
		if err := say(pubUser, "u"); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}
	if err := say(pubMCP, "agent second"); err != nil {
		t.Fatalf("past 2,000: %v", err)
	}
	ms, err := f.query.Messages(ctx, pubUser, f.change, "")
	if err != nil || len(ms.Messages) != review.MaxMessagesPerChange {
		t.Fatalf("kept %d: %v", len(ms.Messages), err)
	}
	if ms.Messages[0].Body == "agent first" || ms.Messages[len(ms.Messages)-1].Body != "agent second" {
		t.Errorf("the agent's oldest did not go: first %q last %q", ms.Messages[0].Body, ms.Messages[len(ms.Messages)-1].Body)
	}
	// The user's say drops the agent's last one; then only the user's are left.
	if err := say(pubUser, "u"); err != nil {
		t.Fatal(err)
	}
	if err := say(pubUser, "u"); !errors.Is(err, review.ErrTooManyMessages) {
		t.Errorf("all the user's: %v", err)
	}
}

// Accepting and throwing away are the user's: an agent cannot, and cannot rewrite an
// accepted proposal. Thrown away, its text stays in the conversation as the agent's.
func TestProposalsAreTheUsers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "提案です"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.AcceptSeen(ctx, pubMCP, line.ID, "提案です", 1); !errors.Is(err, actor.ErrUserOnly) {
		t.Error("an agent accepted")
	}
	if err := f.review.Discard(ctx, pubAgent, line.ID, 1); err == nil {
		t.Error("an agent threw away")
	}
	ds, err := f.query.Drafts(ctx, pubAgent, f.change)
	if err != nil || len(ds.Drafts) != 1 || ds.Drafts[0].Proposal != "waiting" {
		t.Fatalf("drafts: %+v %v", ds, err)
	}
	// Thrown away: gone from the drafts, kept in the conversation.
	if err := f.review.Discard(ctx, pubUser, line.ID, 1); err != nil {
		t.Fatalf("discard: %v", err)
	}
	if got := f.thread(t, line.ID).ReplyDraft; got != nil {
		t.Errorf("draft after discarding = %+v", got)
	}
	ms, err := f.query.Messages(ctx, pubAgent, f.change, "")
	if err != nil || len(ms.Messages) != 1 || ms.Messages[0].Kind != "discarded" || ms.Messages[0].Body != "提案です" || ms.Messages[0].AuthorKind != "agent" {
		t.Errorf("conversation after discarding: %+v %v", ms.Messages, err)
	}
	// Proposed again and accepted: the agent cannot rewrite it, nor is it thrown away.
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "提案です"); err != nil {
		t.Fatal(err)
	}
	// Accepted as read: the agent's rewrite since the user read it is not taken.
	if _, err := f.review.AcceptSeen(ctx, pubUser, line.ID, "前の版", 2); !errors.Is(err, review.ErrProposalChanged) {
		t.Errorf("accept a rewritten proposal: %v", err)
	}
	if got := f.thread(t, line.ID).ReplyDraft; got == nil || got.Proposal != "waiting" {
		t.Errorf("after refusing: %+v", got)
	}
	// Proposed again after a discard: the next version (design-thread.md 3 章).
	if _, err := f.review.AcceptSeen(ctx, pubUser, line.ID, "提案です", 1); !errors.Is(err, review.ErrProposalMoved) {
		t.Errorf("accept the version thrown away: %v", err)
	}
	if _, err := f.review.AcceptSeen(ctx, pubUser, line.ID, "提案です", 2); err != nil {
		t.Fatalf("accept: %v", err)
	}
	if _, err := f.review.DraftReply(ctx, pubMCP, line.ID, "書き換え"); !errors.Is(err, review.ErrAcceptedReply) {
		t.Errorf("rewrite after accepting: %v", err)
	}
	if got := f.thread(t, line.ID).ReplyDraft; got == nil || got.Body != "提案です" || got.Proposal != "accepted" || !got.Picked {
		t.Errorf("accepted draft = %+v", got)
	}
	if err := f.review.Discard(ctx, pubUser, line.ID, 2); !errors.Is(err, review.ErrNotProposal) {
		t.Errorf("discard an accepted one: %v", err)
	}
}

// An agent's list of messages or drafts stays within the MCP tool's 512 KiB however long
// the bodies (and however they grow in JSON): the messages past it are read with after
// (More), the drafts past it are listed without their bodies (BodyOmitted). The user's
// screen reads them all.
func TestAgentListsFitTheTool(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	big := strings.Repeat("<", 60000) // 6 bytes each in JSON
	for i := 0; i < 3; i++ {
		if _, err := f.review.Say(ctx, pubMCP, SayInput{Change: f.change, Body: big}); err != nil {
			t.Fatal(err)
		}
	}
	fits := func(what string, v any) {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil || len(b) > 512<<10 {
			t.Errorf("%s: %d bytes %v", what, len(b), err)
		}
	}
	after, read := "", 0
	for page := 0; ; page++ {
		ms, err := f.query.Messages(ctx, pubMCP, f.change, after)
		if err != nil || len(ms.Messages) == 0 || page > 3 {
			t.Fatalf("page %d: %d %v", page, len(ms.Messages), err)
		}
		fits("messages", ms)
		read += len(ms.Messages)
		after = ms.Messages[len(ms.Messages)-1].ID
		if !ms.More {
			break
		}
	}
	if read != 3 {
		t.Errorf("read %d of 3 page by page", read)
	}
	if ms, err := f.query.Messages(ctx, pubUser, f.change, ""); err != nil || len(ms.Messages) != 3 || ms.More {
		t.Errorf("the user's screen: %d more=%v %v", len(ms.Messages), ms.More, err)
	}
	// A draft as big as a reply may be (65,000 bytes, 6 times that in JSON) is shown whole
	// when it is the first: one is within the tool's limit.
	huge := strings.Repeat("<", review.MaxReplyBytes)
	if _, err := f.review.DraftReply(ctx, pubMCP, f.lineThread(t).ID, huge); err != nil {
		t.Fatal(err)
	}
	ds, err := f.query.Drafts(ctx, pubMCP, f.change)
	if err != nil || len(ds.Drafts) != 1 {
		t.Fatalf("drafts: %d %v", len(ds.Drafts), err)
	}
	fits("drafts", ds)
	if d := ds.Drafts[0]; d.BodyOmitted || d.Body.String() != huge {
		t.Errorf("the first draft is not whole: omitted=%v", d.BodyOmitted)
	}
}

// Past the budget, a draft is listed without its body, which the thread has.
func TestDraftsPastTheBudget(t *testing.T) {
	t.Parallel()
	if n := listedBytes(strings.Repeat("<", 1000), "a.go"); n < 6000 {
		t.Errorf("listedBytes counts the body as written, not as escaped: %d", n)
	}
	if n := listedBytes("", strings.Repeat("&", 1000)); n < 6000 {
		t.Errorf("listedBytes leaves out the path: %d", n)
	}
}
