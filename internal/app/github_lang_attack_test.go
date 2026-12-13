package app

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The languages a tampered payload may carry: none of them is one the bodies are made in.
// A NUL is not among them: the store reads JSON columns through termsafe, which drops it,
// so it reads as "" (the English of before there was a language), and only the signature
// holds it (the stub store of before this test was moved let it reach app as it was).
var badLangs = []string{"en", "fr", "JA", "ja\n", "ja\t", " ja", "ja\x1b[31m", strings.Repeat("ja", 5000)}

// pickConversation drafts a reply to the conversation of the pull request and puts it in
// what to send.
func (f *sendFix) pickConversation(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	for _, th := range f.ghThreads(t) {
		if th.GitHub != nil && th.GitHub.Subject == "conversation" {
			if _, err := f.review.DraftReply(ctx, pubUser, th.ID, "全体へのお返事"); err != nil {
				t.Fatal(err)
			}
			if _, err := f.review.PickReply(ctx, pubUser, th.ID, true); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatal("no conversation")
}

// approveRespondIn approves what fixed picked, and the conversation's reply, in mode.
func (f *sendFix) approveRespondIn(t *testing.T, mode string) {
	t.Helper()
	f.pickConversation(t)
	pv := f.prepareRespond(t)
	pv.SendMode = mode
	if _, err := f.publish.ApproveRespond(context.Background(), pubUser, pv); err != nil {
		t.Fatalf("approve respond: %v", err)
	}
}

// Even when the signer passes, the send holds every kind of operation whose payload lang
// is tampered to any invalid value, and writes nothing of it.
func TestAttackSendBlocksAllOpsOnTamperedLang(t *testing.T) {
	t.Parallel()
	t.Run("publish_pr push held before the push when create_pr has a bad lang", func(t *testing.T) {
		t.Parallel()
		for _, bad := range badLangs {
			f := newSendFix(t)
			f.approve(t)
			f.setLang(t, "create_pr", bad)
			f.send(t)
			push := f.query1(t, `SELECT state || ' ' || coalesce(json_extract(result, '$.message'), '') FROM outbox WHERE kind = 'push_branch'`)
			if want := "held " + outbox.ErrBadLang.Error(); push != want {
				t.Fatalf("bad=%q: push = %q, want %q", bad, push, want)
			}
			if f.creates() != 0 || len(f.remote.pushed()) != 0 {
				t.Fatalf("bad=%q: created %d, pushed %d", bad, f.creates(), len(f.remote.pushed()))
			}
		}
	})
	for _, rk := range []struct {
		kind, mode, write string
	}{
		{"reply_thread", readmodel.SendSubmit, "AddThreadReply"},
		{"comment_pr", readmodel.SendSubmit, "AddPRComment"},
		{"pending_review", readmodel.SendPending, "AddPendingReview"},
		{"resolve_thread", readmodel.SendSubmit, "ResolveThread"},
		{"request_reviews", readmodel.SendSubmit, "RequestReviews"},
	} {
		t.Run(rk.kind, func(t *testing.T) {
			t.Parallel()
			f, _, _ := fixed(t)
			f.approveRespondIn(t, rk.mode)
			for _, bad := range badLangs {
				f.setLang(t, rk.kind, bad)
				f.send(t)
				f.heldForLang(t, rk.kind)
				if n := f.hub.wrote(rk.write); n != 0 {
					t.Fatalf("bad=%q: %s written %d times", bad, rk.write, n)
				}
			}
		})
	}
}

// A review body whose lang is invalid is not made with the pending review: the pending
// review is made without it, and the body is held.
func TestAttackBodyToMakeIgnoresInvalidReviewBodyLang(t *testing.T) {
	t.Parallel()
	for _, bad := range badLangs {
		t.Run(fmt.Sprintf("%.12q", bad), func(t *testing.T) {
			t.Parallel()
			f, _, _ := fixed(t)
			f.approveRespondIn(t, readmodel.SendPending)
			f.setLang(t, "review_body", bad)
			f.send(t)
			var made []hubWrite
			for _, w := range f.hub.writesOf() {
				if w.op == "AddPendingReview" {
					made = append(made, w)
				}
			}
			if len(made) != 1 || made[0].body != "" {
				t.Fatalf("pending reviews made = %+v", made)
			}
			if p := f.hub.pendingOf(1); p == nil || p.body != "" {
				t.Errorf("pending = %+v", p)
			}
			f.heldForLang(t, "review_body")
		})
	}
}

// recordRespond does not mark a draft posted if the approval's Lang is tampered, and still
// matches an English reply of before there was a language (Lang "") while the process runs
// in Japanese.
func TestAttackRecordRespondLangEdgeCases(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, line, fix := fixed(t)
	rid := f.replyID(t, line.ID)
	record := func(op outbox.Op) {
		t.Helper()
		if err := (testStore{f.st}).Update(ctx, func(tx Tx) error {
			return f.publish.sender().recordRespond(ctx, tx, op, false, f.clock.Now())
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{"fr", "JA", "ja\n", "en"} {
		record(f.sentReply(line, rid, outbox.ReplyBody(i18n.En, "2 にしました", "octo", "hello", 1, []string{fix}), bad))
		if s := f.query1(t, `SELECT state FROM gh_replies WHERE id = ?`, rid); s != "draft" {
			t.Fatalf("bad=%q: reply = %s, want draft", bad, s)
		}
	}
	if i18n.Default() != i18n.Ja {
		t.Fatalf("the process runs in %v", i18n.Default())
	}
	record(f.sentReply(line, rid, outbox.ReplyBody(i18n.En, "2 にしました", "octo", "hello", 1, []string{fix}), ""))
	if s := f.query1(t, `SELECT state FROM gh_replies WHERE id = ?`, rid); s != "posted" {
		t.Fatalf("reply = %s, want posted", s)
	}
}

// taskLink checks length limits using i18n.Default() and detects duplicate Asana URLs
// regardless of whether the body contains English or Japanese headings.
func TestAttackTaskLinkHeadingBoundaries(t *testing.T) {
	ctx := context.Background()
	link := outbox.TaskURL("12345")
	enSuffix := "\n\nAsana: " + link
	jaSuffix := "\n\nAsana のタスク: " + link
	boundaryBody := strings.Repeat("x", review.MaxDescriptionBytes-len(jaSuffix)+1)

	g := newGit()
	g.taskFile, g.taskErr = outbox.TaskFile{Data: []byte(`{"task":"12345"}`), Where: ".asana.json"}, nil
	alEn := approvalLocal{git: g}
	i18n.SetDefaultForTests(t, i18n.En)
	gotLink, note, _ := alEn.taskLink(ctx, review.Change{HeadBranch: "feat/x", Body: boundaryBody})
	if gotLink != link || note != "" {
		t.Fatalf("En boundary: link=%q note=%q, want %q", gotLink, note, link)
	}
	i18n.SetDefaultForTests(t, i18n.Ja)
	gotLink, note, _ = alEn.taskLink(ctx, review.Change{HeadBranch: "feat/x", Body: boundaryBody})
	if gotLink != "" || note != outbox.TaskTooLong.In(i18n.Ja) {
		t.Fatalf("Ja boundary: link=%q note=%q, want rejected", gotLink, note)
	}
	if len(enSuffix) >= len(jaSuffix) {
		t.Fatalf("expected jaSuffix (%d) > enSuffix (%d)", len(jaSuffix), len(enSuffix))
	}

	// Duplicate detection works regardless of heading language in the body.
	for _, body := range []string{
		"summary\n\nAsana: " + link,
		"summary\n\nAsana のタスク: " + link,
	} {
		for _, l := range []i18n.Lang{i18n.En, i18n.Ja} {
			i18n.SetDefaultForTests(t, l)
			gotLink, note, _ := alEn.taskLink(ctx, review.Change{HeadBranch: "feat/x", Body: body})
			if gotLink != "" || note != outbox.TaskInBody.In(l) {
				t.Fatalf("lang=%v body=%q: link=%q note=%q", l, body, gotLink, note)
			}
		}
	}
}

// Concurrent sends in English of a Japanese approval, through the store's send lock, make
// one pull request. Serial: it changes the default language.
func TestAttackSendConcurrentRace(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.Ja)
	ctx := context.Background()
	f := newSendFix(t)
	f.approve(t)
	if lang := f.query1(t, `SELECT json_extract(payload, '$.lang') FROM outbox WHERE kind = 'create_pr'`); lang != "ja" {
		t.Fatalf("lang = %q", lang)
	}
	i18n.SetDefaultForTests(t, i18n.En)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.publish.Send(ctx); err != nil {
				t.Errorf("Send: %v", err)
			}
		}()
	}
	wg.Wait()
	if got := f.creates(); got != 1 {
		t.Fatalf("created = %d, want 1 (%s)", got, f.rows(t))
	}
}
