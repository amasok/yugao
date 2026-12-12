package wire

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// Tests for stage 7 of #46 (openspec/changes/i18n/design-github.md 4 章):
// GitHub-sent headings follow the language of the approval, never the sending process;
// old payloads without lang stay English; tampering with payload lang is held (Moved);
// reconciliation between Japanese and English marks the draft posted without double-sending;
// Japanese headings enforce byte limits at approval.

// Note: tests here switch i18n.Default(), so each runs in a process of its own
// (inOwnProcess) and none of its subtests calls t.Parallel().

// Approve both a PR (with Asana task link) and a reply (with fix commit) in Japanese, then
// send them from an English process: no re-approval, signatures verify, and GitHub gets
// Japanese headings with the standard marker at the end.
func TestGitHubLangApproveJaSendEn(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	t.Run("create_pr", func(t *testing.T) {
		f := newPubFixture(t)
		writeTask(t, f.repo.Dir, `{"task": "1203455468597469"}`)
		p := f.prepare(t)
		link := outbox.TaskURL("1203455468597469")
		if !strings.HasSuffix(p.BodyWithTask, "\n\nAsana のタスク: "+link) {
			t.Fatalf("BodyWithTask = %q", p.BodyWithTask)
		}
		in := approveInput(p)
		in.TaskLink = p.TaskLink
		if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
			t.Fatal(err)
		}
		if a := showApproval(t, f.repo.Dir, "feat/x"); a.Recorded == nil || a.Recorded.Lang != "ja" {
			t.Fatalf("recorded = %+v", a.Recorded)
		}

		inEnglish(t)
		r := f.send(t)
		if r.PRNumber != 1 || r.Stopped != "" {
			t.Fatalf("send = %+v (%s)", r, f.states(t))
		}
		body := f.createdBody(t)
		tok, ok := outbox.MarkerAtEnd(body)
		if !ok || !outbox.ValidToken(tok) {
			t.Fatalf("missing valid marker: %q", body)
		}
		if !strings.Contains(body, "\n\nAsana のタスク: "+link+"\n\n<!-- yugao:op="+tok+" -->") {
			t.Errorf("created body = %q", body)
		}
	})

	t.Run("respond_pr", func(t *testing.T) {
		f, _, fix := fixed(t)
		pv := f.prepareRespond(t)
		f.approveRespond(t, false)
		if a := showApproval(t, f.repo.Dir, "feat/x"); a.Recorded == nil || a.Recorded.Lang != "ja" {
			t.Fatalf("recorded = %+v", a.Recorded)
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
		url := "https://github.com/octo/hello/pull/1/commits/" + fix
		wantHead := "2 にしました\n\n修正: [" + fix[:7] + "](" + url + ")\n\n<!-- yugao:op="
		if !strings.HasPrefix(ws[0].Body, wantHead) || !strings.HasPrefix(ws[0].Body, pv.Replies[0].Body+"\n\n") {
			t.Errorf("reply body = %q, want prefix %q", ws[0].Body, wantHead)
		}
		if tok, ok := outbox.MarkerAtEnd(ws[0].Body); !ok || !outbox.ValidToken(tok) {
			t.Errorf("marker = %q %v", tok, ok)
		}
	})
}

// Approve in English (yielding an earlier-version-compatible payload with no "lang" key in
// JSON and the pre-stage-7 digest) and send from a Japanese process: no re-approval,
// recorded.lang is omitted, and GitHub gets English headings.
func TestGitHubLangApproveEnSendJaAndOldPayload(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	t.Run("create_pr", func(t *testing.T) {
		inEnglish(t)
		f := newPubFixture(t)
		writeTask(t, f.repo.Dir, `{"task": "12"}`)
		p := f.prepare(t)
		link := outbox.TaskURL("12")
		if !strings.HasSuffix(p.BodyWithTask, "\n\nAsana: "+link) {
			t.Fatalf("BodyWithTask = %q", p.BodyWithTask)
		}
		in := approveInput(p)
		in.TaskLink = p.TaskLink
		ops, err := f.s.Publish.Approve(ctx, user, in)
		if err != nil {
			t.Fatal(err)
		}
		// Verify the stored payload omits "lang" and the digest equals the legacy calculation.
		var rawPayload, rawDigest string
		if err := f.rawDB(t).QueryRow(`SELECT payload, digest FROM outbox WHERE kind = 'create_pr'`).Scan(&rawPayload, &rawDigest); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(rawPayload, `"lang"`) {
			t.Errorf("english payload contains lang: %s", rawPayload)
		}
		legacyVals, _ := json.Marshal([]any{
			"publish_pr", "octo", "hello", originURL, p.Base, p.BaseOID, p.Head, p.HeadOID,
			p.Title, p.Body, p.Draft, p.ViewerID, p.PushRunsOf, link,
		})
		legacySum := sha256.Sum256(legacyVals)
		if want := hex.EncodeToString(legacySum[:]); rawDigest != want || ops[1].Digest != want {
			t.Errorf("digest = %s, want legacy %s", rawDigest, want)
		}
		a := showApproval(t, f.repo.Dir, "feat/x")
		if a.Recorded == nil || a.Recorded.Lang != "" {
			t.Fatalf("recorded = %+v", a.Recorded)
		}
		if jb, _ := json.Marshal(a.Recorded); strings.Contains(string(jb), `"lang"`) {
			t.Errorf("recorded JSON should omit empty lang: %s", jb)
		}

		// Switch back to Japanese and send.
		i18n.SetDefaultForTests(t, i18n.Ja)
		r := f.send(t)
		if r.PRNumber != 1 || r.Stopped != "" {
			t.Fatalf("send in Ja = %+v (%s)", r, f.states(t))
		}
		body := f.createdBody(t)
		if !strings.Contains(body, "\n\nAsana: "+link+"\n\n<!-- yugao:op=") {
			t.Errorf("created body = %q", body)
		}
	})

	t.Run("respond_pr", func(t *testing.T) {
		inEnglish(t)
		f, _, fix := fixed(t)
		pv := f.prepareRespond(t)
		url := "https://github.com/octo/hello/pull/1/commits/" + fix
		if want := "2 にしました\n\nFixed in [" + fix[:7] + "](" + url + ")"; pv.Replies[0].Body != want {
			t.Fatalf("pv body = %q, want %q", pv.Replies[0].Body, want)
		}
		f.approveRespond(t, false)
		var rawPayload string
		if err := f.rawDB(t).QueryRow(`SELECT payload FROM outbox WHERE kind = 'reply_thread'`).Scan(&rawPayload); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(rawPayload, `"lang"`) {
			t.Errorf("english reply payload contains lang: %s", rawPayload)
		}

		i18n.SetDefaultForTests(t, i18n.Ja)
		res := f.send(t)
		if len(res.Responded) == 0 || res.Stopped != "" {
			t.Fatalf("send in Ja = %+v (%s)", res, f.states(t))
		}
		ws := f.pulls.Writes()
		if len(ws) == 0 || !strings.HasPrefix(ws[0].Body, "2 にしました\n\nFixed in ["+fix[:7]+"]("+url+")\n\n<!-- yugao:op=") {
			t.Errorf("reply body = %+v", ws)
		}
	})
}

// Re-approving in a different language reports "language of the body" / "本文の言語" for
// publish_pr and updates respond_pr's preview body to the new language.
func TestGitHubLangReapproveLanguageChange(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	t.Run("publish ja -> en", func(t *testing.T) {
		f := newPubFixture(t)
		writeTask(t, f.repo.Dir, `{"task": "111"}`)
		p := f.prepare(t)
		in := approveInput(p)
		in.TaskLink = p.TaskLink
		if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
			t.Fatal(err)
		}
		f.pulls.SetViewer("U_other", "other")
		f.send(t)
		if s := f.states(t); !strings.Contains(s, "held") {
			t.Fatalf("states = %s", s)
		}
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
		if len(a.Screens) == 0 || strings.Join(a.Screens[0].Changed, "|") != "language of the body" {
			t.Errorf("approval show Changed = %+v", a.Screens)
		}
		in2 := approveInput(again)
		in2.TaskLink = again.TaskLink
		if _, err := f.s.Publish.Approve(ctx, user, in2); err != nil {
			t.Fatal(err)
		}
		f.send(t)
		if body := f.createdBody(t); !strings.Contains(body, "\n\nAsana: "+outbox.TaskURL("111")+"\n\n<!-- yugao:op=") {
			t.Errorf("reapproved en body = %q", body)
		}
	})

	t.Run("publish en -> ja", func(t *testing.T) {
		inEnglish(t)
		f := newPubFixture(t)
		f.approve(t)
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
	})

	t.Run("respond ja -> en", func(t *testing.T) {
		f, _, fix := fixed(t)
		f.approveRespond(t, false)
		f.pulls.SetViewer("U_other", "other")
		f.send(t)
		f.pulls.SetViewer("U_me", "me")

		inEnglish(t)
		again, err := f.s.Publish.PrepareRespond(ctx, user, f.change, true)
		if err != nil {
			t.Fatal(err)
		}
		url := "https://github.com/octo/hello/pull/1/commits/" + fix
		if want := "2 にしました\n\nFixed in [" + fix[:7] + "](" + url + ")"; again.Replies[0].Body != want {
			t.Fatalf("reapprove reply body = %q, want %q", again.Replies[0].Body, want)
		}
		if _, err := f.s.Publish.ApproveRespond(ctx, user, again); err != nil {
			t.Fatal(err)
		}
		res := f.send(t)
		if len(res.Responded) == 0 {
			t.Fatalf("send = %+v (%s)", res, f.states(t))
		}
		ws := f.pulls.Writes()
		if !strings.HasPrefix(ws[0].Body, "2 にしました\n\nFixed in ["+fix[:7]+"]("+url+")\n\n<!-- yugao:op=") {
			t.Errorf("sent body = %q", ws[0].Body)
		}
	})
}

// Rewriting payload.lang in SQLite ("ja" <-> "", "en", "fr") holds the operation (Moved)
// and sends nothing to GitHub.
func TestAttackGitHubLangTamperedInDB(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	for _, tc := range []struct {
		name    string
		startEn bool
		sql     string
	}{
		{"create ja -> removed", false, `UPDATE outbox SET payload = json_remove(payload, '$.lang') WHERE kind = 'create_pr'`},
		{"create ja -> empty", false, `UPDATE outbox SET payload = json_set(payload, '$.lang', '') WHERE kind = 'create_pr'`},
		{"create ja -> en", false, `UPDATE outbox SET payload = json_set(payload, '$.lang', 'en') WHERE kind = 'create_pr'`},
		{"create ja -> fr", false, `UPDATE outbox SET payload = json_set(payload, '$.lang', 'fr') WHERE kind = 'create_pr'`},
		{"create en -> ja", true, `UPDATE outbox SET payload = json_set(payload, '$.lang', 'ja') WHERE kind = 'create_pr'`},
		{"create en -> fr", true, `UPDATE outbox SET payload = json_set(payload, '$.lang', 'fr') WHERE kind = 'create_pr'`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.startEn {
				inEnglish(t)
			} else {
				i18n.SetDefaultForTests(t, i18n.Ja)
			}
			f := newPubFixture(t)
			writeTask(t, f.repo.Dir, `{"task": "111"}`)
			p := f.prepare(t)
			in := approveInput(p)
			in.TaskLink = p.TaskLink
			if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
				t.Fatal(err)
			}
			if _, err := f.rawDB(t).Exec(tc.sql); err != nil {
				t.Fatal(err)
			}
			f.send(t)
			if len(f.pulls.Creates()) != 0 {
				t.Errorf("PR created despite tampered lang: %+v", f.pulls.Creates())
			}
			if _, ok := f.remoteOID("feat/x"); ok {
				t.Error("branch pushed despite tampered lang")
			}
			if s := f.states(t); !strings.Contains(s, "held") {
				t.Errorf("states = %s, want held", s)
			}
		})
	}

	for _, tc := range []struct {
		name    string
		startEn bool
		sql     string
	}{
		{"reply ja -> removed", false, `UPDATE outbox SET payload = json_remove(payload, '$.lang') WHERE kind = 'reply_thread'`},
		{"reply ja -> empty", false, `UPDATE outbox SET payload = json_set(payload, '$.lang', '') WHERE kind = 'reply_thread'`},
		{"reply ja -> en", false, `UPDATE outbox SET payload = json_set(payload, '$.lang', 'en') WHERE kind = 'reply_thread'`},
		{"reply ja -> fr", false, `UPDATE outbox SET payload = json_set(payload, '$.lang', 'fr') WHERE kind = 'reply_thread'`},
		{"reply en -> ja", true, `UPDATE outbox SET payload = json_set(payload, '$.lang', 'ja') WHERE kind = 'reply_thread'`},
		{"reply en -> fr", true, `UPDATE outbox SET payload = json_set(payload, '$.lang', 'fr') WHERE kind = 'reply_thread'`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.startEn {
				inEnglish(t)
			} else {
				i18n.SetDefaultForTests(t, i18n.Ja)
			}
			f, _, _ := fixed(t)
			f.approveRespond(t, false)
			if _, err := f.rawDB(t).Exec(tc.sql); err != nil {
				t.Fatal(err)
			}
			f.send(t)
			if len(f.pulls.Writes()) != 0 {
				t.Errorf("wrote to GitHub despite tampered lang: %+v", f.pulls.Writes())
			}
			if s, _ := f.held(t); !strings.Contains(s, "held") {
				t.Errorf("states = %s, want held", s)
			}
		})
	}
}

// Reconciling in English a reply approved in Japanese whose answer was lost marks the
// draft posted and does not send a duplicate reply (both on the same approval and when a
// new English approval finds the earlier Japanese approval's reply via recordRespond).
func TestGitHubLangCollateJaReplyInEn(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	t.Run("same approval verify", func(t *testing.T) {
		f, line, _ := fixed(t)
		f.approveRespond(t, false)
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
		if got.ReplyDraft != nil {
			t.Errorf("draft left behind: %+v", got.ReplyDraft)
		}
	})

	t.Run("earlier ja found by en reapproval", func(t *testing.T) {
		f, line, _ := fixed(t)
		f.approveRespond(t, false)
		f.fake.CutAfter("AddThreadReply", 1)
		f.send(t)
		if _, err := f.rawDB(t).Exec(`UPDATE outbox SET state = 'held' WHERE kind = 'reply_thread'`); err != nil {
			t.Fatal(err)
		}

		// Re-approve in English (so op2.Body has "Fixed in", differing from op1.Body's "修正:").
		inEnglish(t)
		f.approveRespond(t, true)
		f.send(t)
		if n := countWrites(f, "AddThreadReply"); n != 1 {
			t.Fatalf("AddThreadReply called %d times, want 1", n)
		}
		got, err := f.s.Query.Thread(ctx, user, line.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.ReplyDraft != nil {
			t.Errorf("draft left behind (could double-send): %+v", got.ReplyDraft)
		}
	})
}

// A PR created with Japanese headings whose answer was lost is found by its marker from an
// English process, and a reply sent with Japanese headings is imported by SyncPR cleanly.
func TestGitHubLangImportAndFindWithJapaneseHeadings(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	t.Run("find created PR by marker", func(t *testing.T) {
		f := newPubFixture(t)
		writeTask(t, f.repo.Dir, `{"task": "123"}`)
		p := f.prepare(t)
		in := approveInput(p)
		in.TaskLink = p.TaskLink
		if _, err := f.s.Publish.Approve(ctx, user, in); err != nil {
			t.Fatal(err)
		}
		f.fake.CutAfter("CreatePullRequest", 1)
		if r := f.send(t); r.PRNumber != 0 {
			t.Fatalf("expected lost answer, got %+v", r)
		}

		inEnglish(t)
		r := f.send(t)
		if !r.PRFound || r.PRNumber != 1 || len(f.pulls.Creates()) != 1 {
			t.Fatalf("find in en = %+v, creates = %d", r, len(f.pulls.Creates()))
		}
		if body := f.createdBody(t); !strings.Contains(body, "Asana のタスク: "+outbox.TaskURL("123")) {
			t.Errorf("body = %q", body)
		}
	})

	t.Run("sync reply sent with Japanese headings", func(t *testing.T) {
		f, line, fix := fixed(t)
		f.approveRespond(t, false)
		res := f.send(t)
		if len(res.Responded) == 0 {
			t.Fatalf("send = %+v", res)
		}

		inEnglish(t)
		f.sync(t)
		got, err := f.s.Query.Thread(ctx, user, line.ID)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		wantPrefix := "2 にしました\n\n修正: [" + fix[:7] + "]("
		for _, c := range got.Comments {
			if c.Author == "github:me" && strings.HasPrefix(c.Body, wantPrefix) {
				found = true
			}
		}
		if !found {
			t.Errorf("synced comments lack Japanese heading reply: %+v", got.Comments)
		}
	})
}

// Japanese headings are rejected at approval when they push the body or reply just past the
// byte limit (including a PR body that would fit in English but exceeds MaxDescriptionBytes
// with the longer Japanese heading).
func TestGitHubLangLengthLimitsInJapanese(t *testing.T) {
	if !inOwnProcess(t) {
		return
	}
	t.Run("task link limit with Japanese vs English heading", func(t *testing.T) {
		link := outbox.TaskURL("111")
		enSuffix := "\n\nAsana: " + link
		jaSuffix := "\n\nAsana のタスク: " + link
		// Exactly fits with Japanese heading: allowed in Ja.
		// 1 byte over Japanese heading (still 12 bytes below English limit): rejected in Ja, allowed in En.
		for _, tc := range []struct {
			name     string
			bodyLen  int
			wantInJa bool
			wantInEn bool
		}{
			{"at ja bound", review.MaxDescriptionBytes - len(jaSuffix), true, true},
			{"one over ja bound (fits en)", review.MaxDescriptionBytes - len(jaSuffix) + 1, false, true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				body := strings.Repeat("x", tc.bodyLen)
				// Check in Japanese.
				i18n.SetDefaultForTests(t, i18n.Ja)
				fJa := newPubFixture(t)
				if _, err := fJa.s.Review.UpdateDescription(ctx, user, fJa.change, nil, &body); err != nil {
					t.Fatal(err)
				}
				writeTask(t, fJa.repo.Dir, `{"task": "111"}`)
				pJa := fJa.prepare(t)
				if (pJa.TaskLink != "") != tc.wantInJa {
					t.Fatalf("Ja TaskLink = %q (note %q), want offered=%v", pJa.TaskLink, pJa.TaskNote, tc.wantInJa)
				}
				if !tc.wantInJa {
					if pJa.TaskNote != outbox.TaskTooLong.In(i18n.Ja) {
						t.Errorf("Ja TaskNote = %q", pJa.TaskNote)
					}
					in := approveInput(pJa)
					in.TaskLink = link
					if _, err := fJa.s.Publish.Approve(ctx, user, in); !errors.Is(err, app.ErrChanged) {
						t.Errorf("forced Approve in Ja = %v, want ErrChanged", err)
					}
				}

				// Check in English.
				inEnglish(t)
				fEn := newPubFixture(t)
				if _, err := fEn.s.Review.UpdateDescription(ctx, user, fEn.change, nil, &body); err != nil {
					t.Fatal(err)
				}
				writeTask(t, fEn.repo.Dir, `{"task": "111"}`)
				pEn := fEn.prepare(t)
				if (pEn.TaskLink != "") != tc.wantInEn {
					t.Fatalf("En TaskLink = %q (note %q), want offered=%v", pEn.TaskLink, pEn.TaskNote, tc.wantInEn)
				}
				if len(enSuffix) >= len(jaSuffix) {
					t.Fatalf("expected jaSuffix (%d) > enSuffix (%d)", len(jaSuffix), len(enSuffix))
				}
			})
		}
	})

	t.Run("reply limit with Japanese fix links", func(t *testing.T) {
		markerOverhead := len(outbox.Marker(strings.Repeat("x", outbox.TokenLen))) + 2
		maxBody := outbox.MaxSentBody - markerOverhead
		for _, extra := range []int{0, 1} {
			i18n.SetDefaultForTests(t, i18n.Ja)
			f := handedOffMine(t)
			line := f.lineThread(t)
			var fixes []string
			for range 6 {
				f.repo.Write("a.go", "1\n2\n3\n// "+string(rune('a'+len(fixes)))+"\n")
				fixes = append(fixes, f.repo.Commit("fix\n\nYugao-Thread: "+line.ID))
			}
			// Measure exact fix-links length in Japanese so the draft stays <= review.MaxReplyBytes.
			withEmpty := outbox.ReplyBody(i18n.Ja, "z", "octo", "hello", 1, fixes)
			linksPartLen := len(withEmpty) - 1 // "\n\n修正: ..."
			draftLen := maxBody - linksPartLen + extra
			if draftLen > review.MaxReplyBytes {
				t.Fatalf("draftLen %d > MaxReplyBytes %d", draftLen, review.MaxReplyBytes)
			}
			draft := strings.Repeat("a", draftLen)
			if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, draft); err != nil {
				t.Fatalf("draft (%d): %v", draftLen, err)
			}
			if _, _, err := f.s.Review.RequestReview(ctx, mcp, f.change, "done"); err != nil {
				t.Fatal(err)
			}
			if _, err := f.s.Review.PickReply(ctx, user, line.ID, true); err != nil {
				t.Fatal(err)
			}
			pv := f.prepareRespond(t)
			if extra == 0 {
				if !pv.Replies[0].CanSend || len(pv.Replies[0].Body) != maxBody {
					t.Fatalf("at limit: CanSend=%v len=%d (want %d), why=%q", pv.Replies[0].CanSend, len(pv.Replies[0].Body), maxBody, pv.Replies[0].Why)
				}
				if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
					t.Fatalf("approve at limit: %v", err)
				}
				res := f.send(t)
				if res.Stopped != "" || len(f.pulls.Writes()) == 0 || len(f.pulls.Writes()[0].Body) != outbox.MaxSentBody {
					t.Fatalf("send at limit: %+v, writes=%+v", res, f.pulls.Writes())
				}
				continue
			}
			if pv.Replies[0].CanSend || pv.Replies[0].Why != outbox.ErrBodyTooLong.Error() {
				t.Fatalf("over limit: CanSend=%v why=%q", pv.Replies[0].CanSend, pv.Replies[0].Why)
			}
			pv.Replies[0].CanSend = true
			pv.Replies[0].Selected = true
			if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); !errors.Is(err, outbox.ErrBodyTooLong) {
				t.Errorf("forced ApproveRespond over limit = %v, want ErrBodyTooLong", err)
			}
		}
	})
}
