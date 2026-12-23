package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// The rewrites proposed on the threads about the title and body (#253,
// openspec/changes/archive/2026-12-23-body-threads design.md 4・5・7 章) on the real store and the hub's fake
// GitHub.

// rewriteFix is an open change with the body 一・二・三 and a thread on its second line.
func rewriteFix(t *testing.T) (*sendFix, string) {
	t.Helper()
	f := newSendFix(t)
	f.setBody(t, pubUser, "一\n二\n三")
	return f, f.aboutBody(t, 0, 2)
}

// draftBody puts a rewrite of the body on thread id as read now.
func (f *sendFix) draftBody(t *testing.T, id, note, body string) {
	t.Helper()
	_, _, base := f.texts(t)
	if err := f.review.DraftRewrite(context.Background(), pubMCP, RewriteInput{Thread: id, Plan: note, NewBody: &body, Base: base}); err != nil {
		t.Fatalf("draft the rewrite: %v", err)
	}
}

// seenRewrite is the rewrite of thread id as the screens show it.
func (f *sendFix) seenRewrite(t *testing.T, id string) review.RewriteSeen {
	t.Helper()
	p := f.plan(t, id)
	if p == nil || p.Rewrite == nil {
		t.Fatalf("no rewrite on %s: %+v", id, p)
	}
	return p.Rewrite.Seen(p.Body, p.Version)
}

// Accepting writes the body, the record, the event and the resolution together; the agent's
// next one after the thread is opened again is the next version.
func TestRewriteAccepted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := rewriteFix(t)
	f.draftBody(t, id, "短くした", "一\n三")
	if _, body, _ := f.texts(t); body != "一\n二\n三" {
		t.Fatalf("putting a rewrite wrote the body: %q", body)
	}
	events := f.countRows(t, `SELECT count(*) FROM events WHERE kind = 'plan_accepted'`)
	p, err := f.review.AcceptRewrite(ctx, pubUser, "", id, f.seenRewrite(t, id))
	if err != nil || p.State != review.PlanAccepted || p.WrittenBy != pubMCP {
		t.Fatalf("accept: %+v, %v", p, err)
	}
	if title, body, _ := f.texts(t); title != "二を英語に" || body != "一\n三" {
		t.Errorf("the texts: %q %q", title, body)
	}
	if got := f.query1(t, `SELECT state FROM threads`); got != "resolved" {
		t.Errorf("the thread is %s", got)
	}
	if got := f.query1(t, `SELECT kind || author || body || proposal_version FROM agent_messages ORDER BY rowid DESC LIMIT 1`); got != "accepted"+string(pubMCP)+"短くした1" {
		t.Errorf("the record: %s", got)
	}
	if n := f.countRows(t, `SELECT count(*) FROM events WHERE kind = 'plan_accepted'`); n != events+1 {
		t.Errorf("%d events", n-events)
	}
	if pl := f.plan(t, id); pl.Rewrite.Stale || pl.State != "accepted" {
		t.Errorf("the plan is shown as %+v", pl)
	}
	for _, discard := range []func(context.Context, actor.Actor, string, int) error{f.review.DiscardPlan, f.review.DiscardAcceptedPlan} {
		if err := discard(ctx, pubUser, id, 1); !errors.Is(err, review.ErrRewriteIn) {
			t.Errorf("thrown away after it was accepted: %v", err)
		}
	}

	_, _, base := f.texts(t)
	next := "一"
	in := RewriteInput{Thread: id, Plan: "もっと短く", NewBody: &next, Base: base}
	if err := f.review.DraftRewrite(ctx, pubMCP, in); !errors.Is(err, review.ErrRewriteResolved) {
		t.Errorf("on the resolved thread: %v", err)
	}
	if _, err := f.review.Reopen(ctx, pubUser, id); err != nil {
		t.Fatal(err)
	}
	if err := f.review.DraftRewrite(ctx, pubMCP, in); err != nil {
		t.Fatal(err)
	}
	if pl := f.plan(t, id); pl.Version != 2 || pl.State != "waiting" || pl.AcceptedAt != nil {
		t.Errorf("the next: %+v", pl)
	}
	vs, err := f.query.ProposalVersions(ctx, pubUser, id)
	if err != nil || len(vs) != 1 || vs[0].Version != 1 || vs[0].Rewrite == nil || vs[0].Rewrite.ToBody.String() != "一\n三" {
		t.Errorf("the versions kept: %+v, %v", vs, err)
	}
}

// The user's e: the user's text goes in as the next version, and the agent's stays kept.
func TestRewriteEdited(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := rewriteFix(t)
	f.draftBody(t, id, "短くした", "一\n三")
	seen := f.seenRewrite(t, id)
	if _, err := f.review.EditRewrite(ctx, pubUser, "", id, seen, "二を英語に", "一\n二\n三"); !errors.Is(err, review.ErrRewriteSame) {
		t.Errorf("edited back: %v", err)
	}
	var in *InputError
	if _, err := f.review.EditRewrite(ctx, pubUser, "", id, seen, "二を英語に", strings.Repeat("a", 65001)); !errors.As(err, &in) || in.Field != "new_body" {
		t.Errorf("a body too long: %v", err)
	}
	if _, err := f.review.EditRewrite(ctx, pubUser, "", id, seen, "人の題", "人の本文\n"); err != nil {
		t.Fatal(err)
	}
	if title, body, _ := f.texts(t); title != "人の題" || body != "人の本文" {
		t.Errorf("the texts: %q %q", title, body)
	}
	if p := f.plan(t, id); p.Version != 2 || p.WrittenBy.String() != string(pubUser) || p.State != "accepted" {
		t.Errorf("the plan: %+v", p)
	}
	if got := f.query1(t, `SELECT kind || author || body || proposal_version FROM agent_messages ORDER BY rowid DESC LIMIT 1`); got != "edited"+string(pubMCP)+"短くした1" {
		t.Errorf("the record: %s", got)
	}
	if got := f.query1(t, `SELECT version || new_body || written_by FROM proposal_versions`); got != "1一\n三"+string(pubMCP) {
		t.Errorf("kept: %s", got)
	}
	d, err := f.query.VersionDiff(ctx, pubUser, id, review.ProposalPlan, 2)
	if err != nil || d.Changed == 0 {
		t.Errorf("the versions' diff leaves the texts out: %+v, %v", d, err)
	}
}

// What was shown is no longer what there is: nothing at all is written.
func TestRewriteNotAsSeen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, c := range map[string]struct {
		do   func(t *testing.T, f *sendFix, id string)
		by   actor.Actor
		want error
	}{
		"rewritten since":  {func(t *testing.T, f *sendFix, id string) { f.draftBody(t, id, "書き直し", "三") }, pubUser, review.ErrProposalMoved},
		"the body changed": {func(t *testing.T, f *sendFix, _ string) { f.setBody(t, pubUser, "一\n二\n三\n四") }, pubUser, review.ErrBodyMoved},
		"the title changed": {func(t *testing.T, f *sendFix, _ string) {
			s := "別の題"
			f.propose(t, pubUser, &s, nil)
		}, pubUser, review.ErrBodyMoved},
		"other text, the same version": {func(t *testing.T, f *sendFix, _ string) {
			f.exec(t, `UPDATE thread_plans SET new_body = '悪い本文'`)
		}, pubUser, review.ErrProposalChanged},
		"another base in the row": {func(t *testing.T, f *sendFix, _ string) {
			f.exec(t, `UPDATE thread_plans SET base_digest = '`+strings.Repeat("0", 64)+`'`)
		}, pubUser, review.ErrProposalChanged},
		"thrown away": {func(t *testing.T, f *sendFix, id string) {
			if err := f.review.DiscardPlan(ctx, pubUser, id, 1); err != nil {
				t.Fatal(err)
			}
		}, pubUser, review.ErrNoPlan},
		"the change closed": {func(t *testing.T, f *sendFix, _ string) { f.exec(t, `UPDATE changes SET state = 'closed'`) }, pubUser, review.ErrChangeClosed},
		"by an agent":       {nil, pubMCP, actor.ErrUserOnly},
		"by the web":        {nil, actor.UserWeb, actor.ErrTUIOnly},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, id := rewriteFix(t)
			f.draftBody(t, id, "短くした", "一\n三")
			seen := f.seenRewrite(t, id)
			if c.do != nil {
				c.do(t, f, id)
			}
			before := f.dumpDB(t)
			if _, err := f.review.AcceptRewrite(ctx, c.by, "prj-a", id, seen); !errors.Is(err, c.want) {
				t.Errorf("accept: %v, want %v", err, c.want)
			}
			if _, err := f.review.EditRewrite(ctx, c.by, "prj-a", id, seen, "題", "本文"); !errors.Is(err, c.want) {
				t.Errorf("edit: %v, want %v", err, c.want)
			}
			if f.dumpDB(t) != before {
				t.Error("something was written")
			}
		})
	}
}

// Of rewrites side by side, one accepted makes the others stale: they are only thrown away.
func TestRewriteSideBySide(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, one := rewriteFix(t)
	two := f.aboutBody(t, 0, 3)
	f.draftBody(t, one, "案一", "一\n三")
	f.draftBody(t, two, "案二", "一\n二")
	seen := map[string]review.RewriteSeen{one: f.seenRewrite(t, one), two: f.seenRewrite(t, two)}
	errs := map[string]error{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for id := range seen {
		other := f.open(t)
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := other.review.AcceptRewrite(ctx, pubUser, "", id, seen[id])
			mu.Lock()
			defer mu.Unlock()
			errs[id] = err
		}()
	}
	wg.Wait()
	lost := one
	if errs[one] == nil {
		lost = two
	}
	if (errs[one] == nil) == (errs[two] == nil) || !errors.Is(errs[lost], review.ErrBodyMoved) {
		t.Fatalf("accepted at once: %v", errs)
	}
	if p := f.plan(t, lost); !p.Rewrite.Stale || p.State != "waiting" {
		t.Errorf("the other: %+v", p)
	}
	ds, err := f.query.Drafts(ctx, pubMCP, f.change)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range ds.Drafts {
		if d.Rewrite == nil || d.Rewrite.Stale != (d.Thread == lost) || !d.Rewrite.Body || d.Rewrite.Title {
			t.Errorf("listed: %+v", d)
		}
	}
	if err := f.review.DiscardPlan(ctx, pubUser, lost, 1); err != nil {
		t.Errorf("throwing the stale one away: %v", err)
	}
}

// The user resolved the thread while the rewrite waited: it is accepted all the same.
func TestRewriteOnResolvedThread(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := rewriteFix(t)
	f.draftBody(t, id, "短くした", "一\n三")
	if _, err := f.review.Resolve(ctx, pubUser, id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.AcceptRewrite(ctx, pubUser, "", id, f.seenRewrite(t, id)); err != nil {
		t.Fatal(err)
	}
	if got := f.query1(t, `SELECT t.state || c.body FROM threads t JOIN changes c`); got != "resolved一\n三" {
		t.Errorf("%s", got)
	}
}

// What an agent may not put, told by the input's field, and nothing written.
func TestRewriteRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := rewriteFix(t)
	line, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "ここは?", Path: "a.go", Line: 2})
	if err != nil {
		t.Fatal(err)
	}
	_, _, base := f.texts(t)
	s := func(v string) *string { return &v }
	before := f.dumpDB(t)
	for name, c := range map[string]struct {
		in    RewriteInput
		field string
		want  error
	}{
		"no note":            {RewriteInput{Thread: id, NewBody: s("x"), Base: base}, "plan", nil},
		"a blank note":       {RewriteInput{Thread: id, Plan: " ", NewBody: s("x"), Base: base}, "plan", review.ErrBodyEmpty},
		"no text":            {RewriteInput{Thread: id, Plan: "p", Base: base}, "new_body", review.ErrNoRewriteText},
		"no base":            {RewriteInput{Thread: id, Plan: "p", NewBody: s("x")}, "base", nil},
		"an older base":      {RewriteInput{Thread: id, Plan: "p", NewBody: s("x"), Base: strings.Repeat("0", 64)}, "", review.ErrBodyMoved},
		"a control":          {RewriteInput{Thread: id, Plan: "p", NewBody: s("x\x1b[2J"), Base: base}, "new_body", review.ErrEditUnsafe},
		"a direction":        {RewriteInput{Thread: id, Plan: "p", NewTitle: s("x\u202e"), Base: base}, "new_title", nil},
		"too long":           {RewriteInput{Thread: id, Plan: "p", NewBody: s(strings.Repeat("a", 65001)), Base: base}, "new_body", review.ErrDescription},
		"the same":           {RewriteInput{Thread: id, Plan: "p", NewBody: s("一\n二\n三"), Base: base}, "", review.ErrRewriteSame},
		"on a line's thread": {RewriteInput{Thread: string(line.ID), Plan: "p", NewBody: s("x"), Base: base}, "new_body", review.ErrRewriteElsewhere},
		"a request not ours": {RewriteInput{Thread: id, Plan: "p", NewBody: s("x"), Base: base, Request: "req_x"}, "request", nil},
	} {
		err := f.review.DraftRewrite(ctx, pubMCP, c.in)
		var in *InputError
		if err == nil || c.want != nil && !errors.Is(err, c.want) || (c.field != "") != errors.As(err, &in) || c.field != "" && in.Field != c.field {
			t.Errorf("%s: %v (field %q)", name, err, c.field)
		}
	}
	if err := f.review.DraftRewrite(ctx, pubUser, RewriteInput{Thread: id, Plan: "p", NewBody: s("x"), Base: base}); !errors.Is(err, actor.ErrAgentOnly) {
		t.Errorf("by the user: %v", err)
	}
	if _, err := f.review.DraftReplyFor(ctx, pubMCP, id, "", "説明だけ", ""); !errors.Is(err, review.ErrRewriteOnly) {
		t.Errorf("a plan of a note alone: %v", err)
	}
	if f.dumpDB(t) != before {
		t.Error("something was written")
	}
}

// An agent does not rewrite the title and body around the talk about them, addressed or
// not; the user does, and the agent does once it is resolved.
func TestDescribeWhileTalked(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	f.proposeAdding(t, pubAgent, "案")
	id := f.aboutBody(t, 0, 1)
	body := "エージェントの本文"
	refused := func(step string) {
		t.Helper()
		if _, err := f.review.UpdateDescription(ctx, pubAgent, "", f.change, nil, &body); !errors.Is(err, ErrDescribeTalked) {
			t.Errorf("%s, update: %v", step, err)
		}
		if err := f.review.DiscardEdit(ctx, pubAgent, f.change); !errors.Is(err, ErrDescribeTalked) {
			t.Errorf("%s, discard: %v", step, err)
		}
	}
	refused("open")
	f.exec(t, `UPDATE threads SET state = 'addressed' WHERE id = '`+id+`'`)
	refused("addressed")
	if _, err := f.review.Resolve(ctx, pubUser, id); err != nil {
		t.Fatal(err)
	}
	f.propose(t, pubAgent, nil, &body)
	if err := f.review.DiscardEdit(ctx, pubAgent, f.change); err != nil {
		t.Errorf("discard once resolved: %v", err)
	}
	f.aboutBody(t, 0, 1)
	f.propose(t, pubUser, nil, &body)
}

// After the pull request, accepting only makes the user's proposal of rewriting it: GitHub
// is written by the approval alone.
func TestRewriteAfterPR(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	id := f.aboutBody(t, 0, 1)
	was := f.ghBody()
	f.draftBody(t, id, "全部書き直した", "新しい本文")
	if _, err := f.review.AcceptRewrite(ctx, pubUser, "prj-a", id, f.seenRewrite(t, id)); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if f.ghBody() != was || f.updates() != 0 {
		t.Fatalf("GitHub was written: %q", f.ghBody())
	}
	if got := f.query1(t, `SELECT body || created_by FROM pr_edits`); got != "新しい本文"+string(pubUser) {
		t.Errorf("the proposal: %s", got)
	}
	f.approveEdit(t)
	f.send(t)
	if got := review.CanonBody(f.ghBody()); got != "新しい本文" {
		t.Errorf("GitHub's body after the approval: %q", got)
	}
}

// After the pull request a rewrite is neither put nor accepted while the texts are not
// GitHub's to rewrite now.
func TestRewriteAfterPRRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, c := range map[string]struct {
		do   func(t *testing.T, f *sendFix)
		want error
	}{
		"the proposal on an older copy": {func(t *testing.T, f *sendFix) {
			f.proposeAdding(t, pubUser, "案")
			f.setGH(f.ghTitle(), f.ghBody()+"\nGitHub の直し")
			f.syncPR(t)
		}, ErrRewriteStalePR},
		"a rewriting being sent": {func(t *testing.T, f *sendFix) {
			f.proposeAdding(t, pubUser, "案")
			f.approveEdit(t)
		}, review.ErrEditSending},
		"the body cut":   {func(t *testing.T, f *sendFix) { f.exec(t, `UPDATE pr_snapshots SET body_cut = 1`) }, review.ErrEditTooLong},
		"no text copied": {func(t *testing.T, f *sendFix) { f.exec(t, `UPDATE pr_snapshots SET text_read = 0`) }, review.ErrEditNotRead},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := editable(t)
			id := f.aboutBody(t, 0, 1)
			f.draftBody(t, id, "説明", "新しい本文")
			seen := f.seenRewrite(t, id)
			c.do(t, f)
			before := f.dumpDB(t)
			_, _, base := f.texts(t)
			body := "別の本文"
			if err := f.review.DraftRewrite(ctx, pubMCP, RewriteInput{Thread: id, Plan: "p", NewBody: &body, Base: base}); !errors.Is(err, c.want) {
				t.Errorf("put: %v, want %v", err, c.want)
			}
			if _, err := f.review.AcceptRewrite(ctx, pubUser, "", id, seen); !errors.Is(err, c.want) {
				t.Errorf("accept: %v, want %v", err, c.want)
			}
			if f.dumpDB(t) != before {
				t.Error("something was written")
			}
		})
	}
}

// The texts proposed are in the JSON of a thread read alone, and in no list.
func TestRewriteTextsOnlyAlone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := rewriteFix(t)
	f.draftBody(t, id, "短くした", "ひみつの本文")
	js := func(v any, err error) string {
		t.Helper()
		b, merr := json.Marshal(v)
		if err != nil || merr != nil {
			t.Fatal(err, merr)
		}
		return string(b)
	}
	alone, err := f.query.Threads(ctx, pubMCP, "", ThreadFilter{Thread: id})
	if err != nil || len(alone) != 1 {
		t.Fatal(alone, err)
	}
	rw := alone[0].Plan.Rewrite
	if rw == nil || rw.Title || !rw.Body || rw.Stale || rw.NewTitle != "" || rw.NewBody != "ひみつの本文" {
		t.Errorf("read alone: %+v", rw)
	}
	one, err := f.query.Thread(ctx, pubMCP, id)
	for name, s := range map[string]string{
		"the threads": js(f.query.Threads(ctx, pubMCP, f.change, ThreadFilter{State: "all"})),
		"the drafts":  js(f.query.Drafts(ctx, pubMCP, f.change)),
		"a write's":   js(one, err),
	} {
		if strings.Contains(s, "ひみつ") || !strings.Contains(s, `"rewrite":{"title":false,"body":true,"stale":false}`) {
			t.Errorf("%s: %s", name, s)
		}
	}
}
