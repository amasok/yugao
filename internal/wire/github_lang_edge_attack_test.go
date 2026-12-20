package wire

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
)

// Independent attack tests for stage 7 of #46 (openspec/changes/archive/2026-12-20-i18n/design-github.md):
// legacy payloads without task_link/lang, publish with reviewers, pending-mode respond
// (with lost-answer collation), re-approval without task_link, malicious lang values in DB
// and approval show, MaxFixLinks + existing heading in draft, and concurrent Send under -race.

func TestAttackGitHubLangLegacyWithoutTaskLinkAndPendingEnToJa(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	t.Run("publish without task_link approved in En sent in Ja", func(t *testing.T) {
		inEnglish(t)
		f := newPubFixture(t)
		p := f.prepare(t)
		if p.TaskLink != "" || p.BodyWithTask != "" {
			t.Fatalf("unexpected task link: %+v", p)
		}
		ops, err := f.s.Publish.Approve(ctx, user, approveInput(p))
		if err != nil {
			t.Fatal(err)
		}
		var rawPayload, rawDigest string
		if err := f.rawDB(t).QueryRow(`SELECT payload, digest FROM outbox WHERE kind = 'create_pr'`).Scan(&rawPayload, &rawDigest); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(rawPayload, `"lang"`) || strings.Contains(rawPayload, `"task_link"`) {
			t.Errorf("legacy payload has extra keys: %s", rawPayload)
		}
		legacyVals, _ := json.Marshal([]any{
			"publish_pr", "octo", "hello", originURL, p.Base, p.BaseOID, p.Head, p.HeadOID,
			p.Title, p.Body, p.Draft, p.ViewerID, p.PushRunsOf,
		})
		legacySum := sha256.Sum256(legacyVals)
		if want := hex.EncodeToString(legacySum[:]); rawDigest != want || ops[1].Digest != want {
			t.Errorf("digest = %s, want legacy %s", rawDigest, want)
		}

		i18n.SetDefaultForTests(t, i18n.Ja)
		r := f.send(t)
		if r.PRNumber != 1 || r.Stopped != "" {
			t.Fatalf("send = %+v (%s)", r, f.states(t))
		}
		body := f.createdBody(t)
		if strings.Contains(body, "Asana") {
			t.Errorf("unexpected Asana heading: %q", body)
		}
		if tok, ok := outbox.MarkerAtEnd(body); !ok || !outbox.ValidToken(tok) {
			t.Errorf("missing valid marker: %q", body)
		}
	})

	t.Run("pending respond approved in En sent in Ja", func(t *testing.T) {
		inEnglish(t)
		f, line, fix := fixed(t)
		conv := f.convThread(t)
		if _, err := f.s.Review.DraftReply(ctx, user, conv.ID, "overall look"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.Review.PickReply(ctx, user, conv.ID, true); err != nil {
			t.Fatal(err)
		}
		pv := f.preparePending(t, false)
		if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
			t.Fatal(err)
		}
		var nLang int
		if err := f.rawDB(t).QueryRow(`SELECT count(*) FROM outbox WHERE payload LIKE '%"lang"%'`).Scan(&nLang); err != nil {
			t.Fatal(err)
		}
		if nLang != 0 {
			t.Errorf("english pending payloads contain lang: count=%d", nLang)
		}

		i18n.SetDefaultForTests(t, i18n.Ja)
		res := f.send(t)
		if len(res.Responded) == 0 || res.Stopped != "" || !res.Stacked {
			t.Fatalf("send = %+v (%s)", res, f.states(t))
		}
		url := "https://github.com/octo/hello/pull/1/commits/" + fix
		var sawReply bool
		for _, w := range f.pulls.Writes() {
			if w.Op == "AddThreadReply" {
				sawReply = true
				if !strings.HasPrefix(w.Body, "2 にしました\n\nFixed in ["+fix[:7]+"]("+url+")\n\n<!-- yugao:op=") {
					t.Errorf("pending reply body = %q", w.Body)
				}
			}
		}
		if !sawReply {
			t.Fatalf("missing AddThreadReply in %+v", f.pulls.Writes())
		}
		if f.onPending(t, line.ID) != 1 {
			t.Errorf("line reply not marked on_pending")
		}
	})
}

func TestAttackGitHubLangPendingRespondJaToEnAndCollate(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	t.Run("pending respond with review body approved in Ja sent in En", func(t *testing.T) {
		f, line, fix := fixed(t)
		conv := f.convThread(t)
		if _, err := f.s.Review.DraftReply(ctx, user, conv.ID, "全体コメント"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.Review.PickReply(ctx, user, conv.ID, true); err != nil {
			t.Fatal(err)
		}
		pv := f.preparePending(t, false)
		if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
			t.Fatal(err)
		}
		if a := showApproval(t, f.repo.Dir, "feat/x"); a.Recorded == nil || a.Recorded.Lang != "ja" {
			t.Fatalf("recorded = %+v", a.Recorded)
		}

		inEnglish(t)
		res := f.send(t)
		if len(res.Responded) == 0 || res.Stopped != "" || !res.Stacked {
			t.Fatalf("send = %+v (%s)", res, f.states(t))
		}
		url := "https://github.com/octo/hello/pull/1/commits/" + fix
		var sawReply bool
		for _, w := range f.pulls.Writes() {
			if w.Op == "AddThreadReply" {
				sawReply = true
				if !strings.HasPrefix(w.Body, "2 にしました\n\n修正: ["+fix[:7]+"]("+url+")\n\n<!-- yugao:op=") {
					t.Errorf("reply body = %q", w.Body)
				}
			}
		}
		if !sawReply {
			t.Fatalf("missing AddThreadReply: %+v", f.pulls.Writes())
		}
		if f.onPending(t, line.ID) != 1 || f.onPending(t, conv.ID) != 1 {
			t.Errorf("replies not marked on_pending")
		}
	})

	t.Run("pending reply lost answer approved in Ja collated in En", func(t *testing.T) {
		f, line, _ := fixed(t)
		pv := f.preparePending(t, false)
		if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
			t.Fatal(err)
		}
		f.fake.CutAfter("AddThreadReply", 1)
		f.send(t)

		inEnglish(t)
		res := f.send(t)
		if len(res.Responded) == 0 || res.Stopped != "" {
			t.Fatalf("send = %+v (%s)", res, f.states(t))
		}
		if n := countWrites(f, "AddThreadReply"); n != 1 {
			t.Errorf("AddThreadReply called %d times, want 1", n)
		}
		got, err := f.s.Query.Thread(ctx, user, line.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.ReplyDraft == nil || got.ReplyDraft.State != "posted" || !got.ReplyDraft.OnPending {
			t.Errorf("reply draft = %+v, want posted with OnPending=true", got.ReplyDraft)
		}
	})
}

func TestAttackGitHubLangPublishWithReviewersJaToEn(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	t.Run("ja to en", func(t *testing.T) {
		f := newPubFixture(t)
		f.pulls.AddUser("octocat")
		f.pulls.AddTeam("core")
		if _, err := f.s.Review.ProposeReviewers(ctx, agent, f.change, []string{"@octocat", "octo/core"}); err != nil {
			t.Fatal(err)
		}
		writeTask(t, f.repo.Dir, `{"task": "98765"}`)
		p := f.prepare(t)
		in := approveInput(p)
		in.TaskLink = p.TaskLink
		in.Reviewers = p.Reviewers
		if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
			t.Fatal(err)
		}
		if a := showApproval(t, f.repo.Dir, "feat/x"); a.Recorded == nil || a.Recorded.Lang != "ja" {
			t.Fatalf("recorded = %+v", a.Recorded)
		}

		inEnglish(t)
		r := f.send(t)
		if r.Sent != 3 || r.PRNumber != 1 || r.Stopped != "" {
			t.Fatalf("send = %+v (%s)", r, f.states(t))
		}
		if got := f.states(t); got != "done,done,done" {
			t.Fatalf("states = %s", got)
		}
		if body := f.createdBody(t); !strings.Contains(body, "\n\nAsana のタスク: "+outbox.TaskURL("98765")+"\n\n<!-- yugao:op=") {
			t.Errorf("body = %q", body)
		}
		var asked bool
		for _, w := range f.pulls.Writes() {
			if w.Op == "RequestReviews" {
				asked = slices.Equal(w.Users, []string{"U_octocat"}) && slices.Equal(w.Teams, []string{"T_core"})
			}
		}
		if !asked {
			t.Errorf("missing reviewer request in %+v", f.pulls.Writes())
		}
	})
}

func TestAttackGitHubLangReapproveWithoutTaskAndFullEnToJa(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	t.Run("ja -> en without task link still reports language diff", func(t *testing.T) {
		f := approved(t)
		f.pulls.SetViewer("U_other", "other")
		f.send(t)
		f.pulls.SetViewer("U_me", "me")

		inEnglish(t)
		again, err := f.s.Publish.Prepare(ctx, user, f.change, true)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(again.Changed, "|") != "language of the body" {
			t.Fatalf("Changed = %q, want [language of the body]", again.Changed)
		}
		a := showApproval(t, f.repo.Dir, "feat/x")
		if len(a.Screens) == 0 || joinTexts(a.Screens[0].Changed, "|") != "language of the body" {
			t.Errorf("approval show Changed = %+v", a.Screens)
		}
		if a.Recorded == nil || a.Recorded.Lang != "ja" {
			t.Errorf("recorded = %+v, want lang ja", a.Recorded)
		}
	})

	t.Run("en -> ja with task link reapproves and sends Japanese heading", func(t *testing.T) {
		inEnglish(t)
		f := newPubFixture(t)
		writeTask(t, f.repo.Dir, `{"task": "222"}`)
		p := f.prepare(t)
		in := approveInput(p)
		in.TaskLink = p.TaskLink
		if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
			t.Fatal(err)
		}
		f.pulls.SetViewer("U_other", "other")
		f.send(t)
		f.pulls.SetViewer("U_me", "me")

		i18n.SetDefaultForTests(t, i18n.Ja)
		again, err := f.s.Publish.Prepare(ctx, user, f.change, true)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(again.Changed, "|") != "本文の言語" {
			t.Fatalf("Changed = %q, want [本文の言語]", again.Changed)
		}
		in2 := approveInput(again)
		in2.TaskLink = again.TaskLink
		if _, err := f.s.Publish.Approve(ctx, user, in2); err != nil {
			t.Fatal(err)
		}
		r := f.send(t)
		if r.PRNumber != 1 || r.Stopped != "" {
			t.Fatalf("send = %+v", r)
		}
		if body := f.createdBody(t); !strings.Contains(body, "\n\nAsana のタスク: "+outbox.TaskURL("222")+"\n\n<!-- yugao:op=") {
			t.Errorf("reapproved ja body = %q", body)
		}
	})
}

// A bad lang written into the store's payload, read back through the real store: the
// approval's record shows "?" and nothing is sent. One value for each kind of approval: the
// values (upper case, a newline, a leading space, a tab, a huge one) are tried one by one
// on the send in app (badLangs of TestAttackSendBlocksAllOpsOnTamperedLang, for create_pr
// and resolve_thread among others) and on the record in readmodel
// (TestAttackApprovalRecordedLangNormalization). Both values here keep their control
// character through termsafe, which the store's reads go through.
func TestAttackGitHubLangTamperedEdgeValuesInDBAndShow(t *testing.T) {
	t.Parallel()
	t.Run("create_newline", func(t *testing.T) {
		f := newPubFixture(t)
		writeTask(t, f.repo.Dir, `{"task": "111"}`)
		p := f.prepare(t)
		in := approveInput(p)
		in.TaskLink = p.TaskLink
		if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
			t.Fatal(err)
		}
		if _, err := f.rawDB(t).Exec(`UPDATE outbox SET payload = json_set(payload, '$.lang', ?) WHERE kind = 'create_pr'`, "ja\n"); err != nil {
			t.Fatal(err)
		}
		a := showApproval(t, f.repo.Dir, "feat/x")
		if a.Recorded == nil || a.Recorded.Lang != "?" {
			t.Errorf("recorded = %+v, want ?", a.Recorded)
		}
		f.send(t)
		if len(f.pulls.Creates()) != 0 {
			t.Errorf("created PR despite tampered lang")
		}
		if _, ok := f.remoteOID("feat/x"); ok {
			t.Errorf("pushed branch despite tampered lang")
		}
		if s := f.states(t); !strings.Contains(s, "held") {
			t.Errorf("states = %s, want held", s)
		}
	})

	t.Run("respond_resolve_tab", func(t *testing.T) {
		f, line, _ := fixed(t)
		// Remove reply draft so only push + resolve + request remain; tamper resolve_thread's lang.
		if _, err := f.s.Review.PickReply(ctx, user, line.ID, false); err != nil {
			t.Fatal(err)
		}
		f.approveRespond(t, false)
		if _, err := f.rawDB(t).Exec(`UPDATE outbox SET payload = json_set(payload, '$.lang', ?) WHERE kind = 'resolve_thread'`, "ja\t"); err != nil {
			t.Fatal(err)
		}
		a := showApproval(t, f.repo.Dir, "feat/x")
		if a.Recorded == nil || a.Recorded.Lang != "?" {
			t.Errorf("recorded = %+v, want ?", a.Recorded)
		}
		f.send(t)
		for _, w := range f.pulls.Writes() {
			if w.Op == "ResolveThread" || w.Op == "RequestReviews" {
				t.Errorf("wrote %s despite tampered lang", w.Op)
			}
		}
		if s, _ := f.held(t); !strings.Contains(s, "held") {
			t.Errorf("states = %s, want held", s)
		}
	})
}

func TestAttackGitHubLangMaxFixLinksAndExistingHeadingInDraft(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	t.Run("max fix links", func(t *testing.T) {
		f := handedOffMine(t)
		line := f.lineThread(t)
		var fixes []string
		for i := range outbox.MaxFixLinks + 2 {
			f.repo.Write("a.go", "1\n2\n3\n// fix "+string(rune('a'+i))+"\n")
			fixes = append(fixes, f.repo.Commit("fix\n\nYugao-Thread: "+line.ID))
		}
		draft := "Fixed in [0000000](https://example.com) を残す"
		if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, draft); err != nil {
			t.Fatal(err)
		}
		if _, _, err := f.s.Review.RequestReview(ctx, mcp, "", f.change, "done"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.Review.PickReply(ctx, user, line.ID, true); err != nil {
			t.Fatal(err)
		}
		pv := f.prepareRespond(t)
		if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
			t.Fatal(err)
		}

		inEnglish(t)
		res := f.send(t)
		if len(res.Responded) == 0 || res.Stopped != "" {
			t.Fatalf("send = %+v (%s)", res, f.states(t))
		}
		ws := f.pulls.Writes()
		if len(ws) == 0 || ws[0].Op != "AddThreadReply" {
			t.Fatalf("writes = %+v", ws)
		}
		body := ws[0].Body
		if !strings.HasPrefix(body, draft+"\n\n修正: [") {
			t.Errorf("draft heading altered or missing 修正:: %q", body)
		}
		if gotCount := strings.Count(body, "修正: ["); gotCount != outbox.MaxFixLinks {
			t.Errorf("got %d fix lines, want %d in %q", gotCount, outbox.MaxFixLinks, body)
		}
		if strings.Contains(body, fixes[outbox.MaxFixLinks]) {
			t.Errorf("11th fix commit included past MaxFixLinks: %q", body)
		}
	})
}

func TestAttackGitHubLangConcurrentSendInEnAfterJaApproval(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	t.Run("concurrent send", func(t *testing.T) {
		f := newPubFixture(t)
		writeTask(t, f.repo.Dir, `{"task": "555"}`)
		p := f.prepare(t)
		in := approveInput(p)
		in.TaskLink = p.TaskLink
		if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
			t.Fatal(err)
		}

		inEnglish(t)
		s1 := f.open(t)
		s2 := f.open(t)
		var wg sync.WaitGroup
		errs := make(chan error, 2)
		for _, s := range []*Services{s1, s2} {
			wg.Add(1)
			go func(sv *Services) {
				defer wg.Done()
				if _, err := sv.Publish.Send(ctx); err != nil {
					errs <- err
				}
			}(s)
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Fatal(err)
		}
		if len(f.pulls.Creates()) != 1 {
			t.Fatalf("creates = %d, want 1", len(f.pulls.Creates()))
		}
		if body := f.createdBody(t); !strings.Contains(body, "\n\nAsana のタスク: "+outbox.TaskURL("555")+"\n\n<!-- yugao:op=") {
			t.Errorf("body = %q", body)
		}
	})
}
