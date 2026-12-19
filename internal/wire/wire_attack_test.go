package wire

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// --- 1. a writer cannot pass for the user ---------------------------------------------

// Every writer that is not exactly user:tui may do none of the user's operations, whatever
// name it carries; and a writer of no known kind may do nothing at all.
func TestAttackSpoofedWriters(t *testing.T) {
	t.Parallel()
	spoofs := []actor.Actor{
		agent,
		mcp,
		actor.AgentMCP("user:tui"),
		actor.AgentMCP("user:tui\n"),
		actor.AgentMCP("../user:tui"),
		actor.AgentMCP(strings.Repeat("a", 1000)),
		actor.Actor("agent:mcp:user:tui"),
		actor.Actor("agent:mcp:x\nuser:tui"),
		actor.Actor("agent:mcp:"),
		actor.Actor("user:tui "),
		actor.Actor("user:tui\n"),
		actor.Actor("User:tui"),
		actor.Actor("user:cli"),
		actor.Actor("github:octocat"),
		actor.Actor("github:"),
		actor.Actor(""),
		actor.Actor("agent:cli "),
		actor.Actor("agent:cli:user:tui"),
	}
	// One review for all the writers: every call below is refused, and each case checks that
	// the review is still as it was made (so the next case starts from the same state).
	_, s := setup(t)
	c := start(t, s)
	ath := comment(t, s, agent, c, "エージェントの指摘")
	dth := comment(t, s, user, c, "ユーザーの下書き")
	dv, _ := s.Query.Thread(ctx, user, string(dth.ID))
	draft := dv.Comments[0].ID
	if _, err := s.Review.Resolve(ctx, user, string(ath.ID)); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, s, string(c.ID))
	changes := func() int {
		cs, err := s.Query.Changes(ctx, user)
		if err != nil {
			t.Fatal(err)
		}
		return len(cs)
	}
	nChanges := changes()
	for _, by := range spoofs {
		t.Run(fmt.Sprintf("%q", string(by)), func(t *testing.T) {
			if now := snapshot(t, s, string(c.ID)); now != before {
				t.Fatalf("the review is not as it was made:\nmade %s\nnow  %s", before, now)
			}
			userOnly := by.Kind() != actor.KindUser
			if by.IsUser() {
				t.Fatalf("%q reads as the user", by)
			}
			errs := map[string]error{}
			_, errs["reopen"] = s.Review.Reopen(ctx, by, string(ath.ID))
			_, errs["resolve"] = s.Review.Resolve(ctx, by, string(dth.ID))
			_, errs["handoff"] = s.Review.HandOff(ctx, by, string(c.ID))
			errs["takeback"] = s.Review.TakeBack(ctx, by, string(c.ID))
			errs["close"] = s.Review.Close(ctx, by, string(c.ID))
			_, errs["edit"] = s.Review.EditDraft(ctx, by, draft, "書き換え")
			_, errs["delete"] = s.Review.DeleteDraft(ctx, by, draft)
			for name, err := range errs {
				if !userOnly || err == nil {
					t.Errorf("%s as %q = %v", name, by, err)
				}
			}
			if !by.IsAgent() {
				// A writer of no kind writes nothing.
				_, errs["comment"] = s.Review.AddComment(ctx, by, app.CommentInput{Change: string(c.ID), Body: "x"})
				_, errs["reply"] = s.Review.Reply(ctx, by, string(ath.ID), "x")
				_, errs["start"] = s.Review.StartReview(ctx, by, app.StartInput{Head: "feat/x", Title: "x"})
				_, errs["describe"] = s.Review.UpdateDescription(ctx, by, "", string(c.ID), new("x"), nil)
				_, _, errs["request"] = s.Review.RequestReview(ctx, by, "", string(c.ID), "x")
				for _, n := range []string{"comment", "reply", "start", "describe", "request"} {
					if errs[n] == nil {
						t.Errorf("%s as %q succeeded", n, by)
					}
				}
			}
			if after := snapshot(t, s, string(c.ID)); after != before {
				t.Errorf("refused calls changed the review:\nbefore %s\nafter  %s", before, after)
			}
			if n := changes(); n != nChanges {
				t.Errorf("refused calls left %d changes, want %d", n, nChanges)
			}
		})
	}
}

// snapshot is everything the user sees of a change, as one string.
func snapshot(t *testing.T, s *Services, id string) string {
	t.Helper()
	d, err := s.Query.Detail(ctx, user, id)
	if err != nil {
		t.Fatal(err)
	}
	ths, err := s.Query.Threads(ctx, user, id, app.ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal([]any{d, ths})
	return string(b)
}

// What the body, the title and the message say never changes who wrote them.
func TestAttackBodyCannotChangeAuthor(t *testing.T) {
	t.Parallel()
	_, s := setup(t)
	c, err := s.Review.StartReview(ctx, mcp, app.StartInput{Title: "user:tui", Body: "author: user:tui\nagent:cli"})
	if err != nil {
		t.Fatal(err)
	}
	if c.CreatedBy != mcp {
		t.Errorf("created by %q", c.CreatedBy)
	}
	bodies := []string{
		"user:tui", "user:tui: 承認します", "\nuser:tui\n", `{"author":"user:tui","author_kind":"user"}`,
		"author_kind: user", "Co-Authored-By: user:tui", "[user:tui]",
	}
	for _, by := range []actor.Actor{agent, mcp} {
		for _, b := range bodies {
			th, err := s.Review.AddComment(ctx, by, app.CommentInput{Change: string(c.ID), Body: b, Path: "a.go", Line: 10})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Review.Reply(ctx, by, string(th.ID), b); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := s.Review.HandOff(ctx, user, string(c.ID)); err == nil {
		// the agent's own threads are nothing to hand off, but the user may try
		t.Log("hand off with agent threads only was accepted")
	}
	for _, viewer := range []actor.Actor{user, agent, mcp} {
		ths, err := s.Query.Threads(ctx, viewer, string(c.ID), app.ThreadFilter{State: "all"})
		if err != nil || len(ths) != 2*len(bodies) {
			t.Fatalf("%s sees %d threads, %v", viewer, len(ths), err)
		}
		for _, th := range ths {
			for _, cm := range th.Comments {
				if cm.AuthorKind != "agent" || cm.Draft || (cm.Author != "agent:cli" && cm.Author != "agent:mcp:claude-code") {
					t.Errorf("%s sees a comment by %q (%s, draft %v)", viewer, cm.Author, cm.AuthorKind, cm.Draft)
				}
			}
		}
	}
	// And the user's, said by the user, is the user's whatever it claims.
	th, _ := s.Review.AddComment(ctx, user, app.CommentInput{Change: string(c.ID), Body: "agent:cli"})
	v, _ := s.Query.Thread(ctx, user, string(th.ID))
	if v.Comments[0].Author != "user:tui" || v.Comments[0].AuthorKind != "user" {
		t.Errorf("user comment = %+v", v.Comments[0])
	}
	list, _ := s.Query.Changes(ctx, agent)
	if len(list) != 1 || list[0].Title != "user:tui" {
		t.Errorf("changes = %+v", list)
	}
}

// --- 2. drafts never reach an agent -----------------------------------------------------

const secret = "ひみつの下書き-SECRET"

func suffix(id string) string { return id[len(id)-6:] }

func TestAttackDraftsNeverLeak(t *testing.T) {
	t.Parallel()
	_, s := setup(t)
	c := start(t, s)
	// 1. a thread made of a draft only; 2. an agent's thread with a draft reply of the
	// user's; 3. a sent comment of the user's, then a draft after it.
	only := comment(t, s, user, c, secret+"-only")
	ath := comment(t, s, agent, c, "エージェントの指摘")
	if _, err := s.Review.Reply(ctx, user, string(ath.ID), secret+"-reply"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review.Resolve(ctx, user, string(ath.ID)); err != nil {
		t.Fatal(err)
	}
	ov, _ := s.Query.Thread(ctx, user, string(only.ID))
	draftOnly := ov.Comments[0].ID
	av, _ := s.Query.Thread(ctx, user, string(ath.ID))
	draftReply := av.Comments[1].ID

	for _, by := range []actor.Actor{agent, mcp, actor.AgentMCP("x")} {
		t.Run(string(by), func(t *testing.T) {
			var seen []string
			add := func(v any) { b, _ := json.Marshal(v); seen = append(seen, string(b)) }
			for _, st := range []string{"", "open", "addressed", "resolved", "all"} {
				for _, na := range []*bool{nil, new(true), new(false)} {
					ths, err := s.Query.Threads(ctx, by, string(c.ID), app.ThreadFilter{State: st, NeedsAgent: na})
					if err != nil {
						t.Fatal(err)
					}
					for _, th := range ths {
						if th.ID == string(only.ID) {
							t.Errorf("state %q: the draft-only thread is listed", st)
						}
						if th.NeedsAgent {
							t.Errorf("state %q: needs_agent is true with nothing handed off: %+v", st, th)
						}
					}
					add(ths)
				}
			}
			sum, err := s.Query.Summary(ctx, by, string(c.ID))
			if err != nil || sum.Threads.Open != 0 || sum.Threads.Resolved != 1 || sum.Threads.Addressed != 0 {
				t.Errorf("summary counts = %+v, %v", sum.Threads, err)
			}
			add(sum)
			d, err := s.Query.Detail(ctx, by, string(c.ID))
			if err != nil || d.Threads.Open != 0 || d.Threads.Resolved != 1 {
				t.Errorf("detail counts = %+v, %v", d.Threads, err)
			}
			add(d)
			list, _ := s.Query.Changes(ctx, by)
			if len(list) != 1 || list[0].Threads.Open != 0 || list[0].Threads.Resolved != 1 {
				t.Errorf("changes = %+v", list)
			}
			add(list)
			// By the whole id and by the last 6 characters.
			for _, ref := range []string{string(only.ID), suffix(string(only.ID))} {
				if _, err := s.Query.Thread(ctx, by, ref); !errors.Is(err, app.ErrThreadNotFound) {
					t.Errorf("Thread(%q) = %v", ref, err)
				}
				if _, err := s.Review.Reply(ctx, by, ref, "x"); !errors.Is(err, app.ErrThreadNotFound) {
					t.Errorf("Reply(%q) = %v", ref, err)
				}
			}
			for _, ref := range []string{string(ath.ID), suffix(string(ath.ID))} {
				v, err := s.Query.Thread(ctx, by, ref)
				if err != nil || len(v.Comments) != 1 {
					t.Errorf("Thread(%q) = %+v, %v", ref, v, err)
				}
				add(v)
			}
			// The id of an unreadable thread is as unknown as one that was never made.
			_, e1 := s.Query.Thread(ctx, by, string(only.ID))
			_, e2 := s.Query.Thread(ctx, by, "th_01J00000000000000000000001")
			if fmt.Sprint(e1) != fmt.Sprint(e2) {
				t.Errorf("the draft thread's error %q differs from an unknown thread's %q", e1, e2)
			}
			_, e1 = s.Review.Reply(ctx, by, string(only.ID), "x")
			_, e2 = s.Review.Reply(ctx, by, "th_01J00000000000000000000001", "x")
			if fmt.Sprint(e1) != fmt.Sprint(e2) {
				t.Errorf("Reply's error on the draft thread %q differs from an unknown thread's %q", e1, e2)
			}
			// Drafts are not the agent's to edit or delete, by id or by suffix.
			for _, ref := range []string{draftOnly, suffix(draftOnly), draftReply, suffix(draftReply)} {
				if _, err := s.Review.EditDraft(ctx, by, ref, "x"); !errors.Is(err, actor.ErrUserOnly) {
					t.Errorf("EditDraft(%q) = %v", ref, err)
				}
				if _, err := s.Review.DeleteDraft(ctx, by, ref); !errors.Is(err, actor.ErrUserOnly) {
					t.Errorf("DeleteDraft(%q) = %v", ref, err)
				}
			}
			for _, out := range seen {
				if strings.Contains(out, "SECRET") {
					t.Errorf("a draft is in %s", out)
				}
			}
		})
	}
	// The drafts are still there for the user, unchanged.
	ov, _ = s.Query.Thread(ctx, user, string(only.ID))
	if len(ov.Comments) != 1 || ov.Comments[0].Body != secret+"-only" || !ov.Comments[0].Draft {
		t.Errorf("the user's draft = %+v", ov)
	}
	av, _ = s.Query.Thread(ctx, user, string(ath.ID))
	if len(av.Comments) != 2 || av.Comments[1].Body != secret+"-reply" {
		t.Errorf("the user's reply = %+v", av)
	}
}

// A draft handed off is sent; one written after it is a draft again and stays hidden, and
// it does not make the thread wait for the agent.
func TestAttackDraftAfterHandOff(t *testing.T) {
	t.Parallel()
	_, s := setup(t)
	c := start(t, s)
	th := comment(t, s, user, c, "渡す指摘")
	if _, err := s.Review.HandOff(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review.Reply(ctx, agent, string(th.ID), "直しました"); err != nil {
		t.Fatal(err)
	}
	if err := s.Review.TakeBack(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review.Reply(ctx, user, string(th.ID), secret+"-later"); err != nil {
		t.Fatal(err)
	}
	for _, by := range []actor.Actor{agent, mcp} {
		v, err := s.Query.Thread(ctx, by, string(th.ID))
		if err != nil || len(v.Comments) != 2 {
			t.Fatalf("%s sees %+v, %v", by, v, err)
		}
		if v.NeedsAgent {
			t.Errorf("%s: a draft made the thread wait for the agent", by)
		}
		ths, _ := s.Query.Threads(ctx, by, string(c.ID), app.ThreadFilter{NeedsAgent: new(true)})
		if len(ths) != 0 {
			t.Errorf("%s: needs-agent lists %+v", by, ths)
		}
		b, _ := json.Marshal(v)
		if strings.Contains(string(b), "SECRET") {
			t.Errorf("a draft is in %s", b)
		}
	}
}

// --- 3. ids that are not the ones asked for ---------------------------------------------

func TestAttackMalformedIDs(t *testing.T) {
	t.Parallel()
	_, s := setup(t)
	c := start(t, s)
	th := comment(t, s, agent, c, "x")
	dth := comment(t, s, user, c, "d")
	dv, _ := s.Query.Thread(ctx, user, string(dth.ID))
	tid, cid := string(th.ID), string(c.ID)
	bad := []string{
		"", " ", "%", "%%%%%%", "_", "______", "'", "' OR 1=1 --", "\"; DROP TABLE threads; --", "*", "..", "../..",
		"th_", "th_%", "th_" + strings.Repeat("%", 26), "th_01J8Z2DWC614PJ03VKDSHABH9\n", "\nABCDEF", suffix(tid) + "\n",
		strings.ToLower(suffix(tid)), strings.ToLower(tid), strings.ToUpper("th_") + tid[3:], tid + " ", " " + tid,
		tid[:len(tid)-1], tid + "0", suffix(tid) + "0", suffix(tid)[1:], "ＡＢＣＤＥＦ", "００００００", "ABCDEI", "ABCDEL", "ABCDEO", "ABCDEU",
		"\x00\x00\x00\x00\x00\x00", suffix(tid) + "\x00", cid, suffix(cid),
	}
	// A lowercased id whose letters happen to be all digits (a suffix of six digits, about
	// one id in a thousand) is the id itself, not a malformed one.
	bad = slices.DeleteFunc(bad, func(ref string) bool { return ref == tid || ref == suffix(tid) })
	// A comment's id is not a thread's.
	for _, ref := range []string{dv.Comments[0].ID, suffix(dv.Comments[0].ID)} {
		if _, err := s.Query.Thread(ctx, user, ref); err == nil {
			t.Errorf("Thread(%q) worked", ref)
		}
		if _, err := s.Review.Resolve(ctx, user, ref); err == nil {
			t.Errorf("Resolve(%q) worked", ref)
		}
	}
	for _, ref := range bad {
		if v, err := s.Query.Thread(ctx, user, ref); err == nil {
			t.Errorf("Thread(%q) = %+v", ref, v)
		}
		if _, err := s.Review.Reply(ctx, agent, ref, "x"); err == nil {
			t.Errorf("Reply(%q) worked", ref)
		}
		if _, err := s.Review.Resolve(ctx, user, ref); err == nil {
			t.Errorf("Resolve(%q) worked", ref)
		}
		if _, err := s.Review.Reopen(ctx, user, ref); err == nil {
			t.Errorf("Reopen(%q) worked", ref)
		}
		if _, err := s.Review.EditDraft(ctx, user, ref, "x"); err == nil {
			t.Errorf("EditDraft(%q) worked", ref)
		}
		if _, err := s.Review.DeleteDraft(ctx, user, ref); err == nil {
			t.Errorf("DeleteDraft(%q) worked", ref)
		}
	}
	for _, ref := range append(bad, "") {
		if ref == "" || ref == cid || ref == suffix(cid) {
			continue
		}
		if _, err := s.Query.Threads(ctx, user, ref, app.ThreadFilter{}); err == nil {
			t.Errorf("Threads(%q) worked", ref)
		}
		if _, err := s.Review.HandOff(ctx, user, ref); err == nil {
			t.Errorf("HandOff(%q) worked", ref)
		}
		if err := s.Review.Close(ctx, user, ref); err == nil {
			t.Errorf("Close(%q) worked", ref)
		}
		if _, err := s.Review.AddComment(ctx, agent, app.CommentInput{Change: ref, Body: "x"}); err == nil {
			t.Errorf("AddComment(%q) worked", ref)
		}
		if _, err := s.Query.Diff(ctx, ref, ""); err == nil {
			t.Errorf("Diff(%q) worked", ref)
		}
	}
	// Nothing changed and nothing is lost.
	ths, _ := s.Query.Threads(ctx, user, string(c.ID), app.ThreadFilter{State: "all"})
	if len(ths) != 2 || ths[0].State != "open" || ths[1].State != "open" || len(ths[0].Comments)+len(ths[1].Comments) != 2 {
		t.Errorf("threads = %+v", ths)
	}
	if got, _ := s.Query.Changes(ctx, user); len(got) != 1 || got[0].State != "open" {
		t.Errorf("changes = %+v", got)
	}
}

// Threads of one change are not those of another, and a thread's id works for its own change only.
func TestAttackOtherChange(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	cx := start(t, s)
	r.Switch("main")
	r.Feature("feat/y", "b.go", "b\n")
	cy, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/y", Title: "Y"})
	if err != nil {
		t.Fatal(err)
	}
	thx := comment(t, s, agent, cx, "on x")
	thy, err := s.Review.AddComment(ctx, agent, app.CommentInput{Change: string(cy.ID), Body: "on y", Path: "b.go", Line: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		change string
		own    string
		other  string
	}{{string(cx.ID), string(thx.ID), string(thy.ID)}, {string(cy.ID), string(thy.ID), string(thx.ID)}} {
		ths, _ := s.Query.Threads(ctx, user, c.change, app.ThreadFilter{State: "all"})
		if len(ths) != 1 || ths[0].ID != c.own {
			t.Errorf("change %s lists %+v", c.change, ths)
		}
	}
	// The line of x's file is not in y's diff.
	if _, err := s.Review.AddComment(ctx, agent, app.CommentInput{Change: string(cy.ID), Body: "x", Path: "a.go", Line: 10}); err == nil {
		t.Error("commented on a file that is in the other change's diff only")
	}
	// The diff of a change is its own.
	d, err := s.Query.Diff(ctx, string(cy.ID), "a.go")
	if err == nil {
		t.Errorf("Diff of y has a.go: %+v", d)
	}
	// Closing x leaves y's threads writable.
	if err := s.Review.Close(ctx, user, string(cx.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review.Reply(ctx, agent, string(thx.ID), "x"); !errors.Is(err, review.ErrChangeClosed) {
		t.Errorf("reply to a closed change's thread = %v", err)
	}
	if _, err := s.Review.Reply(ctx, agent, string(thy.ID), "x"); err != nil {
		t.Errorf("reply to y = %v", err)
	}
	if _, err := s.Review.Resolve(ctx, user, string(thx.ID)); !errors.Is(err, review.ErrChangeClosed) {
		t.Errorf("resolve in a closed change = %v", err)
	}
}

// Two threads (or changes) whose ids end in the same 6 characters: the suffix is refused.
func TestAttackAmbiguousSuffix(t *testing.T) {
	t.Parallel()
	_, s := setup(t)
	c := start(t, s)
	mk := func(id string) {
		err := s.store.Update(ctx, func(tx *store.Tx) error {
			return tx.InsertThread(review.Thread{ID: review.ThreadID(id), ChangeID: c.ID, State: review.ThreadOpen, CreatedBy: agent, CreatedAt: time.Now(), UpdatedAt: time.Now()})
		})
		if err != nil {
			t.Fatal(err)
		}
		err = s.store.Update(ctx, func(tx *store.Tx) error {
			return tx.InsertComment(review.Comment{ID: review.CommentID("cm_" + id[3:]), ThreadID: review.ThreadID(id), Author: agent, State: review.SentLocal, Body: "x", CreatedAt: time.Now(), UpdatedAt: time.Now()})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	a, b := "th_01J00000000000000000AAAAAA", "th_01J00000000000000001AAAAAA"
	mk(a)
	mk(b)
	for _, f := range []func() error{
		func() error { _, err := s.Query.Thread(ctx, user, "AAAAAA"); return err },
		func() error { _, err := s.Review.Reply(ctx, agent, "AAAAAA", "x"); return err },
		func() error { _, err := s.Review.Resolve(ctx, user, "AAAAAA"); return err },
	} {
		if err := f(); !errors.Is(err, app.ErrAmbiguous) {
			t.Errorf("ambiguous suffix = %v", err)
		}
	}
	if v, err := s.Query.Thread(ctx, user, a); err != nil || v.ID != a || v.State != "open" {
		t.Errorf("full id = %+v, %v", v, err)
	}
}

// --- 4. limits --------------------------------------------------------------------------

func TestAttackBodyLimits(t *testing.T) {
	t.Parallel()
	_, s := setup(t)
	c := start(t, s)
	for _, tc := range []struct {
		name string
		body string
		ok   bool
	}{
		{"max", strings.Repeat("a", 65536), true},
		{"max+1", strings.Repeat("a", 65537), false},
		{"max multi-byte", strings.Repeat("あ", 21845) + "a", true}, // 65,536 bytes
		{"max+1 multi-byte", strings.Repeat("あ", 21845) + "aa", false},
		{"bad utf-8", "a\xffb", false},
		{"bad utf-8 at the end", "ab\xe3\x81", false},
		{"overlong", "\xc0\xaf", false},
		{"surrogate", "\xed\xa0\x80", false},
		{"empty", "", false},
		{"blanks", " \t\n ", false},
		{"nul", "a\x00b", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.Review.AddComment(ctx, agent, app.CommentInput{Change: string(c.ID), Body: tc.body})
			if (err == nil) != tc.ok {
				t.Errorf("AddComment = %v, ok=%v", err, tc.ok)
			}
			var ie *app.InputError
			if err != nil && !errors.As(err, &ie) {
				t.Errorf("error is not an input error: %v", err)
			}
		})
	}
	// What was accepted is read back whole (a NUL is dropped as a control, nothing else).
	ths, _ := s.Query.Threads(ctx, user, string(c.ID), app.ThreadFilter{})
	got := map[int]bool{}
	for _, th := range ths {
		got[len(th.Comments[0].Body)] = true
	}
	for _, n := range []int{65536, 3*21845 + 1, 2} {
		if !got[n] {
			t.Errorf("no comment of %d bytes came back (%v)", n, got)
		}
	}
}

func TestAttackTitleDescriptionMessageLimits(t *testing.T) {
	t.Parallel()
	_, s := setup(t)
	for _, tc := range []struct {
		title string
		ok    bool
	}{
		{strings.Repeat("a", 256), true},
		{strings.Repeat("a", 257), false},
		{strings.Repeat("あ", 256), true},
		{strings.Repeat("あ", 257), false},
		{strings.Repeat("😀", 256), true},
		{strings.Repeat("😀", 257), false},
		{"a\xff", false},
		{"", false},
		{"   ", false},
		{"a\x00b", false},
		{"a b", false},
		{"a\u0085b", false},
		{"a\rb", false},
		{"a\tb", false},
		{"a\x1b[2Jb", false},
		{"rlo‮fdp", true}, // shown through termsafe, not refused
	} {
		_, err := s.Review.StartReview(ctx, agent, app.StartInput{Title: tc.title})
		if (err == nil) != tc.ok {
			t.Errorf("StartReview(title %q…) = %v, ok=%v", clip(tc.title), err, tc.ok)
		}
		if err == nil {
			list, _ := s.Query.Changes(ctx, agent)
			if len(list) == 0 || list[0].State != "open" { // the newest first
				t.Fatalf("changes = %+v", list)
			}
			if err := s.Review.Close(ctx, user, list[0].ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, tc := range []struct {
		body string
		ok   bool
	}{
		{strings.Repeat("a", 65000), true},
		{strings.Repeat("a", 65001), false},
		{strings.Repeat("あ", 21666) + "ab", true}, // 64,998 + 2
		{strings.Repeat("あ", 21667) + "a", false}, // 65,002
		{"a\xff", false},
		{"", true},
		{"a\x00b", true},
	} {
		c, err := s.Review.StartReview(ctx, agent, app.StartInput{Title: "t", Body: tc.body})
		if (err == nil) != tc.ok {
			t.Errorf("StartReview(body of %d bytes) = %v, ok=%v", len(tc.body), err, tc.ok)
		}
		if err == nil {
			if _, err := s.Review.UpdateDescription(ctx, agent, "", string(c.ID), nil, new(tc.body)); err != nil {
				t.Errorf("UpdateDescription of the same body = %v", err)
			}
			if _, err := s.Review.UpdateDescription(ctx, agent, "", string(c.ID), nil, new(tc.body+"a")); (err == nil) != (len(tc.body)+1 <= 65000) {
				t.Errorf("UpdateDescription +1 = %v", err)
			}
			s.Review.Close(ctx, user, string(c.ID))
		}
	}
	c := start(t, s)
	if _, err := s.Review.UpdateDescription(ctx, agent, "", string(c.ID), new(strings.Repeat("a", 257)), nil); err == nil {
		t.Error("UpdateDescription with a long title")
	}
	if _, err := s.Review.UpdateDescription(ctx, agent, "", string(c.ID), nil, nil); err == nil {
		t.Error("UpdateDescription with nothing")
	}
	if _, err := s.Review.UpdateDescription(ctx, agent, "", string(c.ID), new(""), nil); err == nil {
		t.Error("UpdateDescription with an empty title")
	}
	// The message of a request.
	if _, err := s.Review.AddComment(ctx, user, app.CommentInput{Change: string(c.ID), Body: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review.HandOff(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{strings.Repeat("a", 65537), "a\xff"} {
		if _, _, err := s.Review.RequestReview(ctx, agent, "", string(c.ID), m); err == nil {
			t.Errorf("RequestReview with a message of %d bytes", len(m))
		}
	}
	if _, _, err := s.Review.RequestReview(ctx, agent, "", string(c.ID), strings.Repeat("a", 65536)); err != nil {
		t.Errorf("RequestReview with a message of 65,536 bytes = %v", err)
	}
}

func clip(s string) string {
	if len(s) > 20 {
		return s[:20]
	}
	return s
}

// addThreads writes n threads (each with one sent comment) straight into the store.
func addThreads(t *testing.T, s *Services, changeID string, from, n int) {
	t.Helper()
	now := time.Now()
	err := s.store.Update(ctx, func(tx *store.Tx) error {
		for i := from; i < from+n; i++ {
			th := review.ThreadID(fmt.Sprintf("th_01K%023d", i))
			if err := tx.InsertThread(review.Thread{ID: th, ChangeID: review.ChangeID(changeID), State: review.ThreadOpen, CreatedBy: agent, CreatedAt: now, UpdatedAt: now}); err != nil {
				return err
			}
			if err := tx.InsertComment(review.Comment{ID: review.CommentID(fmt.Sprintf("cm_01K%023d", i)), ThreadID: th, Author: agent, State: review.SentLocal, Body: "x", Round: 0, CreatedAt: now, UpdatedAt: now}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// addLineDrafts puts n line drafts of `by` on b.go line 1 of change changeID (another
// person's pull request) straight into the store, as DraftReplyAt writes them (a local line
// thread with no comment and its draft), without running git's diff for each.
func addLineDrafts(t *testing.T, s *Services, changeID string, by actor.Actor, body string, n int) {
	t.Helper()
	now := time.Now()
	err := s.store.Update(ctx, func(tx *store.Tx) error {
		c, err := tx.Change(review.ChangeID(changeID))
		if err != nil {
			return err
		}
		for i := range n {
			th := review.NewLineDraftThread(review.ThreadID(fmt.Sprintf("th_01M%023d", i)), c, anchor.Anchor{Path: "b.go", Side: anchor.Right, StartLine: 1, Line: 1}, by, now)
			rp, err := review.WriteDraft(&th, c, nil, by, body, false, fmt.Sprintf("rp_01M%023d", i), now)
			if err != nil {
				return err
			}
			if err := tx.InsertThread(th); err != nil {
				return err
			}
			if err := tx.InsertReply(rp); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The thread limit of a change, first with many comments at once at its edge (what was
// TestAttackLimitsUnderRace): of 8 at once at the 2000th, exactly one is taken.
func TestAttackThreadLimit(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	c := start(t, s)
	addThreads(t, s, string(c.ID), 1, review.MaxThreadsPerChange-1)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Review.AddComment(ctx, agent, app.CommentInput{Change: string(c.ID), Body: "the 2000th"}); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("%d threads were added at the limit, want 1", ok)
	}
	for _, by := range []actor.Actor{agent, user} {
		if _, err := s.Review.AddComment(ctx, by, app.CommentInput{Change: string(c.ID), Body: "the 2001st"}); !errors.Is(err, review.ErrTooManyThreads) {
			t.Errorf("%s: the 2001st thread = %v", by, err)
		}
	}
	// A reply is not a thread.
	if _, err := s.Review.Reply(ctx, agent, fmt.Sprintf("th_01K%023d", 1), "ok"); err != nil {
		t.Errorf("reply at the thread limit = %v", err)
	}
	// Deleting a draft frees a place (the user's drafts count as threads).
	ths, _ := s.Query.Threads(ctx, user, string(c.ID), app.ThreadFilter{State: "all"})
	if len(ths) != review.MaxThreadsPerChange {
		t.Errorf("%d threads", len(ths))
	}
	// Another change has its own count.
	r.Switch("main")
	r.Feature("feat/z", "z.txt", "z\n")
	c2, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/z", Title: "Z"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review.AddComment(ctx, agent, app.CommentInput{Change: string(c2.ID), Body: "x"}); err != nil {
		t.Errorf("another change at the limit of the first: %v", err)
	}
}

func TestAttackCommentLimit(t *testing.T) {
	t.Parallel()
	_, s := setup(t)
	c := start(t, s)
	th := comment(t, s, agent, c, "1")
	now := time.Now()
	err := s.store.Update(ctx, func(tx *store.Tx) error {
		for i := 2; i < review.MaxCommentsPerThread; i++ { // the 499th
			if err := tx.InsertComment(review.Comment{ID: review.CommentID(fmt.Sprintf("cm_01K%023d", i)), ThreadID: th.ID, Author: agent, State: review.SentLocal, Body: "x", CreatedAt: now, UpdatedAt: now}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Review.Reply(ctx, agent, string(th.ID), "the 500th"); err != nil {
		t.Fatalf("the 500th comment: %v", err)
	}
	for _, by := range []actor.Actor{agent, user} {
		if _, err := s.Review.Reply(ctx, by, string(th.ID), "the 501st"); !errors.Is(err, review.ErrTooManyComments) {
			t.Errorf("%s: the 501st comment = %v", by, err)
		}
	}
}

// --- 5. refs, branches and lines ----------------------------------------------------------

func TestAttackStartBranchNames(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	r.Git("branch", "other", "feat/x")
	for _, head := range []string{
		"-x", "--help", "-", "--upload-pack=x", "feat/‮x", "feat/⁦x", "@{-1}", "@{-2}", "feat/x\n", "feat/x ", " feat/x",
		"feat/x\x00", "a..b", "feat/x..", "feat\x01x", "feat\x7fx", "feat\x1b[2J", "feat/x~1", "feat/x^", "HEAD", "@{0}", "refs/heads/feat/x",
		"heads/feat/x", "feat/x/", "feat/*", "feat/?", "feat\\x", "feat/x.lock", "feat//x",
	} {
		before, _ := s.Query.Changes(ctx, user)
		_, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: head, Title: "x"})
		if err == nil {
			t.Errorf("StartReview(head %q) worked", head)
		}
		var ie *app.InputError
		if err != nil && !errors.As(err, &ie) {
			t.Errorf("StartReview(head %q) = %v, not an input error", head, err)
		}
		if err != nil && !strings.Contains(fmt.Sprint(err), "‮") && strings.ContainsAny(fmt.Sprint(err), "\x1b\x00\x07") {
			t.Errorf("the error shows raw control characters: %q", err)
		}
		after, _ := s.Query.Changes(ctx, user)
		if len(before) != len(after) {
			t.Errorf("StartReview(head %q) made a change", head)
		}
		_, err = s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/x", Base: head, Title: "x"})
		if err == nil {
			t.Errorf("StartReview(base %q) worked", head)
		}
	}
	if list, _ := s.Query.Changes(ctx, user); len(list) != 0 {
		t.Errorf("changes = %+v", list)
	}
	// A branch that really has a bidi character in its name is refused, not shown.
	if _, err := r.TryGit("branch", "feat/‮y", "feat/x"); err == nil {
		if _, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/‮y", Title: "x"}); err == nil {
			t.Error("a branch with U+202E in its name was reviewed")
		}
	}
}

// A diff of one file in two hunks, an insertion that moves the new side, a deleted file, an
// added file, a rename, a binary file, an empty file and a mode change.
func shapedRepo(t *testing.T) (*gitfixture.Repo, *Services, review.Change) {
	r := gitfixture.New(t)
	r.Write("two.go", lines(40, nil))
	r.Write("ins.go", lines(30, nil))
	r.Write("gone.go", lines(5, nil))
	r.Write("old name.go", lines(8, nil))
	r.Write("bin.dat", "a\x00b\n")
	r.Write("mode.sh", "echo\n")
	r.Commit("base")
	r.Branch("feat/x")
	r.Write("two.go", lines(40, map[int]string{3: "changed 3", 35: "changed 35"}))
	// Two lines inserted after line 10.
	var b strings.Builder
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&b, "line %d\n", i)
		if i == 10 {
			b.WriteString("new a\nnew b\n")
		}
	}
	r.Write("ins.go", b.String())
	r.Git("rm", "-q", "gone.go")
	r.Write("added.go", "one\ntwo\nthree\n")
	r.Git("mv", "old name.go", "newer name.go")
	r.Write("bin.dat", "a\x00c\n")
	r.Write("empty.txt", "")
	if err := os.Chmod(filepath.Join(r.Dir, "mode.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.Commit("change")
	s := open(t, r.Dir)
	c, err := s.Review.StartReview(ctx, agent, app.StartInput{Title: "shapes"})
	if err != nil {
		t.Fatal(err)
	}
	return r, s, c
}

func TestAttackAnchorsAgainstTheDiff(t *testing.T) {
	t.Parallel()
	_, s, c := shapedRepo(t)
	d, err := s.Query.Diff(ctx, string(c.ID), "")
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	paths := map[string]bool{}
	for _, f := range d.Files {
		paths[string(f.Path)] = true
	}
	for _, p := range []string{"two.go", "ins.go", "gone.go", "added.go", "newer name.go", "bin.dat", "empty.txt", "mode.sh"} {
		if !paths[p] {
			t.Errorf("the diff has no %s (has %v)", p, paths)
		}
	}
	for _, tc := range []struct {
		name string
		in   app.CommentInput
		ok   bool
	}{
		{"hunk 1 first line", app.CommentInput{Path: "two.go", Line: 1}, true},
		{"hunk 1 last line", app.CommentInput{Path: "two.go", Line: 6}, true},
		{"between the hunks", app.CommentInput{Path: "two.go", Line: 7}, false},
		{"between the hunks, last", app.CommentInput{Path: "two.go", Line: 31}, false},
		{"hunk 2 first line", app.CommentInput{Path: "two.go", Line: 32}, true},
		{"range across two hunks", app.CommentInput{Path: "two.go", StartLine: 5, Line: 33}, false},
		{"range from a hunk to the gap", app.CommentInput{Path: "two.go", StartLine: 5, Line: 7}, false},
		{"range inside a hunk", app.CommentInput{Path: "two.go", StartLine: 1, Line: 6}, true},
		{"past the end of the file", app.CommentInput{Path: "two.go", Line: 41}, false},
		{"line 0", app.CommentInput{Path: "two.go", Line: 0}, false},
		{"negative", app.CommentInput{Path: "two.go", Line: -1}, false},
		{"negative start", app.CommentInput{Path: "two.go", StartLine: -3, Line: 3}, false},
		{"start after line", app.CommentInput{Path: "two.go", StartLine: 6, Line: 3}, false},
		{"huge", app.CommentInput{Path: "two.go", Line: math.MaxInt}, false},
		{"huge start", app.CommentInput{Path: "two.go", StartLine: math.MaxInt, Line: math.MaxInt}, false},
		{"min", app.CommentInput{Path: "two.go", StartLine: math.MinInt, Line: 3}, false},
		{"huge range", app.CommentInput{Path: "two.go", StartLine: 1, Line: math.MaxInt}, false},
		{"2^31", app.CommentInput{Path: "two.go", Line: 1 << 31}, false},
		// An insertion moves the new side by two: line 14 exists on the new side only.
		{"RIGHT on an inserted line", app.CommentInput{Path: "ins.go", Line: 11}, true},
		{"RIGHT after the insertion", app.CommentInput{Path: "ins.go", Line: 15}, true},
		{"RIGHT past the new hunk", app.CommentInput{Path: "ins.go", Line: 16}, false},
		{"LEFT where the old hunk ends", app.CommentInput{Path: "ins.go", Line: 13, Side: "LEFT"}, true},
		{"LEFT past the old hunk", app.CommentInput{Path: "ins.go", Line: 14, Side: "LEFT"}, false},
		{"LEFT range past the old hunk", app.CommentInput{Path: "ins.go", StartLine: 12, Line: 15, Side: "LEFT"}, false},
		{"lower case side", app.CommentInput{Path: "ins.go", Line: 8, Side: "left"}, false},
		{"side with a space", app.CommentInput{Path: "ins.go", Line: 8, Side: "LEFT "}, false},
		{"unknown side", app.CommentInput{Path: "ins.go", Line: 8, Side: "BOTH"}, false},
		// A deleted file has an old side only; an added file a new side only.
		{"deleted file, LEFT", app.CommentInput{Path: "gone.go", Line: 3, Side: "LEFT"}, true},
		{"deleted file, RIGHT", app.CommentInput{Path: "gone.go", Line: 3}, false},
		{"deleted file, past the end", app.CommentInput{Path: "gone.go", Line: 6, Side: "LEFT"}, false},
		{"added file, RIGHT", app.CommentInput{Path: "added.go", Line: 3}, true},
		{"added file, LEFT", app.CommentInput{Path: "added.go", Line: 1, Side: "LEFT"}, false},
		{"added file, past the end", app.CommentInput{Path: "added.go", Line: 4}, false},
		// A rename is the new path's; a pure rename has no line to comment on.
		{"renamed file, old path", app.CommentInput{Path: "old name.go", Line: 1}, false},
		{"renamed file, new path (no hunk)", app.CommentInput{Path: "newer name.go", Line: 1}, false},
		{"binary file", app.CommentInput{Path: "bin.dat", Line: 1}, false},
		{"empty file", app.CommentInput{Path: "empty.txt", Line: 1}, false},
		{"mode only", app.CommentInput{Path: "mode.sh", Line: 1}, false},
		{"file that is not changed", app.CommentInput{Path: "README", Line: 1}, false},
		{"unknown file", app.CommentInput{Path: "nope.go", Line: 1}, false},
		{"parent directory", app.CommentInput{Path: "../two.go", Line: 1}, false},
		{"dot path", app.CommentInput{Path: "./two.go", Line: 1}, false},
		{"absolute path", app.CommentInput{Path: "/etc/passwd", Line: 1}, false},
		{"with b/ prefix", app.CommentInput{Path: "b/two.go", Line: 1}, false},
		{"trailing slash", app.CommentInput{Path: "two.go/", Line: 1}, false},
		{"with a newline", app.CommentInput{Path: "two.go\n", Line: 1}, false},
		{"upper case", app.CommentInput{Path: "TWO.GO", Line: 1}, false},
		{"U+202E", app.CommentInput{Path: "two.go‮", Line: 1}, false},
		{"NUL", app.CommentInput{Path: "two.go\x00", Line: 1}, false},
		{"4,097 bytes", app.CommentInput{Path: strings.Repeat("a", 4097), Line: 1}, false},
		{"line without a path", app.CommentInput{Line: 3}, false},
		{"side without a path", app.CommentInput{Side: "LEFT"}, false},
		{"start line without a path", app.CommentInput{StartLine: 1}, false},
		{"path without a line", app.CommentInput{Path: "two.go"}, false},
		{"whole change", app.CommentInput{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.in.Change, tc.in.Body = string(c.ID), "x"
			th, err := s.Review.AddComment(ctx, agent, tc.in)
			if (err == nil) != tc.ok {
				t.Errorf("AddComment(%+v) = %v, ok=%v", tc.in, err, tc.ok)
			}
			if err != nil {
				var ie *app.InputError
				if !errors.As(err, &ie) {
					t.Errorf("not an input error: %v", err)
				}
			}
			if err == nil && tc.in.Path != "" {
				v, _ := s.Query.Thread(ctx, agent, string(th.ID))
				if v.Anchor == nil || string(v.Anchor.Path) != tc.in.Path || v.Anchor.CommitOID != c.HeadOID {
					t.Errorf("anchor = %+v", v.Anchor)
				}
			}
		})
	}
}

// A comment on a line of a head that has since moved is refused (the diff it was checked
// against is not the change's any more), not stored on the wrong lines.
func TestAttackCommentWhileHeadMoves(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	c := start(t, s)
	r.Write("a.go", lines(30, map[int]string{10: "fixed 10", 20: "second"}))
	r.Commit("more")
	if _, err := s.Review.HandOff(ctx, user, string(c.ID)); err == nil {
		t.Fatal("hand off with nothing")
	}
	// The change still points at its old head: line 20 is not in its diff.
	if _, err := s.Review.AddComment(ctx, agent, app.CommentInput{Change: string(c.ID), Body: "x", Path: "a.go", Line: 20}); err == nil {
		t.Error("commented on a line of a head the change does not have yet")
	}
}

// --- 6. where the store lives ------------------------------------------------------------

func TestAttackStoreLocationRefusals(t *testing.T) {
	t.Parallel()
	t.Run("yugao is a link", func(t *testing.T) {
		r := gitfixture.New(t)
		target := t.TempDir()
		if err := os.Symlink(target, filepath.Join(r.CommonDir(), store.DirName)); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(ctx, r.Dir, WithEnv(tenv(t))); err == nil {
			t.Error("opened")
		}
		if es, _ := os.ReadDir(target); len(es) != 0 {
			t.Errorf("wrote through the link: %v", es)
		}
	})
	t.Run("shared repository", func(t *testing.T) {
		r := gitfixture.New(t)
		if err := os.Chmod(r.CommonDir(), 0o775); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(ctx, r.Dir, WithEnv(tenv(t))); err == nil {
			t.Error("opened a group-writable common directory")
		}
		if _, err := os.Lstat(filepath.Join(r.CommonDir(), store.DirName)); err == nil {
			t.Error("made yugao/")
		}
	})
}

// A bare repository with a worktree attached: opened from the worktree, the store is the
// bare repository's (the common directory), and from the bare one nothing opens.
func TestAttackBareWithWorktree(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	bare := filepath.Join(filepath.Dir(r.Dir), "bare.git")
	r.Git("clone", "-q", "--bare", r.Dir, bare)
	b := gitfixture.At(t, bare)
	wt := filepath.Join(filepath.Dir(r.Dir), "wt")
	b.Git("worktree", "add", "-q", "-b", "feat/w", wt, "main")
	w := gitfixture.At(t, wt)
	w.Write("w.txt", "w\n")
	w.Commit("w")
	if _, err := Open(ctx, bare, WithEnv(tenv(t))); err == nil {
		t.Error("opened the bare repository")
	}
	if _, err := os.Stat(filepath.Join(bare, store.DirName)); err == nil {
		t.Error("made yugao/ in the bare repository before the check")
	}
	s, err := Open(ctx, wt, WithEnv(tenv(t)))
	if err != nil {
		// Refusing is allowed too: ADR 0106 says a bare repository is not used.
		if _, err2 := os.Stat(filepath.Join(bare, store.DirName)); err2 == nil {
			t.Errorf("refused (%v) but made yugao/", err)
		}
		return
	}
	defer s.Close()
	c, err := s.Review.StartReview(ctx, agent, app.StartInput{Title: "W"})
	if err != nil || c.HeadBranch != "feat/w" {
		t.Fatalf("start = %+v, %v", c, err)
	}
}

// The environment of the agent: every GIT_ variable that moves git, together.
func TestAttackGitEnvironment(t *testing.T) {
	t.Parallel()
	other := gitfixture.New(t)
	other.Write("o.txt", "o\n")
	other.Commit("o")
	r, s := setup(t)
	c := start(t, s)
	r.Write("a.go", lines(30, map[int]string{10: "fixed"}))
	r.Commit("fix") // before the environment is set: the fixture's own git runs without it
	marker := filepath.Join(t.TempDir(), "ran")
	script := filepath.Join(t.TempDir(), "x.sh")
	testenv.WriteScript(t, script, "#!/bin/sh\ntouch "+marker+"\n")
	setVar(t, "GIT_DIR", filepath.Join(other.Dir, ".git"))
	setVar(t, "GIT_WORK_TREE", other.Dir)
	setVar(t, "GIT_INDEX_FILE", filepath.Join(other.Dir, ".git", "index"))
	setVar(t, "GIT_COMMON_DIR", filepath.Join(other.Dir, ".git"))
	setVar(t, "GIT_OBJECT_DIRECTORY", filepath.Join(other.Dir, ".git", "objects"))
	setVar(t, "GIT_EXTERNAL_DIFF", script)
	setVar(t, "GIT_CONFIG_COUNT", "1")
	setVar(t, "GIT_CONFIG_KEY_0", "core.fsmonitor")
	setVar(t, "GIT_CONFIG_VALUE_0", script)
	setVar(t, "GIT_NAMESPACE", "evil")
	s2 := open(t, r.Dir)
	d, err := s2.Query.Detail(ctx, agent, string(c.ID))
	if err != nil || len(d.Files) != 1 || d.Files[0].Path != "a.go" || len(d.Commits) != 1 {
		t.Errorf("detail = %+v, %v", d, err)
	}
	if _, err := s2.Review.AddComment(ctx, user, app.CommentInput{Change: string(c.ID), Body: "x", Path: "a.go", Line: 10}); err != nil {
		t.Errorf("AddComment = %v", err)
	}
	if _, err := s2.Review.HandOff(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s2.Review.RequestReview(ctx, agent, "", string(c.ID), "x"); err != nil {
		t.Errorf("RequestReview = %v", err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a command named by the environment ran")
	}
	if _, err := os.Stat(filepath.Join(other.Dir, ".git", store.DirName)); err == nil {
		t.Error("made yugao/ in the repository GIT_DIR names")
	}
}

// --- 8. at the same time ---------------------------------------------------------------

// both runs a and b at the same moment and returns their errors.
func both(a, b func() error) (error, error) {
	var wg sync.WaitGroup
	var ea, eb error
	start := make(chan struct{})
	wg.Add(2)
	go func() { defer wg.Done(); <-start; ea = a() }()
	go func() { defer wg.Done(); <-start; eb = b() }()
	close(start)
	wg.Wait()
	return ea, eb
}

func TestAttackHandOffTwice(t *testing.T) {
	t.Parallel()
	for _, twoServices := range []bool{false, true} {
		t.Run(fmt.Sprintf("two services %v", twoServices), func(t *testing.T) {
			for i := 0; i < 5; i++ {
				r, s := setup(t)
				c := start(t, s)
				comment(t, s, user, c, "x")
				s2 := s
				if twoServices {
					s2 = open(t, r.Dir)
				}
				e1, e2 := both(
					func() error { _, err := s.Review.HandOff(ctx, user, string(c.ID)); return err },
					func() error { _, err := s2.Review.HandOff(ctx, user, string(c.ID)); return err },
				)
				if (e1 == nil) == (e2 == nil) {
					t.Fatalf("hand offs: %v, %v (exactly one must work)", e1, e2)
				}
				d, _ := s.Query.Detail(ctx, user, string(c.ID))
				if d.Round != 1 || d.Turn != "agent" {
					t.Fatalf("round %d, turn %s", d.Round, d.Turn)
				}
				ths, _ := s.Query.Threads(ctx, agent, string(c.ID), app.ThreadFilter{})
				if len(ths) != 1 || *ths[0].Comments[0].Round != 1 {
					t.Fatalf("threads = %+v", ths)
				}
				checkRounds(t, s, string(c.ID), 1, 1)
			}
		})
	}
}

// checkRounds checks the rounds table directly: n rounds, open of them still open.
func checkRounds(t *testing.T, s *Services, ref string, n, open int) {
	id := review.ChangeID(ref)
	t.Helper()
	err := s.store.View(ctx, func(tx *store.Tx) error {
		_, hasOpen, err := tx.OpenRound(id)
		if err != nil {
			return err
		}
		if hasOpen != (open == 1) {
			t.Errorf("open round = %v, want %v", hasOpen, open == 1)
		}
		c, err := tx.Change(id)
		if err != nil {
			return err
		}
		if c.Round != n {
			t.Errorf("change.round = %d, want %d", c.Round, n)
		}
		if (c.Turn == review.TurnAgent) != hasOpen {
			t.Errorf("turn %s with open round %v", c.Turn, hasOpen)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAttackRequestReviewTwice(t *testing.T) {
	t.Parallel()
	for _, twoServices := range []bool{false, true} {
		t.Run(fmt.Sprintf("two services %v", twoServices), func(t *testing.T) {
			for i := 0; i < 5; i++ {
				r, s := setup(t)
				c := start(t, s)
				comment(t, s, user, c, "x")
				if _, err := s.Review.HandOff(ctx, user, string(c.ID)); err != nil {
					t.Fatal(err)
				}
				r.Write("a.go", lines(30, map[int]string{10: "fixed"}))
				r.Commit("fix")
				s2 := s
				if twoServices {
					s2 = open(t, r.Dir)
				}
				e1, e2 := both(
					func() error { _, _, err := s.Review.RequestReview(ctx, agent, "", string(c.ID), "one"); return err },
					func() error { _, _, err := s2.Review.RequestReview(ctx, mcp, "", string(c.ID), "two"); return err },
				)
				if (e1 == nil) == (e2 == nil) {
					t.Fatalf("requests: %v, %v (exactly one must work)", e1, e2)
				}
				d, _ := s.Query.Detail(ctx, user, string(c.ID))
				if d.Turn != "user" || d.Round != 1 || (d.LastRoundMessage != "one") == (d.LastRoundMessage != "two") {
					t.Fatalf("detail = %+v", d)
				}
				checkRounds(t, s, string(c.ID), 1, 0)
			}
		})
	}
}

// A hand off and a request at once, and a hand off and a take back: whatever the order,
// the turn and the open round agree.
func TestAttackTurnRaces(t *testing.T) {
	t.Parallel()
	for i := 0; i < 10; i++ {
		r, s := setup(t)
		c := start(t, s)
		comment(t, s, user, c, "x")
		s2 := open(t, r.Dir)
		both(
			func() error { _, err := s.Review.HandOff(ctx, user, string(c.ID)); return err },
			func() error { _, _, err := s2.Review.RequestReview(ctx, agent, "", string(c.ID), "x"); return err },
		)
		d, _ := s.Query.Detail(ctx, user, string(c.ID))
		checkRounds(t, s, string(c.ID), d.Round, map[bool]int{true: 1, false: 0}[d.Turn == "agent"])
		both(
			func() error { return s.Review.TakeBack(ctx, user, string(c.ID)) },
			func() error { _, err := s2.Review.HandOff(ctx, user, string(c.ID)); return err },
		)
		d, _ = s.Query.Detail(ctx, user, string(c.ID))
		checkRounds(t, s, string(c.ID), d.Round, map[bool]int{true: 1, false: 0}[d.Turn == "agent"])
	}
}

// Starting the same branch at once makes one change.
func TestAttackStartTwiceAtOnce(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	s2 := open(t, r.Dir)
	e1, e2 := both(
		func() error { _, err := s.Review.StartReview(ctx, agent, app.StartInput{Title: "1"}); return err },
		func() error { _, err := s2.Review.StartReview(ctx, mcp, app.StartInput{Title: "2"}); return err },
	)
	if (e1 == nil) == (e2 == nil) {
		t.Fatalf("starts: %v, %v", e1, e2)
	}
	if list, _ := s.Query.Changes(ctx, user); len(list) != 1 {
		t.Errorf("changes = %+v", list)
	}
}

// A request while the branch moves: the head it records is one that existed.
func TestAttackRequestWhileCommitting(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	c := start(t, s)
	comment(t, s, user, c, "x")
	if _, err := s.Review.HandOff(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	r.Write("a.go", lines(30, map[int]string{10: "fixed"}))
	want := r.Commit("fix")
	if _, _, err := s.Review.RequestReview(ctx, agent, "", string(c.ID), "x"); err != nil {
		t.Fatal(err)
	}
	d, _ := s.Query.Detail(ctx, user, string(c.ID))
	if d.HeadOID != want || d.BaseOID != c.BaseOID {
		t.Errorf("head %s base %s, want %s %s", d.HeadOID, d.BaseOID, want, c.BaseOID)
	}
}

// On a file system that ignores case, "FEAT/X" finds the branch feat/x. A review of it
// must not be a second live review of the same branch.
func TestAttackBranchNameCase(t *testing.T) {
	t.Parallel()
	_, s := setup(t)
	c := start(t, s)
	c2, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: "FEAT/X", Title: "again"})
	if err != nil {
		return // refused: case-sensitive file system, or yugao checked
	}
	t.Errorf("a second live review of feat/x was started as %q (%s, first %s)", c2.HeadBranch, c2.ID, c.ID)
}

// A renamed file (names of different lengths) does not stop the diff of the change from being read.
func TestAttackRenameDoesNotBreakTheReview(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	r.Write("a.txt", "same\ncontent\nhere\nfor\nrename\nplease\n")
	r.Commit("base")
	r.Branch("feat/r")
	r.Git("mv", "a.txt", "bb.txt")
	r.Write("c.go", "x\n")
	r.Commit("mv")
	s := open(t, r.Dir)
	c, err := s.Review.StartReview(ctx, agent, app.StartInput{Title: "rename"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Query.Detail(ctx, user, string(c.ID)); err != nil {
		t.Errorf("Detail = %v", err)
	}
	if _, err := s.Review.AddComment(ctx, agent, app.CommentInput{Change: string(c.ID), Body: "x", Path: "c.go", Line: 1}); err != nil {
		t.Errorf("AddComment on another file = %v", err)
	}
}

// The head branch is deleted while the agent works: the request is refused and the turn,
// the round and the head stay as they were.
func TestAttackRequestWithBranchGone(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	c := start(t, s)
	comment(t, s, user, c, "x")
	if _, err := s.Review.HandOff(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	r.Switch("main")
	r.Git("branch", "-D", "feat/x")
	if _, _, err := s.Review.RequestReview(ctx, agent, "", string(c.ID), "x"); err == nil {
		t.Error("requested a review of a branch that is gone")
	}
	d, _ := s.Query.Detail(ctx, user, string(c.ID))
	if d.Turn != "agent" || d.HeadOID != c.HeadOID {
		t.Errorf("detail = %+v", d)
	}
	checkRounds(t, s, string(c.ID), 1, 1)
	if err := s.Review.TakeBack(ctx, user, string(c.ID)); err != nil {
		t.Errorf("TakeBack = %v", err)
	}
}

// The head branch is moved back to the base: the review of "no commits" is refused or
// recorded whole, never half-written.
func TestAttackRequestWithBranchAtBase(t *testing.T) {
	t.Parallel()
	r, s := setup(t)
	c := start(t, s)
	comment(t, s, user, c, "x")
	if _, err := s.Review.HandOff(ctx, user, string(c.ID)); err != nil {
		t.Fatal(err)
	}
	r.Git("update-ref", "refs/heads/feat/x", r.OID("main"))
	_, _, err := s.Review.RequestReview(ctx, agent, "", string(c.ID), "x")
	d, derr := s.Query.Detail(ctx, user, string(c.ID))
	if derr != nil {
		t.Fatalf("Detail after the branch moved to the base: %v", derr)
	}
	if err == nil && (d.HeadOID != r.OID("main") || len(d.Files) != 0) {
		t.Errorf("recorded %+v", d)
	}
}
