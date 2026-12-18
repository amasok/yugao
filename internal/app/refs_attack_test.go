package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// change-refs (#216) stage 2, the attacking side: the user and an agent writing at once,
// a refused call that writes half, and a store rewritten past the CHECKs.

// The user and an agent set the same keys at the same time, again and again: whichever
// goes first, the user's value is the one left (the agent is refused, or is written over),
// and the agent only ever fails with the errors that name the user's key.
func TestAttackSetRefsUserAndAgentAtOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for round := 0; round < 12; round++ {
		f := newPubFix(t)
		var wg sync.WaitGroup
		errs := make([]error, 6)
		start := make(chan struct{})
		for i := range errs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				by := pubAgent
				if i%2 == 1 {
					by = pubMCP
				}
				_, errs[i] = f.review.SetRefs(ctx, by, f.change, review.RefsInput{Prj: strp("agent-" + string(rune('a'+i))), Asagao: strp("77")})
			}()
		}
		var userErr error
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, userErr = f.review.SetRefs(ctx, pubUser, f.change, review.RefsInput{Prj: strp("mine"), Asagao: strp("")})
		}()
		close(start)
		wg.Wait()
		if userErr != nil {
			t.Fatalf("round %d: the user was refused: %v", round, userErr)
		}
		for i, err := range errs {
			if err != nil && !errors.Is(err, review.ErrRefUserSet) && !errors.Is(err, review.ErrRefUserCleared) {
				t.Errorf("round %d agent %d: %v", round, i, err)
			}
		}
		want := review.Refs{Prj: "mine", PrjBy: actor.KindUser, AsagaoBy: actor.KindUser}
		if got := f.storedChange(t, f.change).Refs; got != want {
			t.Fatalf("round %d: refs = %+v, want %+v", round, got, want)
		}
	}
}

// Many agents at once on keys nobody owns: one writer's whole call wins, never a mix that
// no single call asked for (prj from one, asagao from another).
func TestAttackSetRefsAgentsAtOnceKeepEachCallWhole(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := string(rune('a' + i))
			if _, err := f.review.SetRefs(ctx, pubMCP, f.change, review.RefsInput{Prj: strp("p-" + s), Asagao: strp(strings.Repeat(string(rune('1'+i)), 3))}); err != nil {
				t.Errorf("agent %d: %v", i, err)
			}
		}()
	}
	wg.Wait()
	got := f.storedChange(t, f.change).Refs
	// "p-a" goes with "111", "p-b" with "222", and so on.
	if len(got.Prj) != 3 || len(got.Asagao) != 3 || got.Asagao[0]-'1' != got.Prj[2]-'a' || got.PrjBy != actor.KindAgent || got.AsagaoBy != actor.KindAgent {
		t.Errorf("refs = %+v: two calls were mixed", got)
	}
}

// One key refused refuses the call: the other key, which the agent may write, is not
// written; nor are updated_at and the events.
func TestAttackSetRefsRefusedCallWritesNothing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newPubFix(t)
	if _, err := f.review.SetRefs(ctx, pubUser, f.change, review.RefsInput{Asagao: strp("")}); err != nil {
		t.Fatal(err)
	}
	before, events := f.storedChange(t, f.change), len(f.allEvents(t))
	_, err := f.review.SetRefs(ctx, pubAgent, f.change, review.RefsInput{Prj: strp("fine"), Asagao: strp("9")})
	if !errors.Is(err, review.ErrRefUserCleared) {
		t.Fatalf("err = %v", err)
	}
	after := f.storedChange(t, f.change)
	if after.Refs != before.Refs || !after.UpdatedAt.Equal(before.UpdatedAt) || len(f.allEvents(t)) != events {
		t.Errorf("a refused call wrote: %+v → %+v", before.Refs, after.Refs)
	}
	// A bad value in the other key refuses it all the same, for the user too.
	for _, by := range []actor.Actor{pubUser, pubAgent} {
		if _, err := f.review.SetRefs(ctx, by, f.change, review.RefsInput{Prj: strp("fine"), Asagao: strp("desk:UP")}); err == nil {
			t.Errorf("%s: a bad asagao was taken", by)
		}
		if got := f.storedChange(t, f.change).Refs; got != before.Refs {
			t.Errorf("%s: refs = %+v", by, got)
		}
	}
}

// Values and writers rewritten in the store, NUL and near-misses of the writer's name
// included: none of them is in the summary, the list, the overview nor a request, as
// JSON or as fields.
func TestAttackRewrittenRefsEverywhere(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	type want struct{ prj, prjBy, asagao, asagaoBy string }
	cases := map[string]struct {
		set string
		w   want
	}{
		"writer case":     {`prj = 'p', prj_by = 'User', asagao = '42', asagao_by = 'AGENT'`, want{}},
		"writer actor":    {`prj = 'p', prj_by = 'agent:cli', asagao = '42', asagao_by = 'user:tui'`, want{}},
		"writer space":    {`prj = 'p', prj_by = ' user', asagao = '42', asagao_by = 'agent '`, want{}},
		"writer NUL":      {`prj = 'p', prj_by = 'user' || char(0), asagao = '42', asagao_by = 'agent' || char(0) || 'x'`, want{"p", "user", "", ""}},     // washed: 'user' is the writer, 'agentx' nobody
		"value NUL user":  {`prj = 'a' || char(0) || 'b', prj_by = 'user', asagao = '4' || char(0), asagao_by = 'user'`, want{"ab", "user", "4", "user"}}, // the driver washes the NUL first
		"value NUL agent": {`prj = 'a' || char(0), prj_by = 'agent', asagao = char(0), asagao_by = 'agent'`, want{"a", "agent", "", ""}},
		"newline":         {`prj = 'a' || char(10) || 'b', prj_by = 'agent', asagao = '1' || char(10), asagao_by = 'agent'`, want{}},
		"bidi":            {`prj = 'a' || char(8238), prj_by = 'agent', asagao = 'desk:' || char(8238), asagao_by = 'agent'`, want{"a", "agent", "", ""}},
		"multibyte":       {`prj = 'ａｂｃ', prj_by = 'agent', asagao = '１２３', asagao_by = 'agent'`, want{}},
		"cut at 64":       {`prj = '` + strings.Repeat("a", 64) + `x', prj_by = 'agent', asagao = '` + strings.Repeat("9", 20) + `9', asagao_by = 'agent'`, want{}},
		"fine":            {`prj = '` + strings.Repeat("a", 64) + `', prj_by = 'agent', asagao = 'desk:` + strings.Repeat("z", 32) + `', asagao_by = 'user'`, want{strings.Repeat("a", 64), "agent", "desk:" + strings.Repeat("z", 32), "user"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := publishedReviewed(t, false)
			line := f.lineThread(t)
			if _, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: "reply", Threads: []string{line.ID}}); err != nil {
				t.Fatal(err)
			}
			f.execConn(t, `PRAGMA ignore_check_constraints = ON`, `UPDATE changes SET `+tc.set+` WHERE id = '`+f.change+`'`)
			sum, err := f.query.Summary(ctx, pubMCP, f.change)
			if err != nil {
				t.Fatal(err)
			}
			got := want{sum.Prj, sum.PrjBy, sum.Asagao, sum.AsagaoBy}
			if got != tc.w {
				t.Errorf("summary = %+v, want %+v", got, tc.w)
			}
			cs, err := f.query.Changes(ctx, pubMCP)
			if err != nil || len(cs) != 1 || (want{cs[0].Prj, cs[0].PrjBy, cs[0].Asagao, cs[0].AsagaoBy}) != tc.w {
				t.Errorf("changes = %+v, %v", cs, err)
			}
			rs, err := f.query.Requests(ctx, pubMCP, "")
			if err != nil || len(rs.Requests) != 1 || rs.Requests[0].Prj != tc.w.prj || rs.Requests[0].Asagao != tc.w.asagao {
				t.Errorf("requests = %+v, %v", rs, err)
			}
			for what, v := range map[string]any{"summary": sum, "changes": cs, "requests": rs} {
				js := jsonOf(t, v)
				if strings.ContainsAny(js, "\x00\x1b\x0a") || strings.Contains(js, `\u0000`) || strings.Contains(js, `\u001b`) || strings.Contains(js, `\n`) || strings.Contains(js, `‮`) {
					t.Errorf("%s: %s", what, js)
				}
				if what == "requests" && (strings.Contains(js, "prj_by") || strings.Contains(js, "asagao_by")) {
					t.Errorf("requests show the writers: %s", js)
				}
			}
		})
	}
}
