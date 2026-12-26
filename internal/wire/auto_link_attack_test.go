package wire

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on linking without asking and on taking the link off (#419,
// openspec/changes/archive/2026-12-26-send-all design-link.md 6 章).

// autoReviewed is ownFixture linked without asking to #3, whose review (a line thread and
// the conversation) was synced and handed to the agent, with a reply drafted and picked and
// a commit here that is not pushed. It gives the line thread.
func autoReviewed(t *testing.T) (*pubFixture, string) {
	t.Helper()
	f := ownFixture(t)
	f.repo.Git("push", "-q", f.bare, "feat/x")
	f.own(t, 3, "feat/x", "main", func(r *fakegithub.ReviewData) {
		r.Threads = []fakegithub.Thread{{Path: "a.go", Line: 2,
			Comments: []fakegithub.Comment{{Author: "rev", Association: "MEMBER", Body: "2 のほうがよい"}}}}
		r.Comments = []fakegithub.Comment{{Author: "ci-bot", AuthorType: "Bot", Body: "coverage 80%"}}
	})
	if res := f.auto(t); !res.Linked || res.SyncErr != nil {
		t.Fatalf("AutoLink = %+v", res)
	}
	if _, err := f.s.Review.HandOff(ctx, user, f.change); err != nil {
		t.Fatalf("hand off: %v", err)
	}
	line := f.lineThread(t)
	f.repo.Switch("feat/x")
	f.repo.Write("a.go", "1\n2\n3\n")
	f.repo.Commit("fix\n\nYugao-Thread: " + line.ID)
	f.repo.Switch("main")
	if _, err := f.s.Review.DraftReply(ctx, mcp, line.ID, "2 にしました"); err != nil {
		t.Fatalf("draft: %v", err)
	}
	if _, _, err := f.s.Review.RequestReview(ctx, mcp, "", f.change, "直しました"); err != nil {
		t.Fatalf("request: %v", err)
	}
	if err := pickNow(f.s, user, line.ID, true); err != nil {
		t.Fatalf("pick: %v", err)
	}
	return f, line.ID
}

// A screen opened for the pull request linked before cannot send to anything, and what was
// seen of it does not count, once the change is linked to another of the user's own.
func TestAttackAutoLinkOldScreenAfterRelink(t *testing.T) {
	t.Parallel()
	f, _ := autoReviewed(t)
	old := f.prepareRespond(t)
	if len(old.Replies) != 1 || !old.Replies[0].Selected || !old.Push {
		t.Fatalf("screen = %+v", old)
	}
	f.exec(t, `INSERT INTO send_seen (change_id, item, digest, seen_at, mac)
  SELECT id, 'push', 'd', '2026-12-26T00:00:00.000000000Z', 'm' FROM changes WHERE pr_number = 3`)

	scr, err := f.s.Sync.AutoLinkedPR(ctx, user, f.change)
	if err != nil || scr.Blocked != nil || scr.Discards.Replies != 1 {
		t.Fatalf("AutoLinkedPR = %+v %v", scr, err)
	}
	if err := f.s.Sync.UnlinkPR(ctx, user, scr); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT count(*) FROM send_seen`) + f.count(t, `SELECT count(*) FROM gh_replies`) +
		f.count(t, `SELECT count(*) FROM pr_snapshots`); n != 0 {
		t.Errorf("%d rows of the pull request are left", n)
	}
	// The thread handed to the agent stays, as one gone from GitHub; the conversation,
	// with nothing done here, does not.
	if n := f.count(t, `SELECT count(*) FROM threads WHERE origin = 'github' AND gh_gone = 1 AND gh_can_reply = 0`); n != 1 {
		t.Errorf("%d threads kept", n)
	}
	if n := f.count(t, `SELECT count(*) FROM threads WHERE origin = 'github'`); n != 1 {
		t.Errorf("%d GitHub threads", n)
	}

	refused := func(when string) {
		t.Helper()
		if _, err := f.s.approveScreen(ctx, user, old); err == nil {
			t.Errorf("%s: the old screen was approved", when)
		}
		f.send(t)
		noMutation(t, f.fake)
		if got, _ := f.remoteOID("feat/x"); got == f.repo.OID("feat/x") {
			t.Errorf("%s: pushed", when)
		}
	}
	refused("taken off")
	f.pulls.SetState(3, "CLOSED")
	remote, _ := f.remoteOID("feat/x")
	f.own(t, 5, "feat/x", "main", func(r *fakegithub.ReviewData) { r.HeadOID = remote })
	ch, err := f.s.Sync.FindLink(ctx, user, f.change)
	if err != nil || len(ch.Choices) != 1 || ch.Choices[0].Candidate.PR.Number != 5 {
		t.Fatalf("FindLink = %+v %v", ch, err)
	}
	if _, err := f.s.Sync.LinkPR(ctx, user, ch.Choices[0].Candidate); err != nil {
		t.Fatal(err)
	}
	refused("linked to another")
}

// The link is not taken off with a send waiting or made, though the screen was opened
// before; and not when a draft was written since the screen.
func TestAttackUnlinkRefusedOnOldScreen(t *testing.T) {
	t.Parallel()
	f, _ := autoReviewed(t)
	open := func() app.LinkedPRScreen {
		t.Helper()
		scr, err := f.s.Sync.AutoLinkedPR(ctx, user, f.change)
		if err != nil {
			t.Fatal(err)
		}
		return scr
	}
	scr := open()
	title := "別の題"
	if _, err := f.s.Review.UpdateDescription(ctx, mcp, "", f.change, &title, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Sync.UnlinkPR(ctx, user, scr); !errors.Is(err, app.ErrChanged) {
		t.Errorf("a proposal made since the screen: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM gh_replies`) + f.count(t, `SELECT count(*) FROM pr_edits`); n != 2 || f.changeState(t).PRNumber != 3 {
		t.Errorf("discarded by a refusal: %d", n)
	}

	scr = open()
	blocked := func(when string, why review.UnlinkBlock) {
		t.Helper()
		var b *review.UnlinkBlockedError
		if err := f.s.Sync.UnlinkPR(ctx, user, scr); !errors.As(err, &b) || b.Why != why {
			t.Errorf("%s: %v", when, err)
		}
		if f.changeState(t).PRNumber != 3 {
			t.Fatalf("%s: taken off", when)
		}
	}
	if _, err := f.s.approveScreen(ctx, user, f.prepareRespond(t)); err != nil {
		t.Fatal(err)
	}
	blocked("approved", review.UnlinkUnfinished)
	f.send(t)
	blocked("sent", review.UnlinkSent)
	if got := open(); got.Blocked == nil || got.Blocked.Why != review.UnlinkSent {
		t.Errorf("screen = %+v", got.Blocked)
	}
	if ov, err := f.s.Query.Overview(ctx, user, f.change); err != nil || ov.AutoLinked == nil || !ov.AutoLinked.Sent {
		t.Errorf("overview = %+v %v", ov.AutoLinked, err)
	}
}

// What another process does after GitHub was read and before the write links nothing.
func TestAttackAutoLinkStoreMovedBeforeWrite(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		do   func(t *testing.T, f *pubFixture)
		want review.AutoLinkMiss
	}{
		"taken off elsewhere": {func(t *testing.T, f *pubFixture) {
			f.exec(t, `INSERT INTO auto_links (change_id, pr_node_id, pr_number, head_oid, linked_at, undone_at)
  VALUES ('chg_other', 'PR_3', 3, 'x', 'x', 'x')`)
		}, review.MissUndone},
		"another change linked to it": {func(t *testing.T, f *pubFixture) {
			if _, err := f.s.Review.StartReview(ctx, user, app.StartInput{Head: "feat/y", Base: "main", Title: "y"}); err != nil {
				t.Fatal(err)
			}
			f.exec(t, `UPDATE changes SET state = 'published', pr_number = 3, pr_node_id = 'PR_3' WHERE head_branch = 'feat/y'`)
		}, review.MissLinkedElsewhere},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := ownFixture(t)
			f.own(t, 3, "feat/x", "main", nil)
			var once sync.Once
			f.s.Sync.WithBeforeApplyForTests(func() { once.Do(func() { tc.do(t, f) }) })
			res := f.auto(t)
			if res.Linked || !slices.Contains(res.Misses, tc.want) {
				t.Errorf("AutoLink = %+v, want %v", res, tc.want)
			}
			if c := f.changeState(t); c.State != review.StateOpen || c.PRNumber != 0 {
				t.Errorf("linked: %+v", c)
			}
		})
	}
}

// A reading that fails links nothing, says so to the caller only, and is not made again at
// once; after GitHub's rate limit nothing is asked at all.
func TestAttackAutoLinkReadFails(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		op     string
		break_ func(f *pubFixture, op string)
	}{
		"500 on the list":    {"OpenPullsOfHead", func(f *pubFixture, op string) { f.fake.Fail(op, http.StatusInternalServerError, "boom") }},
		"401 on the list":    {"OpenPullsOfHead", func(f *pubFixture, op string) { f.fake.Fail(op, http.StatusUnauthorized, "bad") }},
		"429 on the list":    {"OpenPullsOfHead", func(f *pubFixture, op string) { f.fake.Fail(op, http.StatusTooManyRequests, "slow down") }},
		"not of the form":    {"OpenPullsOfHead", func(f *pubFixture, op string) { f.fake.Answer(op, `{"repository":{"ref":{}}}`) }},
		"not JSON":           {"OpenPullsOfHead", func(f *pubFixture, op string) { f.fake.Answer(op, `<html>`) }},
		"500 on the 2nd one": {"LinkPR", func(f *pubFixture, op string) { f.fake.Fail(op, http.StatusBadGateway, "boom") }},
		"gone at the 2nd":    {"LinkPR", func(f *pubFixture, op string) { f.fake.Answer(op, `{"repository":{"pullRequest":null}}`) }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := ownFixture(t)
			f.own(t, 3, "feat/x", "main", nil)
			tc.break_(f, tc.op)
			res, err := f.s.Sync.AutoLink(ctx, user, f.change, false)
			if err == nil || res.Linked || res.Found() {
				t.Errorf("AutoLink = %+v %v", res, err)
			}
			n := len(f.fake.Queries())
			if res, err := f.s.Sync.AutoLink(ctx, user, f.change, false); err != nil || res.Linked || len(f.fake.Queries()) != n {
				t.Errorf("asked again at once: %+v %v, %d queries more", res, err, len(f.fake.Queries())-n)
			}
			if strings.HasPrefix(name, "429") {
				f.fake.Clear(tc.op)
				if res, err := f.s.Sync.AutoLink(ctx, user, f.change, true); res.Linked || len(f.fake.Queries()) != n {
					t.Errorf("asked in a pause: %+v %v", res, err)
				}
			}
			if f.autoLinks(t) != 0 || f.changeState(t).PRNumber != 0 {
				t.Error("linked")
			}
			noMutation(t, f.fake)
		})
	}
}

// The sync just after the link fails: the link stays, and the failure is told.
func TestAttackAutoLinkSyncFailsAfter(t *testing.T) {
	t.Parallel()
	f := ownFixture(t)
	f.own(t, 3, "feat/x", "main", nil)
	f.fake.Fail("PullRequestReview", http.StatusInternalServerError, "boom")
	res := f.auto(t)
	if !res.Linked || res.SyncErr == nil {
		t.Fatalf("AutoLink = %+v", res)
	}
	if c := f.changeState(t); c.State != review.StatePublished || c.PRNumber != 3 || f.autoLinks(t) != 1 {
		t.Errorf("the link was taken back: %+v", c)
	}
}

// A published change whose link no longer checks out is not linked without asking: the user
// chooses with B.
func TestAttackAutoLinkPublishedRewritten(t *testing.T) {
	t.Parallel()
	f := ownFixture(t)
	f.own(t, 3, "feat/x", "main", nil)
	if res := f.auto(t); !res.Linked {
		t.Fatalf("AutoLink = %+v", res)
	}
	f.pulls.SetState(3, "CLOSED")
	f.own(t, 5, "feat/x", "main", nil)
	f.exec(t, `UPDATE changes SET pr_number = 5, pr_node_id = 'PR_5'`)
	n := len(f.fake.Queries())
	if res := f.auto(t); res.Linked || res.Found() || len(f.fake.Queries()) != n {
		t.Errorf("AutoLink = %+v", res)
	}
	// The record is of #3: it is not said of #5, nor taken off.
	if ov, err := f.s.Query.Overview(ctx, user, f.change); err != nil || ov.AutoLinked != nil {
		t.Errorf("overview = %+v %v", ov.AutoLinked, err)
	}
	var b *review.UnlinkBlockedError
	if _, err := f.s.Sync.AutoLinkedPR(ctx, user, f.change); !errors.As(err, &b) || b.Why != review.UnlinkNotAuto {
		t.Errorf("AutoLinkedPR: %v", err)
	}
	if ch, err := f.s.Sync.FindLink(ctx, user, f.change); err != nil || !ch.Published {
		t.Errorf("FindLink = %+v %v", ch, err)
	}
	noMutation(t, f.fake)
}

// A rewritten row of auto_links breaks nothing and gives no right to send.
func TestAttackAutoLinkRowRewritten(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]string{
		"number huge":      `pr_number = 9223372036854775807`,
		"number negative":  `pr_number = -3`,
		"number a text":    `pr_number = 'three'`,
		"head short":       `head_oid = 'a'`,
		"head a blob":      `head_oid = x'00ff1b'`,
		"proposer control": `proposed_by = 'agent:' || char(27) || '[31m' || char(10) || 'x'`,
		"proposer long":    `proposed_by = replace(hex(zeroblob(100000)), '0', 'a')`,
		"linked at junk":   `linked_at = 'tomorrow'`,
		"linked in 9999":   `linked_at = '9999-12-31T23:59:59.999999999Z'`,
		"undone junk":      `undone_at = x'1b'`,
		"undone empty":     `undone_at = ''`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := ownFixture(t)
			f.own(t, 3, "feat/x", "main", nil)
			if res := f.auto(t); !res.Linked {
				t.Fatalf("AutoLink = %+v", res)
			}
			f.exec(t, `UPDATE auto_links SET `+set)
			ov, err := f.s.Query.Overview(ctx, user, f.change)
			if err != nil || ov.PRNumber != 3 {
				t.Fatalf("overview: %v", err)
			}
			scr, err := f.s.Sync.AutoLinkedPR(ctx, user, f.change)
			var b *review.UnlinkBlockedError
			if err != nil && !errors.As(err, &b) {
				t.Errorf("AutoLinkedPR: %v", err)
			}
			// (newlines are the screen's to fold: it draws this on one line)
			if s := scr.ProposedBy.String(); strings.ContainsRune(s, '\x1b') || len(s) > 1000 {
				t.Errorf("proposer %d bytes %.80q", len(s), s)
			}
			if strings.HasPrefix(name, "undone") && (ov.AutoLinked != nil || err == nil) {
				t.Errorf("a record taken off is said: %+v %v", ov.AutoLinked, err)
			}
			if res := f.auto(t); res.Linked || res.Found() {
				t.Errorf("AutoLink = %+v", res)
			}
			noMutation(t, f.fake)
		})
	}
}

// GitHub's title reaches the result and the screens without its control characters.
func TestAttackAutoLinkTitle(t *testing.T) {
	t.Parallel()
	f := ownFixture(t)
	f.pulls.Add(fakegithub.PR{Number: 3, Head: "feat/x", Base: "main", Title: "a\x1b]52;c;aGk=\x07\u202eb\nc" + strings.Repeat("長", 5000)})
	f.pulls.EditReview(3, func(r *fakegithub.ReviewData) {
		r.HeadOID, r.BaseOID, r.HeadRepo, r.Commits = f.repo.OID("feat/x"), f.repo.OID("main"), "octo/hello", 1
	})
	res := f.auto(t)
	if !res.Linked {
		t.Fatalf("AutoLink = %+v", res)
	}
	ov, err := f.s.Query.Overview(ctx, user, f.change)
	if err != nil || ov.AutoLinked == nil {
		t.Fatalf("overview: %v", err)
	}
	scr, err := f.s.Sync.AutoLinkedPR(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	for what, s := range map[string]string{"result": res.Title.String(), "overview": ov.AutoLinked.Title.String(), "screen": scr.Title.String()} {
		if strings.ContainsAny(s, "\x1b\x07\n\u202e") || len([]rune(s)) > 1100 {
			t.Errorf("%s: %d runes %.60q", what, len([]rune(s)), s)
		}
	}
}
