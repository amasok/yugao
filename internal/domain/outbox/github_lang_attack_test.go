package outbox

import (
	"bytes"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// Independent attack tests for stage 7 of #46 (openspec/changes/archive/2026-12-20-i18n/design-github.md):
// strict validation of payload lang, digest/signature binding, boundary behavior of
// WithTaskLink and ReplyBody, language-diff detection, and race safety.

func TestAttackBodyLangRejectsMaliciousValues(t *testing.T) {
	badValues := []string{
		"en",
		"fr",
		"JA",
		"jA",
		"En",
		"ja\n",
		"ja\r",
		"ja\r\n",
		"\tja",
		" ja",
		"ja ",
		"ja\x00",
		"\x00",
		"ja-JP",
		"ja_JP",
		"ja\u00a0",
		"ja\u200b",
		"a\x1b[31m",
		"日本語",
		"\x80\xff",
		strings.Repeat("ja", 5000),
	}

	a := Approval{
		ChangeID: "chg_1", ApprovalID: "apv_1", PushID: "op_1", CreateID: "op_2",
		Token: "abcdefghijABCDEFGHIJ01", By: actor.UserTUI, At: time.Unix(0, 0).UTC(),
		Remote: "origin", RepoID: "R_1", Viewer: Viewer{ID: "U_1", Login: "me"},
		Values: Fingerprint{
			Owner: "octo", Name: "hello", PushURL: "https://github.com/octo/hello.git",
			BaseBranch: "main", BaseOID: strings.Repeat("a", 40),
			HeadBranch: "feat/x", HeadOID: strings.Repeat("b", 40),
			Title: "t", Body: "b", ViewerID: "U_1", PushRuns: PushRunsDigest(nil),
		},
	}
	ra := RespondApproval{
		ChangeID: "chg_1", ApprovalID: "apv_1", PushID: "op_1", PendingID: "op_p",
		By: actor.UserTUI, At: time.Unix(0, 0).UTC(), Viewer: Viewer{ID: "U_1", Login: "me"},
		Whole: RespondPayload{
			Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1",
			PushURL: "https://github.com/octo/hello.git", Remote: "origin", Branch: "feat/x",
			HeadOID: strings.Repeat("b", 40), GitHubOID: strings.Repeat("b", 40),
		},
		Ops: []RespondOp{{
			Kind: KindReply, Target: "thr_1", ID: "op_2", Token: "abcdefghijABCDEFGHIJ01",
			ThreadNodeID: "PRRT_1", ReplyID: "rpl_1", Body: "ok",
		}},
	}

	for _, bad := range badValues {
		if ValidBodyLang(bad) {
			t.Errorf("ValidBodyLang(%q) = true, want false", bad)
		}
		if _, ok := ParseBodyLang(bad); ok {
			t.Errorf("ParseBodyLang(%q) ok = true, want false", bad)
		}
		ap := a
		ap.Values.Lang = bad
		if _, err := NewApproval(ap); !errors.Is(err, ErrBadLang) {
			t.Errorf("NewApproval(lang=%q) = %v, want ErrBadLang", bad, err)
		}
		rap := ra
		rap.Whole.Lang = bad
		if _, err := NewRespondApproval(rap); !errors.Is(err, ErrBadLang) {
			t.Errorf("NewRespondApproval(lang=%q) = %v, want ErrBadLang", bad, err)
		}
	}

	// BodyLang always maps to "" or "ja", never an invalid string.
	for _, l := range []i18n.Lang{i18n.En, i18n.Ja, i18n.Lang(-1), i18n.Lang(99)} {
		got := BodyLang(l)
		if !ValidBodyLang(got) {
			t.Errorf("BodyLang(%v) = %q is not valid", l, got)
		}
	}
	if BodyLang(i18n.En) != "" || BodyLang(i18n.Ja) != "ja" {
		t.Errorf("BodyLang unexpected: en=%q ja=%q", BodyLang(i18n.En), BodyLang(i18n.Ja))
	}
}

func TestAttackDigestAndSignedMessageCoverLang(t *testing.T) {
	base := Fingerprint{
		Owner: "octo", Name: "hello", PushURL: "https://github.com/octo/hello.git",
		BaseBranch: "main", BaseOID: strings.Repeat("a", 40),
		HeadBranch: "feat/x", HeadOID: strings.Repeat("b", 40),
		Title: "t", Body: "b", ViewerID: "U_1", PushRuns: "pr",
	}

	// Ambiguity / shift resistance between TaskLink and Lang in Fingerprint.Digest.
	f1 := base
	f1.TaskLink = "lang"
	f2 := base
	f2.Lang = "ja"
	f3 := base
	f3.TaskLink = TaskURL("1")
	f3.Lang = ""
	f4 := base
	f4.TaskLink = ""
	f4.Lang = TaskURL("1")
	f5 := base
	f5.TaskLink = TaskURL("1")
	f5.Lang = "ja"

	digests := map[string]string{
		"base": base.Digest(),
		"f1":   f1.Digest(),
		"f2":   f2.Digest(),
		"f3":   f3.Digest(),
		"f4":   f4.Digest(),
		"f5":   f5.Digest(),
	}
	seen := map[string]string{}
	for name, d := range digests {
		if prev, dup := seen[d]; dup {
			t.Errorf("digest collision between %s and %s: %s", prev, name, d)
		}
		seen[d] = name
	}

	// SignedMessage covers Lang for CreatePR (v1) and all Respond kinds (v2), even when Body
	// has no fix commits and is identical across languages.
	createEn := Op{
		ID: "op_2", ApprovalID: "apv_1", ChangeID: "chg_1", Seq: 2, Kind: KindCreatePR,
		Marker: "abcdefghijABCDEFGHIJ01", ApprovedBy: actor.UserTUI, ApprovedAt: time.Unix(1, 0).UTC(),
		Viewer: Viewer{ID: "U_1", Login: "me"},
		Create: &CreatePayload{Owner: "octo", Name: "hello", Base: "main", Head: "feat/x", Title: "t", Body: "b"},
	}
	createJa := createEn
	cp := *createEn.Create
	cp.Lang = "ja"
	createJa.Create = &cp
	if bytes.Equal(SignedMessage(createEn), SignedMessage(createJa)) {
		t.Error("SignedMessage(create_pr) did not change when Lang changed")
	}

	for _, k := range []Kind{KindPush, KindPendingReview, KindReply, KindComment, KindReviewBody, KindResolve, KindRequest} {
		rpEn := Op{
			ID: "op_1", ApprovalID: "apv_1", ApprovalKind: ApprovalRespond, ChangeID: "chg_1", Seq: 1, Kind: k,
			Target: "thr_1", Marker: "abcdefghijABCDEFGHIJ01", ApprovedBy: actor.UserTUI, ApprovedAt: time.Unix(1, 0).UTC(),
			Viewer:  Viewer{ID: "U_1", Login: "me"},
			Respond: &RespondPayload{Owner: "octo", Name: "hello", Number: 1, Branch: "feat/x", Body: "plain reply"},
		}
		rpJa := rpEn
		p := *rpEn.Respond
		p.Lang = "ja"
		rpJa.Respond = &p
		rpBad := rpEn
		pBad := *rpEn.Respond
		pBad.Lang = "fr"
		rpBad.Respond = &pBad

		mEn := SignedMessage(rpEn)
		mJa := SignedMessage(rpJa)
		mBad := SignedMessage(rpBad)
		if bytes.Equal(mEn, mJa) || bytes.Equal(mEn, mBad) || bytes.Equal(mJa, mBad) {
			t.Errorf("%s: SignedMessage did not distinguish Lang (en=%q ja=%q bad=%q)", k, mEn, mJa, mBad)
		}
	}
}

func TestAttackWithTaskLinkAndReplyBodyEdges(t *testing.T) {
	link := TaskURL("12")
	oid := strings.Repeat("a", 40)
	commitURL := CommitURL("octo", "hello", 7, oid)

	// WithTaskLink: whitespace-only, trailing spaces/CRLF, format specifiers, control chars,
	// existing Asana text in body.
	for _, tc := range []struct {
		name string
		lang i18n.Lang
		body string
		link string
		want string
	}{
		{"en empty body", i18n.En, "", link, "Asana: " + link},
		{"ja empty body", i18n.Ja, "", link, "Asana のタスク: " + link},
		{"en whitespace only", i18n.En, " \t\r\n\n ", link, "Asana: " + link},
		{"ja whitespace only", i18n.Ja, " \t\r\n\n ", link, "Asana のタスク: " + link},
		{"ja trailing crlf", i18n.Ja, "本文\r\n \t\r\n", link, "本文\n\nAsana のタスク: " + link},
		{"en format verbs in body", i18n.En, "%s %d %[1]s %% %v", link, "%s %d %[1]s %% %v\n\nAsana: " + link},
		{"ja format verbs in body", i18n.Ja, "%s %d %[1]s %% %v", link, "%s %d %[1]s %% %v\n\nAsana のタスク: " + link},
		{"empty link preserves whitespace", i18n.Ja, "body \r\n", "", "body \r\n"},
		{"ja when body mentions Asana", i18n.Ja, "Asana: https://app.asana.com/0/0/99", link, "Asana: https://app.asana.com/0/0/99\n\nAsana のタスク: " + link},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := WithTaskLink(tc.lang, tc.body, tc.link); got != tc.want {
				t.Errorf("WithTaskLink = %q, want %q", got, tc.want)
			}
		})
	}

	// HasTask detects both English and Japanese Asana lines, and respects GID boundaries.
	if !HasTask("本文\n\nAsana のタスク: "+TaskURL("12"), "12") {
		t.Error("HasTask failed on Japanese Asana line")
	}
	if !HasTask("body\n\nAsana: "+TaskURL("12"), "12") {
		t.Error("HasTask failed on English Asana line")
	}
	if HasTask("本文\n\nAsana のタスク: "+TaskURL("123"), "12") {
		t.Error("HasTask matched prefix GID 12 inside 123")
	}

	// ReplyBody: whitespace-only, embedded marker, format verbs, existing Fixed in / 修正: in
	// draft, and > MaxFixLinks fixes.
	manyFixes := make([]string, MaxFixLinks+3)
	for i := range manyFixes {
		manyFixes[i] = strings.Repeat(string(rune('a'+i)), 40)
	}
	for _, lang := range []i18n.Lang{i18n.En, i18n.Ja} {
		head := "Fixed in "
		if lang == i18n.Ja {
			head = "修正: "
		}
		if got := ReplyBody(lang, " \t\r\n ", "octo", "hello", 7, []string{oid}); got != head+"[aaaaaaa]("+commitURL+")" {
			t.Errorf("%v whitespace draft = %q", lang, got)
		}
		draftWithMarker := "done %s %d %%\r\n\n<!-- yugao:op=abcdefghijABCDEFGHIJ01 --> \t\n"
		if got := ReplyBody(lang, draftWithMarker, "octo", "hello", 7, []string{oid}); got != "done %s %d %%\n\n"+head+"[aaaaaaa]("+commitURL+")" {
			t.Errorf("%v marker+verbs = %q", lang, got)
		}
		// User's own "Fixed in ..." / "修正: ..." text in draft is never rewritten when fixes is empty,
		// and is kept verbatim above the generated heading when fixes are present.
		userText := "Fixed in [1111111](https://example.com) / 修正: [2222222](https://example.com)"
		if got := ReplyBody(lang, userText, "octo", "hello", 7, nil); got != userText {
			t.Errorf("%v no fixes rewrote user text: %q", lang, got)
		}
		got := ReplyBody(lang, userText, "octo", "hello", 7, manyFixes)
		if !strings.HasPrefix(got, userText+"\n\n"+head) {
			t.Errorf("%v many fixes prefix = %q", lang, got)
		}
		lines := strings.Split(strings.TrimPrefix(got, userText+"\n\n"), "\n")
		if len(lines) != MaxFixLinks {
			t.Errorf("%v fix line count = %d, want %d", lang, len(lines), MaxFixLinks)
		}
		for i, line := range lines {
			if !strings.HasPrefix(line, head) {
				t.Errorf("%v line %d = %q, want prefix %q", lang, i, line, head)
			}
		}
	}
}

func TestAttackChangesInLanguageDiff(t *testing.T) {
	a := Fingerprint{Owner: "o", Name: "n", PushURL: "u", BaseBranch: "main", HeadBranch: "feat/x", Title: "t", Body: "b"}
	b := a
	b.Lang = "ja"

	// Only Lang differs: ChangesIn reports only the body language in the requested language,
	// regardless of i18n.Default().
	i18n.SetDefaultForTests(t, i18n.En)
	if got := ChangesIn(i18n.Ja, a, b); len(got) != 1 || got[0] != "本文の言語" {
		t.Errorf("ChangesIn(Ja) under En = %v", got)
	}
	i18n.SetDefaultForTests(t, i18n.Ja)
	if got := ChangesIn(i18n.En, b, a); len(got) != 1 || got[0] != "language of the body" {
		t.Errorf("ChangesIn(En) under Ja = %v", got)
	}
	bad := a
	bad.Lang = "fr"
	if got := ChangesIn(i18n.En, bad, a); len(got) != 1 || got[0] != "language of the body" {
		t.Errorf("ChangesIn(En) bad->empty = %v", got)
	}

	// RespondChangesIn reports reply body when Body changes (e.g. due to Lang), and nothing
	// if only Lang differs while Body is unchanged.
	ra := RespondPayload{Owner: "o", Name: "n", Number: 1, Branch: "x", Body: "same"}
	rb := ra
	rb.Lang = "ja"
	if got := RespondChangesIn(i18n.En, KindReply, ra, rb); len(got) != 0 {
		t.Errorf("RespondChangesIn with identical Body = %v, want empty", got)
	}
	rb.Body = "same\n\n修正: [aaaaaaa](u)"
	if got := RespondChangesIn(i18n.En, KindReply, ra, rb); len(got) != 1 || got[0] != "reply body" {
		t.Errorf("RespondChangesIn(En) = %v", got)
	}
	if got := RespondChangesIn(i18n.Ja, KindReply, ra, rb); len(got) != 1 || got[0] != "返信の本文" {
		t.Errorf("RespondChangesIn(Ja) = %v", got)
	}
}

func TestAttackConcurrentReplyBodyAndWithTaskLink(t *testing.T) {
	oid := strings.Repeat("c", 40)
	link := TaskURL("99")
	wantEnReply := ReplyBody(i18n.En, "msg", "o", "n", 1, []string{oid})
	wantJaReply := ReplyBody(i18n.Ja, "msg", "o", "n", 1, []string{oid})
	wantEnTask := WithTaskLink(i18n.En, "body", link)
	wantJaTask := WithTaskLink(i18n.Ja, "body", link)

	defer i18n.SetDefault(i18n.Ja)
	var wg, flip sync.WaitGroup
	stop := make(chan struct{})
	flip.Add(1)
	go func() {
		defer flip.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			if i%2 == 0 {
				i18n.SetDefault(i18n.En)
			} else {
				i18n.SetDefault(i18n.Ja)
			}
		}
	}()

	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				if got := ReplyBody(i18n.En, "msg", "o", "n", 1, []string{oid}); got != wantEnReply {
					t.Errorf("En reply = %q, want %q", got, wantEnReply)
				}
				if got := ReplyBody(i18n.Ja, "msg", "o", "n", 1, []string{oid}); got != wantJaReply {
					t.Errorf("Ja reply = %q, want %q", got, wantJaReply)
				}
				if got := WithTaskLink(i18n.En, "body", link); got != wantEnTask {
					t.Errorf("En task = %q, want %q", got, wantEnTask)
				}
				if got := WithTaskLink(i18n.Ja, "body", link); got != wantJaTask {
					t.Errorf("Ja task = %q, want %q", got, wantJaTask)
				}
			}
		}()
	}

	wg.Wait() // the default changes all along
	close(stop)
	flip.Wait()
}
