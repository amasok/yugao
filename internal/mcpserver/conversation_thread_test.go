package mcpserver

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// post_message's and list_messages' thread, and list_threads' messages
// (openspec/changes/archive/2026-12-22-review-layout design-thread.md 5 章, design-local.md 4 章).
func TestConversationThread(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFixture(t, "claude", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	th, first, err := f.user.Review.StartThread(ctx, actor.UserTUI, app.CommentInput{Change: id, Body: "なぜ?", Path: "a.go", Line: 3})
	if err != nil {
		t.Fatal(err)
	}
	drafts, err := f.user.Review.AddComment(ctx, actor.UserTUI, app.CommentInput{Change: id, Body: "下書き", Path: "a.go", Line: 3})
	if err != nil {
		t.Fatal(err)
	}
	mustCall(t, f.cs, "post_message", map[string]any{"change": id, "body": "会話"}, nil)
	var said readmodel.MessageResult
	mustCall(t, f.cs, "post_message", map[string]any{"thread": string(th.ID), "body": "こうだから"}, &said)
	if said.Message.Thread != string(th.ID) || said.Message.Path != "a.go" || said.Message.Line != 3 || said.ChangeID != id {
		t.Errorf("the answer = %+v", said)
	}
	if res := call(t, f.cs, "post_message", map[string]any{"thread": string(th.ID), "body": "x", "path": "a.go", "line": 3}, nil); !res.IsError {
		t.Error("thread with path and line was taken")
	}
	// A thread the agent does not reach answers as one that is not there.
	none := call(t, f.cs, "post_message", map[string]any{"thread": "th_01J0000000000000000000ZZZZ", "body": "x"}, nil)
	for tool, args := range map[string]map[string]any{
		"post_message":  {"change": id, "thread": string(drafts.ID), "body": "x"},
		"list_messages": {"change": id, "thread": string(drafts.ID)},
	} {
		res := call(t, f.cs, tool, args, nil)
		if !res.IsError || text(res) != text(none) {
			t.Errorf("%s on the drafts' thread: %v %q, want %q", tool, res.IsError, text(res), text(none))
		}
	}
	var ms readmodel.Messages
	mustCall(t, f.cs, "list_messages", map[string]any{"thread": string(th.ID)}, &ms)
	if len(ms.Messages) != 2 || ms.Messages[0].ID != first.ID || ms.Messages[1].ID != said.Message.ID {
		t.Errorf("the thread's messages = %+v", ms.Messages)
	}
	var threads readmodel.ThreadsResult
	mustCall(t, f.cs, "list_threads", map[string]any{"change": id, "state": "all"}, &threads)
	found := false
	for _, x := range threads.Threads {
		switch x.ID {
		case string(th.ID):
			found = true
			if x.Messages != 2 {
				t.Errorf("list_threads' messages = %d", x.Messages)
			}
		case string(drafts.ID):
			t.Error("the drafts' thread is listed")
		}
	}
	if !found {
		t.Error("the talk's thread is not listed")
	}
}
