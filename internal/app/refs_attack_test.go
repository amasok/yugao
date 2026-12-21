package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// change-refs (#216) attack tests: a store rewritten from outside through every output
// that carries the references, and the writers racing.

func TestAttackRewrittenRefsInEveryOutput(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	line := f.lineThread(t)
	if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}}); err != nil {
		t.Fatal(err)
	}
	v200 := strings.Repeat("v", 200)
	ins := func(key, value, by string) string {
		return `INSERT INTO change_refs (change_id, key, value, written_by) VALUES ('` + f.change + `', ` + key + `, ` + value + `, ` + by + `)`
	}
	qs := []string{`PRAGMA ignore_check_constraints = ON`,
		ins(`'good'`, `'fine'`, `'agent'`),
		ins(`'v201'`, `'`+v200+`v'`, `'agent'`),
		ins(`'esc'`, `'PRJ' || char(27) || '[2J'`, `'agent'`),
		ins(`'tail'`, `'`+v200+`' || char(27) || 'x'`, `'agent'`),
		ins(`'nul'`, `'a' || char(0) || 'b'`, `'user'`),
		ins(`'bidi'`, `'a' || char(8238) || 'b'`, `'agent'`),
		ins(`'rootby'`, `'v'`, `'root'`),
		ins(`'empty'`, `''`, `'agent'`),
		ins(`'agentnull'`, `NULL`, `'agent'`),
		ins(`'ESC' || char(27)`, `'v'`, `'user'`),
	}
	for i := range 20 { // 20 rows of the form after 'good': only 7 more are read
		qs = append(qs, ins(`'m`+string(rune('a'+i))+`'`, `'v'`, `'agent'`))
	}
	f.execConn(t, qs...)

	check := func(what, js string) {
		t.Helper()
		for _, bad := range []string{`\u001b`, "v201", "tail", "nul", "bidi", "rootby", "empty", "agentnull", "202e", `\u0000`} {
			if strings.Contains(js, bad) {
				t.Errorf("%s has %q: %s", what, bad, js)
			}
		}
		if !strings.Contains(js, `"good":"fine"`) {
			t.Errorf("%s lacks the good row: %s", what, js)
		}
	}
	sum, err := f.query.Summary(ctx, pubMCP, f.change)
	if err != nil {
		t.Fatal(err)
	}
	check("summary", jsonOf(t, sum))
	if len(sum.Refs) != review.MaxRefs || len(sum.RefsBy) != review.MaxRefs {
		t.Errorf("summary: %d %d rows", len(sum.Refs), len(sum.RefsBy))
	}
	cs, err := f.query.Changes(ctx, pubMCP)
	if err != nil || len(cs) != 1 {
		t.Fatalf("changes %v %v", cs, err)
	}
	check("changes", jsonOf(t, cs[0]))
	ov, err := f.query.Overview(ctx, pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	check("overview", jsonOf(t, ov.ChangeSummary))
	rs, err := f.query.Requests(ctx, pubMCP, "")
	if err != nil || len(rs.Requests) != 1 {
		t.Fatalf("requests %v %v", rs, err)
	}
	check("request", jsonOf(t, rs.Requests[0]))
	if len(rs.Requests[0].Refs) != review.MaxRefs || strings.Contains(jsonOf(t, rs.Requests[0]), "refs_by") {
		t.Errorf("request: %s", jsonOf(t, rs.Requests[0]))
	}
	w, err := f.query.WaitRequests(ctx, pubMCP, RequestFilter{}, time.Second)
	if err != nil || len(w.Requests) != 1 {
		t.Fatalf("wait %v %v", w, err)
	}
	check("wait", jsonOf(t, w.Requests[0]))
}

// The user and an agent putting the same key at once: whoever wins, an agent never
// overwrites the user's, so the user's value is what is left; and no call fails but with
// the changed-references error.
func TestAttackSetRefsUserAndAgentRace(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for range 5 {
		f := newPubFix(t)
		var wg sync.WaitGroup
		errs := make(chan error, 40)
		for i := range 20 {
			wg.Add(2)
			go func() {
				defer wg.Done()
				_, err := f.review.SetRefs(ctx, pubAgent, f.change, review.RefsInput{rset("prj", "agent-"+string(rune('a'+i)))})
				errs <- err
			}()
			go func() {
				defer wg.Done()
				_, err := f.review.SetRefs(ctx, pubUser, f.change, review.RefsInput{rset("prj", "user")})
				errs <- err
			}()
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil && !errors.Is(err, review.ErrRefUserSet) && !errors.Is(err, review.ErrRefsChanged) {
				t.Errorf("err = %v", err)
			}
		}
		got, ok := f.storedChange(t, f.change).Refs.Get("prj")
		if !ok || got.By != actor.KindUser || got.Value != "user" {
			t.Fatalf("prj = %+v", got)
		}
	}
}

// The errors that reach a person name no value, whoever sends the call.
func TestAttackSetRefsErrorsNameNoValue(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	if _, err := f.review.SetRefs(ctx, pubUser, f.change, review.RefsInput{rset("prj", "user-secret-1")}); err != nil {
		t.Fatal(err)
	}
	for _, in := range []review.RefsInput{
		{rset("BADKEY", "secret-x")},
		{rset("good", "a b secret-x")},
		{rset("good", "esc\x1b[2Jsecret-x")},
		{rset("prj", "secret-x")},
		{rset("a", "secret-x"), rset("a", "secret-y")},
		nil,
	} {
		for _, by := range []actor.Actor{pubAgent, pubMCP, pubUser} {
			_, err := f.review.SetRefs(ctx, by, f.change, in)
			if err == nil && len(in) > 0 && in[0].Key == "prj" && by != pubUser {
				t.Errorf("%s changed the user's key", by)
			}
			if err == nil {
				continue
			}
			for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
				if m := i18n.Message(l, err); strings.Contains(m, "secret") || strings.Contains(m, "BADKEY") || strings.Contains(m, "\x1b") {
					t.Errorf("%q", m)
				}
			}
		}
	}
	// The user's own call may change its key; no agent did (the key is still the user's).
	if got := f.storedChange(t, f.change).Refs; len(got) != 1 || got[0].By != actor.KindUser {
		t.Errorf("refs = %+v", got)
	}
}
