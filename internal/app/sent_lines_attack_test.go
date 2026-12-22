package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the sent line drafts of another person's pull request
// (openspec/changes/archive/2026-12-23-review-parity design.md 3.2〜3.4).

// draftedBody is drafted with the agent's line draft saying body.
func draftedBody(t *testing.T, body string) (*theirsFix, string, string) {
	t.Helper()
	ctx := context.Background()
	w := newTheirsFix(t)
	id := w.start(t)
	w.give(t, id)
	th, _, err := w.review.DraftReplyAt(ctx, pubAgent, DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: body})
	if err != nil {
		t.Fatalf("draft at: %v", err)
	}
	if _, _, err := w.review.RequestReview(ctx, pubAgent, "", id, "読みました"); err != nil {
		t.Fatal(err)
	}
	return w, id, string(th.ID)
}

// Whatever the text is made of, the thread goes once GitHub gave the comment back.
func TestAttackSentLineOddTexts(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"emoji with joiners":  "よさそう 👨‍👩‍👧 ❤️ です",
		"crlf and tabs":       "一行目\r\n\t二行目\r\n",
		"leading lines":       "\n\n  字下げから始まる",
		"trailing blanks":     "末尾に空白   \n\n\t ",
		"full width space":    "全角の空白で終わる　",
		"a marker inside":     "これは <!-- yugao:op=AAAAAAAAAAAAAAAAAAAAAA --> の説明",
		"html comment":        "```\n<!-- memo -->\n```",
		"direction controls":  "右から ‮ 左 ​ 見えない",
		"long":                strings.Repeat("あ", (65000-3)/3),
		"a suggestion fenced": "```suggestion\nfoo()\n```",
	} {
		w, id, line := draftedBody(t, body)
		w.approveLine(t, id, "")
		w.send(t)
		w.syncReview(t, id)
		ov := w.overview(t, id)
		if threadIn(ov.Threads, line) != nil || len(ov.SentLines) != 1 {
			t.Errorf("%s: the sent thread is still listed (sent lines %d)", name, len(ov.SentLines))
		}
	}
}

// A comment of the viewer's with yugao's marker and the same text is on the pull request
// already (another clone, or a change closed and started again). The draft sent now is not
// read back yet: its thread is still shown as sent.
func TestAttackSentLineOlderCommentSameText(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t)
	w.hub.edit(2, func(p *hubPR) {
		v := w.hub.viewerNow()
		p.threads = append(p.threads, &hubThread{id: "PRRT_old", path: "b.go", line: 1, startLine: 1, side: anchor.Right, commit: w.head,
			comments: []hubComment{{id: "PRRC_old", url: w.hub.urlOf(p, "discussion_r"), body: outbox.WithMarker("直して", sentToken),
				login: v.Login, userID: v.ID, association: "OWNER", at: w.hub.Now()}}})
	})
	id := w.start(t)
	w.give(t, id)
	th, _, err := w.review.DraftReplyAt(ctx, pubAgent, DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: "直して"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.review.RequestReview(ctx, pubAgent, "", id, "読みました"); err != nil {
		t.Fatal(err)
	}
	w.approveLine(t, id, "")
	w.send(t)
	// Not synced since the send.
	ov := w.overview(t, id)
	if threadIn(ov.Threads, string(th.ID)) == nil {
		t.Errorf("hidden before its own comment was read back (an older one has the text): sent lines %d", len(ov.SentLines))
	}
}

// The send ends while a sync holds what it read before it: what was sent is shown, as sent
// or as GitHub's, after the stale reading is written and after the next one.
func TestAttackSentLineSentWhileSyncing(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"", readmodel.SendPending} {
		w, id, line := drafted(t)
		w.approveLine(t, id, mode)
		reads := &theirsReads{hubReader: hubReader{h: w.hub}}
		w.sync.reader = reads
		sends := 0
		reads.setEdit(func(*review.PRRead) {
			if sends++; sends == 1 {
				if res := w.send(t); res.Sent == 0 {
					t.Errorf("mode %q: nothing sent: %+v", mode, res)
				}
			}
		})
		w.syncReview(t, id)
		if sends == 0 {
			t.Fatal("the sync did not read")
		}
		ov := w.overview(t, id)
		th := threadIn(ov.Threads, line)
		if th == nil || th.ReplyDraft == nil || th.ReplyDraft.Body != "名前が分かりにくい" {
			t.Fatalf("mode %q: after the stale reading: %+v", mode, th)
		}
		reads.setEdit(nil)
		w.syncReview(t, id)
		ov = w.overview(t, id)
		th = threadIn(ov.Threads, line)
		if mode == "" && th != nil {
			t.Errorf("read back and still listed: %+v", th)
		}
		if mode != "" && (th == nil || th.Sent) {
			t.Errorf("stacked: %+v", th)
		}
	}
}

// The review fails and is sent again: the second send tells what it sent, and the thread is
// never told as sent before.
func TestAttackSentLineFailedThenSent(t *testing.T) {
	t.Parallel()
	w, id, line := drafted(t)
	w.approveLine(t, id, "")
	w.hub.fails = map[string]outbox.Report{"SubmitReview": {Outcome: outbox.Refused, Message: "500"}}
	res := w.send(t)
	if res.Review != nil || len(res.Reviewed) != 0 {
		t.Errorf("failed: %+v", res)
	}
	if th := threadIn(w.overview(t, id).Threads, line); th == nil || th.Sent || th.ReplyDraft == nil {
		t.Fatalf("failed: %+v", th)
	}
	w.hub.fails = nil
	ops := w.reviewOps(t, id)
	if len(ops) == 0 || ops[0].Lines != 1 || ops[0].Event != readmodel.ReviewComment {
		t.Errorf("the failed operation does not say what it sends: %+v", ops)
	}
}

// A comment edited, or deleted, on GitHub brings the thread back as sent.
func TestAttackSentLineEditedOrDeletedOnGitHub(t *testing.T) {
	t.Parallel()
	for name, do := range map[string]func(p *hubPR){
		"edited": func(p *hubPR) {
			for _, th := range p.threads {
				th.comments[0].body = outbox.WithMarker("直した文", sentToken)
				th.comments[0].edited = th.comments[0].at.Add(1)
			}
		},
		"marker removed": func(p *hubPR) {
			for _, th := range p.threads {
				th.comments[0].body = "名前が分かりにくい"
				th.comments[0].edited = th.comments[0].at.Add(1)
			}
		},
		"deleted": func(p *hubPR) { p.threads = nil },
	} {
		w, id, line := drafted(t)
		w.approveLine(t, id, "")
		w.send(t)
		w.syncReview(t, id)
		if threadIn(w.overview(t, id).Threads, line) != nil {
			t.Fatalf("%s: not hidden at first", name)
		}
		w.hub.edit(2, do)
		w.syncReview(t, id)
		th := threadIn(w.overview(t, id).Threads, line)
		if th == nil || !th.Sent || th.ReplyDraft == nil || th.ReplyDraft.Body != "名前が分かりにくい" {
			t.Errorf("%s: %+v", name, th)
		}
	}
}

// The record of the approval keeps the line after its thread is hidden, and the JSON of
// every read has no key of this change's.
func TestAttackSentLineRecordsAndJSON(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w, id, line := drafted(t)
	w.approveLine(t, id, "")
	res := w.send(t)
	w.syncReview(t, id)
	// The records of the approvals are kept for what agents may read, the hidden one too.
	v, err := w.query.view(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if !v.visibleToAnyAgent()[line] {
		t.Error("the records of the approvals lost the sent line's thread")
	}
	ov := w.overview(t, id)
	if len(ov.SentLines) != 1 || ov.SentLines[0].ID != line {
		t.Fatalf("sent lines %+v", ov.SentLines)
	}
	aths, err := w.query.Threads(ctx, pubAgent, id, ThreadFilter{State: "all"})
	if err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]any{"overview": ov, "result": res, "ops": ov.Outbox, "threads": aths} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{`"sent_lines"`, `"SentLines"`, `"Sent":`, `"Review":`, `"review":{`, `"has_body"`, `"HasBody"`, `"Event":`, `"Lines":`} {
			if name != "result" && key == `"Sent":` || name == "result" && key != `"Sent":` {
				if strings.Contains(string(b), key) {
					t.Errorf("%s has %s: %s", name, key, b)
				}
			}
		}
	}
}
