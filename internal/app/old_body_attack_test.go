package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the body of an earlier head (openspec/changes/archive/2026-12-23-review-parity design.md 3.5):
// the user's text must not drop out unseen, and a proposal left out must not be sent, turn
// into a memo or go away.

// draftRow is the conversation's draft as stored.
func (w *theirsFix) draftRow(t *testing.T, conv string) string {
	t.Helper()
	return w.query1(t, `SELECT body || '|' || written_by || '|' || picked || '|' || memo || '|' || (accepted_at IS NOT NULL) || '|' ||
  version || '|' || ifnull(head_oid, 'NULL') || '|' || state FROM gh_replies WHERE thread_id = ? ORDER BY rowid DESC LIMIT 1`, conv)
}

// An agent writing again, the same text or another, over what the user wrote or took does
// not move its head, so the note cannot be cleared from outside; nor do taking it out,
// putting it back in, leaving it out of an approval (a memo) and another push.
func TestOldBodyUsersTextKeepsItsHead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, mine := range []bool{false, true} {
		w, id, _ := drafted(t)
		conv := w.convOf(t, id).ID
		by := pubAgent
		if mine {
			by = pubUser
		}
		if _, err := w.review.DraftReply(ctx, by, conv, oldBodyText); err != nil {
			t.Fatal(err)
		}
		if !mine {
			if _, err := w.review.AcceptSeen(ctx, pubUser, conv, oldBodyText, 1); err != nil {
				t.Fatal(err)
			}
		}
		written := w.head
		w.authorPushes(t, id)
		row := w.draftRow(t, conv)
		for _, text := range []string{oldBodyText, "別の文"} {
			if _, err := w.review.DraftReply(ctx, pubAgent, conv, text); err == nil {
				t.Errorf("mine=%v: the agent wrote %q over the user's", mine, text)
			}
		}
		if got := w.draftRow(t, conv); got != row {
			t.Errorf("mine=%v: the draft changed: %s, was %s", mine, got, row)
		}
		check := func(step string, picked bool) {
			t.Helper()
			pv := w.prepareReview(t, id)
			if pv.Body == nil || pv.Body.Selected != picked || pv.OldBody != readmodel.OldBodyKept ||
				!strings.Contains(strings.Join(strs(pv.Warnings), "\n"), written[:7]) {
				t.Errorf("mine=%v: %s: body %+v, warnings %q", mine, step, pv.Body, pv.Warnings)
			}
			if got := w.headOf(t, conv); got != written {
				t.Errorf("mine=%v: %s: the head moved to %s", mine, step, got)
			}
		}
		if _, err := w.review.PickReply(ctx, pubUser, conv, false); err != nil {
			t.Fatal(err)
		}
		check("taken out", false)
		if _, err := w.review.PickReply(ctx, pubUser, conv, true); err != nil {
			t.Fatal(err)
		}
		check("put back", true)
		pv := w.prepareReview(t, id)
		pv.Body.Selected, pv.Lines[0].Selected = false, true
		if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err != nil {
			t.Fatal(err)
		}
		w.send(t)
		if d := w.convOf(t, id).ReplyDraft; d == nil || !d.Memo {
			t.Fatalf("mine=%v: no memo: %+v", mine, d)
		}
		check("a memo", false)
		w.authorPushes(t, id)
		check("after the second push", false)
		for _, x := range w.hub.reviewWrites() {
			if strings.Contains(x.body, "全体に良さそう") {
				t.Errorf("mine=%v: the text taken out went: %+v", mine, x)
			}
		}
	}
}

// Over two pushes and both ways of sending, the proposal left out is never sent, the
// browser's picks cannot put it back, a screen made before the push is refused, and the
// draft stays as it was written.
func TestOldBodyProposalCannotBeSentAround(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, mode := range []string{readmodel.SendSubmit, readmodel.SendPending} {
		w, id, _ := drafted(t)
		conv := w.convOf(t, id).ID
		if _, err := w.review.DraftReply(ctx, pubAgent, conv, oldBodyText); err != nil {
			t.Fatal(err)
		}
		row := w.draftRow(t, conv)
		first := w.head[:7]
		before := w.prepareReview(t, id)
		before.Body.Selected = true
		w.authorPushes(t, id)
		if _, err := w.publish.ApproveReview(ctx, pubUser, before); !errors.Is(err, ErrChanged) {
			t.Errorf("%s: the screen of before the push: %v", mode, err)
		}
		w.authorPushes(t, id)
		pv := w.prepareReview(t, id)
		if pv.Body != nil || pv.OldBody != readmodel.OldBodyUnused || !strings.Contains(strings.Join(strs(pv.Warnings), "\n"), first) {
			t.Fatalf("%s: body %+v, warnings %q (written at %s)", mode, pv.Body, pv.Warnings, first)
		}
		for _, on := range []bool{true, false} {
			if _, err := ApplyWebPicks(pv, WebPicks{Items: map[string]bool{KeyBody + conv: on}}); err == nil {
				t.Errorf("%s: picked the body left out (%v)", mode, on)
			}
		}
		pv.SendMode, pv.Lines[0].Selected = mode, true
		if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err != nil {
			t.Fatal(err)
		}
		w.send(t)
		ws := w.hub.reviewWrites()
		if len(ws) == 0 {
			t.Fatalf("%s: nothing was sent", mode)
		}
		for _, x := range ws {
			if strings.Contains(x.body, "全体に良さそう") {
				t.Errorf("%s: sent: %+v", mode, x)
			}
		}
		if got := w.draftRow(t, conv); got != row {
			t.Errorf("%s: the draft = %s, was %s", mode, got, row)
		}
	}
}

// The author puts the head back: the text is of this head again. Another push, and the
// agent writes while the screen without the body is open: the new text is not sent by that
// screen's approval, and still waits.
func TestOldBodyHeadBackAndRewriteUnderTheScreen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	conv := w.convOf(t, id).ID
	if _, err := w.review.DraftReply(ctx, pubAgent, conv, oldBodyText); err != nil {
		t.Fatal(err)
	}
	first := w.head
	w.authorPushes(t, id)
	w.head = first
	w.hub.edit(2, func(p *hubPR) { p.headOID = first })
	if _, err := w.sync.SyncPR(ctx, pubUser, id, SyncOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	if pv := w.prepareReview(t, id); pv.Body == nil || pv.OldBody != "" || len(pv.Warnings) != 0 {
		t.Fatalf("the head back: %+v %q", pv.Body, pv.Warnings)
	}
	w.authorPushes(t, id)
	pv := w.prepareReview(t, id)
	if pv.Body != nil {
		t.Fatalf("body = %+v", pv.Body)
	}
	if _, err := w.review.DraftReply(ctx, pubAgent, conv, "新しい版の文です"); err != nil {
		t.Fatal(err)
	}
	row := w.draftRow(t, conv)
	pv.Lines[0].Selected = true
	if _, err := w.publish.ApproveReview(ctx, pubUser, pv); err != nil {
		t.Fatal(err)
	}
	w.send(t)
	for _, x := range w.hub.reviewWrites() {
		if strings.Contains(x.body, "新しい版") || strings.Contains(x.body, "全体に良さそう") {
			t.Errorf("sent: %+v", x)
		}
	}
	if got := w.draftRow(t, conv); got != row {
		t.Errorf("the draft = %s, was %s", got, row)
	}
}

// A head rewritten in the store: only an oid is read, and the warning shows 7 characters of
// it; anything else leaves the screen as before the column, with none of the value on it.
func TestOldBodyTamperedHead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, _ := drafted(t)
	conv := w.convOf(t, id).ID
	if _, err := w.review.DraftReply(ctx, pubAgent, conv, oldBodyText); err != nil {
		t.Fatal(err)
	}
	other := strings.Repeat("e", 40)
	for _, tc := range []struct {
		name, sql string
		old       bool
	}{
		{"another oid", `'` + other + `'`, true},
		{"a long oid", `'` + strings.Repeat("d", 64) + `'`, true},
		{"an oid and a newline", `'` + other + `' || char(10) || 'SECRET'`, false},
		{"an oid, NUL and more", `'` + other + `' || char(0) || 'SECRET' || hex(zeroblob(100000))`, false},
		{"control characters", `char(27) || '[2JSECRET'`, false},
		{"huge", `hex(zeroblob(1000000))`, false},
		{"a blob", `zeroblob(40)`, false},
		{"a number", `4e40`, false},
	} {
		if err := w.exec(t, `UPDATE gh_replies SET head_oid = `+tc.sql); err != nil {
			t.Fatal(tc.name, err)
		}
		pv := w.prepareReview(t, id)
		all := strings.Join(strs(pv.Warnings), "\n")
		if (pv.Body == nil) != tc.old || strings.Contains(all, "SECRET") || strings.ContainsRune(all, 0x1b) || len(all) > 400 {
			t.Errorf("%s: body %+v, warnings %.500q", tc.name, pv.Body, all)
		}
		if tc.old && (strings.Contains(all, other[:8]) || strings.Contains(all, "dddddddd")) {
			t.Errorf("%s: more than 7 characters: %q", tc.name, all)
		}
	}
}

// Only the conversation's draft is looked at: line drafts of an earlier head are listed as
// before, and no note is made of them.
func TestOldBodyLeavesTheLinesAlone(t *testing.T) {
	t.Parallel()
	w, id, th := drafted(t)
	if err := w.exec(t, `UPDATE gh_replies SET head_oid = ?`, strings.Repeat("e", 40)); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, id)
	if len(pv.Lines) != 1 || pv.Lines[0].ThreadID != th || pv.OldBody != "" || len(pv.Warnings) != 0 {
		t.Errorf("lines %+v, old %q, warnings %q", pv.Lines, pv.OldBody, pv.Warnings)
	}
	if !slices.ContainsFunc(pv.Lines, func(l readmodel.ReviewItem) bool { return l.Proposal && review.ValidOID(pv.HeadOID) }) {
		t.Errorf("the line is no proposal: %+v", pv.Lines)
	}
}
