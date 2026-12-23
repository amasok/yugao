package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The threads about a pull request's title and body (#253, openspec/changes/archive/2026-12-23-body-threads
// design.md 3・5・7 章) on the real store and the hub's fake GitHub.

const bodyTalk = "この言い方で伝わりますか"

// texts are the title, body and digest the user reads (the overview's).
func (f *sendFix) texts(t *testing.T) (title, body, base string) {
	t.Helper()
	ov, err := f.query.Overview(context.Background(), pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	return ov.TextTitle.String(), ov.TextBody.String(), ov.TextBase
}

// aboutBody starts a thread on the body's lines start..line, as they are read now.
func (f *sendFix) aboutBody(t *testing.T, start, line int) string {
	t.Helper()
	return f.about(t, review.PartBody, start, line)
}

func (f *sendFix) about(t *testing.T, part review.BodyPart, start, line int) string {
	t.Helper()
	_, _, base := f.texts(t)
	th, _, err := f.review.StartThread(context.Background(), pubUser,
		CommentInput{Change: f.change, Body: bodyTalk, About: part, StartLine: start, Line: line, Base: base})
	if err != nil {
		t.Fatalf("start on %s %d-%d: %v", part, start, line, err)
	}
	return string(th.ID)
}

func (f *sendFix) setBody(t *testing.T, by actor.Actor, body string) {
	t.Helper()
	f.propose(t, by, nil, &body)
}

// place is where thread id is, read alone; the text its lines show must be the one of the
// body given with it.
func (f *sendFix) place(t *testing.T, id string) *readmodel.ThreadAbout {
	t.Helper()
	ths, err := f.query.Threads(context.Background(), pubUser, "", ThreadFilter{Thread: id})
	if err != nil || len(ths) != 1 || ths[0].About == nil {
		t.Fatalf("thread %s = %+v, %v", id, ths, err)
	}
	return ths[0].About
}

// at checks that thread id is on the line of the body now that reads want.
func (f *sendFix) at(t *testing.T, step, id, want string, changed bool) {
	t.Helper()
	a := f.place(t, id)
	_, body, base := f.texts(t)
	if a.Body.String() != body || a.Base != base {
		t.Fatalf("%s: read alone, the texts are %+v; the overview's %q", step, a, body)
	}
	ls := strings.Split(body, "\n")
	if a.Line < 1 || a.Line > len(ls) {
		t.Fatalf("%s: line %d of %d", step, a.Line, len(ls))
	}
	if got := ls[a.Line-1]; got != want || a.Changed != changed {
		t.Errorf("%s: on %q (changed %v), want %q (%v)", step, got, a.Changed, want, changed)
	}
}

// A thread is made without the turn or the round moving, the agent's word is awaited as on
// any talk, and the list leaves the texts out while the thread read alone has them.
func TestBodyThreadStart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.setBody(t, pubUser, "一\n二\n三")
	turn := f.query1(t, `SELECT turn || state || (SELECT count(*) FROM rounds) FROM changes`)
	id, title := f.aboutBody(t, 2, 3), f.about(t, review.PartTitle, 0, 0)
	if got := f.query1(t, `SELECT turn || state || (SELECT count(*) FROM rounds) FROM changes`); got != turn {
		t.Errorf("the turn or the round moved: %s, was %s", got, turn)
	}
	a := f.place(t, id)
	if a.Part != "body" || a.StartLine != 2 || a.Line != 3 || a.Quote != "二\n三" || a.Changed || a.Title.String() != "二を英語に" {
		t.Errorf("read alone: %+v", a)
	}
	if a := f.place(t, title); a.Part != "title" || a.Line != 0 || a.Quote != "二を英語に" {
		t.Errorf("the title's: %+v", a)
	}
	for _, by := range []actor.Actor{pubUser, pubMCP} {
		ths, err := f.query.Threads(ctx, by, f.change, ThreadFilter{State: "all"})
		if err != nil || len(ths) != 2 {
			t.Fatalf("%s lists %d threads, %v", by, len(ths), err)
		}
		for _, th := range ths {
			if th.About == nil || th.Anchor != nil || th.About.Title != "" || th.About.Body != "" || th.About.Base != "" || th.Messages != 1 {
				t.Errorf("%s's list has %+v (about %+v)", by, th, th.About)
			}
		}
	}
	if _, err := f.review.Say(ctx, pubMCP, SayInput{Thread: id, Body: "伝わります"}); err != nil {
		t.Errorf("the agent's answer: %v", err)
	}
	th, err := f.query.Thread(ctx, pubMCP, id)
	if err != nil || th.About == nil || th.About.Line != 3 || th.About.Base != "" {
		t.Errorf("after a write: %+v, %v", th.About, err)
	}
	b, err := json.Marshal(th)
	if err != nil || !strings.Contains(string(b), `"about":{"part":"body","start_line":2,"line":3,"changed":false,"quote":"二\n三"}`) {
		t.Errorf("JSON = %s, %v", b, err)
	}
}

// What is refused leaves nothing written.
func TestBodyThreadStartRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.setBody(t, pubUser, "一\n二")
	_, _, old := f.texts(t)
	f.setBody(t, pubAgent, "一\n二\n三")
	_, _, base := f.texts(t)
	before := f.dumpDB(t)
	in := func(fn func(*CommentInput)) CommentInput {
		c := CommentInput{Change: f.change, Body: "x", About: review.PartBody, Line: 1, Base: base}
		fn(&c)
		return c
	}
	for _, c := range []struct {
		name string
		by   actor.Actor
		in   CommentInput
		want error
	}{
		{"an older text", pubUser, in(func(c *CommentInput) { c.Base = old }), review.ErrBodyMoved},
		{"no text", pubUser, in(func(c *CommentInput) { c.Base = "" }), review.ErrBodyMoved},
		{"past the end", pubUser, in(func(c *CommentInput) { c.Line = 4 }), review.ErrBodyRange},
		{"no line", pubUser, in(func(c *CommentInput) { c.Line = 0 }), review.ErrBodyRange},
		{"backwards", pubUser, in(func(c *CommentInput) { c.StartLine, c.Line = 3, 2 }), review.ErrBodyRange},
		{"a line of the title", pubUser, in(func(c *CommentInput) { c.About = review.PartTitle }), review.ErrBodyRange},
		{"another part", pubUser, in(func(c *CommentInput) { c.About = "x" }), errAboutPart},
		{"with a path", pubUser, in(func(c *CommentInput) { c.Path = "a.go" }), errAboutPlace},
		{"an agent", pubMCP, in(func(*CommentInput) {}), actor.ErrUserOnly},
		{"an empty word", pubUser, in(func(c *CommentInput) { c.Body = " " }), review.ErrBodyEmpty},
	} {
		if _, _, err := f.review.StartThread(ctx, c.by, c.in); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
	for _, by := range []actor.Actor{pubUser, pubMCP} {
		if _, err := f.review.AddComment(ctx, by, in(func(*CommentInput) {})); !errors.Is(err, errAboutComment) {
			t.Errorf("a comment by %s: %v", by, err)
		}
	}
	if f.dumpDB(t) != before {
		t.Error("a refusal wrote something")
	}
	if err := f.review.Close(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.review.StartThread(ctx, pubUser, in(func(*CommentInput) {})); !errors.Is(err, review.ErrChangeClosed) {
		t.Errorf("on a closed change: %v", err)
	}
	if n := f.countRows(t, `SELECT count(*) FROM threads`); n != 0 {
		t.Errorf("%d threads", n)
	}
}

// On another person's pull request, and on a body not copied whole, none is made.
func TestBodyThreadStartRefusedOnPR(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := editable(t)
	_, _, base := f.texts(t)
	in := CommentInput{Change: f.change, Body: "x", About: review.PartBody, Line: 1, Base: base}
	f.exec(t, `UPDATE pr_snapshots SET body_cut = 1`)
	if _, _, err := f.review.StartThread(ctx, pubUser, in); !errors.Is(err, errAboutCut) {
		t.Errorf("on a body cut: %v", err)
	}
	f.exec(t, `UPDATE pr_snapshots SET body_cut = 0`)
	f.exec(t, `UPDATE changes SET role = 'theirs'`)
	if _, _, err := f.review.StartThread(ctx, pubUser, in); !errors.Is(err, errStartThreadTheirs) {
		t.Errorf("on another's pull request: %v", err)
	}
	if n := f.countRows(t, `SELECT (SELECT count(*) FROM threads WHERE origin = 'local') + (SELECT count(*) FROM body_texts)`); n != 0 {
		t.Errorf("%d rows", n)
	}
}

// Each way the title and body are rewritten leaves the threads on their lines, though none
// of them writes the threads, and a second thread writes the first's place with the texts.
func TestBodyThreadFollowsEachRewriting(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.setBody(t, pubUser, "一\n二\n三")
	id := f.aboutBody(t, 0, 2)
	f.at(t, "made", id, "二", false)
	f.setBody(t, pubUser, "零\n一\n二\n三")
	f.at(t, "the user's e", id, "二", false)
	// (the agent's update_description is refused while the thread is open: resolved)
	if _, err := f.review.Resolve(ctx, pubUser, id); err != nil {
		t.Fatal(err)
	}
	f.setBody(t, pubMCP, "零\n一\n一と半\n二\n三")
	f.at(t, "update_description", id, "二", false)
	if got := f.query1(t, `SELECT line FROM threads`); got != "2" {
		t.Errorf("a rewriting wrote the thread: line %s", got)
	}
	second := f.aboutBody(t, 0, 5)
	if got := f.query1(t, `SELECT group_concat(line, ',') FROM (SELECT line FROM threads ORDER BY line)`); got != "4,5" {
		t.Errorf("stored lines after the second thread: %s", got)
	}
	f.at(t, "a second thread", id, "二", false)
	f.at(t, "a second thread", second, "三", false)

	f.published(t)
	f.at(t, "the pull request just made", id, "二", false)
	f.syncPR(t)
	f.at(t, "the first copy", id, "二", false)
	marker := review.OwnMarkers(f.ghBody())[0]
	f.setGH("二を英語に", "GitHub で足した行\n零\n一\n一と半\n二\n三\n\n"+marker)
	f.syncPR(t)
	f.at(t, "rewritten on GitHub", id, "二", false)
	f.proposeAdding(t, pubUser, "末尾")
	b := "案の行\n" + review.CanonBody(f.ghBody())
	f.setBody(t, pubUser, b)
	f.at(t, "a proposal", id, "二", false)
	third := f.aboutBody(t, 0, 1)
	f.at(t, "a thread on a proposal", third, "案の行", false)
	if err := f.review.DiscardEdit(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	f.at(t, "the proposal thrown away", id, "二", false)
	f.at(t, "the proposal thrown away", third, "GitHub で足した行", true)
	f.setBody(t, pubUser, strings.Replace(review.CanonBody(f.ghBody()), "二", "弐", 1))
	f.at(t, "its line proposed anew", id, "弐", true)
	f.approveEdit(t)
	f.at(t, "the rewriting approved", id, "弐", true)
	f.send(t)
	f.at(t, "the rewriting sent", id, "弐", true)
	f.syncPR(t)
	f.at(t, "copied again", id, "弐", true)
	f.at(t, "copied again", second, "三", false)
	if n := f.countRows(t, `SELECT count(*) FROM body_texts`); n != 1 {
		t.Errorf("%d rows of texts", n)
	}
}

// Once written, the mark of a text rewritten stays when the text comes back.
func TestBodyThreadMarkStays(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.setBody(t, pubUser, "一\n二\n三")
	id, title := f.aboutBody(t, 0, 2), f.about(t, review.PartTitle, 0, 0)
	other := "別の題"
	f.propose(t, pubUser, &other, nil)
	f.setBody(t, pubUser, "一\n弐\n三")
	f.aboutBody(t, 0, 1) // writes the places
	was := "二を英語に"
	f.propose(t, pubUser, &was, nil)
	f.setBody(t, pubUser, "一\n二\n三")
	if _, err := f.review.Resolve(ctx, pubUser, id); err != nil {
		t.Fatal(err)
	}
	f.at(t, "written back and resolved", id, "二", true)
	if a := f.place(t, title); !a.Changed || a.Quote != "二を英語に" {
		t.Errorf("the title's: %+v", a)
	}
	f.setBody(t, pubUser, "")
	if a := f.place(t, id); a.Line != 0 || a.StartLine != 0 || !a.Changed || a.Base == "" || a.Body.String() != "" {
		t.Errorf("on an empty body: %+v", a)
	}
}

// Nothing said on the title or the body is in what is approved for GitHub or on GitHub, and
// no fix is asked for on such a thread.
func TestBodyThreadIsNeverSent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	id := f.aboutBody(t, 0, 1)
	before := f.countRows(t, `SELECT count(*) FROM agent_requests`)
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "fix", Threads: []string{id}, Show: true}); !errors.Is(err, errRequestThreadAbout) {
		t.Errorf("a fix before the pull request: %v", err)
	}
	f.published(t)
	f.reviewed()
	f.syncPR(t)
	f.aboutBody(t, 0, 1)
	for _, kind := range []string{"fix", "reply"} {
		if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: kind, Threads: []string{id}, Show: true}); err == nil {
			t.Errorf("a %s after the pull request was asked for", kind)
		}
	}
	if n := f.countRows(t, `SELECT count(*) FROM agent_requests`); n != before {
		t.Errorf("%d requests, were %d", n, before)
	}
	if _, err := f.review.DraftReply(ctx, pubUser, f.lineThread(t).ID, "お返事"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.PickReply(ctx, pubUser, f.lineThread(t).ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.PickReply(ctx, pubUser, id, true); err == nil {
		t.Error("a reply on the body's thread was picked")
	}
	f.approveRespond(t, false)
	f.send(t)
	f.proposeAdding(t, pubUser, "足した行")
	f.approveEdit(t)
	f.send(t)
	if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE state = 'done'`); n < 4 {
		t.Fatalf("only %d operations were sent: %s", n, f.rows(t))
	}
	if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE instr(payload, ?) OR instr(payload, ?)`, bodyTalk, id); n != 0 {
		t.Errorf("%d operations have the thread", n)
	}
	f.hub.hmu.Lock()
	defer f.hub.hmu.Unlock()
	p := f.hub.byNumber(1)
	all := []string{p.title, p.body}
	for _, c := range p.comments {
		all = append(all, c.body)
	}
	for _, th := range p.threads {
		for _, c := range th.comments {
			all = append(all, c.body)
		}
	}
	if s := strings.Join(all, "\n"); strings.Contains(s, bodyTalk) || !strings.Contains(s, "お返事") {
		t.Errorf("GitHub has: %s", s)
	}
}

// Once the pull request is opened its title and body may be others' on GitHub: every reading
// of a thread about them says so, as get_review does.
func TestBodyThreadTellsExternal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	id := f.aboutBody(t, 0, 1)
	check := func(step string, want bool) {
		t.Helper()
		all, err := f.query.Threads(ctx, pubMCP, f.change, ThreadFilter{State: "all"})
		if err != nil {
			t.Fatal(err)
		}
		alone, err := f.query.Threads(ctx, pubMCP, "", ThreadFilter{Thread: id})
		if err != nil {
			t.Fatal(err)
		}
		one, err := f.query.Thread(ctx, pubMCP, id)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, th := range append(append(all, alone...), one) {
			if th.About == nil {
				continue
			}
			if n++; th.About.External != want {
				t.Errorf("%s: external %v, want %v", step, th.About.External, want)
			}
			if b, err := json.Marshal(th.About); err != nil || strings.Contains(string(b), `"external":true`) != want {
				t.Errorf("%s: JSON = %s, %v", step, b, err)
			}
		}
		if n != 3 {
			t.Errorf("%s: %d readings of the thread", step, n)
		}
	}
	check("before the pull request", false)
	f.published(t)
	f.syncPR(t)
	check("after it", true)
}

// The words of GitHub's title and body come out safe for the terminal.
func TestBodyThreadIsTerminalSafe(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.setGH("題\x1b[31m\u202e", "本文\x1b]0;x\x07の行\n二")
	f.syncPR(t)
	a, title := f.place(t, f.aboutBody(t, 0, 1)), f.place(t, f.about(t, review.PartTitle, 0, 0))
	for _, s := range []string{string(a.Quote), a.Title.String(), a.Body.String(), string(title.Quote)} {
		if s == "" || strings.ContainsAny(s, "\x1b\x07\u202e") {
			t.Errorf("%q", s)
		}
	}
}
