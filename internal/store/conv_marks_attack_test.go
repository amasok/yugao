//go:build !windows

package store

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// A sandbox may write anything in agent_messages and message_reads (design-status.md 11.1):
// the columns the marks read are blobs, huge or not times. CrossSummary and ConversationMarks
// do not fail and what they say is bounded.
func hostileMarksStore(t *testing.T, stmts ...string) (*Store, review.CrossSummary) {
	t.Helper()
	c := gitDir(t, true)
	at := fmtTime(t0)
	all := []string{
		change + `('` + chg1 + `','mine','main','feat/x','o','o','o','user',1,'open','T','user:tui','` + at + `','` + at + `')`,
	}
	rawExec(t, c, append(all, stmts...)...)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatalf("CrossSummary failed on hostile rows: %v", err)
	}
	w, err := OpenInRepo(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })
	return w, s
}

func rawMsg(n int, author, kind, created string) string {
	return `INSERT INTO agent_messages (id, change_id, author, kind, body, created_at) VALUES ('` + msgID(n) + `','` + chg1 + `',` +
		author + `,'` + kind + `','b',` + created + `)`
}

func TestAttackMarksHostileMessageColumns(t *testing.T) {
	t.Parallel()
	ok := fmtTime(t0.Add(time.Second))
	w, s := hostileMarksStore(t,
		rawMsg(1, `x'6167656e743a'`, "say", `'`+ok+`'`),                           // a blob author that spells agent:
		rawMsg(2, `'agent:mcp:claude'`, "say", `x'ff00fe'`),                       // a blob time
		rawMsg(3, `'agent:mcp:claude'`, "say", `12345`),                           // an integer time (stored as text)
		rawMsg(4, `'agent:mcp:claude'`, "say", `'`+strings.Repeat("9", 5000)+`'`), // a huge time
		rawMsg(5, `'agent:mcp:claude'`, "say", `'not a time'`),                    // a strange string
		rawMsg(6, `'user:tui'`, "say", `x'0102'`),                                 // the user's, a blob time
		rawMsg(7, `'user:tui'`, "request", `'`+strings.Repeat("z", 5000)+`'`),
		rawMsg(8, `42`, "say", `'`+ok+`'`), // an integer author
		rawMsg(9, `'agent:mcp:claude'`, "say", `'`+ok+`'`),
	)
	if len(s.Changes) != 1 {
		t.Fatalf("changes = %d", len(s.Changes))
	}
	m := s.Changes[0].Marks
	// Every say of an agent past no read mark is unread, at most the rows there are.
	if m.Unread < 0 || m.Unread > 9 {
		t.Errorf("unread = %d", m.Unread)
	}
	if !m.ReadAt.IsZero() {
		t.Errorf("read_at from nowhere: %v", m.ReadAt)
	}
	var got review.ConversationMarks
	if err := w.View(bg, func(tx *Tx) error {
		var err error
		got, err = tx.ConversationMarks(chg1)
		return err
	}); err != nil {
		t.Fatalf("ConversationMarks failed on hostile rows: %v", err)
	}
	if got != m {
		t.Errorf("the two readings differ: %+v vs %+v", got, m)
	}
}

// Rows by the thousands: the store counts up to maxUnreadCounted (no more are read), and
// the row shows it bounded.
func TestAttackMarksUnreadCountBounded(t *testing.T) {
	t.Parallel()
	ok := fmtTime(t0.Add(time.Second))
	_, s := hostileMarksStore(t, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 3000)
INSERT INTO agent_messages (id, change_id, author, kind, body, created_at)
SELECT 'msg_big' || i, '`+chg1+`', 'agent:cli', 'say', 'b', '`+ok+`' FROM n`)
	m := s.Changes[0].Marks
	if m.Unread != maxUnreadCounted {
		t.Fatalf("unread = %d, want %d", m.Unread, maxUnreadCounted)
	}
	unread, _ := readmodel.ConvMarksOf(m)
	if unread != maxUnreadCounted {
		t.Errorf("a row's unread = %d", unread)
	}
	if neg, _ := readmodel.ConvMarksOf(review.ConversationMarks{Unread: -7}); neg != 0 {
		t.Errorf("a negative count = %d", neg)
	}
}

// message_reads.read_at that is not text (a blob, as a sandbox can write it) is taken as
// not read at all, and ReadConversation puts a real time over it instead of failing or
// staying behind it.
func TestAttackReadConversationOverNonTextReadAt(t *testing.T) {
	t.Parallel()
	ok := fmtTime(t0.Add(time.Second))
	w, s := hostileMarksStore(t,
		rawMsg(1, `'agent:cli'`, "say", `'`+ok+`'`),
		`INSERT INTO message_reads (change_id, read_at) VALUES ('`+chg1+`', x'00ff00ff')`,
	)
	if m := s.Changes[0].Marks; m.Unread != 1 {
		t.Errorf("a blob read_at: unread = %d, want 1 (counted as unread)", m.Unread)
	}
	var moved bool
	if err := w.Update(bg, func(tx *Tx) error {
		var err error
		moved, err = tx.ReadConversation(chg1, t0.Add(time.Minute))
		return err
	}); err != nil || !moved {
		t.Fatalf("ReadConversation over a blob: %v %v", moved, err)
	}
	var m review.ConversationMarks
	if err := w.View(bg, func(tx *Tx) error {
		var err error
		m, err = tx.ConversationMarks(chg1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if m.Unread != 0 || !m.ReadAt.Equal(t0.Add(time.Minute)) {
		t.Errorf("after reading over the blob: %+v", m)
	}
}

// A mark for a change that does not exist, a time far in the past and a time far ahead:
// no panic, and the forward-only rule holds.
func TestAttackReadConversationTimes(t *testing.T) {
	t.Parallel()
	w, _ := hostileMarksStore(t)
	read := func(c review.ChangeID, at time.Time) (bool, error) {
		var moved bool
		err := w.Update(bg, func(tx *Tx) error {
			var err error
			moved, err = tx.ReadConversation(c, at)
			return err
		})
		return moved, err
	}
	if moved, err := read(chg1, time.Unix(0, 0)); err != nil || !moved {
		t.Fatalf("the epoch: %v %v", moved, err)
	}
	if moved, err := read(chg1, time.Date(2999, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil || !moved {
		t.Fatalf("far ahead: %v %v", moved, err)
	}
	if moved, err := read(chg1, t0); err != nil || moved {
		t.Fatalf("back from far ahead: %v %v", moved, err)
	}
	// A change with no row: the foreign key refuses (nothing is made up), and does not panic.
	if _, err := read("chg_01J0000000000000000000ZZZZ", t0); err == nil {
		t.Log("a mark for an unknown change was taken")
	}
}
