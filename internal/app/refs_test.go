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
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// change-refs (#216) stage 2: Review.SetRefs and the outputs that carry the references
// (openspec/changes/change-refs design.md 2・4 章, tasks 2.5).

func strp(s string) *string { return &s }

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
		if _, err := f.review.SetRefs(ctx, by, f.change, review.RefsInput{Prj: strp("p")}); err == nil {
			t.Errorf("%q set the references", by)
		}
		if got := f.storedChange(t, f.change).Refs; got != (review.Refs{}) {
			t.Errorf("%q: refs = %+v", by, got)
		}
	}
	for by, kind := range map[actor.Actor]actor.Kind{pubUser: actor.KindUser, pubAgent: actor.KindAgent, pubMCP: actor.KindAgent} {
		f := newPubFix(t)
		c, err := f.review.SetRefs(ctx, by, f.change, review.RefsInput{Prj: strp("prj-a"), Asagao: strp("desk:3f9a")})
		if err != nil {
			t.Fatalf("%s: %v", by, err)
		}
		want := review.Refs{Prj: "prj-a", PrjBy: kind, Asagao: "desk:3f9a", AsagaoBy: kind}
		if c.Refs != want || string(c.ID) != f.change {
			t.Errorf("%s: returned %+v", by, c.Refs)
		}
		if got := f.storedChange(t, f.change).Refs; got != want {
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
	if _, err := f.review.SetRefs(ctx, pubUser, f.change, review.RefsInput{Prj: strp("mine"), Asagao: strp("")}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.SetRefs(ctx, pubMCP, f.change, review.RefsInput{Prj: strp("mine")}); err != nil {
		t.Errorf("the same value again: %v", err)
	}
	_, err := f.review.SetRefs(ctx, pubMCP, f.change, review.RefsInput{Prj: strp("other-secret")})
	if !errors.Is(err, review.ErrRefUserSet) || strings.Contains(err.Error(), "other-secret") || !strings.Contains(err.Error(), "prj") {
		t.Errorf("an agent over the user's prj: %v", err)
	}
	_, err = f.review.SetRefs(ctx, pubAgent, f.change, review.RefsInput{Prj: strp("p2"), Asagao: strp("123")})
	if !errors.Is(err, review.ErrRefUserSet) && !errors.Is(err, review.ErrRefUserCleared) {
		t.Errorf("an agent over both: %v", err)
	}
	_, err = f.review.SetRefs(ctx, pubAgent, f.change, review.RefsInput{Asagao: strp("123")})
	if !errors.Is(err, review.ErrRefUserCleared) || !strings.Contains(err.Error(), "asagao") {
		t.Errorf("an agent on the key the user cleared: %v", err)
	}
	want := review.Refs{Prj: "mine", PrjBy: actor.KindUser, AsagaoBy: actor.KindUser}
	if got := f.storedChange(t, f.change).Refs; got != want {
		t.Errorf("refs = %+v, want %+v", got, want)
	}
	// The input's own errors name their key (InputError), even for a change not there.
	for in, field := range map[*review.RefsInput]string{{}: "prj", {Prj: strp("Bad")}: "prj", {Asagao: strp("desk:")}: "asagao"} {
		for _, ref := range []string{f.change, "chg_nope"} {
			_, err := f.review.SetRefs(ctx, pubUser, ref, *in)
			var ie *InputError
			if !errors.As(err, &ie) || ie.Field != field {
				t.Errorf("%+v on %s: %v", *in, ref, err)
			}
		}
	}
	if _, err := f.review.SetRefs(ctx, pubUser, "chg_nope", review.RefsInput{Prj: strp("p")}); err == nil {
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
		if _, err := f.review.SetRefs(ctx, pubMCP, id, review.RefsInput{Prj: strp("p"), Asagao: strp("42")}); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		after := f.storedChange(t, id)
		if after.Refs != (review.Refs{Prj: "p", PrjBy: actor.KindAgent, Asagao: "42", AsagaoBy: actor.KindAgent}) {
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
// values and their writers; none is no key, and a key the user cleared is its writer only.
func TestSummaryCarriesRefs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	sum, err := f.query.Summary(ctx, pubMCP, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if js := jsonOf(t, sum); strings.Contains(js, `"prj`) || strings.Contains(js, `"asagao`) {
		t.Errorf("no references: %s", js)
	}
	if _, err := f.review.SetRefs(ctx, pubUser, f.change, review.RefsInput{Prj: strp("")}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.review.SetRefs(ctx, pubAgent, f.change, review.RefsInput{Asagao: strp("desk:3f9a0c1d2e4b5a69")}); err != nil {
		t.Fatal(err)
	}
	sum, err = f.query.Summary(ctx, pubMCP, f.change)
	if err != nil {
		t.Fatal(err)
	}
	js := jsonOf(t, sum)
	for _, want := range []string{`"prj_by":"user"`, `"asagao":"desk:3f9a0c1d2e4b5a69"`, `"asagao_by":"agent"`} {
		if !strings.Contains(js, want) {
			t.Errorf("summary lacks %s: %s", want, js)
		}
	}
	if strings.Contains(js, `"prj":`) {
		t.Errorf("a cleared prj has a value: %s", js)
	}
	cs, err := f.query.Changes(ctx, pubMCP)
	if err != nil || len(cs) != 1 || cs[0].Asagao != "desk:3f9a0c1d2e4b5a69" || cs[0].PrjBy != "user" {
		t.Errorf("changes = %+v %v", cs, err)
	}
	ov, err := f.query.Overview(ctx, pubUser, f.change)
	if err != nil || ov.Asagao != "desk:3f9a0c1d2e4b5a69" || ov.PrjBy != "user" {
		t.Errorf("overview = %+v %v", ov.ChangeSummary, err)
	}
}

// Values written into the store from elsewhere (past the CHECKs) are not shown: a
// control character, one too long, not of the form, a writer neither user nor agent.
func TestSummaryHidesRewrittenRefs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cases := map[string]string{
		"control":       `prj = 'a' || char(27) || '[2J', prj_by = 'agent', asagao = '1' || char(7) || ' 2', asagao_by = 'agent'`,
		"long":          `prj = '` + strings.Repeat("a", 65) + `', prj_by = 'user', asagao = '` + strings.Repeat("1", 21) + `', asagao_by = 'user'`,
		"form":          `prj = 'Upper', prj_by = 'agent', asagao = 'desk:a.b', asagao_by = 'agent'`,
		"writer":        `prj = 'p', prj_by = 'root', asagao = '42', asagao_by = 'agent:mcp:x'`,
		"no writer":     `prj = 'p', prj_by = NULL, asagao = '42', asagao_by = ''`,
		"url":           `prj = 'https://evil.example/x', prj_by = 'agent', asagao = 'desk:` + strings.Repeat("a", 33) + `', asagao_by = 'agent'`,
		"agent cleared": `prj = NULL, prj_by = 'agent', asagao = '', asagao_by = 'agent'`,
	}
	for name, set := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newPubFix(t)
			f.execConn(t, `PRAGMA ignore_check_constraints = ON`, `UPDATE changes SET `+set+` WHERE id = '`+f.change+`'`)
			sum, err := f.query.Summary(ctx, pubMCP, f.change)
			if err != nil {
				t.Fatal(err)
			}
			wantBy := ""
			if name == "long" {
				wantBy = "user" // the user's keys, their values not of the form: cleared
			}
			if sum.Prj != "" || sum.Asagao != "" || sum.PrjBy != wantBy || sum.AsagaoBy != wantBy {
				t.Errorf("summary refs = %q %q %q %q", sum.Prj, sum.PrjBy, sum.Asagao, sum.AsagaoBy)
			}
			js := jsonOf(t, sum)
			if strings.Contains(js, `"prj"`) || strings.Contains(js, `"asagao"`) || strings.Contains(js, `\u001b`) {
				t.Errorf("summary: %s", js)
			}
		})
	}
}

// A request (wait_for_request, take_request, agent list|wait|take) carries its change's
// references as they are now; none is no key.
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
	if js := jsonOf(t, rs.Requests[0]); strings.Contains(js, `"prj"`) || strings.Contains(js, `"asagao"`) {
		t.Errorf("no references: %s", js)
	}
	if _, err := f.review.SetRefs(ctx, pubAgent, f.change, review.RefsInput{Prj: strp("prj-x"), Asagao: strp("1209876543210987")}); err != nil {
		t.Fatal(err)
	}
	prj := "prj-x"
	check := func(what string, r readmodel.Request) {
		t.Helper()
		js := jsonOf(t, r)
		if r.Prj != prj || r.Asagao != "1209876543210987" || strings.Contains(js, "prj_by") || strings.Contains(js, "asagao_by") {
			t.Errorf("%s: %s", what, js)
		}
	}
	w, err := f.query.WaitRequests(ctx, pubMCP, time.Second)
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
	if _, err := f.review.SetRefs(ctx, pubAgent, f.change, review.RefsInput{Prj: strp("prj-y")}); err != nil {
		t.Fatal(err)
	}
	prj = "prj-y"
	got, err := f.query.RequestTaken(ctx, pubMCP, req.ID)
	if err != nil {
		t.Fatal(err)
	}
	check("take", got.Request)
	// Rewritten in the store: not shown.
	f.execConn(t, `PRAGMA ignore_check_constraints = ON`,
		`UPDATE changes SET prj = 'x'||char(27)||'[2J', asagao = 'desk:Z' WHERE id = '`+f.change+`'`)
	got, err = f.query.RequestTaken(ctx, pubMCP, req.ID)
	if err != nil || got.Request.Prj != "" || got.Request.Asagao != "" {
		t.Errorf("rewritten: %+v %v", got.Request, err)
	}
}
