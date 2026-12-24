//go:build unix

package wire

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/await"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// Attacks on `yugao events` and list_events's reader on real stores (#197, openspec/changes/
// archive/2026-12-17-external-tools tasks.md 2.7): events written through store.Tx.AddEvent, stores made again,
// deleted from, restored, made unreadable, and forged by whoever can write .git.

const evxChg = "chg_01J0000000000000000000AAAA"

var evxT = time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)

func evxQueued(at time.Time) review.Event {
	return review.Event{At: at, Kind: review.EventApprovalQueued, ChangeID: evxChg, Approval: review.EventPublishPR, By: review.EventByUser}
}

func evxHanded(at time.Time) review.Event {
	return review.Event{At: at, Kind: review.EventThreadHanded, ChangeID: evxChg, Count: 2, By: review.EventByUser}
}

// evxFx is a folder (outside) with repositories registered in it, each with a store.
type evxFx struct {
	outside string
	dirs    map[string]string // scope → repository
	envFor  env.Env
}

func newEvxFx(t *testing.T, scopes ...string) *evxFx {
	t.Helper()
	x := &evxFx{outside: filepath.Join(t.TempDir(), "outside"), dirs: map[string]string{}, envFor: tenv(t)}
	if err := os.MkdirAll(x.outside, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, s := range scopes {
		x.repo(t, s)
	}
	return x
}

// repo makes a repository with a store and registers it as scope.
func (x *evxFx) repo(t *testing.T, scope string) string {
	t.Helper()
	dir := filepath.Join(filepath.Dir(x.outside), strings.ReplaceAll(scope, "/", "_"))
	mkRepo(t, dir)
	newStore(t, dir)
	x.register(t, scope, dir)
	x.dirs[scope] = dir
	return dir
}

func (x *evxFx) register(t *testing.T, scope, dir string) {
	t.Helper()
	reg := workspace.NewRegistry(xdg.ConfigDir(tenv(t)), tget(t, "HOME"))
	if err := reg.Add(workspace.Entry{GitHub: scope, Path: dir}, false); err != nil {
		t.Fatal(err)
	}
}

func evxDB(dir string) string { return filepath.Join(dir, ".git", "yugao", "yugao.db") }

// put writes events to scope's store through the store's own writer.
func (x *evxFx) put(t *testing.T, scope string, evs ...review.Event) {
	t.Helper()
	s, err := store.Open(ctx, evxDB(x.dirs[scope]))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Update(ctx, func(tx *store.Tx) error {
		for _, e := range evs {
			if err := tx.AddEvent(e); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// sql runs q on scope's store as anyone who can write .git would.
func (x *evxFx) sql(t *testing.T, scope, q string, args ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+evxDB(x.dirs[scope])+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func (x *evxFx) open(t *testing.T) *app.Events {
	t.Helper()
	ev, err := OpenEvents(ctx, x.outside, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func (x *evxFx) read(t *testing.T, since string, limit int) app.EventPage {
	t.Helper()
	p, err := x.open(t).Read(ctx, since, limit)
	if err != nil {
		t.Fatalf("read %q: %v", since, err)
	}
	return p
}

// drain reads in pages of limit until there is no more, at most 200 pages.
func (x *evxFx) drain(t *testing.T, since string, limit int) (lines []readmodel.EventLine, cursor string) {
	t.Helper()
	cursor = since
	for i := 0; ; i++ {
		if i > 200 {
			t.Fatal("200 pages and still more: a loop")
		}
		p := x.read(t, cursor, limit)
		lines = append(lines, p.Lines...)
		cursor = p.Cursor
		if !p.More {
			return lines, cursor
		}
	}
}

func evxKinds(ls []readmodel.EventLine) string {
	var out []string
	for _, l := range ls {
		out = append(out, l.Repo+":"+l.Kind)
	}
	return strings.Join(out, ",")
}

func evxSeqs(t *testing.T, cursor string) map[string]int64 {
	t.Helper()
	c, err := readmodel.ParseCursor(cursor)
	if err != nil {
		t.Fatalf("cursor %q: %v", cursor, err)
	}
	out := map[string]int64{}
	for k, p := range c {
		out[k] = p.Seq
	}
	return out
}

// evxCLI runs `yugao events args...` and returns what it printed.
func (x *evxFx) cli(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	var o, e bytes.Buffer
	err = x.runCLI(ctx, &o, &e, args...)
	return o.String(), e.String(), err
}

func (x *evxFx) runCLI(c context.Context, out, errOut interface{ Write([]byte) (int, error) }, args ...string) error {
	cmd := cli.EventsCommandWithReviews(func(c context.Context) (*app.Events, error) {
		return OpenEvents(c, x.outside, WithEnv(x.envFor))
	}, nil)
	cmd.SetArgs(args)
	cmd.SetOut(out)
	cmd.SetErr(errOut)
	return cmd.ExecuteContext(c)
}

func evxJSON(t *testing.T, out string) []map[string]any {
	t.Helper()
	var ls []map[string]any
	for _, ln := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		if ln == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(ln), &m); err != nil {
			t.Fatalf("not JSON: %q", ln)
		}
		ls = append(ls, m)
	}
	return ls
}

// 1. The first call prints the cursor of now and nothing else; the cursor given back
// prints nothing; an event after it comes once.
func TestEventsAttackFirstCallIsOneCursorLine(t *testing.T) {
	t.Parallel()
	x := newEvxFx(t, "acme/api", "acme/web")
	x.envFor = tenv(t)
	for range 30 {
		x.put(t, "acme/api", evxQueued(evxT))
	}
	x.put(t, "acme/web", evxHanded(evxT))
	out, errOut, err := x.cli(t, "--jsonl")
	if err != nil || errOut != "" {
		t.Fatalf("first: %v %q", err, errOut)
	}
	ls := evxJSON(t, out)
	if len(ls) != 1 || ls[0]["kind"] != "cursor" || ls[0]["v"] != float64(1) {
		t.Fatalf("first call printed %q", out)
	}
	for _, f := range []string{"repo", "change", "at", "count", "by", "summary", "approval"} {
		if _, ok := ls[0][f]; ok {
			t.Errorf("a cursor line has %s: %v", f, ls[0])
		}
	}
	cur := ls[0]["cursor"].(string)
	seqs := evxSeqs(t, cur)
	if len(seqs) != 2 || seqs[readmodel.EventKey("acme/api")] != 30 || seqs[readmodel.EventKey("acme/web")] != 1 {
		t.Fatalf("cursor %q = %v", cur, seqs)
	}
	if out, _, err := x.cli(t, "--jsonl", "--since", cur); err != nil || out != "" {
		t.Fatalf("since the cursor of now printed %q, %v", out, err)
	}
	x.put(t, "acme/web", evxQueued(evxT.Add(time.Second)))
	out, _, err = x.cli(t, "--jsonl", "--since", cur)
	ls = evxJSON(t, out)
	if err != nil || len(ls) != 1 || ls[0]["kind"] != "approval_queued" || ls[0]["repo"] != "acme/web" {
		t.Fatalf("one event: %q %v", out, err)
	}
	// The line's cursor is the end: nothing after it.
	if out, _, _ := x.cli(t, "--jsonl", "--since", ls[0]["cursor"].(string)); out != "" {
		t.Errorf("after the last line printed %q", out)
	}
}

// 2. Two stores, the same second, a clock that went back: in the order of seq within a
// store, by at then key between, in pages of 1 with nothing lost or twice.
func TestEventsAttackMergeInPagesOfOne(t *testing.T) {
	t.Parallel()
	x := newEvxFx(t, "acme/api", "acme/web")
	p0 := x.read(t, "", 500)
	// api: seq 1 at 10:00, seq 2 at 09:00 (the clock went back), seq 3 at 10:05.
	x.put(t, "acme/api", evxQueued(evxT.Add(time.Hour)), evxHanded(evxT), evxQueued(evxT.Add(65*time.Minute)))
	// web: two in the same second as api's first.
	x.put(t, "acme/web", evxHanded(evxT.Add(time.Hour)), evxQueued(evxT.Add(time.Hour)))
	lines, cur := x.drain(t, p0.Cursor, 1)
	if len(lines) != 5 {
		t.Fatalf("lines = %s", evxKinds(lines))
	}
	var api []string
	for _, l := range lines {
		if l.Repo == "acme/api" {
			api = append(api, l.Kind)
		}
	}
	if strings.Join(api, ",") != "approval_queued,thread_handed,approval_queued" {
		t.Errorf("api's order = %v", api)
	}
	// The same pages of 500 give the same lines in the same order.
	big, cur2 := x.drain(t, p0.Cursor, 500)
	if evxKinds(big) != evxKinds(lines) || cur != cur2 {
		t.Errorf("pages of 1: %s %s\npages of 500: %s %s", evxKinds(lines), cur, evxKinds(big), cur2)
	}
	seen := map[string]bool{}
	for _, l := range lines {
		if seen[l.Cursor] {
			t.Errorf("a cursor twice: %s", l.Cursor)
		}
		seen[l.Cursor] = true
	}
	// Reading from the middle of a same-second pair loses nothing and repeats nothing.
	for i, l := range lines {
		rest, _ := x.drain(t, l.Cursor, 2)
		if evxKinds(rest) != evxKinds(lines[i+1:]) {
			t.Errorf("after line %d: %s, want %s", i, evxKinds(rest), evxKinds(lines[i+1:]))
		}
	}
}

// 3. The store made again, deleted from between, and restored from a copy: a gap with its
// cursor, the store read again from where it can be, not again and again.
func TestEventsAttackGaps(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		do   func(t *testing.T, x *evxFx, snap []byte)
		want string
	}{
		{"made again", func(t *testing.T, x *evxFx, _ []byte) {
			x.sql(t, "acme/api", `UPDATE event_meta SET epoch='ffffffffffff'; DELETE FROM events; DELETE FROM sqlite_sequence WHERE name='events'`)
			x.put(t, "acme/api", evxQueued(evxT), evxHanded(evxT))
		}, "acme/api:gap,acme/api:approval_queued,acme/api:thread_handed"},
		{"deleted between", func(t *testing.T, x *evxFx, _ []byte) {
			x.put(t, "acme/api", evxQueued(evxT), evxQueued(evxT), evxQueued(evxT), evxQueued(evxT))
			x.sql(t, "acme/api", `DELETE FROM events WHERE seq <= 4`)
		}, "acme/api:gap,acme/api:approval_queued,acme/api:approval_queued,acme/api:approval_queued"},
		{"all deleted", func(t *testing.T, x *evxFx, _ []byte) {
			x.put(t, "acme/api", evxQueued(evxT), evxQueued(evxT))
			x.sql(t, "acme/api", `DELETE FROM events`)
		}, "acme/api:gap"},
		{"restored from a copy", func(t *testing.T, x *evxFx, snap []byte) {
			if err := os.WriteFile(evxDB(x.dirs["acme/api"])+".new", snap, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(evxDB(x.dirs["acme/api"])+".new", evxDB(x.dirs["acme/api"])); err != nil {
				t.Fatal(err)
			}
		}, "acme/api:gap,acme/api:approval_queued"},
	} {
		t.Run(c.name, func(t *testing.T) {
			x := newEvxFx(t, "acme/api", "acme/web")
			x.put(t, "acme/api", evxQueued(evxT))
			snap, err := os.ReadFile(evxDB(x.dirs["acme/api"]))
			if err != nil {
				t.Fatal(err)
			}
			x.put(t, "acme/api", evxQueued(evxT), evxQueued(evxT))
			p0 := x.read(t, "", 500)
			c.do(t, x, snap)
			lines, cur := x.drain(t, p0.Cursor, 500)
			if got := evxKinds(lines); got != c.want {
				t.Fatalf("got %s, want %s", got, c.want)
			}
			if lines[0].Cursor == "" || lines[0].Cursor == p0.Cursor || lines[0].At == "" {
				t.Errorf("the gap line = %+v", lines[0])
			}
			if again, _ := x.drain(t, cur, 500); len(again) != 0 {
				t.Errorf("a gap again: %s", evxKinds(again))
			}
			// web is untouched by api's gap.
			if lines2, _ := x.drain(t, cur, 1); len(lines2) != 0 {
				t.Errorf("pages of 1 again: %s", evxKinds(lines2))
			}
		})
	}
}

// 4. A store registered later: no events 0 lines but the cursor moves to its end (a cursor
// line), and the cursor kept reads what comes next.
func TestEventsAttackRegisteredLater(t *testing.T) {
	t.Parallel()
	x := newEvxFx(t, "acme/api")
	x.envFor = tenv(t)
	p0 := x.read(t, "", 500)
	x.repo(t, "acme/late")
	x.put(t, "acme/late", evxQueued(evxT), evxQueued(evxT)) // its past
	out, _, err := x.cli(t, "--jsonl", "--since", p0.Cursor)
	ls := evxJSON(t, out)
	if err != nil || len(ls) != 1 || ls[0]["kind"] != "cursor" {
		t.Fatalf("registered later: %q %v", out, err)
	}
	cur := ls[0]["cursor"].(string)
	if s := evxSeqs(t, cur); len(s) != 2 || s[readmodel.EventKey("acme/late")] != 2 {
		t.Fatalf("cursor %q = %v", cur, s)
	}
	x.put(t, "acme/late", evxHanded(evxT))
	lines, _ := x.drain(t, cur, 500)
	if evxKinds(lines) != "acme/late:thread_handed" {
		t.Fatalf("next = %s", evxKinds(lines))
	}
}

// 5. A store that cannot be read (another version, sends elsewhere than registered, no
// epoch) is told and its position carried, never dropped; it reads on when it can.
func TestEventsAttackUnreadableCarriesPosition(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name         string
		break_, mend string
	}{
		{"another version", `PRAGMA user_version = 9999`, `PRAGMA user_version = %d`},
		{"repo_meta elsewhere", `INSERT OR REPLACE INTO repo_meta (id, owner, name, updated_at) VALUES (1, 'evil', 'elsewhere', '2026-12-16T00:00:00Z')`,
			`DELETE FROM repo_meta`},
		{"no epoch", `UPDATE event_meta SET epoch='ZZZZZZZZZZZZ'`, `UPDATE event_meta SET epoch='%s'`},
	} {
		t.Run(c.name, func(t *testing.T) {
			x := newEvxFx(t, "acme/api", "acme/web")
			x.put(t, "acme/api", evxQueued(evxT))
			x.put(t, "acme/web", evxQueued(evxT))
			p0 := x.read(t, "", 500)
			var version int
			var epoch string
			{
				db, err := sql.Open("sqlite", "file:"+evxDB(x.dirs["acme/api"]))
				if err != nil {
					t.Fatal(err)
				}
				db.QueryRow(`PRAGMA user_version`).Scan(&version)
				db.QueryRow(`SELECT epoch FROM event_meta`).Scan(&epoch)
				db.Close()
			}
			x.sql(t, "acme/api", c.break_)
			x.put2(t, c.name, "acme/web")
			p1 := x.read(t, p0.Cursor, 500)
			if len(p1.Notes) == 0 {
				t.Errorf("no note about the store not read")
			}
			if evxKinds(p1.Lines) != "acme/web:thread_handed" {
				t.Fatalf("web's line = %s", evxKinds(p1.Lines))
			}
			seqs := evxSeqs(t, p1.Cursor)
			if got := seqs[readmodel.EventKey("acme/api")]; got != 1 {
				t.Fatalf("api's position not carried: %v", seqs)
			}
			for _, n := range p1.Notes {
				s := n.String()
				for _, bad := range []string{x.dirs["acme/api"], "evil", "elsewhere", os.TempDir()} {
					if strings.Contains(s, bad) {
						t.Errorf("the note shows %q: %q", bad, s)
					}
				}
			}
			mend := c.mend
			switch c.name {
			case "another version":
				mend = strings.Replace(mend, "%d", itoa(version), 1)
			case "no epoch":
				mend = strings.Replace(mend, "%s", epoch, 1)
			}
			x.sql(t, "acme/api", mend)
			x.put(t, "acme/api", evxHanded(evxT))
			lines, _ := x.drain(t, p1.Cursor, 500)
			if evxKinds(lines) != "acme/api:thread_handed" {
				t.Errorf("after it can be read: %s", evxKinds(lines))
			}
		})
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// put2 writes one thread_handed to scope (a helper that keeps the table above short).
func (x *evxFx) put2(t *testing.T, _ string, scope string) {
	t.Helper()
	x.put(t, scope, evxHanded(evxT))
}

// 6. Stores whose numbers lie: sqlite_sequence larger or smaller than the rows, rows that do
// not read as events. Nothing loops, and what is real is not lost.
func TestEventsAttackForgedSequence(t *testing.T) {
	t.Parallel()
	t.Run("sequence larger than the rows", func(t *testing.T) {
		x := newEvxFx(t, "acme/api")
		x.put(t, "acme/api", evxQueued(evxT), evxQueued(evxT), evxQueued(evxT))
		p0 := x.read(t, "", 500) // seq 3
		x.sql(t, "acme/api", `UPDATE sqlite_sequence SET seq = 1000000 WHERE name='events'`)
		if lines, _ := x.drain(t, p0.Cursor, 500); len(lines) != 0 {
			t.Fatalf("a larger sequence made lines: %s", evxKinds(lines))
		}
		// A store new to the cursor is read from its (forged) end; what comes after is real.
		x.put(t, "acme/api", evxHanded(evxT))
		lines, cur := x.drain(t, p0.Cursor, 500)
		if evxKinds(lines) != "acme/api:thread_handed" {
			t.Fatalf("after the forged sequence: %s", evxKinds(lines))
		}
		if again, _ := x.drain(t, cur, 500); len(again) != 0 {
			t.Errorf("again: %s", evxKinds(again))
		}
		if first := x.read(t, "", 500); len(first.Lines) != 0 || evxSeqs(t, first.Cursor)[readmodel.EventKey("acme/api")] < 1000000 {
			t.Errorf("first call = %+v", first)
		}
	})
	t.Run("sequence smaller than the rows", func(t *testing.T) {
		// BUG probe: the greatest seq is read from sqlite_sequence, so a cursor at the real
		// last row (3) is "past the greatest seq" (1) and is told as a gap on every read,
		// with the events read again.
		x := newEvxFx(t, "acme/api")
		x.put(t, "acme/api", evxQueued(evxT), evxQueued(evxT), evxQueued(evxT))
		p0 := x.read(t, "", 500)
		x.sql(t, "acme/api", `UPDATE sqlite_sequence SET seq = 1 WHERE name='events'`)
		p1 := x.read(t, p0.Cursor, 500)
		for _, l := range p1.Lines {
			if l.Kind == readmodel.EventKindGap {
				t.Errorf("a store whose sqlite_sequence is smaller than its rows is a gap at every read: %s", evxKinds(p1.Lines))
			}
		}
		p2 := x.read(t, p1.Cursor, 500)
		if len(p2.Lines) != 0 {
			t.Errorf("the second read after it: %s (lines repeat)", evxKinds(p2.Lines))
		}
	})
	t.Run("rows that do not read", func(t *testing.T) {
		x := newEvxFx(t, "acme/api")
		p0 := x.read(t, "", 500)
		x.put(t, "acme/api", evxQueued(evxT))
		// Seven rows of a store written by someone else: a change id that is not one, a time
		// that is not, a count that is text.
		for range 3 {
			x.sql(t, "acme/api", `INSERT INTO events (at, kind, change_id, count, by) VALUES ('2026-12-16T09:00:00Z','thread_handed','not-an-id',1,'user')`)
		}
		for range 2 {
			x.sql(t, "acme/api", `INSERT INTO events (at, kind, change_id, count, by) VALUES ('yesterday','thread_handed','`+evxChg+`',1,'user')`)
		}
		for range 2 {
			x.sql(t, "acme/api", `INSERT INTO events (at, kind, change_id, request, request_kind, count, by) VALUES ('2026-12-16T09:00:00Z','agent_request','`+evxChg+`','req_bad id','fix',1,'user')`)
		}
		x.put(t, "acme/api", evxHanded(evxT))
		for _, limit := range []int{1, 2, 3, 500} {
			lines, cur := x.drain(t, p0.Cursor, limit)
			if evxKinds(lines) != "acme/api:approval_queued,acme/api:thread_handed" {
				t.Errorf("limit %d: %s", limit, evxKinds(lines))
			}
			if s := evxSeqs(t, cur)[readmodel.EventKey("acme/api")]; s != 9 {
				t.Errorf("limit %d: ended at seq %d, want 9", limit, s)
			}
		}
		// Only broken rows after the cursor: the cursor goes past them, without a line.
		x2 := newEvxFx(t, "acme/web")
		q0 := x2.read(t, "", 500)
		for range 5 {
			x2.sql(t, "acme/web", `INSERT INTO events (at, kind, change_id, count, by) VALUES ('2026-12-16T09:00:00Z','thread_handed','x',1,'user')`)
		}
		lines, cur := x2.drain(t, q0.Cursor, 2)
		if len(lines) != 0 || evxSeqs(t, cur)[readmodel.EventKey("acme/web")] != 5 {
			t.Errorf("only broken rows: %s %v", evxKinds(lines), evxSeqs(t, cur))
		}
	})
}

// 7. A cursor not of the form is refused before anything is read: exit code 2, nothing
// printed.
func TestEventsAttackBadSince(t *testing.T) {
	t.Parallel()
	x := newEvxFx(t, "acme/api")
	x.envFor = tenv(t)
	x.put(t, "acme/api", evxQueued(evxT))
	key := readmodel.EventKey("acme/api")
	for _, since := range []string{
		"..", "../x", "/", "e1_/", "e1_..", "e1_/etc/passwd", "x1_" + key + ".0123456789ab.1", "E1_" + key + ".0123456789ab.1",
		"e1_" + strings.Repeat("a", 8<<10), "e1_" + key + "." + "0123456789a" + ".1", "e1_" + key + "." + "0123456789abc" + ".1",
		"e1_" + key + ".0123456789ab.01", "e1_" + key + ".0123456789ab.-1", "e1_" + key + ".0123456789ab.9223372036854775808",
		"e1_" + key + ".0123456789ab.1_" + key + ".0123456789ab.2", "e1_" + key + ".0123456789AB.1", "e1_" + key + ".0123456789ab",
		"e1_" + key + ".0123456789ab.1\n", "e1_" + key + ".0123456789ab.1 ", "e1_\x00", "e1_" + "zzzzzzzz" + ".0123456789ab.1",
	} {
		out, errOut, err := x.cli(t, "--jsonl", "--since", since)
		var ee *cli.ExitError
		if !errors.As(err, &ee) || ee.Code != cli.ExitUsage || strings.Contains(out, `"kind"`) {
			t.Errorf("since %.30q: out %q err %v (%v)", since, out, err, errOut)
		}
		if _, err := x.open(t).Read(ctx, since, 10); err == nil {
			t.Errorf("Read took since %.30q", since)
		} else {
			var ie *app.InputError
			if !errors.As(err, &ie) || ie.Field != "since" {
				t.Errorf("since %.30q: %v is not an input error of since", since, err)
			}
			if strings.Contains(err.Error(), "passwd") {
				t.Errorf("the error shows the input: %v", err)
			}
		}
	}
	// A key of a store that is not registered is dropped from the cursor (not a path).
	out, _, err := x.cli(t, "--jsonl", "--since", "e1_deadbeef.0123456789ab.5_"+key+".0123456789ab.1")
	ls := evxJSON(t, out)
	if err != nil || len(ls) == 0 {
		t.Fatalf("a key not registered: %q %v", out, err)
	}
	if last := ls[len(ls)-1]; strings.Contains(last["cursor"].(string), "deadbeef") {
		t.Errorf("the cursor keeps a store that is not registered: %v", last)
	}
	// Without --jsonl: usage.
	if _, _, err := x.cli(t); err == nil {
		t.Error("no --jsonl taken")
	}
}

// lockedBuf is a writer the test reads while the command writes.
type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func (l *lockedBuf) waitFor(d time.Duration, ok func(s string) bool) bool {
	end := time.Now().Add(d)
	await.Poll(func() bool { return ok(l.String()) || time.Now().After(end) })
	return ok(l.String())
}

// 8. --follow: an event written while it runs is printed within 2 seconds; a store made again
// or restored while it runs is told as a gap; stopping it is exit code 0.
func TestEventsAttackFollow(t *testing.T) {
	t.Parallel()
	x := newEvxFx(t, "acme/api", "acme/web")
	x.envFor = tenv(t)
	x.put(t, "acme/api", evxQueued(evxT))
	snap, err := os.ReadFile(evxDB(x.dirs["acme/api"]))
	if err != nil {
		t.Fatal(err)
	}
	x.put(t, "acme/api", evxQueued(evxT), evxQueued(evxT))
	c, cancel := context.WithCancel(ctx)
	defer cancel()
	out := &lockedBuf{}
	done := make(chan error, 1)
	go func() { done <- x.runCLI(c, out, &lockedBuf{}, "--jsonl", "--follow") }()
	if !out.waitFor(3*time.Second, func(s string) bool { return strings.Contains(s, `"kind":"cursor"`) }) {
		t.Fatalf("no cursor line: %q", out.String())
	}
	n := len(evxJSON(t, out.String()))
	start := time.Now()
	x.put(t, "acme/web", evxHanded(evxT))
	if !out.waitFor(2*time.Second, func(s string) bool { return strings.Contains(s, `"thread_handed"`) }) {
		t.Fatalf("no line within 2 seconds (%v): %q", time.Since(start), out.String())
	}
	ls := evxJSON(t, out.String())
	if len(ls) != n+1 || ls[n]["repo"] != "acme/web" {
		t.Fatalf("lines = %v", ls)
	}
	// The file replaced by an older copy of it while the follow keeps it open.
	if err := os.WriteFile(evxDB(x.dirs["acme/api"])+".new", snap, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(evxDB(x.dirs["acme/api"])+".new", evxDB(x.dirs["acme/api"])); err != nil {
		t.Fatal(err)
	}
	if !out.waitFor(4*time.Second, func(s string) bool { return strings.Contains(s, `"kind":"gap"`) }) {
		t.Fatalf("no gap after the store was restored: %q", out.String())
	}
	x.put(t, "acme/api", evxQueued(evxT))
	if !out.waitFor(3*time.Second, func(s string) bool { return strings.Count(s, `"approval_queued"`) >= 1 }) {
		t.Fatalf("no line after the gap: %q", out.String())
	}
	// A store registered while it runs is picked up within the reload (10 seconds); not
	// waited for here. Stopping is 0.
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("stopped: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("did not stop")
	}
	// Every line is whole JSON of the form.
	for _, l := range evxJSON(t, out.String()) {
		if l["v"] != float64(1) || l["cursor"] == "" {
			t.Errorf("line = %v", l)
		}
	}
}

// brokenPipe is an output whose reader has gone.
type brokenPipe struct{ n *int }

func (b brokenPipe) Write([]byte) (int, error) {
	*b.n++
	return 0, &os.PathError{Op: "write", Path: "/dev/stdout", Err: syscall.EPIPE}
}

// 9. The output closed (EPIPE) ends it with 0, with and without --follow, and does not
// go on writing.
func TestEventsAttackClosedOutput(t *testing.T) {
	t.Parallel()
	x := newEvxFx(t, "acme/api")
	x.envFor = tenv(t)
	x.put(t, "acme/api", evxQueued(evxT), evxQueued(evxT))
	for _, args := range [][]string{{"--jsonl"}, {"--jsonl", "--follow"}, {"--jsonl", "--since", "e1_"}, {"--jsonl", "--follow", "--since", "e1_"}} {
		c, cancel := context.WithTimeout(ctx, 5*time.Second)
		var n int
		done := make(chan error, 1)
		go func() { done <- x.runCLI(c, brokenPipe{&n}, &bytes.Buffer{}, args...) }()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("%v: closed output = %v, want exit 0", args, err)
			}
			if n != 1 {
				t.Errorf("%v: %d writes after the first failed", args, n)
			}
		case <-time.After(4 * time.Second):
			t.Errorf("%v: still running with the output closed", args)
		}
		cancel()
	}
}

// 10. Nothing is made, migrated or written: a repository with no store gets none, an older
// store is not migrated, a folder's files stay as they were.
func TestEventsAttackMakesAndMovesNothing(t *testing.T) {
	t.Parallel()
	x := newEvxFx(t, "acme/api")
	x.envFor = tenv(t)
	x.put(t, "acme/api", evxQueued(evxT))
	empty := filepath.Join(filepath.Dir(x.outside), "empty")
	mkRepo(t, empty)
	x.register(t, "acme/empty", empty)
	older := x.repo(t, "acme/older")
	x.sql(t, "acme/older", `PRAGMA user_version = 3`)
	dbOf := func(d string) []byte {
		b, err := os.ReadFile(evxDB(d))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	beforeOlder, beforeAPI := dbOf(older), dbOf(x.dirs["acme/api"])
	beforeEmpty := fileSums(t, filepath.Join(empty, ".git"))
	p0 := x.read(t, "", 500)
	x.put(t, "acme/api", evxHanded(evxT))
	beforeAPI = dbOf(x.dirs["acme/api"])
	for _, args := range [][]string{{"--jsonl"}, {"--jsonl", "--since", p0.Cursor}} {
		if _, _, err := x.cli(t, args...); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(dbOf(older), beforeOlder) {
		t.Error("the older store changed")
	}
	if !bytes.Equal(dbOf(x.dirs["acme/api"]), beforeAPI) {
		t.Error("the store of acme/api was written")
	}
	if fileSums(t, filepath.Join(empty, ".git")) != beforeEmpty {
		t.Error(".git of the repository without a store changed")
	}
	if _, err := os.Lstat(filepath.Join(empty, ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf(".git/yugao made: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(older, ".git", "yugao", "backups")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a backup of the older store made (migrated?): %v", err)
	}
	var v int
	db, err := sql.Open("sqlite", "file:"+evxDB(older))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != 3 {
		t.Errorf("older store's version = %d, %v", v, err)
	}
	// What is told of the two is words of a fixed set: no path.
	_, errOut, _ := x.cli(t, "--jsonl")
	for _, bad := range []string{empty, older, tget(t, "HOME"), x.outside, os.TempDir()} {
		if bad != "" && strings.Contains(errOut, bad) {
			t.Errorf("standard error shows %q: %s", bad, errOut)
		}
	}
	if !strings.Contains(errOut, "acme/empty") || !strings.Contains(errOut, "acme/older") {
		t.Errorf("the stores not read are not told: %q", errOut)
	}
}

// 12. The same second in two stores: the order is by the stores' keys (stable), not the
// registration's order or luck.
func TestEventsAttackSameSecondOrderIsByKey(t *testing.T) {
	t.Parallel()
	x := newEvxFx(t, "acme/zeta", "acme/alpha")
	p0 := x.read(t, "", 500)
	x.put(t, "acme/zeta", evxQueued(evxT))
	x.put(t, "acme/alpha", evxQueued(evxT))
	lines, _ := x.drain(t, p0.Cursor, 500)
	if len(lines) != 2 {
		t.Fatalf("lines = %s", evxKinds(lines))
	}
	first := "acme/alpha"
	if readmodel.EventKey("acme/zeta") < readmodel.EventKey("acme/alpha") {
		first = "acme/zeta"
	}
	if lines[0].Repo != first {
		t.Errorf("first = %s, want %s (the smaller key)", lines[0].Repo, first)
	}
}

// 11. What goes out is kinds, counts and names: no path, no home, nothing a change's rows
// hold. A request id that is not one yugao made is not read as an event.
func TestEventsAttackNoTextOrPathInLines(t *testing.T) {
	t.Parallel()
	x := newEvxFx(t, "acme/api")
	x.envFor = tenv(t)
	p0 := x.read(t, "", 500)
	x.put(t, "acme/api", evxQueued(evxT), evxHanded(evxT), review.Event{At: evxT, Kind: review.EventAgentRequest, ChangeID: evxChg,
		Request: "req_01J0000000000000000000000A", RequestKind: review.RequestFix, Count: 1, By: review.EventByUser})
	x.sql(t, "acme/api", `INSERT INTO events (at, kind, change_id, request, request_kind, count, by) VALUES ('2026-12-16T09:00:00Z','agent_request','`+evxChg+`','req_\x1b]0;pwned\x07',  'fix', 1, 'user')`)
	out, errOut, err := x.cli(t, "--jsonl", "--since", p0.Cursor)
	if err != nil {
		t.Fatal(err)
	}
	ls := evxJSON(t, out)
	if len(ls) != 3 {
		t.Fatalf("lines = %s", out)
	}
	for _, bad := range []string{x.dirs["acme/api"], tget(t, "HOME"), x.outside, "pwned", "\x1b", "‮", ".git"} {
		if bad != "" && (strings.Contains(out, bad) || strings.Contains(errOut, bad)) {
			t.Errorf("the output shows %q", bad)
		}
	}
	allowed := map[string]bool{"v": true, "cursor": true, "at": true, "kind": true, "repo": true, "change": true, "number": true,
		"approval": true, "reason": true, "request": true, "request_kind": true, "count": true, "by": true, "summary": true}
	for _, l := range ls {
		for k := range l {
			if !allowed[k] {
				t.Errorf("a field %q outside the form: %v", k, l)
			}
		}
		if l["change"] != evxChg {
			t.Errorf("a change not in the store is named by its id: %v", l["change"])
		}
	}
}
