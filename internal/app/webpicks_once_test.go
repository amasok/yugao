package app

import (
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/readmodel"
)

// TestApplyThreadsResolvesAThreadOnce: a reply picked in the browser to resolve its thread
// too takes the place of the thread's own row of a resolve, so that the approval, which
// refuses a thread named twice (#365), is not refused for what the screen let be picked.
func TestApplyThreadsResolvesAThreadOnce(t *testing.T) {
	t.Parallel()
	ours := map[string]bool{KeyReply: true, KeyResolve: true}
	screen := func() (replies, resolves []readmodel.RespondItem) {
		return []readmodel.RespondItem{{ThreadID: "t1", Kind: string(outbox.KindReply), CanSend: true, CanResolve: true, Mine: true}},
			[]readmodel.RespondItem{
				{ThreadID: "t1", Kind: string(outbox.KindResolve), CanSend: true, Selected: true},
				{ThreadID: "t2", Kind: string(outbox.KindResolve), CanSend: true, Selected: true},
			}
	}

	replies, resolves := screen()
	w := WebPicks{Items: map[string]bool{KeyReply + "t1": true}, Resolve: map[string]bool{KeyReply + "t1": true}}
	if err := applyThreads(replies, resolves, w, ours); err != nil {
		t.Fatal(err)
	}
	if !replies[0].Selected || !replies[0].Resolve {
		t.Errorf("the reply is not picked to resolve too: %+v", replies[0])
	}
	if resolves[0].Selected {
		t.Error("the thread's own resolve is still picked beside its reply's")
	}
	if !resolves[1].Selected {
		t.Error("another thread's resolve was left out")
	}

	// A reply that does not resolve, or is not picked, leaves the thread's resolve as it was.
	for name, w := range map[string]WebPicks{
		"reply only":          {Items: map[string]bool{KeyReply + "t1": true}},
		"resolve, no reply":   {Resolve: map[string]bool{KeyReply + "t1": true}},
		"reply put out again": {Items: map[string]bool{KeyReply + "t1": false}, Resolve: map[string]bool{KeyReply + "t1": true}},
	} {
		replies, resolves := screen()
		if err := applyThreads(replies, resolves, w, ours); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !resolves[0].Selected {
			t.Errorf("%s: the thread's own resolve was left out", name)
		}
	}
}
