package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/await"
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

// heldWrite stops its write transaction after what it wrote and before the commit: it
// closes wrote, and goes on once release is closed. It holds the write lock meanwhile.
type heldWrite struct {
	Store
	wrote, release chan struct{}
}

func (s heldWrite) Update(ctx context.Context, fn func(Tx) error) error {
	return s.Store.Update(ctx, func(tx Tx) error {
		err := fn(tx)
		close(s.wrote)
		<-s.release
		return err
	})
}

// The user and an agent putting the same key at once, from two processes: the one that
// comes while the other writes waits for it, and plans on what it left. So an agent never
// overwrites the user's, the user's value is what is left whichever is first, and neither
// fails for the other's lock.
//
// Only one write is waited for, and it ends as soon as the other is seen waiting. Many
// writers at once would each wait for all the rest, which on a loaded machine outlasts the
// store's wait for the lock (SQLITE_BUSY): that tests the machine, not SetRefs.
func TestAttackSetRefsUserAndAgentRace(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const busyWait = "_sqliteDefaultBusyCallback(" // SQLite's wait for a lock another holds
	for _, tc := range []struct {
		name          string
		first, second actor.Actor
		want          error // the second's
	}{
		{"the user waits for the agent", pubAgent, pubUser, nil},
		{"the agent waits for the user", pubUser, pubAgent, review.ErrRefUserSet},
	} {
		// Not in parallel with each other: await.Blocked looks for this test's goroutine.
		t.Run(tc.name, func(t *testing.T) {
			f := newPubFix(t)
			other := f.open(t)
			held := heldWrite{testStore{f.st}, make(chan struct{}), make(chan struct{})}
			first, _ := New(held, f.git, f.clock, fakeLinks{})
			set := func(rv *Review, by actor.Actor) chan error {
				done := make(chan error, 1)
				go func() {
					_, err := rv.SetRefs(ctx, by, f.change, review.RefsInput{rset("prj", string(by.Kind()))})
					done <- err
				}()
				return done
			}
			firstDone := set(first, tc.first)
			select {
			case <-held.wrote:
			case err := <-firstDone:
				t.Fatalf("the first wrote nothing: %v", err)
			}
			secondDone := set(other.review, tc.second)
			waited := await.Poll(func() bool {
				return len(secondDone) > 0 || await.Blocked(busyWait, "app.TestAttackSetRefsUserAndAgentRace")
			}) && len(secondDone) == 0
			close(held.release)
			if !waited {
				t.Error("the second did not wait for the first's write")
			}
			if err := <-firstDone; err != nil {
				t.Errorf("first: %v", err)
			}
			if err := <-secondDone; !errors.Is(err, tc.want) {
				t.Errorf("second: %v, want %v", err, tc.want)
			}
			got, ok := f.storedChange(t, f.change).Refs.Get("prj")
			if !ok || got.By != actor.KindUser || got.Value != "user" {
				t.Errorf("prj = %+v", got)
			}
		})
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
