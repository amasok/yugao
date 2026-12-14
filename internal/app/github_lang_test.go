package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// App's own handling of a payload's body language even when the signer passes every row
// (defense in depth when a payload's lang is broken or tampered), on the real store.

// setLang writes lang into the payload of the operations of kind, as whoever can write the
// store would; the signer then passes every row, so only app's own checks stand.
func (f *sendFix) setLang(t *testing.T, kind, lang string) {
	t.Helper()
	enc, err := json.Marshal(lang) // as JSON: a NUL bound as TEXT would end the string
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.db(t).Exec(`UPDATE outbox SET payload = json_set(payload, '$.lang', json(?)), state = 'pending', result = NULL
  WHERE kind = ? AND state IN ('pending', 'held', 'failed')`, string(enc), kind)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		t.Fatalf("no operation %s to tamper (%s)", kind, f.rows(t))
	}
	f.signer.mu.Lock()
	f.signer.any = true
	f.signer.mu.Unlock()
}

// heldForLang reports the operation of kind not held for its language.
func (f *sendFix) heldForLang(t *testing.T, kind string) {
	t.Helper()
	got := f.query1(t, `SELECT state || ' ' || coalesce(json_extract(result, '$.message'), '') FROM outbox WHERE kind = ?
  ORDER BY created_at DESC LIMIT 1`, kind)
	if want := "held " + outbox.ErrBadLang.Error(); got != want {
		t.Errorf("%s = %q, want %q (%s)", kind, got, want, f.rows(t))
	}
}

// replyID is the id of the draft reply of thread.
func (f *sendFix) replyID(t *testing.T, thread string) string {
	t.Helper()
	return f.query1(t, `SELECT id FROM gh_replies WHERE thread_id = ? ORDER BY created_at DESC LIMIT 1`, thread)
}

// Even when the signer passes, the send holds an operation with an invalid payload lang
// ("fr") or a respond payload whose lang was flipped without its body, and never writes.
func TestSendRefusesInvalidOrMismatchedBodyLang(t *testing.T) {
	t.Parallel()
	t.Run("create_pr invalid lang", func(t *testing.T) {
		t.Parallel()
		f := newSendFix(t)
		f.approve(t)
		// The push goes; the create is not made the first time (nothing reached GitHub).
		f.makeOnce(func(outbox.Op) outbox.Report { return outbox.Report{Outcome: outbox.NotSent, Message: "timeout"} })
		f.send(t)
		if got := f.rows(t); !strings.Contains(got, "1:push_branch:done") || strings.Contains(got, "create_pr:done") {
			t.Fatalf("rows = %s", got)
		}
		tried := f.creates()
		f.clock.add(time.Hour)
		f.setLang(t, "create_pr", "fr")
		f.send(t)
		f.heldForLang(t, "create_pr")
		if n := f.creates() - tried; n != 0 {
			t.Errorf("created %d", n)
		}
	})
	t.Run("respond_pr invalid lang on push", func(t *testing.T) {
		t.Parallel()
		f, _, _ := fixed(t)
		f.approveRespond(t, false)
		before := len(f.remote.pushed())
		f.setLang(t, "push_branch", "fr")
		f.send(t)
		var got string
		for _, o := range f.ops(t) {
			if o.Kind == "push_branch" && o.Approval == string(outbox.ApprovalRespond) {
				got = o.State + " " + string(o.Message)
			}
		}
		if want := "held " + outbox.ErrBadLang.Error(); got != want {
			t.Errorf("push = %q, want %q", got, want)
		}
		if n := len(f.remote.pushed()) - before; n != 0 || len(f.hub.writesOf()) != 0 {
			t.Errorf("pushed %d, wrote %s", n, f.hub.opsOf())
		}
	})
	t.Run("respond_pr flipped lang with fix commits", func(t *testing.T) {
		t.Parallel()
		f, _, _ := fixed(t)
		f.approveRespond(t, false)
		if lang := f.query1(t, `SELECT json_extract(payload, '$.lang') FROM outbox WHERE kind = 'reply_thread'`); lang != "ja" {
			t.Fatalf("lang = %q", lang)
		}
		// From "ja" to "" (English, as before there was a language) without the body.
		f.setLang(t, "reply_thread", "")
		f.exec(t, `UPDATE outbox SET payload = json_remove(payload, '$.lang') WHERE kind = 'reply_thread'`)
		f.send(t)
		s := f.query1(t, `SELECT state || ' ' || coalesce(json_extract(result, '$.message'), '') FROM outbox WHERE kind = 'reply_thread'`)
		if !strings.HasPrefix(s, "held ") || strings.Contains(s, tLinkChanged.In(i18n.Default())) {
			t.Errorf("reply = %q", s)
		}
		if n := f.hub.wrote("AddThreadReply"); n != 0 {
			t.Errorf("replied %d times", n)
		}
	})
}

// recordRespond uses the recorded approval's Lang (not i18n.Default()) when comparing the
// draft against what another operation already sent, so an English process reconciling a
// Japanese approval still marks the draft posted. Serial: it changes the default language.
func TestRecordRespondUsesApprovalLang(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	ctx := context.Background()
	f, line, fix := fixed(t)
	rid := f.replyID(t, line.ID)
	op := f.sentReply(line, rid, outbox.ReplyBody(i18n.Ja, "2 にしました", "octo", "hello", 1, []string{fix}), "ja")
	if err := (testStore{f.st}).Update(ctx, func(tx Tx) error {
		return f.publish.sender().recordRespond(ctx, tx, op, false, f.clock.Now())
	}); err != nil {
		t.Fatal(err)
	}
	if s := f.query1(t, `SELECT state FROM gh_replies WHERE id = ?`, rid); s != "posted" {
		t.Fatalf("reply = %s, want posted", s)
	}
}

// sentReply is an operation of another approval that replied body to line's thread (its
// answer recorded), as recordRespond takes it.
func (f *sendFix) sentReply(line readmodel.Thread, replyID, body, lang string) outbox.Op {
	head := f.git.oid("feat/x")
	return outbox.Op{
		ID: "op_other", ChangeID: f.change, ApprovalKind: outbox.ApprovalRespond, Kind: outbox.KindReply,
		Target: line.ID, Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
		Result: outbox.Result{NodeID: "PRRC_sent", URL: "https://github.com/octo/hello/pull/1#discussion_r9", At: f.clock.Now()},
		Respond: &outbox.RespondPayload{Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1", HeadOID: head,
			ThreadNodeID: "PRRT_1", ReplyID: replyID, Body: body, Lang: lang},
	}
}
