package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// forge runs q on the store past its CHECK constraints and foreign keys, as a writer in the
// sandbox may.
func (w *theirsFix) forge(t *testing.T, q string, args ...any) {
	t.Helper()
	db := w.sendFix.db(t)
	db.SetMaxOpenConns(1)
	for _, p := range []string{`PRAGMA ignore_check_constraints = ON`, `PRAGMA foreign_keys = OFF`} {
		if _, err := db.Exec(p); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// A row rewritten from outside is no suggestion, and it takes nothing down with it: the
// other draft's suggestion is listed and answered, and the review is approved.
func TestSuggestForgedRowsAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, set := range map[string]string{
		"a megabyte of reason":   `reason = replace(hex(zeroblob(524288)), '00', 'aa')`,
		"no reason":              `reason = ''`,
		"reason of controls":     `reason = char(27, 7, 8238, 8203)`,
		"reason of bytes":        `reason = x'fffefd'`,
		"another writer":         `suggested_by = 'agent:other'`,
		"the user as writer":     `suggested_by = 'user:tui'`,
		"writer with a NUL":      `suggested_by = suggested_by || char(0) || 'x'`,
		"unknown decision":       `decision = 'maybe'`,
		"decided at no time":     `decided_at = ''`,
		"version of text":        `version = '1e0x'`,
		"version below":          `version = -1`,
		"version past":           `version = 9223372036854775807`,
		"another version":        `version = 2`,
		"another change":         `change_id = 'ch_01J0000000000000000000ZZZZ'`,
		"a thread of no form":    `thread_id = char(27) || '[2J'`,
		"another thread":         `thread_id = 'th_01J0000000000000000000ZZZZ'`,
		"request of no form":     `request_id = 'req'`,
		"head of no form":        `head_oid = 'HEAD'`,
		"time of no form":        `suggested_at = 'soon'`,
		"everything very large":  `reason = replace(hex(zeroblob(524288)), '00', 'aa'), head_oid = reason, request_id = reason, suggested_at = reason`,
		"nothing but the answer": `decision = 'kept'`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, id, threads := two(t)
			bad, good := w.replyID(t, threads[0]), w.replyID(t, threads[1])
			w.forge(t, `UPDATE withdraw_suggestions SET `+set+` WHERE reply_id = ?`, bad)
			seen := w.seen(t, id)
			if len(seen) != 1 || seen[0].ReplyID != good {
				t.Fatalf("suggestions = %+v", seen)
			}
			if ov := w.overview(t, id); ov.Suggested != 1 {
				t.Errorf("the overview tells %d", ov.Suggested)
			}
			pv := w.prepareReview(t, id)
			for i := range pv.Lines {
				pv.Lines[i].Selected = true
			}
			if _, err := w.publish.ApprovalDigests(ctx, actor.UserWeb, pv); err != nil {
				t.Errorf("web: %v", err)
			}
			if err := w.review.TakeSuggestions(ctx, pubUser, id, seen); err != nil {
				t.Fatalf("take the other: %v", err)
			}
			if _, err := w.publish.ApproveReview(ctx, pubUser, w.prepareReview(t, id)); err != nil {
				t.Errorf("approve what is left: %v", err)
			}
		})
	}
}

// A draft whose own row would make no withdrawn one has no suggestion to answer, so that
// withdrawing all of those shown still goes.
func TestSuggestForgedDraftRowAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, set := range []string{`created_at = 'x'`, `updated_at = ''`, `head_oid = 'main'`} {
		w, id, threads := two(t)
		w.forge(t, `UPDATE gh_replies SET `+set+` WHERE thread_id = ?`, threads[0])
		seen := w.seen(t, id)
		if len(seen) != 1 || seen[0].ReplyID != w.replyID(t, threads[1]) {
			t.Fatalf("%s: suggestions = %+v", set, seen)
		}
		if err := w.review.TakeSuggestions(ctx, pubUser, id, seen); err != nil {
			t.Errorf("%s: %v", set, err)
		}
	}
}

// Rows of no draft, however many and whatever they hold, are read by nothing.
func TestSuggestOrphanRowsAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := two(t)
	w.forge(t, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 3000)
  INSERT INTO withdraw_suggestions (reply_id, change_id, thread_id, version, reason, suggested_by, request_id, head_oid, suggested_at)
  SELECT 'rp_orphan' || i, ?, 'x', 1, char(27), 'agent:cli', 'x', 'x', 'x' FROM n`, id)
	seen := w.seen(t, id)
	if len(seen) != 2 {
		t.Fatalf("suggestions = %d", len(seen))
	}
	if err := w.review.TakeSuggestions(ctx, pubUser, id, seen); err != nil {
		t.Fatal(err)
	}
}

// The draft's row has a request id of no form: it is still withdrawn as suggested.
func TestTakeSuggestionBadReplyRequestAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, thread, _ := suggested(t)
	w.forge(t, `UPDATE gh_replies SET request_id = char(27) || 'x' WHERE thread_id = ?`, thread)
	if err := w.review.TakeSuggestions(ctx, pubUser, id, w.seen(t, id)); err != nil {
		t.Fatal(err)
	}
}

// Whatever the agent's reason holds, what the screen shows of it is what the user's answer
// is taken for, and the approval of a screen that showed it goes.
func TestSuggestOddReasonAnsweredAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	odd := []string{
		"a\x1b[2J\x1b]0;x\x07b", "a\u202eb\u2066c", "a\u2028b\u2029c", "a\r\nb\tc",
		"\U0001F468\u200d\U0001F469\u200d\U0001F467", "a\u200d\ufe0f\u200bb", "\u2764\u200b\ufe0f", "x\U000E0041\U000E007F",
		"\u3042\u200c\u3044", "\u261d\U0001F3FD\u200d\x1b\ufe0f", strings.Repeat("\x1b", review.MaxWithdrawReason-1) + "a",
		strings.Repeat("長", review.MaxWithdrawReason/3),
	}
	for _, reason := range odd {
		for _, answer := range []string{"take", "keep", "approve"} {
			w, id, thread, req := accepted(t)
			if _, err := w.review.WithdrawDraft(ctx, pubAgent, WithdrawInput{Thread: thread, Reason: reason, Request: req}); err != nil {
				t.Fatalf("%q: %v", reason, err)
			}
			ss := w.suggestions(t, id)
			if len(ss) != 1 {
				t.Fatalf("%q: told the agent it is suggested, the user sees %d", reason, len(ss))
			}
			var err error
			switch answer {
			case "take":
				err = w.review.TakeSuggestions(ctx, pubUser, id, []review.SuggestionSeen{ss[0].Seen()})
			case "keep":
				err = w.review.KeepSuggested(ctx, pubUser, ss[0].Seen())
			case "approve":
				pv := w.prepareReview(t, id)
				pv.Lines[0].Selected = true
				_, err = w.publish.ApproveReview(ctx, pubUser, pv)
			}
			if err != nil {
				t.Errorf("%q, %s: %v", reason, answer, err)
			}
		}
	}
}

// termsafe made twice (the store's reading, then the screen's Text) is the same as once: an
// answer compares the two.
func TestSuggestSeenStableAttack(t *testing.T) {
	t.Parallel()
	runes := []rune{'a', '1', '#', 0x1b, 0x200b, 0x200c, 0x200d, 0x202e, 0x2028, 0xfe0e, 0xfe0f, 0x20e3, 0x2764, 0x1f468, 0x1f3fd,
		0x1f3f4, 0xe0061, 0xe007f, 0x1f1ef, 0x034f, 0x2060, 0x180b, 0x1820, 0x3042, 0xfffd, 0x00ad}
	var walk func(s string, n int)
	bad := 0
	walk = func(s string, n int) {
		if once := termsafe.String(s); termsafe.String(once) != once && bad < 5 {
			bad++
			t.Errorf("%+q: once %+q, twice %+q", s, once, termsafe.String(once))
		}
		if n == 0 {
			return
		}
		for _, r := range runes {
			walk(s+string(r), n-1)
		}
	}
	walk("", 4)
}

// once runs a and b at once.
func once(a, b func() error) (ea, eb error) {
	var wg sync.WaitGroup
	start := make(chan struct{})
	wg.Go(func() { <-start; ea = a() })
	wg.Go(func() { <-start; eb = b() })
	close(start)
	wg.Wait()
	return ea, eb
}

// Suggesting at once with the approval of a screen that did not show it: one of the two, so
// that nothing is queued over a suggestion not seen.
func TestSuggestRaceApproveAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for range 24 {
		w, id, thread, req := accepted(t)
		pv := w.prepareReview(t, id)
		pv.Lines[0].Selected = true
		sug, app := once(
			func() error { return w.withdraw(pubAgent, thread, req) },
			func() error { _, err := w.publish.ApproveReview(ctx, pubUser, pv); return err })
		n := w.query1(t, `SELECT count(*) FROM outbox WHERE kind = 'submit_review'`)
		rows := w.query1(t, `SELECT count(*) FROM withdraw_suggestions`)
		switch {
		case sug == nil && errors.Is(app, ErrChanged) && n == "0" && rows == "1":
		case errors.Is(sug, review.ErrReplySending) && app == nil && n == "1" && rows == "0":
		default:
			t.Fatalf("suggest %v, approve %v, queued %s, rows %s", sug, app, n, rows)
		}
	}
}

// Suggesting at once with sending a failed review again: one of the two.
func TestSuggestRaceRetryAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for range 16 {
		w, id, thread, req := accepted(t)
		w.hub.fail("SubmitReview", &outbox.Report{Outcome: outbox.Refused, Message: "no"})
		w.approveLine(t, id, "")
		w.send(t)
		w.hub.fail("SubmitReview", nil)
		sug, retry := once(
			func() error { return w.withdraw(pubAgent, thread, req) },
			func() error { return w.publish.Retry(ctx, pubUser, id) })
		switch {
		case sug == nil && errors.Is(retry, ErrRetrySuggested):
		case errors.Is(sug, review.ErrReplySending) && retry == nil:
		default:
			t.Fatalf("suggest %v, retry %v", sug, retry)
		}
	}
}

// Stacked one comment at a time, one refused stops those after it: sending again sends those
// too, so a suggestion on either draft stops it, the refused one's answered or not.
func TestRetrySuggestedStackedAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for keep := range 2 {
		w, id, threads := two(t)
		pv := w.prepareReview(t, id)
		pv.SendMode = readmodel.SendPending
		for i := range pv.Lines {
			pv.Lines[i].Selected = true
		}
		if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err != nil {
			t.Fatal(err)
		}
		w.hub.fail("AddReviewThread", &outbox.Report{Outcome: outbox.Refused, Message: "no"})
		w.send(t)
		w.hub.fail("AddReviewThread", nil)
		reply := w.replyID(t, threads[keep])
		for _, s := range w.seen(t, id) {
			if s.ReplyID == reply {
				if err := w.review.KeepSuggested(ctx, pubUser, s); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := w.publish.Retry(ctx, pubUser, id); !errors.Is(err, ErrRetrySuggested) {
			t.Errorf("kept %d: retry = %v, ops %+v", keep, err, w.reviewOps(t, id))
		}
	}
}

// Calling on a draft that waits at once with the user's accepting it: the draft is never
// both gone and accepted, and an accepted one is only ever suggested.
func TestSuggestRaceAcceptAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for range 24 {
		w, id, thread := drafted(t)
		req := w.again(t, id)
		reply := w.replyID(t, thread)
		var suggested bool
		wd, acc := once(
			func() (err error) {
				suggested, err = w.review.WithdrawDraft(ctx, pubAgent, WithdrawInput{Thread: thread, Reason: wdReason, Request: req})
				return err
			},
			func() error { _, err := w.review.AcceptSeen(ctx, pubUser, thread, sugBody, 1); return err })
		live := w.query1(t, `SELECT count(*) FROM gh_replies WHERE id = ?`, reply)
		gone := w.query1(t, `SELECT count(*) FROM withdrawn_drafts WHERE reply_id = ?`, reply)
		sugs := w.query1(t, `SELECT count(*) FROM withdraw_suggestions`)
		switch {
		case acc == nil && wd == nil && suggested && live == "1" && gone == "0" && sugs == "1":
		case acc != nil && wd == nil && !suggested && live == "0" && gone == "1" && sugs == "0":
		default:
			t.Fatalf("withdraw %v (suggested %v), accept %v; live %s, gone %s, rows %s", wd, suggested, acc, live, gone, sugs)
		}
	}
}

// Two screens answering the same at once: one answer, and the draft is in one place.
func TestAnswerSuggestionTwiceRaceAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for range 8 {
		w, id, threads := two(t)
		seen := w.seen(t, id)
		one := []review.SuggestionSeen{seen[1]}
		a, b := once(
			func() error { return w.review.TakeSuggestions(ctx, pubUser, id, seen) },
			func() error { return w.review.TakeSuggestions(ctx, pubUser, id, one) })
		if (a == nil) == (b == nil) {
			t.Fatalf("all %v, one %v", a, b)
		}
		live := w.query1(t, `SELECT count(*) FROM gh_replies`)
		gone := w.query1(t, `SELECT count(*) FROM withdrawn_drafts`)
		taken := w.query1(t, `SELECT count(*) FROM withdraw_suggestions WHERE decision = 'taken'`)
		if want := map[bool][2]string{true: {"0", "2"}, false: {"1", "1"}}[a == nil]; live != want[0] || gone != want[1] || taken != gone {
			t.Errorf("live %s, gone %s, taken %s (%v, %v; %v)", live, gone, taken, a, b, threads)
		}
	}
}

// The reason changed under an open screen: its approval and its answers stop.
func TestSuggestionRewrittenUnderScreenAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _, _ := suggested(t)
	pv := w.prepareReview(t, id)
	pv.Lines[0].Selected = true
	seen := w.seen(t, id)
	w.forge(t, `UPDATE withdraw_suggestions SET reason = '別の理由'`)
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); !errors.Is(err, ErrChanged) {
		t.Errorf("approve: %v", err)
	}
	if err := w.review.TakeSuggestions(ctx, pubUser, id, seen); !errors.Is(err, review.ErrSuggestionMoved) {
		t.Errorf("take: %v", err)
	}
	if err := w.review.KeepSuggested(ctx, pubUser, seen[0]); !errors.Is(err, review.ErrSuggestionMoved) {
		t.Errorf("keep: %v", err)
	}
}

// The browser's screen shown before the suggestion differs from the one made again: that
// is what stops a press on the old page, the operations being the same.
func TestSuggestionChangesWebScreenAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, thread, req := accepted(t)
	shown := func() string {
		s, err := w.publish.WebScreenAgain(ctx, actor.UserWeb, id, readmodel.ScreenReview, WebPicks{})
		if err != nil {
			t.Fatal(err)
		}
		if s.Preview == nil {
			t.Fatalf("no screen: %+v", s.Screen)
		}
		b, err := json.Marshal(s.Screen)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), wdReason) {
			t.Errorf("the browser is given the reason: %s", b)
		}
		return string(b)
	}
	before := shown()
	w.suggest(t, thread, req)
	after := shown()
	if before == after || !strings.Contains(after, `"withdraw_suggested":true`) {
		t.Errorf("the screen did not change:\n%s\n%s", before, after)
	}
}

// An agent reads that it is suggested and no more, from errors too: kept, taken or put back,
// neither the reason nor the answer is in what it gets.
func TestSuggestedAfterAnswerNotToldAttack(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, threads := two(t)
	seen := w.seen(t, id)
	at := slices.IndexFunc(seen, func(s review.SuggestionSeen) bool { return s.ReplyID == w.replyID(t, threads[0]) })
	first := seen[at]
	if err := w.review.TakeSuggestions(ctx, pubUser, id, []review.SuggestionSeen{first}); err != nil {
		t.Fatal(err)
	}
	if err := w.review.KeepSuggested(ctx, pubUser, w.seen(t, id)[0]); err != nil {
		t.Fatal(err)
	}
	for _, by := range []actor.Actor{pubAgent, pubMCP} {
		var all []any
		th, err := w.query.Threads(ctx, by, id, ThreadFilter{State: "all"})
		if err != nil {
			t.Fatal(err)
		}
		ds, err := w.query.Drafts(ctx, by, id)
		if err != nil {
			t.Fatal(err)
		}
		reqs, err := w.query.Requests(ctx, by, id)
		if err != nil {
			t.Fatal(err)
		}
		msgs, err := w.query.ThreadMessages(ctx, by, id, "", "")
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, th, ds, reqs, msgs)
		b, err := json.Marshal(all)
		if err != nil {
			t.Fatal(err)
		}
		for _, word := range []string{wdReason, "kept", "by_user", "withdraw_suggested", "decision"} {
			if strings.Contains(string(b), word) {
				t.Errorf("%s reads %q: %s", by, word, b)
			}
		}
		if _, err := w.query.WithdrawnDrafts(ctx, by, id); err == nil {
			t.Errorf("%s reads the withdrawn drafts", by)
		}
	}
	// Calling again on the one the user withdrew says only that nothing waits.
	req := w.query1(t, `SELECT id FROM agent_requests WHERE state = 'taken'`)
	if err := w.withdraw(pubAgent, threads[0], req); !errors.Is(err, review.ErrWithdrawNone) {
		t.Errorf("on the withdrawn one: %v", err)
	}
}
