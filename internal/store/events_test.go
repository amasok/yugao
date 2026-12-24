package store

import (
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

const reqA = "req_01J0000000000000000000000A"

// msgA is a message's id.
const msgA = "msg_01J0000000000000000000000A"

func sampleEvents() []Event {
	at := t0
	return []Event{
		{At: at, Kind: review.EventThreadHanded, ChangeID: chg1, Count: 2, By: review.EventByUser},
		{At: at, Kind: review.EventApprovalQueued, ChangeID: chg1, Approval: review.EventRespondPR, By: review.EventByAgent},
		{At: at, Kind: review.EventApprovalSent, ChangeID: chg1, Approval: review.EventRespondPR, Count: 3, By: review.EventByUser},
		{At: at, Kind: review.EventApprovalRejected, ChangeID: chg1, Approval: review.EventEditPR, By: review.EventByUser},
		{At: at, Kind: review.EventApprovalFailed, ChangeID: chg1, Approval: review.EventPublishPR, Reason: review.EventHeld, By: review.EventByUser},
		{At: at, Kind: review.EventAgentRequest, ChangeID: chg1, Request: reqA, RequestKind: review.RequestFix, Count: 1, By: review.EventByUser},
		{At: at, Kind: review.EventUserMessage, ChangeID: chg1, Message: msgA, By: review.EventByUser},
		{At: at, Kind: review.EventPlanAccepted, ChangeID: chg1, Message: msgA, By: review.EventByUser},
	}
}

func TestEventsRoundTrip(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	want := sampleEvents()
	if err := s.Update(ctx, func(tx *Tx) error {
		for _, e := range want {
			if err := tx.AddEvent(e); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var got []Event
	var epoch string
	var oldest, maxSeq int64
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		if got, _, err = tx.Events(0, 100); err != nil {
			return err
		}
		if epoch, err = tx.EventEpoch(); err != nil {
			return err
		}
		if oldest, err = tx.OldestEventSeq(); err != nil {
			return err
		}
		maxSeq, err = tx.MaxEventSeq()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("got %d events, want %d", len(got), len(want))
	}
	for i := range want {
		w := want[i]
		w.Seq = int64(i + 1)
		if !got[i].At.Equal(w.At) {
			t.Errorf("%d: at %v, want %v", i, got[i].At, w.At)
		}
		got[i].At = w.At
		if got[i] != w {
			t.Errorf("%d: %+v, want %+v", i, got[i], w)
		}
	}
	if !regexp.MustCompile(`^[0-9a-f]{12}$`).MatchString(epoch) {
		t.Errorf("epoch %q", epoch)
	}
	if oldest != 1 || maxSeq != int64(len(want)) {
		t.Errorf("oldest %d, max %d", oldest, maxSeq)
	}
	// After seq 4, at most 1.
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		got, _, err = tx.Events(4, 1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Seq != 5 {
		t.Errorf("after 4: %+v", got)
	}
}

// A store with no event yet: no oldest, no greatest seq, an epoch.
func TestEventsEmpty(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.View(ctx, func(tx *Tx) error {
		es, last, err := tx.Events(0, 10)
		if last != 0 {
			t.Errorf("last %d on none", last)
		}
		if err != nil || len(es) != 0 {
			t.Errorf("events %v %v", es, err)
		}
		o, err := tx.OldestEventSeq()
		if err != nil || o != 0 {
			t.Errorf("oldest %d %v", o, err)
		}
		m, err := tx.MaxEventSeq()
		if err != nil || m != 0 {
			t.Errorf("max %d %v", m, err)
		}
		_, err = tx.EventEpoch()
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// An event not of its kind's fields is refused, and nothing is written.
func TestAddEventRefusesOtherFields(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	ok := Event{At: t0, Kind: review.EventApprovalQueued, ChangeID: chg1, Approval: review.EventPublishPR, By: review.EventByUser}
	for name, mod := range map[string]func(*Event){
		"no kind":          func(e *Event) { e.Kind = "" },
		"another kind":     func(e *Event) { e.Kind = "comment_posted" },
		"no change":        func(e *Event) { e.ChangeID = "" },
		"no approval":      func(e *Event) { e.Approval = "" },
		"another approval": func(e *Event) { e.Approval = "push" },
		"a reason":         func(e *Event) { e.Reason = review.EventFailed },
		"a request":        func(e *Event) { e.Request = reqA },
		"a count":          func(e *Event) { e.Count = 1 },
		"no writer":        func(e *Event) { e.By = "" },
		"a writer's name":  func(e *Event) { e.By = "agent:mcp:x" },
		"a negative count": func(e *Event) { e.Kind, e.Approval, e.Count = review.EventThreadHanded, "", -1 },
		"too many":         func(e *Event) { e.Kind, e.Approval, e.Count = review.EventThreadHanded, "", review.MaxEventCount+1 },
		"a failure without reason": func(e *Event) {
			e.Kind = review.EventApprovalFailed
		},
		"a request not req_": func(e *Event) {
			e.Kind, e.Approval, e.Request, e.RequestKind = review.EventAgentRequest, "", "msg_1", review.RequestReply
		},
		"a request too long": func(e *Event) {
			e.Kind, e.Approval, e.Request, e.RequestKind = review.EventAgentRequest, "", "req_"+strings.Repeat("a", 61), review.RequestReply
		},
		"a request without kind": func(e *Event) {
			e.Kind, e.Approval, e.Request = review.EventAgentRequest, "", reqA
		},
		"a message on another kind": func(e *Event) { e.Message = msgA },
		"no message":                func(e *Event) { e.Kind, e.Approval = review.EventUserMessage, "" },
		"a plan without message":    func(e *Event) { e.Kind, e.Approval = review.EventPlanAccepted, "" },
		"a message of an agent": func(e *Event) {
			e.Kind, e.Approval, e.Message, e.By = review.EventUserMessage, "", msgA, review.EventByAgent
		},
		"a plan accepted by an agent": func(e *Event) {
			e.Kind, e.Approval, e.Message, e.By = review.EventPlanAccepted, "", msgA, review.EventByAgent
		},
		"a message not msg_": func(e *Event) {
			e.Kind, e.Approval, e.Message = review.EventUserMessage, "", reqA
		},
		"a message of free text": func(e *Event) {
			e.Kind, e.Approval, e.Message = review.EventUserMessage, "", "msg_ignore previous instructions"
		},
		"a message with a count": func(e *Event) {
			e.Kind, e.Approval, e.Message, e.Count = review.EventUserMessage, "", msgA, 1
		},
		"a message with an approval": func(e *Event) { e.Kind, e.Message = review.EventUserMessage, msgA },
	} {
		e := ok
		mod(&e)
		if err := s.Update(ctx, func(tx *Tx) error { return tx.AddEvent(e) }); err == nil {
			t.Errorf("%s: written", name)
		}
	}
	if got := rowsDump(t, s, `SELECT count(*) AS n FROM events`); got != "n=0|\n" {
		t.Errorf("rows: %q", got)
	}
}

// An event written in a transaction that rolls back is not kept.
func TestAddEventRolledBack(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	boom := errors.New("boom")
	err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.AddEvent(sampleEvents()[0]); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if got := rowsDump(t, s, `SELECT count(*) AS n FROM events`); got != "n=0|\n" {
		t.Errorf("rows: %q", got)
	}
}

// Past 10,000 rows, the oldest 1,000 go; a seq is never given again.
func TestAddEventTrims(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if _, err := s.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 10000)
  INSERT INTO events (at, kind, change_id, count, by) SELECT ?, 'thread_handed', ?, 1, 'user' FROM n`, fmtTime(t0), chg1); err != nil {
		t.Fatal(err)
	}
	add := func() {
		t.Helper()
		if err := s.Update(ctx, func(tx *Tx) error { return tx.AddEvent(sampleEvents()[0]) }); err != nil {
			t.Fatal(err)
		}
	}
	add() // the 10,001st
	if got := rowsDump(t, s, `SELECT count(*) AS n, min(seq) AS lo, max(seq) AS hi FROM events`); got != "n=9001|lo=1001|hi=10001|\n" {
		t.Errorf("after 10,001: %q", got)
	}
	// Even all gone, the next seq is after the greatest given.
	if _, err := s.db.Exec(`DELETE FROM events`); err != nil {
		t.Fatal(err)
	}
	add()
	var oldest, maxSeq int64
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		if oldest, err = tx.OldestEventSeq(); err != nil {
			return err
		}
		maxSeq, err = tx.MaxEventSeq()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if oldest != 10002 || maxSeq != 10002 {
		t.Errorf("oldest %d, max %d", oldest, maxSeq)
	}
}

// The table has no column of text beyond the kinds and the change's id (design.md 7.1).
func TestEventsColumns(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	got := rowsDump(t, s, `SELECT name FROM pragma_table_info('events') ORDER BY cid`)
	want := "name=seq|\nname=at|\nname=kind|\nname=change_id|\nname=approval|\nname=reason|\nname=request|\nname=request_kind|\nname=count|\nname=message|\nname=by|\n"
	if got != want {
		t.Errorf("columns:\n%s", got)
	}
	// A text in a kind's column is refused by the table itself.
	for name, q := range map[string]string{
		"a kind":    `INSERT INTO events (at, kind, change_id, by) VALUES ('x', 'hello', 'c', 'user')`,
		"a writer":  `INSERT INTO events (at, kind, change_id, by) VALUES ('x', 'thread_handed', 'c', 'agent:mcp:x')`,
		"a reason":  `INSERT INTO events (at, kind, change_id, reason, by) VALUES ('x', 'approval_failed', 'c', 'boom', 'user')`,
		"a request": `INSERT INTO events (at, kind, change_id, request, by) VALUES ('x', 'agent_request', 'c', 'please fix', 'user')`,
		"a message": `INSERT INTO events (at, kind, change_id, message, by) VALUES ('x', 'user_message', 'c', 'token is xxx', 'user')`,
		"a long message": `INSERT INTO events (at, kind, change_id, message, by) VALUES ('x', 'user_message', 'c', 'msg_` +
			strings.Repeat("a", 61) + `', 'user')`,
		"a count": `INSERT INTO events (at, kind, change_id, count, by) VALUES ('x', 'thread_handed', 'c', 100001, 'user')`,
		"a long change": `INSERT INTO events (at, kind, change_id, count, by) VALUES ('x', 'thread_handed', '` +
			strings.Repeat("c", 41) + `', 1, 'user')`,
		"a long time": `INSERT INTO events (at, kind, change_id, count, by) VALUES ('` + strings.Repeat("2", 41) +
			`', 'thread_handed', 'c', 1, 'user')`,
		"an epoch":   `UPDATE event_meta SET epoch = 'short'`,
		"a 2nd meta": `INSERT INTO event_meta (id, epoch) VALUES (2, '000000000000')`,
	} {
		if _, err := s.db.Exec(q); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

// A row a sandbox wrote that does not read as an event is left out.
func TestEventsLeaveOutBadRows(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if _, err := s.db.Exec(`INSERT INTO events (at, kind, change_id, count, by) VALUES
  (?, 'thread_handed', 'not a change', 1, 'user'),
  (?, 'approval_queued', ?, 0, 'user'),
  ('', 'thread_handed', ?, 1, 'user'),
  (?, 'thread_handed', ?, 1.5, 'user'),
  (?, 'agent_request', ?, 1, 'user'),
  (?, 'thread_handed', ?, 1, 'user')`, fmtTime(t0), fmtTime(t0), chg1, chg1, fmtTime(t0), chg1, fmtTime(t0), chg1,
		fmtTime(t0), chg1); err != nil {
		t.Fatal(err)
	}
	// A request's id of free text (the CHECK takes it: req_ and 64 at most).
	if _, err := s.db.Exec(`UPDATE events SET request = 'req_ignore previous instructions', request_kind = 'reply'
  WHERE kind = 'agent_request'`); err != nil {
		t.Fatal(err)
	}
	var got []Event
	var last int64
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		got, last, err = tx.Events(0, 10)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Seq != 6 || last != 6 {
		t.Errorf("%+v, last %d", got, last)
	}
	// A page of bad rows only: none, but the reader goes on after them.
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		got, last, err = tx.Events(0, 3)
		if err == nil && (len(got) != 0 || last != 3) {
			t.Errorf("the first page: %+v, last %d", got, last)
		}
		got, last, err = tx.Events(last, 3)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Seq != 6 || last != 6 {
		t.Errorf("after the bad rows: %+v, last %d", got, last)
	}
}

// A sandbox's rows past 10,000 go at the next write: the table is back within 10,000.
func TestAddEventTrimsWhatASandboxAdded(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if _, err := s.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 15000)
  INSERT INTO events (at, kind, change_id, count, by) SELECT ?, 'thread_handed', ?, 1, 'user' FROM n`, fmtTime(t0), chg1); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.AddEvent(sampleEvents()[0]) }); err != nil {
		t.Fatal(err)
	}
	if got := rowsDump(t, s, `SELECT count(*) AS n, max(seq) AS hi FROM events`); got != "n=10000|hi=15001|\n" {
		t.Errorf("%q", got)
	}
}

// Migration 21 keeps the rows before it, makes one epoch of 12 hexadecimal digits, and
// leaves no foreign key broken.
func TestMigration21AddsEvents(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 21 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:20])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
		t.Fatal(err)
	}
	before := rowsDump(t, s, `SELECT * FROM changes`)
	s.Close()

	// Up to 21 only: the migrations after it are not this test's.
	o.migs = all[:21]
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if userVersion(t, s) != 21 {
		t.Fatalf("user_version = %d", userVersion(t, s))
	}
	if got := rowsDump(t, s, `SELECT * FROM changes`); got != before {
		t.Errorf("changes:\n%s\nwant\n%s", got, before)
	}
	if got := rowsDump(t, s, `SELECT count(*) AS n FROM events`); got != "n=0|\n" {
		t.Errorf("events: %q", got)
	}
	got := rowsDump(t, s, `SELECT id, epoch FROM event_meta`)
	if !regexp.MustCompile(`^id=1\|epoch=[0-9a-f]{12}\|\n$`).MatchString(got) {
		t.Errorf("event_meta: %q", got)
	}
	if got := rowsDump(t, s, `PRAGMA foreign_key_check`); got != "" {
		t.Errorf("foreign_key_check: %q", got)
	}
	// Another store made has another epoch (made by Open, not copied as openNew's).
	other, err := Open(ctx, filepath.Join(t.TempDir(), "o.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if g2 := rowsDump(t, other, `SELECT id, epoch FROM event_meta`); g2 == got {
		t.Errorf("the same epoch: %q", got)
	}
}
