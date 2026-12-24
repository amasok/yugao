package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// useRec tells which use case draft_reply reached (another call panics).
type useRec struct {
	app.AgentReview
	call string
}

func (r *useRec) DraftReplyFor(context.Context, actor.Actor, string, string, string, string) (review.GHReply, error) {
	r.call += "-> reply"
	return review.GHReply{}, nil
}

func (r *useRec) DraftReplyAt(context.Context, actor.Actor, app.DraftAtInput) (review.Thread, review.GHReply, error) {
	r.call += "-> place"
	return review.Thread{}, review.GHReply{}, nil
}

func (r *useRec) DraftRewrite(context.Context, actor.Actor, app.RewriteInput) error {
	r.call += "-> rewrite"
	return nil
}

func (r *useRec) WithdrawDraft(context.Context, actor.Actor, app.WithdrawInput) (bool, error) {
	r.call += "-> discard"
	return false, nil
}

type useQuery struct{ app.AgentQuery }

func (useQuery) Thread(context.Context, actor.Actor, string) (readmodel.Thread, error) {
	return readmodel.Thread{}, nil
}

// What draft_reply answers to every mix of its inputs: the use case it calls, or the words it
// refuses with, before anything is opened. testdata/draft_uses.golden has the same rows as
// internal/cli's (thread draft-reply): a diff of the two files is where they differ.
func TestDraftReplyUses(t *testing.T) {
	t.Parallel()
	title := "t"
	inputs := []struct {
		name string
		set  func(*DraftReplyInput)
	}{
		{"thread", func(in *DraftReplyInput) { in.Thread = "th_1" }},
		{"body", func(in *DraftReplyInput) { in.Body = "x" }},
		{"plan", func(in *DraftReplyInput) { in.Plan = "p" }},
		{"place", func(in *DraftReplyInput) { in.Path, in.Line = "a.go", 3 }},
		{"title", func(in *DraftReplyInput) { in.NewTitle = &title }},
		{"base", func(in *DraftReplyInput) { in.Base = "b" }},
		{"discard", func(in *DraftReplyInput) { in.Discard = true }},
		{"reason", func(in *DraftReplyInput) { in.Reason = "r" }},
		{"request", func(in *DraftReplyInput) { in.Request = "req_1" }},
	}
	words := map[string]string{
		"reason は discard: true と一緒に渡します":                                                    "reason alone",
		"discard は、body・plan・new_title・new_body・base や位置 (path・line) とは一緒に渡せません":             "discard with others",
		"discard には thread・reason・request が要ります":                                             "discard needs",
		"new_title・new_body・base は、題・本文のスレッドに plan と一緒に渡します。body や位置 (path・line) とは一緒に渡せません": "rewrite with others",
		"thread と位置 (path・line) は一緒に渡せません。どちらか 1 つにしてください":                                   "thread and place",
		"plan はスレッドに置きます。位置 (path・line) とは一緒に渡せません":                                          "plan and place",
	}
	var got strings.Builder
	for mix := range 1 << len(inputs) {
		var in DraftReplyInput
		var names []string
		for i, x := range inputs {
			if mix&(1<<i) != 0 {
				x.set(&in)
				names = append(names, x.name)
			}
		}
		rec := &useRec{}
		answer := ""
		call, err := (&Server{}).draftReply(context.Background(), actor.AgentMCP("claude"), in)
		if err != nil {
			text := i18n.Message(i18n.Ja, err)
			if answer = words[text]; answer == "" {
				t.Fatalf("%v: refused with other words: %s", names, text)
			}
		} else {
			if _, err := call.run(Face{Agent: app.Agent{Review: rec, Query: useQuery{}}}); err != nil {
				t.Fatalf("%v: %v", names, err)
			}
			answer = rec.call
		}
		got.WriteString(strings.Join(append(names, ""), " ") + "= " + answer + "\n")
	}
	path := filepath.Join("testdata", "draft_uses.golden")
	if *updateGolden {
		if err := os.WriteFile(path, []byte(got.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	g, w := strings.Split(got.String(), "\n"), strings.Split(string(want), "\n")
	if len(g) != len(w) {
		t.Fatalf("%d rows, want %d", len(g), len(w))
	}
	for i := range g {
		if g[i] != w[i] {
			t.Errorf("got  %s\nwant %s", g[i], w[i])
		}
	}
}
