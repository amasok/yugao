package app

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// markedDrafts is a change with a line draft of every mark, and their threads by name.
func markedDrafts(t *testing.T) (w *theirsFix, id string, threads map[string]string) {
	t.Helper()
	ctx := context.Background()
	w, id, first := drafted(t)
	threads = map[string]string{"waiting": first}
	draft := func(name string, by actor.Actor) {
		t.Helper()
		th, _, err := w.review.DraftReplyAt(ctx, by, DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: name})
		if err != nil {
			t.Fatal(err)
		}
		threads[name] = string(th.ID)
	}
	for _, name := range []string{"suggested", "memo", "withdrawn", "restored"} {
		draft(name, pubAgent)
	}
	draft("the user's", pubUser)
	for _, name := range []string{"suggested", "memo"} {
		w.accept(t, threads[name], name)
	}
	w.exec(t, `UPDATE gh_replies SET memo = 1, picked = 0 WHERE thread_id = ?`, threads["memo"])
	restored := w.replyID(t, threads["restored"])
	req := w.again(t, id)
	for _, name := range []string{"suggested", "memo"} {
		w.suggest(t, threads[name], req)
	}
	for _, name := range []string{"withdrawn", "restored"} {
		if err := w.withdraw(pubAgent, threads[name], req); err != nil {
			t.Fatal(err)
		}
	}
	w.clock.add(time.Minute)
	if _, err := w.review.RestoreDraft(ctx, pubUser, restored); err != nil {
		t.Fatal(err)
	}
	return w, id, threads
}

// marksOf is what thread th tells of the marks on its draft.
func marksOf(th readmodel.Thread) string {
	var out []string
	add := func(on bool, s string) {
		if on {
			out = append(out, s)
		}
	}
	add(th.Withdrawn, "withdrawn")
	if d := th.ReplyDraft; d != nil {
		add(true, "draft")
		add(d.Proposal != "", d.Proposal)
		add(d.Memo, "memo")
		add(d.Restored, "restored")
		add(d.WithdrawSuggested, "suggested")
	}
	return strings.Join(out, " ")
}

// What each reading tells of the marks on a draft, by who reads: an agent is told that
// withdrawing one is suggested, never why, nor that one was withdrawn or put back.
func TestDraftMarksByReader(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, threads := markedDrafts(t)
	user := map[string]string{
		"waiting": "draft waiting", "suggested": "draft accepted suggested", "memo": "draft accepted memo suggested",
		"withdrawn": "withdrawn", "restored": "draft waiting restored", "the user's": "draft",
	}
	agent := maps.Clone(user)
	agent["withdrawn"], agent["restored"] = "", "draft waiting"
	for _, tc := range []struct {
		by                   actor.Actor
		want                 map[string]string
		withdrawn, suggested int
	}{
		{pubUser, user, 1, 1},
		{actor.UserWeb, user, 1, 1},
		{actor.UserChrome, user, 1, 1},
		{pubAgent, agent, 0, 0},
		{pubMCP, agent, 0, 0},
	} {
		ths, err := w.query.Threads(ctx, tc.by, id, ThreadFilter{State: "all"})
		if err != nil {
			t.Fatal(err)
		}
		ov, err := w.query.Overview(ctx, tc.by, id)
		if err != nil {
			t.Fatal(err)
		}
		if ov.Withdrawn != tc.withdrawn || ov.Suggested != tc.suggested {
			t.Errorf("%s: the overview tells %d withdrawn, %d suggested", tc.by, ov.Withdrawn, ov.Suggested)
		}
		ds, err := w.query.Drafts(ctx, tc.by, id)
		if err != nil {
			t.Fatal(err)
		}
		all := []any{ths, ov, ds}
		for name, thread := range threads {
			one, err := w.query.Thread(ctx, tc.by, thread)
			if err != nil {
				t.Fatalf("%s: %s: %v", tc.by, name, err)
			}
			all = append(all, one)
			got := map[string]string{"Thread": marksOf(one)}
			for from, list := range map[string][]readmodel.Thread{"Threads": ths, "Overview": ov.Threads} {
				got[from] = "not there"
				for _, th := range list {
					if th.ID == thread {
						got[from] = marksOf(th)
					}
				}
			}
			for from, g := range got {
				if g != tc.want[name] {
					t.Errorf("%s: %s: %s = %q, want %q", tc.by, name, from, g, tc.want[name])
				}
			}
			listed, sug := false, false
			for _, d := range ds.Drafts {
				if d.Thread == thread {
					listed, sug = true, d.WithdrawSuggested
				}
			}
			if listed != strings.Contains(tc.want[name], "draft") || sug != strings.Contains(tc.want[name], "suggested") {
				t.Errorf("%s: %s: Drafts lists it %v, suggested %v", tc.by, name, listed, sug)
			}
		}
		b, err := json.Marshal(all)
		if err != nil {
			t.Fatal(err)
		}
		// (%+v goes into no pointer: the fields kept from the JSON are looked at above)
		if strings.Contains(string(b)+fmt.Sprintf("%+v", all), wdReason) {
			t.Errorf("%s reads the reason", tc.by)
		}
	}

	pv := w.prepareReview(t, id)
	if got, want := strings.Join(strs(pv.Warnings), "\n"), SuggestedNote(i18n.Ja, 1)+"\n"+WithdrawnNote(i18n.Ja, 1); got != want {
		t.Errorf("the screen's warnings = %q, want %q", got, want)
	}
	for name, thread := range threads {
		it := lineItem(pv, thread)
		if (it != nil) != (name != "withdrawn") {
			t.Errorf("the screen: %s = %+v", name, it)
		}
		if it == nil {
			continue
		}
		if s := it.Suggested; (s != nil) != strings.Contains(user[name], "suggested") || s != nil && (s.ID != it.ReplyID || s.Reason.String() != wdReason) {
			t.Errorf("the screen: %s is suggested %+v", name, s)
		}
	}
}

// countStore counts the queries of the drafts and their marks that the readings make.
type countStore struct {
	Store
	n map[string]int
}

func (s countStore) View(ctx context.Context, fn func(ReadTx) error) error {
	return s.Store.View(ctx, func(tx ReadTx) error { return fn(countTx{tx, s.n}) })
}

type countTx struct {
	ReadTx
	n map[string]int
}

func (t countTx) count(name string) { t.n[name]++; t.n["all"]++ }

func (t countTx) Thread(id review.ThreadID) (review.Thread, error) {
	t.count("Thread")
	return t.ReadTx.Thread(id)
}

func (t countTx) Threads(id review.ChangeID) ([]review.Thread, error) {
	t.count("Threads")
	return t.ReadTx.Threads(id)
}

func (t countTx) Reply(id string) (review.GHReply, bool, error) {
	t.count("Reply")
	return t.ReadTx.Reply(id)
}

func (t countTx) LiveReply(id review.ThreadID) (review.GHReply, bool, error) {
	t.count("LiveReply")
	return t.ReadTx.LiveReply(id)
}

func (t countTx) RepliesOfChange(id review.ChangeID) ([]review.GHReply, error) {
	t.count("RepliesOfChange")
	return t.ReadTx.RepliesOfChange(id)
}

func (t countTx) ReplyRequest(id string) (string, error) {
	t.count("ReplyRequest")
	return t.ReadTx.ReplyRequest(id)
}

func (t countTx) Suggestion(id string) (review.WithdrawSuggestion, bool, error) {
	t.count("Suggestion")
	return t.ReadTx.Suggestion(id)
}

func (t countTx) HasWithdrawnRow(id string) (bool, error) {
	t.count("HasWithdrawnRow")
	return t.ReadTx.HasWithdrawnRow(id)
}

func (t countTx) WithdrawnMarks(id review.ChangeID) ([]review.WithdrawnDraft, error) {
	t.count("WithdrawnMarks")
	return t.ReadTx.WithdrawnMarks(id)
}

// The readings of a change with six threads and five drafts, two of them suggested to be
// withdrawn, make no more queries of the drafts and their marks than these. (An agent's
// Thread reads the withdrawn marks too, one query, and is not told of them.)
func TestDraftMarksQueries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, threads := markedDrafts(t)
	n := map[string]int{}
	st := countStore{testStore{w.st}, n}
	w.query.store, w.publish.store = st, st
	for _, tc := range []struct {
		name string
		most int
		do   func() error
	}{
		{"Changes", 8, func() error { _, err := w.query.Changes(ctx, pubUser); return err }},
		{"Threads", 7, func() error { _, err := w.query.Threads(ctx, pubUser, id, ThreadFilter{}); return err }},
		{"Drafts", 12, func() error { _, err := w.query.Drafts(ctx, pubAgent, id); return err }},
		{"Overview", 8, func() error { _, err := w.query.Overview(ctx, pubUser, id); return err }},
		{"Overview of an agent", 7, func() error { _, err := w.query.Overview(ctx, pubAgent, id); return err }},
		{"Thread", 6, func() error { _, err := w.query.Thread(ctx, pubUser, threads["suggested"]); return err }},
		{"Thread of an agent", 6, func() error { _, err := w.query.Thread(ctx, pubAgent, threads["suggested"]); return err }},
		{"PrepareReview", 16, func() error { _, err := w.publish.PrepareReview(ctx, pubUser, id, false); return err }},
	} {
		clear(n)
		if err := tc.do(); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if n["all"] > tc.most {
			t.Errorf("%s: %d queries, want at most %d: %v", tc.name, n["all"], tc.most, n)
		}
	}
}
