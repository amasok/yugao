package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Attacks on the rewrites of the title and body (#253, stage 3): an acceptance that fails
// half way, two at once, the limits, hostile text, and what an agent may try around the
// user.

// failOn makes the next writes matching event on table fail.
func (f *sendFix) failOn(t *testing.T, event, table string) {
	t.Helper()
	f.exec(t, `CREATE TRIGGER attack_fail BEFORE `+event+` ON `+table+` BEGIN SELECT RAISE(ABORT, 'attack'); END`)
}

// Whichever write of the acceptance fails, nothing of it stays.
func TestAttackRewriteAcceptFailsWhole(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, c := range [][2]string{
		{"UPDATE", "thread_plans"}, {"UPDATE", "changes"}, {"INSERT", "agent_messages"}, {"UPDATE", "threads"}, {"INSERT", "events"},
		{"INSERT", "proposal_versions"},
	} {
		t.Run(c[0]+" "+c[1], func(t *testing.T) {
			t.Parallel()
			f, id := rewriteFix(t)
			f.draftBody(t, id, "短くした", "一\n三")
			seen := f.seenRewrite(t, id)
			f.failOn(t, c[0], c[1])
			before := f.dumpDB(t)
			if c[1] != "proposal_versions" { // (only e keeps a version)
				if _, err := f.review.AcceptRewrite(ctx, pubUser, "", id, seen); err == nil {
					t.Error("accepted")
				}
			}
			if _, err := f.review.EditRewrite(ctx, pubUser, "", id, seen, "題", "本文"); err == nil {
				t.Error("edited")
			}
			if f.dumpDB(t) != before {
				t.Error("a part of it was written")
			}
		})
	}
}

// After the pull request the same: no proposal of rewriting is left of an acceptance that
// failed.
func TestAttackRewriteAcceptFailsWholeAfterPR(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, c := range [][2]string{{"INSERT", "pr_edits"}, {"INSERT", "agent_messages"}, {"INSERT", "events"}} {
		t.Run(c[0]+" "+c[1], func(t *testing.T) {
			t.Parallel()
			f := editable(t)
			id := f.aboutBody(t, 0, 1)
			f.draftBody(t, id, "説明", "新しい本文")
			seen := f.seenRewrite(t, id)
			f.failOn(t, c[0], c[1])
			before := f.dumpDB(t)
			if _, err := f.review.AcceptRewrite(ctx, pubUser, "", id, seen); err == nil {
				t.Error("accepted")
			}
			if f.dumpDB(t) != before {
				t.Error("a part of it was written")
			}
		})
	}
}

// The same rewrite accepted from many processes at once goes in once.
func TestAttackRewriteAcceptedOnceAtOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := rewriteFix(t)
	f.draftBody(t, id, "短くした", "一\n三")
	seen := f.seenRewrite(t, id)
	events := f.countRows(t, `SELECT count(*) FROM events WHERE kind = 'plan_accepted'`)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for range 4 {
		other := f.open(t)
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := other.review.AcceptRewrite(ctx, pubUser, "", id, seen)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				ok++
			}
		}()
	}
	wg.Wait()
	if n := f.countRows(t, `SELECT count(*) FROM events WHERE kind = 'plan_accepted'`); ok != 1 || n != events+1 {
		t.Errorf("%d accepted, %d events", ok, n-events)
	}
}

// The agent puts another while the user accepts: what goes in is what the user saw, or
// nothing does.
func TestAttackRewriteRedraftedWhileAccepted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for range 8 {
		f, id := rewriteFix(t)
		f.draftBody(t, id, "短くした", "一\n三")
		seen := f.seenRewrite(t, id)
		_, _, base := f.texts(t)
		agent, user := f.open(t), f.open(t)
		var wg sync.WaitGroup
		var draftErr, acceptErr error
		other := "見ていない本文"
		wg.Add(2)
		go func() {
			defer wg.Done()
			draftErr = agent.review.DraftRewrite(ctx, pubMCP, RewriteInput{Thread: id, Plan: "短くした", NewBody: &other, Base: base})
		}()
		go func() {
			defer wg.Done()
			_, acceptErr = user.review.AcceptRewrite(ctx, pubUser, "", id, seen)
		}()
		wg.Wait()
		_, body, _ := f.texts(t)
		switch {
		case acceptErr == nil && body == "一\n三" && draftErr != nil:
		case errors.Is(acceptErr, review.ErrProposalMoved) && body == "一\n二\n三" && draftErr == nil:
		default:
			t.Fatalf("body %q, accept %v, draft %v", body, acceptErr, draftErr)
		}
	}
}

// The limits: exactly the longest goes in, one over is refused and nothing is written.
func TestAttackRewriteLimits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := rewriteFix(t)
	_, _, base := f.texts(t)
	s := func(v string) *string { return &v }
	longTitle := strings.Repeat("題", review.MaxTitleRunes)
	longBody := strings.Repeat("a", review.MaxDescriptionBytes)
	before := f.dumpDB(t)
	for name, in := range map[string]RewriteInput{
		"title over":  {NewTitle: s(longTitle + "a"), Plan: "p"},
		"body over":   {NewBody: s(longBody + "a"), Plan: "p"},
		"note over":   {NewBody: s("x"), Plan: strings.Repeat("a", 16*1024+1)},
		"title empty": {NewTitle: s(""), Plan: "p"},
		"title lines": {NewTitle: s("a\nb"), Plan: "p"},
	} {
		in.Thread, in.Base = id, base
		if err := f.review.DraftRewrite(ctx, pubMCP, in); err == nil {
			t.Errorf("%s: put", name)
		}
	}
	if f.dumpDB(t) != before {
		t.Fatal("something was written")
	}
	in := RewriteInput{Thread: id, Plan: strings.Repeat("a", 16*1024), NewTitle: &longTitle, NewBody: &longBody, Base: base}
	if err := f.review.DraftRewrite(ctx, pubMCP, in); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.AcceptRewrite(ctx, pubUser, "", id, f.seenRewrite(t, id)); err != nil {
		t.Fatal(err)
	}
	if title, body, _ := f.texts(t); title != longTitle || body != longBody {
		t.Errorf("not whole: %d %d", len(title), len(body))
	}
}

// Controls, characters that turn the direction, tags and the marks of yugao are refused in
// either text, on put and on the user's e.
func TestAttackRewriteHostileText(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := rewriteFix(t)
	f.draftBody(t, id, "短くした", "一\n三")
	seen := f.seenRewrite(t, id)
	_, _, base := f.texts(t)
	before := f.dumpDB(t)
	for _, bad := range []string{"\x00", "\x07", "\x1b]0;t\x07", "\x7f", "\u009b2J", "\u202a", "\u202e", "\u2066", "\U000e0041"} {
		title, body := "t"+bad, "b"+bad
		for name, in := range map[string]RewriteInput{"title": {NewTitle: &title}, "body": {NewBody: &body}} {
			in.Thread, in.Base, in.Plan = id, base, "p"
			if err := f.review.DraftRewrite(ctx, pubMCP, in); err == nil {
				t.Errorf("%q in the %s: put", bad, name)
			}
		}
		if _, err := f.review.EditRewrite(ctx, pubUser, "", id, seen, title, "本文"); err == nil {
			t.Errorf("%q: e took the title", bad)
		}
		if _, err := f.review.EditRewrite(ctx, pubUser, "", id, seen, "題", body); err == nil {
			t.Errorf("%q: e took the body", bad)
		}
	}
	if f.dumpDB(t) != before {
		t.Error("something was written")
	}
}

// A text that differs only by its line ends is the same; CRLF goes in as LF.
func TestAttackRewriteCRLF(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := rewriteFix(t)
	_, _, base := f.texts(t)
	same, other := "一\r\n二\r\n三", "一\r\n四\r\n"
	err := f.review.DraftRewrite(ctx, pubMCP, RewriteInput{Thread: id, Plan: "p", NewBody: &same, Base: base})
	if !errors.Is(err, review.ErrRewriteSame) {
		t.Errorf("only the line ends: %v", err)
	}
	// The size is of what is written: past the limit only by its CRs, it goes in.
	f.draftBody(t, id, "p", strings.Repeat("a\r\n", review.MaxDescriptionBytes/2-1))
	f.draftBody(t, id, "p", other)
	if _, err := f.review.AcceptRewrite(ctx, pubUser, "", id, f.seenRewrite(t, id)); err != nil {
		t.Fatal(err)
	}
	if _, body, _ := f.texts(t); strings.Contains(body, "\r") || !strings.HasPrefix(body, "一\n四") {
		t.Errorf("%q", body)
	}
}

// Emptying the body: it is what was shown, and the threads go to the title.
func TestAttackRewriteEmptiesBody(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := rewriteFix(t)
	f.draftBody(t, id, "消した", "")
	seen := f.seenRewrite(t, id)
	if seen.Rewrite.Body == nil || *seen.Rewrite.Body != "" {
		t.Fatalf("seen %+v", seen.Rewrite)
	}
	if _, err := f.review.AcceptRewrite(ctx, pubUser, "", id, seen); err != nil {
		t.Fatal(err)
	}
	if title, body, _ := f.texts(t); title == "" || body != "" {
		t.Errorf("%q %q", title, body)
	}
}

// An agent writing on a thread the user resolved does not open it, so that no rewrite can
// be put after it.
func TestAttackRewriteAgentCannotReopen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := rewriteFix(t)
	if _, err := f.review.Resolve(ctx, pubUser, id); err != nil {
		t.Fatal(err)
	}
	f.review.Reply(ctx, pubMCP, id, "続けます")
	if _, err := f.review.Resolve(ctx, pubMCP, id); err == nil {
		t.Error("an agent resolved it")
	}
	if _, err := f.review.Reopen(ctx, pubMCP, id); err == nil {
		t.Error("an agent reopened it")
	}
	_, _, base := f.texts(t)
	body := "x"
	err := f.review.DraftRewrite(ctx, pubMCP, RewriteInput{Thread: id, Plan: "p", NewBody: &body, Base: base})
	if !errors.Is(err, review.ErrRewriteResolved) {
		t.Errorf("put: %v", err)
	}
}

// On a closed change nothing is put, accepted or edited.
func TestAttackRewriteClosed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := rewriteFix(t)
	_, _, base := f.texts(t)
	f.exec(t, `UPDATE changes SET state = 'closed'`)
	before := f.dumpDB(t)
	body := "x"
	if err := f.review.DraftRewrite(ctx, pubMCP, RewriteInput{Thread: id, Plan: "p", NewBody: &body, Base: base}); err == nil {
		t.Error("put on a closed change")
	}
	if f.dumpDB(t) != before {
		t.Error("something was written")
	}
}

// A thread not handed to the agent is not found by it, and on another person's pull
// request nothing is put or taken.
func TestAttackRewriteNotTheAgents(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := rewriteFix(t)
	cm, err := f.review.AddComment(ctx, pubUser, CommentInput{Change: f.change, Body: "下書き", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	_, _, base := f.texts(t)
	body := "x"
	before := f.dumpDB(t)
	err = f.review.DraftRewrite(ctx, pubMCP, RewriteInput{Thread: string(cm.ID), Plan: "p", NewBody: &body, Base: base})
	if !errors.Is(err, ErrThreadNotFound) {
		t.Errorf("on a thread not handed over: %v", err)
	}
	if f.dumpDB(t) != before {
		t.Error("something was written")
	}

	f.draftBody(t, id, "短くした", "一\n三")
	seen := f.seenRewrite(t, id)
	f.exec(t, `UPDATE changes SET role = 'theirs'`)
	before = f.dumpDB(t)
	if err := f.review.DraftRewrite(ctx, pubMCP, RewriteInput{Thread: id, Plan: "p", NewBody: &body, Base: base}); err == nil {
		t.Error("put on another's pull request")
	}
	if _, err := f.review.AcceptRewrite(ctx, pubUser, "", id, seen); err == nil {
		t.Error("accepted on another's pull request")
	}
	if _, err := f.review.EditRewrite(ctx, pubUser, "", id, seen, "題", "本文"); err == nil {
		t.Error("edited on another's pull request")
	}
	if f.dumpDB(t) != before {
		t.Error("something was written")
	}
}

// Many versions: only the last are kept and the numbers never repeat.
func TestAttackRewriteManyVersions(t *testing.T) {
	t.Parallel()
	f, id := rewriteFix(t)
	for i := range review.MaxProposalVersions + 5 {
		f.draftBody(t, id, "p", strings.Repeat("a", i+1))
	}
	if n := f.countRows(t, `SELECT count(*) FROM proposal_versions`); n != review.MaxProposalVersions {
		t.Errorf("%d kept", n)
	}
	if p := f.plan(t, id); p.Version != review.MaxProposalVersions+5 {
		t.Errorf("v%d", p.Version)
	}
}

// After the pull request a rewrite that gives back GitHub's own body takes the proposal of
// rewriting it away, and leaves the user's other text of the proposal alone.
func TestAttackRewriteBackToGitHubs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, withTitle := range []bool{false, true} {
		f := editable(t)
		was := review.CanonBody(f.ghBody())
		changed := "人の案の本文"
		var title *string
		if withTitle {
			s := "人の案の題"
			title = &s
		}
		f.propose(t, pubUser, title, &changed)
		id := f.aboutBody(t, 0, 1)
		f.draftBody(t, id, "戻した", was)
		if _, err := f.review.AcceptRewrite(ctx, pubUser, "", id, f.seenRewrite(t, id)); err != nil {
			t.Fatal(err)
		}
		gotTitle, body, _ := f.texts(t)
		if review.CanonBody(body) != was {
			t.Errorf("title %v: body %q", withTitle, body)
		}
		n := f.countRows(t, `SELECT count(*) FROM pr_edits`)
		if withTitle && (n != 1 || gotTitle != "人の案の題") || !withTitle && n != 0 {
			t.Errorf("title %v: %d proposals, %q", withTitle, n, gotTitle)
		}
	}
}

// The publish was approved, not sent, when a rewrite is accepted: nothing unapproved is
// sent to GitHub.
func TestAttackRewriteWhilePublishWaits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := rewriteFix(t)
	f.approve(t)
	f.draftBody(t, id, "p", "承認していない本文")
	if _, err := f.review.AcceptRewrite(ctx, pubUser, "", id, f.seenRewrite(t, id)); err != nil {
		t.Logf("refused: %v", err)
		return
	}
	r, err := f.publish.Send(ctx)
	t.Logf("send: %+v, %v", r, err)
	if f.creates() != 0 {
		t.Errorf("a pull request was made after the text changed: %+v", f.remote.createOps())
	}
}
