package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// noJapanese fails the test when what was written has Japanese in it.
func noJapanese(t *testing.T, what string, outs ...string) {
	t.Helper()
	for _, s := range outs {
		if i18n.HasJapanese(s) {
			t.Errorf("%s wrote Japanese in English:\n%s", what, s)
		}
	}
}

// bothLangs writes with write in Japanese and in English: Japanese has Japanese in it (so
// the English check sees the same lines), English none.
func bothLangs(t *testing.T, what string, write func(l i18n.Lang) string) string {
	t.Helper()
	if ja := write(i18n.Ja); !i18n.HasJapanese(ja) {
		t.Errorf("%s in Japanese has no Japanese:\n%s", what, ja)
	}
	en := write(i18n.En)
	noJapanese(t, what, en)
	return en
}

// A thread with every mark the text has (outdated, moved, fix commits lost, the user's,
// draft, external, the reply's three states) is written in the language given (#46 段 12).
func TestWriteThreadInEnglish(t *testing.T) {
	one := 1
	base := readmodel.Thread{ID: "thr_1", State: "addressed", NeedsAgent: true,
		Anchor:     &readmodel.Anchor{Path: "a.go", Side: "RIGHT", StartLine: 2, Line: 3, CommitOID: "0123456789abcdef", Outdated: true},
		FixCommits: []readmodel.FixCommit{{OID: "abcdef0123456789", Subject: "Fix it", Source: "trailer", Lost: true}},
		Comments: []readmodel.Comment{
			{ID: "c1", Author: "user:tui", AuthorKind: "user", Body: "Use digits", Round: &one, Draft: true},
			{ID: "c2", Author: "octocat", AuthorKind: "github", Body: "Looks off", External: true},
		},
		ReplyDraft: &readmodel.ReplyDraft{Body: "Fixed", WrittenBy: "agent:cli", Picked: true}}
	moved := base
	moved.Anchor = &readmodel.Anchor{Path: "a.go", Side: "RIGHT", StartLine: 3, Line: 3,
		Current: &readmodel.Position{Path: "b.go", StartLine: 4, Line: 5}}
	whole := base
	whole.Anchor = nil
	whole.ReplyDraft = &readmodel.ReplyDraft{Body: "Fixed", WrittenBy: "agent:cli", OnPending: true}
	lost := base
	lost.ReplyDraft = &readmodel.ReplyDraft{Body: "Fixed", WrittenBy: "agent:cli", PendingGone: true}
	for _, th := range []readmodel.Thread{base, moved, whole, lost} {
		en := bothLangs(t, "writeThread", func(l i18n.Lang) string {
			var b bytes.Buffer
			writeThread(&b, l, th)
			return b.String()
		})
		if !strings.Contains(en, "[addressed]") || !strings.Contains(en, "fix commit") {
			t.Errorf("writeThread in English:\n%s", en)
		}
	}
}

// The thread's plan is in its text: its body, its version, its writer and whether it was
// accepted (openspec/changes/archive/2026-12-22-review-layout, the lead's L5), in both languages.
func TestWriteThreadPlan(t *testing.T) {
	for _, c := range []struct {
		state, ja, en string
	}{
		{"waiting", "対応案 v2 (agent:cli) [受け入れ待ち]", "plan v2 (agent:cli) [waiting to be accepted]"},
		{"accepted", "対応案 v2 (agent:cli) [受け入れた]", "plan v2 (agent:cli) [accepted]"},
	} {
		th := readmodel.Thread{ID: "thr_1", State: "open",
			Plan: &readmodel.Plan{Body: "byDue を SliceStable にする\n2 行目", WrittenBy: "agent:cli", State: c.state, Version: 2}}
		for l, want := range map[i18n.Lang]string{i18n.Ja: c.ja, i18n.En: c.en} {
			var b bytes.Buffer
			writeThread(&b, l, th)
			out := b.String()
			if !strings.Contains(out, want) || !strings.Contains(out, "     byDue を SliceStable にする\n     2 行目\n") {
				t.Errorf("%s %v:\n%s", c.state, l, out)
			}
		}
	}
}

// Where a thread about the pull request's title or body is, in both languages (#253).
func TestWriteThreadAbout(t *testing.T) {
	for _, c := range []struct {
		about  readmodel.ThreadAbout
		ja, en string
	}{
		{readmodel.ThreadAbout{Part: "title"}, "PR の題\n", "the PR's title\n"},
		{readmodel.ThreadAbout{Part: "title", Changed: true}, "PR の題 (書き換わった)", "the PR's title (rewritten since)"},
		{readmodel.ThreadAbout{Part: "body", StartLine: 3, Line: 3}, "PR の本文 3 行目\n", "the PR's body, line 3\n"},
		{readmodel.ThreadAbout{Part: "body", StartLine: 3, Line: 5}, "PR の本文 3〜5 行目\n", "the PR's body, lines 3-5\n"},
		{readmodel.ThreadAbout{Part: "body", Changed: true}, "PR の本文 (書き換わった)", "the PR's body (rewritten since)"},
	} {
		for l, want := range map[i18n.Lang]string{i18n.Ja: c.ja, i18n.En: c.en} {
			var b bytes.Buffer
			writeThread(&b, l, readmodel.Thread{ID: "thr_1", State: "open", About: &c.about})
			if !strings.Contains(b.String(), want) {
				t.Errorf("%+v %v:\n%s", c.about, l, b.String())
			}
		}
	}
}

// approval show's text with screens that do not open, sends of each kind, a proposal of
// a link and the record is written in the language given (#46 段 12).
func TestWriteApprovalInEnglish(t *testing.T) {
	yes, no, hidden := true, false, 2
	at := time.Date(2026, 12, 20, 9, 18, 0, 0, time.Local)
	a := readmodel.Approval{Status: readmodel.ApprovalOK,
		Change: &readmodel.ApprovalChange{ChangeID: "chg_1", Head: "feat/x", Base: "main", PRNumber: 7},
		Screens: []readmodel.ApprovalScreen{
			{Kind: readmodel.ScreenMerge, TUIKey: "M", WhyNot: []termsafe.Text{"checks failed", "not approved"}},
			{Kind: readmodel.ScreenRespond, TUIKey: "S", Opens: true, Reapprove: &yes, AsOf: &at, MoreItems: 3, HiddenItems: &hidden,
				Warnings: []termsafe.Text{"the head moved"},
				Sends: []readmodel.ApprovalSend{
					{Op: "reply_thread", Label: "a.go:3", Author: "agent:cli", Text: &readmodel.ApprovalText{Body: "Fixed"}},
					{Op: "resolve_thread", Text: &readmodel.ApprovalText{BodyOmitted: true}, CanSend: &no, Why: "gone"},
					{Op: "request_reviews", Selected: &no},
					{Op: "no_such_op"},
				}},
			{Kind: readmodel.ScreenLink, TUIKey: "B", Opens: true, AsOf: &at, PRNumber: 7,
				Link: &readmodel.ApprovalLink{Title: "Add it", Head: "feat/x", Base: "main", Author: "alice", ProposedBy: "agent:cli"}},
		},
		Recorded: &readmodel.ApprovalRecorded{Kind: readmodel.ScreenPublish, ApprovedAt: at, Fingerprint: "0123456789abcdef",
			Ops: []readmodel.ApprovalRecordedOp{{Op: "push_branch", State: "done"}, {Op: "create_pr", State: "held"}}},
	}
	en := bothLangs(t, "writeApproval", func(l i18n.Lang) string {
		var b bytes.Buffer
		writeApproval(&b, l, a)
		return b.String()
	})
	for _, w := range []string{"M merge  does not open: checks failed; not approved", "S send replies (approve again; ",
		"  PR #7 feat/x → main Add it (alice, proposed by agent:cli)", "  reply  a.go:3  [agent:cli]  Fixed",
		"(cannot send: gone)", "(not picked)", "  ?", "  3 more", "Last approval (publish PR, 09:18)  held 1  done 1  fingerprint 0123456789ab"} {
		if !strings.Contains(en, w) {
			t.Errorf("no %q in:\n%s", w, en)
		}
	}
	none := bothLangs(t, "writeApproval (no screens)", func(l i18n.Lang) string {
		var b bytes.Buffer
		writeApproval(&b, l, readmodel.Approval{Status: readmodel.ApprovalOK, Change: &readmodel.ApprovalChange{}})
		return b.String()
	})
	if !strings.Contains(none, "No confirmation screen opens") {
		t.Errorf("no screens:\n%s", none)
	}
}

// status's text with every mark, notes, more, the totals, the planned branches and the
// reviews is written in the language given (#46 段 12).
func TestWriteStatusInEnglish(t *testing.T) {
	var rows []readmodel.CrossRow
	for _, m := range []string{readmodel.MarkFailed, readmodel.MarkHeld, readmodel.MarkSending, readmodel.MarkUser,
		readmodel.MarkAgent, readmodel.MarkPRClosed, "nothing"} {
		rows = append(rows, readmodel.CrossRow{Head: "feat/" + termsafe.Text(m), Title: "Do it", Mark: m, Awaiting: 1, Unresolved: 2})
	}
	at := time.Date(2026, 12, 20, 9, 0, 0, 0, time.Local)
	st := readmodel.Status{Mode: readmodel.StatusFolder,
		Repos: []readmodel.CrossRepo{{Name: "api", Status: readmodel.CrossOK, Rows: rows, More: 2}},
		Planned: &readmodel.StatusPlanned{State: readmodel.PlannedOK, More: 1,
			Notes: []readmodel.PlannedNote{{Repo: "api", Excluded: 1, NoBranch: 2, More: 3}}},
		Reviews: &readmodel.StatusReviews{State: readmodel.ReviewsOK, ReadAt: at, More: 1, DirectMore: 2, TeamMore: 3,
			PRs: []readmodel.ReviewPR{
				{OtherPR: readmodel.OtherPR{Repo: "api", Number: 1, Title: "One", Author: "bob", Ask: "direct", Draft: true, TeamUnsure: true, TeamsKnown: true},
					ReviewingChange: "chg_2", Answered: 1},
				{OtherPR: readmodel.OtherPR{Repo: "api", Number: 2, Title: "Two", Author: "bob", Ask: "team"}},
			}},
	}
	en := bothLangs(t, "writeStatus", func(l i18n.Lang) string { return statusTextInLang(t, l, st) })
	for _, w := range []string{"✗ failed", "⏸ held", "⇡ sending", "● your turn", "◆ agent", "✗ PR closed", "  ?  ",
		"awaiting reply 1, open 2", "api  2 more", "Your turn, held or failed:", "Planned PRs (worktrees",
		"No planned branches", "excluded 1, no branch 2, 3 more", "Pull requests to review (read at 09:00)",
		"Asked of you", "Not requested (just looking)", "draft", "▸ reviewing, answered 1", "team?", "(over the search's count)"} {
		if !strings.Contains(en, w) {
			t.Errorf("no %q in:\n%s", w, en)
		}
	}
	notRead := bothLangs(t, "writeStatus (not read)", func(l i18n.Lang) string {
		return statusTextInLang(t, l, readmodel.Status{Mode: readmodel.StatusRepo,
			Planned: &readmodel.StatusPlanned{State: "unavailable", Reason: "no place"},
			Reviews: &readmodel.StatusReviews{State: readmodel.ReviewsWait, Reason: "too soon", RetryAfterSec: 30}})
	})
	for _, w := range []string{"Planned PRs: no place", "Pull requests to review: too soon (readable in 30 seconds)"} {
		if !strings.Contains(notRead, w) {
			t.Errorf("no %q in:\n%s", w, notRead)
		}
	}
}
