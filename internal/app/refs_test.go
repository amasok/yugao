package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// change-refs (#216): Review.SetRefs and the outputs that carry the references
// (openspec/changes/archive/2026-12-18-change-refs design.md 2・4 章).

func rset(k, v string) review.RefEdit { return review.RefEdit{Key: k, Op: review.RefSet, Value: v} }
func runset(k string) review.RefEdit  { return review.RefEdit{Key: k, Op: review.RefUnset} }

func aref(k, v string, by actor.Kind) review.Ref { return review.Ref{Key: k, Value: v, By: by} }

// storedChange is change id as the store has it now.
func (f *pubFix) storedChange(t *testing.T, id string) review.Change {
	t.Helper()
	var c review.Change
	if err := f.st.View(context.Background(), func(tx *store.Tx) error {
		var err error
		c, err = tx.Change(review.ChangeID(id))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return c
}

// Who may set them: the user (user:tui) and the agents (agent:cli, agent:mcp:*); not the
// web screen nor anyone else. Nothing is written for one refused.
func TestSetRefsWriters(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, by := range []actor.Actor{actor.UserWeb, actor.Actor("github:octocat"), actor.Actor("")} {
		f := newPubFix(t)
		if _, err := f.review.SetRefs(ctx, by, f.change, review.RefsInput{rset("prj", "p")}); err == nil {
			t.Errorf("%q set the references", by)
		}
		if got := f.storedChange(t, f.change).Refs; len(got) != 0 {
			t.Errorf("%q: refs = %+v", by, got)
		}
	}
	for by, kind := range map[actor.Actor]actor.Kind{pubUser: actor.KindUser, pubAgent: actor.KindAgent, pubMCP: actor.KindAgent} {
		f := newPubFix(t)
		c, err := f.review.SetRefs(ctx, by, f.change, review.RefsInput{rset("prj", "prj-a"), rset("asana", "https://app.asana.com/0/1/2")})
		if err != nil {
			t.Fatalf("%s: %v", by, err)
		}
		want := review.Refs{aref("asana", "https://app.asana.com/0/1/2", kind), aref("prj", "prj-a", kind)}
		if !c.Refs.Equal(want) || string(c.ID) != f.change {
			t.Errorf("%s: returned %+v", by, c.Refs)
		}
		if got := f.storedChange(t, f.change).Refs; !got.Equal(want) {
			t.Errorf("%s: stored %+v", by, got)
		}
	}
}

// The user's keys are kept from the agents through the use case (PlanRefs), with the key
// named and the value never quoted; a call refused writes nothing.
func TestSetRefsKeepsTheUsersKeys(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	if _, err := f.review.SetRefs(ctx, pubUser, f.change, review.RefsInput{rset("prj", "mine"), runset("jira")}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.SetRefs(ctx, pubMCP, f.change, review.RefsInput{rset("prj", "mine"), runset("jira")}); err != nil {
		t.Errorf("the same again: %v", err)
	}
	_, err := f.review.SetRefs(ctx, pubMCP, f.change, review.RefsInput{rset("desk", "d1"), rset("prj", "other-secret")})
	if !errors.Is(err, review.ErrRefUserSet) || strings.Contains(err.Error(), "other-secret") || !strings.Contains(err.Error(), "prj") {
		t.Errorf("an agent over the user's prj: %v", err)
	}
	_, err = f.review.SetRefs(ctx, pubAgent, f.change, review.RefsInput{rset("jira", "J-1")})
	if !errors.Is(err, review.ErrRefUserCleared) || !strings.Contains(err.Error(), "jira") {
		t.Errorf("an agent on the key the user cleared: %v", err)
	}
	want := review.Refs{aref("jira", "", actor.KindUser), aref("prj", "mine", actor.KindUser)}
	if got := f.storedChange(t, f.change).Refs; !got.Equal(want) {
		t.Errorf("refs = %+v, want %+v", got, want)
	}
	// The input's own errors are under the one field "refs", even for a change not there,
	// and a bad key is never quoted.
	for _, in := range []review.RefsInput{nil, {rset("BADKEY", "v")}, {rset("ok", "a b")}, {rset("x", "1"), rset("x", "2")}} {
		for _, ref := range []string{f.change, "chg_nope"} {
			_, err := f.review.SetRefs(ctx, pubUser, ref, in)
			var ie *InputError
			if !errors.As(err, &ie) || ie.Field != "refs" {
				t.Errorf("%+v on %s: %v", in, ref, err)
			}
			if err != nil && strings.Contains(i18n.Message(i18n.En, err), "BADKEY") {
				t.Errorf("%+v: quotes the key: %v", in, err)
			}
		}
	}
	if _, err := f.review.SetRefs(ctx, pubUser, "chg_nope", review.RefsInput{rset("prj", "p")}); err == nil {
		t.Error("a change that is not there")
	}
}

// Any change takes them: a closed one, and another person's pull request's. Setting them
// moves neither updated_at nor the events.
func TestSetRefsOnAnyChangeQuietly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	w := newTheirsFix(t)
	theirs := w.start(t)
	f := w.pubFix
	if err := f.review.Close(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{f.change, theirs} {
		before := f.storedChange(t, id)
		events := len(f.allEvents(t))
		f.clock.add(time.Hour)
		if _, err := f.review.SetRefs(ctx, pubMCP, id, review.RefsInput{rset("prj", "p"), rset("asana", "42")}); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		after := f.storedChange(t, id)
		if !after.Refs.Equal(review.Refs{aref("asana", "42", actor.KindAgent), aref("prj", "p", actor.KindAgent)}) {
			t.Errorf("%s: refs = %+v", id, after.Refs)
		}
		if !after.UpdatedAt.Equal(before.UpdatedAt) || after.State != before.State {
			t.Errorf("%s: updated_at %v → %v, state %s → %s", id, before.UpdatedAt, after.UpdatedAt, before.State, after.State)
		}
		if n := len(f.allEvents(t)); n != events {
			t.Errorf("%s: events %d → %d", id, events, n)
		}
	}
}

// allEvents are all the store's events.
func (f *pubFix) allEvents(t *testing.T) []review.Event {
	t.Helper()
	var es []review.Event
	if err := f.st.View(context.Background(), func(tx *store.Tx) error {
		var err error
		es, _, err = tx.Events(0, store.MaxEventsRead)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return es
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The change's summary (get_review, review show|list --json, the overview) carries the
// values and their writers; none is no key, and a key the user cleared is in refs_by only.
func TestSummaryCarriesRefs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	sum, err := f.query.Summary(ctx, pubMCP, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if js := jsonOf(t, sum); strings.Contains(js, `"refs`) {
		t.Errorf("no references: %s", js)
	}
	if _, err := f.review.SetRefs(ctx, pubUser, f.change, review.RefsInput{runset("jira"), rset("prj", "prj-security")}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.SetRefs(ctx, pubAgent, f.change, review.RefsInput{rset("asana", "https://app.asana.com/0/1/2")}); err != nil {
		t.Fatal(err)
	}
	sum, err = f.query.Summary(ctx, pubMCP, f.change)
	if err != nil {
		t.Fatal(err)
	}
	js := jsonOf(t, sum)
	for _, want := range []string{
		`"refs":{"asana":"https://app.asana.com/0/1/2","prj":"prj-security"}`,
		`"refs_by":{"asana":"agent","jira":"user","prj":"user"}`,
	} {
		if !strings.Contains(js, want) {
			t.Errorf("summary lacks %s: %s", want, js)
		}
	}
	cs, err := f.query.Changes(ctx, pubMCP)
	if err != nil || len(cs) != 1 || cs[0].Refs["asana"] != "https://app.asana.com/0/1/2" || cs[0].RefsBy["jira"] != "user" {
		t.Errorf("changes = %+v %v", cs, err)
	}
	ov, err := f.query.Overview(ctx, pubUser, f.change)
	if err != nil || ov.Refs["prj"] != "prj-security" || ov.RefsBy["jira"] != "user" {
		t.Errorf("overview = %+v %v", ov.ChangeSummary, err)
	}
}

// Rows written into the store from elsewhere (past the CHECKs) are not shown.
func TestSummaryHidesRewrittenRefs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	ins := func(key, value, by string) string {
		return `INSERT INTO change_refs (change_id, key, value, written_by) VALUES ('` + f.change + `', ` + key + `, ` + value + `, ` + by + `)`
	}
	f.execConn(t, `PRAGMA ignore_check_constraints = ON`,
		ins(`'esc'`, `'a' || char(27) || '[2J'`, `'agent'`),
		ins(`'long'`, `'`+strings.Repeat("a", 201)+`'`, `'user'`),
		ins(`'Upper'`, `'v'`, `'agent'`),
		ins(`'root'`, `'v'`, `'root'`),
		ins(`'nobody'`, `'v'`, `''`),
		ins(`'agentnull'`, `NULL`, `'agent'`),
		ins(`'ok'`, `'fine'`, `'agent'`),
	)
	sum, err := f.query.Summary(ctx, pubMCP, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if len(sum.Refs) != 1 || sum.Refs["ok"] != "fine" || len(sum.RefsBy) != 1 {
		t.Errorf("summary refs = %v %v", sum.Refs, sum.RefsBy)
	}
	if js := jsonOf(t, sum); strings.Contains(js, `\u001b`) || strings.Contains(js, "Upper") {
		t.Errorf("summary: %s", js)
	}
}

// A request (wait_for_request, take_request, agent list|wait|take) carries its change's
// references as they are now, values only; none is no key.
func TestRequestsCarryRefs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	req, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}})
	if err != nil {
		t.Fatal(err)
	}
	rs, err := f.query.Requests(ctx, pubMCP, "")
	if err != nil || len(rs.Requests) != 1 {
		t.Fatalf("requests = %+v %v", rs, err)
	}
	if js := jsonOf(t, rs.Requests[0]); strings.Contains(js, `"refs`) {
		t.Errorf("no references: %s", js)
	}
	if _, err := f.review.SetRefs(ctx, pubAgent, f.change, review.RefsInput{rset("prj", "prj-x"), rset("asana", "1209876543210987")}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.SetRefs(ctx, pubUser, f.change, review.RefsInput{runset("jira")}); err != nil {
		t.Fatal(err)
	}
	prj := "prj-x"
	check := func(what string, r readmodel.Request) {
		t.Helper()
		js := jsonOf(t, r)
		if r.Refs["prj"] != prj || r.Refs["asana"] != "1209876543210987" || len(r.Refs) != 2 || strings.Contains(js, "refs_by") {
			t.Errorf("%s: %s", what, js)
		}
	}
	w, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{}, time.Second)
	if err != nil || len(w.Requests) != 1 {
		t.Fatalf("wait = %+v %v", w, err)
	}
	check("wait", w.Requests[0])
	rs, err = f.query.Requests(ctx, pubMCP, f.change)
	if err != nil || len(rs.Requests) != 1 {
		t.Fatalf("list = %+v %v", rs, err)
	}
	check("list", rs.Requests[0])
	if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
		t.Fatal(err)
	}
	// Set again after it was taken: take shows them as they are now.
	if _, err := f.review.SetRefs(ctx, pubAgent, f.change, review.RefsInput{rset("prj", "prj-y")}); err != nil {
		t.Fatal(err)
	}
	prj = "prj-y"
	got, err := f.query.RequestTaken(ctx, pubMCP, req.ID)
	if err != nil {
		t.Fatal(err)
	}
	check("take", got.Request)
}
