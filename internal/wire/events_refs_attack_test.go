//go:build unix

package wire

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// change-refs (#216) stage 3 attacks: the references on the lines of the store's events,
// read through the ReadOnly reader (OpenEvents) of stores that are many, big, deleted from
// or rewritten.

func evrRef(key, value string, by actor.Kind) review.Ref {
	return review.Ref{Key: key, Value: value, By: by}
}

// chg makes changes (id → head) in scope's store, each with its refs, through the store's
// own writer.
func (x *evxFx) chg(t *testing.T, scope string, refs map[string]review.Refs, heads map[string]string) {
	t.Helper()
	s, err := store.Open(ctx, evxDB(x.dirs[scope]))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	at := time.Date(2026, 12, 4, 1, 2, 3, 0, time.UTC)
	if err := s.Update(ctx, func(tx *store.Tx) error {
		for id, head := range heads {
			c := review.Change{ID: review.ChangeID(id), Role: review.RoleMine, BaseBranch: "main", HeadBranch: head,
				StartOID: strings.Repeat("a", 40), BaseOID: strings.Repeat("b", 40), HeadOID: strings.Repeat("a", 40),
				Turn: review.TurnUser, State: review.StateOpen, Title: "t", CreatedBy: actor.AgentCLI, CreatedAt: at, UpdatedAt: at}
			if err := tx.InsertChange(c); err != nil {
				return err
			}
			if r := refs[id]; len(r) > 0 {
				if err := tx.SetRefs(review.ChangeID(id), nil, r); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// setRefs replaces the references of one change (the user's write).
func (x *evxFx) setRefs(t *testing.T, scope, id string, cur, next review.Refs) {
	t.Helper()
	s, err := store.Open(ctx, evxDB(x.dirs[scope]))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Update(ctx, func(tx *store.Tx) error { return tx.SetRefs(review.ChangeID(id), cur, next) }); err != nil {
		t.Fatal(err)
	}
}

// rewrite runs stmts on one connection of scope's store with the CHECKs off, as whoever can
// write .git would.
func (x *evxFx) rewrite(t *testing.T, scope string, stmts ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+evxDB(x.dirs[scope])+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, q := range append(append([]string{`PRAGMA ignore_check_constraints = ON`}, stmts...), `PRAGMA ignore_check_constraints = OFF`) {
		if _, err := db.ExecContext(context.Background(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

func evrEvent(id string, at time.Time) review.Event {
	return review.Event{At: at, Kind: review.EventApprovalQueued, ChangeID: review.ChangeID(id), Approval: review.EventPublishPR, By: review.EventByAgent}
}

const (
	evrA = "chg_01J0000000000000000000AAAA"
	evrB = "chg_01J0000000000000000000BBBB"
)

// Two repositories whose changes have the same id: a line has the references of the
// change of its own store, never of the other's; a change in neither is without.
func TestEventsRefsAttackStoresDoNotMix(t *testing.T) {
	t.Parallel()
	x := newEvxFx(t, "acme/api", "acme/web", "acme/none")
	start := x.read(t, "", 1).Cursor
	x.chg(t, "acme/api", map[string]review.Refs{evrA: {evrRef("prj", "api-only", actor.KindUser), evrRef("shared", "api", actor.KindAgent)}},
		map[string]string{evrA: "feat/a", evrB: "feat/b"})
	x.chg(t, "acme/web", map[string]review.Refs{evrA: {evrRef("prj", "web-only", actor.KindUser), evrRef("onlyweb", "w", actor.KindAgent)}},
		map[string]string{evrA: "feat/a"})
	x.chg(t, "acme/none", nil, map[string]string{evrA: "feat/a"})
	x.put(t, "acme/api", evrEvent(evrA, evxT), evrEvent(evrB, evxT))
	x.put(t, "acme/web", evrEvent(evrA, evxT))
	x.put(t, "acme/none", evrEvent(evrA, evxT))
	lines, _ := x.drain(t, start, 10)
	if len(lines) != 4 {
		t.Fatalf("lines = %d: %s", len(lines), evxKinds(lines))
	}
	n := 0
	for _, l := range lines {
		switch {
		case l.Repo == "acme/api" && l.Change == "feat/a":
			if len(l.Refs) != 2 || l.Refs["prj"] != "api-only" || l.Refs["shared"] != "api" {
				t.Errorf("api a = %v", l.Refs)
			}
		case l.Repo == "acme/api" && l.Change == "feat/b":
			if l.Refs != nil {
				t.Errorf("api b = %v", l.Refs)
			}
		case l.Repo == "acme/web":
			if len(l.Refs) != 2 || l.Refs["prj"] != "web-only" || l.Refs["onlyweb"] != "w" {
				t.Errorf("web = %v", l.Refs)
			}
		case l.Repo == "acme/none":
			if l.Refs != nil {
				t.Errorf("none = %v", l.Refs)
			}
		default:
			t.Errorf("line %+v", l)
		}
		n++
	}
	if n != 4 {
		t.Errorf("n = %d", n)
	}
}

// More than 200 changes in one reading (the batches of the changes and of the references
// are 200): every line has its own change's references; the changes at the edges of the
// batches (0, 199, 200, 399, 400, 449) are not left out nor given another's.
func TestEventsRefsAttackBatchesOver200(t *testing.T) {
	t.Parallel()
	x := newEvxFx(t, "acme/api")
	start := x.read(t, "", 1).Cursor
	const total = 450
	id := func(i int) string { return fmt.Sprintf("chg_01J00000000000000%09d", i) }
	refs := map[string]review.Refs{}
	heads := map[string]string{}
	var evs []review.Event
	for i := range total {
		heads[id(i)] = fmt.Sprintf("feat/%d", i)
		if i%3 != 1 { // every third change has none
			refs[id(i)] = review.Refs{evrRef("n", fmt.Sprint(i), actor.KindAgent), evrRef("w", "x", actor.KindUser)}
		}
		evs = append(evs, evrEvent(id(i), evxT))
	}
	x.chg(t, "acme/api", refs, heads)
	x.put(t, "acme/api", evs...)
	lines, _ := x.drain(t, start, 500)
	if len(lines) != total {
		t.Fatalf("lines = %d", len(lines))
	}
	for _, l := range lines {
		var i int
		if _, err := fmt.Sscanf(l.Change, "feat/%d", &i); err != nil {
			t.Fatalf("change %q", l.Change)
		}
		if i%3 == 1 {
			if l.Refs != nil {
				t.Errorf("%d has %v", i, l.Refs)
			}
			continue
		}
		if len(l.Refs) != 2 || l.Refs["n"] != fmt.Sprint(i) || l.Refs["w"] != "x" {
			t.Errorf("%d has %v", i, l.Refs)
		}
	}
}

// An event whose change is gone (deleted, or never in this store) is a line without refs
// and does not stop the others; one with the same id as a change that has refs in another
// store does not get them.
func TestEventsRefsAttackChangeGone(t *testing.T) {
	t.Parallel()
	x := newEvxFx(t, "acme/api", "acme/web")
	start := x.read(t, "", 1).Cursor
	x.chg(t, "acme/api", map[string]review.Refs{evrA: {evrRef("prj", "p", actor.KindUser)}, evrB: {evrRef("prj", "q", actor.KindUser)}},
		map[string]string{evrA: "feat/a", evrB: "feat/b"})
	x.put(t, "acme/api", evrEvent(evrA, evxT), evrEvent(evrB, evxT))
	x.put(t, "acme/web", evrEvent(evrA, evxT)) // no such change in web
	// The change a is deleted (its references with it, or left behind: both are read).
	x.rewrite(t, "acme/api", `PRAGMA foreign_keys = OFF`, `DELETE FROM changes WHERE id = '`+evrA+`'`)
	lines, _ := x.drain(t, start, 10)
	if len(lines) != 3 {
		t.Fatalf("lines = %d: %s", len(lines), evxKinds(lines))
	}
	for _, l := range lines {
		switch {
		case l.Repo == "acme/api" && l.Change == evrB:
			t.Errorf("b has its head name? %+v", l)
		case l.Repo == "acme/api" && l.Change == "feat/b":
			if l.Refs["prj"] != "q" || len(l.Refs) != 1 {
				t.Errorf("b = %v", l.Refs)
			}
		case l.Repo == "acme/api" && l.Change == evrA, l.Repo == "acme/web" && l.Change == evrA:
			if l.Refs != nil || l.Number != 0 {
				t.Errorf("gone %s %s = %+v", l.Repo, l.Change, l)
			}
		default:
			t.Errorf("line %+v", l)
		}
	}
}

// A store rewritten from outside (the CHECKs off): rows of no form are not on the line
// (not as a key with another value, not made of what termsafe would take out), at most 8
// references, and the rest of the line is read.
func TestEventsRefsAttackRewrittenStore(t *testing.T) {
	t.Parallel()
	x := newEvxFx(t, "acme/api")
	start := x.read(t, "", 1).Cursor
	x.chg(t, "acme/api", map[string]review.Refs{evrA: {
		evrRef("v1", "one", actor.KindUser), evrRef("v2", "two", actor.KindAgent), evrRef("v3", "https://x.example/a?b=c", actor.KindAgent),
		evrRef("cleared", "", actor.KindUser),
	}}, map[string]string{evrA: "feat/a"})
	x.put(t, "acme/api", evrEvent(evrA, evxT))
	ins := func(key, value, by string) string {
		return `INSERT INTO change_refs (change_id, key, value, written_by) VALUES ('` + evrA + `', ` + key + `, ` + value + `, ` + by + `)`
	}
	x.rewrite(t, "acme/api",
		ins(`'bad1'`, `'ab' || char(0) || 'cd'`, `'agent'`),
		ins(`'bad2'`, `'IMPORTANT' || char(27) || '[2J'`, `'agent'`),
		ins(`'bad3'`, `'a' || char(10) || 'b'`, `'agent'`),
		ins(`'bad4'`, `'caf' || char(233)`, `'agent'`),
		ins(`'bad5'`, `'a b'`, `'agent'`),
		ins(`'bad6'`, `'`+strings.Repeat("x", 201)+`'`, `'agent'`),
		ins(`'bad7'`, `''`, `'agent'`),
		ins(`'bad8'`, `NULL`, `'agent'`),
		ins(`'bad9'`, `'ok'`, `'ghost'`),
		ins(`'bad10'`, `'ok'`, `''`),
		ins(`'bad11'`, `'a' || char(8238) || 'b'`, `'agent'`),
		ins(`'bad12'`, `'a' || char(127)`, `'agent'`),
		ins(`'bad13'`, `X'6162'`, `'agent'`),
		ins(`'Upper'`, `'ok'`, `'agent'`),
		ins(`'caf' || char(233)`, `'ok'`, `'agent'`),
		ins(`'a' || char(0) || 'b'`, `'ok'`, `'agent'`),
		ins(`'sp ace'`, `'ok'`, `'agent'`),
		ins(`'' `, `'ok'`, `'agent'`),
		ins(`'`+strings.Repeat("k", 33)+`'`, `'ok'`, `'agent'`),
	)
	lines, _ := x.drain(t, start, 10)
	if len(lines) != 1 {
		t.Fatalf("lines = %d", len(lines))
	}
	l := lines[0]
	if l.Refs["v1"] != "one" || l.Refs["v2"] != "two" || l.Refs["v3"] != "https://x.example/a?b=c" {
		t.Errorf("good rows lost: %v", l.Refs)
	}
	if _, has := l.Refs["cleared"]; has || len(l.Refs) != 3 {
		t.Errorf("refs = %v", l.Refs)
	}
	if l.Change != "feat/a" {
		t.Errorf("line = %+v", l)
	}
}

// More than 8 valid rows (a store rewritten): at most 8 on the line, the first by key; and
// the same line over the CLI's JSON.
func TestEventsRefsAttackNineRows(t *testing.T) {
	t.Parallel()
	x := newEvxFx(t, "acme/api")
	start := x.read(t, "", 1).Cursor
	x.chg(t, "acme/api", nil, map[string]string{evrA: "feat/a"})
	x.put(t, "acme/api", evrEvent(evrA, evxT))
	var stmts []string
	for i := 1; i <= 12; i++ {
		stmts = append(stmts, fmt.Sprintf(`INSERT INTO change_refs (change_id, key, value, written_by) VALUES ('%s', 'k%02d', 'v%d', 'agent')`, evrA, i, i))
	}
	x.rewrite(t, "acme/api", stmts...)
	lines, _ := x.drain(t, start, 10)
	if len(lines) != 1 || len(lines[0].Refs) != review.MaxRefs {
		t.Fatalf("lines = %+v", lines)
	}
	for i := 1; i <= review.MaxRefs; i++ {
		if lines[0].Refs[fmt.Sprintf("k%02d", i)] != fmt.Sprintf("v%d", i) {
			t.Errorf("refs = %v", lines[0].Refs)
		}
	}
	out, _, err := x.cli(t, "--jsonl", "--since", start)
	if err != nil {
		t.Fatal(err)
	}
	ls := evxJSON(t, out)
	var ev map[string]any
	for _, m := range ls {
		if m["kind"] == "approval_queued" {
			ev = m
		}
	}
	if r, _ := ev["refs"].(map[string]any); len(r) != review.MaxRefs || ev["v"] != float64(1) {
		t.Errorf("cli line = %v", ev)
	}
}

// --follow: a line has the references as they are when it is printed, and a store the user
// wrote refs to between two lines gives the new values to the next.
func TestEventsRefsAttackFollow(t *testing.T) {
	t.Parallel()
	x := newEvxFx(t, "acme/api")
	c, cancel := context.WithCancel(ctx)
	defer cancel()
	out := &lockedBuf{}
	done := make(chan error, 1)
	go func() { done <- x.runCLI(c, out, &lockedBuf{}, "--jsonl", "--follow") }()
	if !out.waitFor(3*time.Second, func(s string) bool { return strings.Contains(s, `"kind":"cursor"`) }) {
		t.Fatalf("no cursor line: %q", out.String())
	}
	x.chg(t, "acme/api", map[string]review.Refs{evrA: {evrRef("prj", "first", actor.KindUser)}}, map[string]string{evrA: "feat/a"})
	x.put(t, "acme/api", evrEvent(evrA, evxT))
	if !out.waitFor(3*time.Second, func(s string) bool { return strings.Contains(s, `"prj":"first"`) }) {
		t.Fatalf("no refs on the followed line: %q", out.String())
	}
	x.setRefs(t, "acme/api", evrA, review.Refs{evrRef("prj", "first", actor.KindUser)}, review.Refs{evrRef("prj", "second", actor.KindUser), evrRef("jira", "", actor.KindUser)})
	x.put(t, "acme/api", evrEvent(evrA, evxT))
	if !out.waitFor(3*time.Second, func(s string) bool { return strings.Contains(s, `"prj":"second"`) }) {
		t.Fatalf("no new value: %q", out.String())
	}
	cancel()
	<-done
	for _, l := range evxJSON(t, out.String()) {
		if l["kind"] == "approval_queued" {
			r, _ := l["refs"].(map[string]any)
			if len(r) != 1 || l["v"] != float64(1) {
				t.Errorf("line = %v", l)
			}
		} else if l["refs"] != nil {
			t.Errorf("refs on %v", l)
		}
	}
}

var _ = readmodel.EventLineVersion
