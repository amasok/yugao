package app

import (
	"context"
	"strings"
	"testing"
)

// Attacks on the ids' types (C13, #154): a change id of a wrong form, handed to an approval
// or kept in the outbox, names no change: nothing is written to another, nothing is sent,
// and nothing panics.

const ulid26 = "01J8Z2DWC614PJ03VKDSHABH9Q"

// malformedChangeIDs are shapes that are not a change's id.
var malformedChangeIDs = map[string]string{
	"prefix only":      "chg_",
	"lower case ulid":  "chg_" + strings.ToLower(ulid26),
	"25 characters":    "chg_" + ulid26[:25],
	"27 characters":    "chg_" + ulid26 + "A",
	"a thread's id":    "th_" + ulid26,
	"a comment's id":   "cm_" + ulid26,
	"a reply's id":     "rp_" + ulid26,
	"upper prefix":     "CHG_" + ulid26,
	"no prefix":        ulid26,
	"trailing newline": "chg_" + ulid26 + "\n",
	"leading space":    " chg_" + ulid26,
	"nul":              "chg_" + ulid26[:10] + "\x00" + ulid26[11:],
	"escape":           "chg_\x1b[31m" + ulid26[:20],
	"letter U":         "chg_" + strings.Replace(ulid26, "J", "U", 1),
	"letter I":         "chg_" + strings.Replace(ulid26, "J", "I", 1),
	"multibyte":        "chg_" + strings.Repeat("あ", 26),
}

func (f *sendFix) noForeignOps(t *testing.T) {
	t.Helper()
	if n := f.countRows(t, `SELECT count(*) FROM outbox WHERE change_id <> ?`, f.change); n != 0 {
		t.Errorf("%d operations name another change", n)
	}
}

// An approval to merge whose preview names a change of a wrong form is refused, as one that
// names no change.
func TestAttackIDsApproveMergeMalformedChange(t *testing.T) {
	t.Parallel()
	for name, id := range malformedChangeIDs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := mergeable(t)
			pv := f.prepareMerge(t)
			pv.ChangeID = id
			before := f.countRows(t, `SELECT count(*) FROM outbox`)
			if ops, err := f.publish.ApproveMerge(context.Background(), pubUser, pv); err == nil {
				t.Errorf("approved: %+v", ops)
			}
			f.noForeignOps(t)
			if n := f.countRows(t, `SELECT count(*) FROM outbox`); n != before {
				t.Errorf("%d operations written", n)
			}
			_, _ = f.publish.Send(context.Background())
			f.noMerge(t)
		})
	}
}

// The same for an approval to respond.
func TestAttackIDsApproveRespondMalformedChange(t *testing.T) {
	t.Parallel()
	for name, id := range malformedChangeIDs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, _, _ := fixed(t)
			pv := f.prepareRespond(t)
			pv.ChangeID = id
			before := f.countRows(t, `SELECT count(*) FROM outbox`)
			if ops, err := f.publish.ApproveRespond(context.Background(), pubUser, pv); err == nil {
				t.Errorf("approved: %+v", ops)
			}
			f.noForeignOps(t)
			if n := f.countRows(t, `SELECT count(*) FROM outbox`); n != before {
				t.Errorf("%d operations written", n)
			}
			_, _ = f.publish.Send(context.Background())
			if ws := f.hub.writesOf(); len(ws) != 0 {
				t.Errorf("sent: %+v", ws)
			}
		})
	}
}

// Rows of the outbox whose change or target is of a wrong form (written over, with the
// foreign keys off): sending them writes nothing to GitHub and nothing panics.
func TestAttackIDsOutboxRowsMalformed(t *testing.T) {
	t.Parallel()
	targets := map[string]string{
		"empty":      "",
		"prefix":     "th_",
		"lower":      "th_" + strings.ToLower(ulid26),
		"short":      "th_" + ulid26[:25],
		"long":       "th_" + ulid26 + "A",
		"a change":   "chg_" + ulid26,
		"newline":    "th_" + ulid26 + "\n",
		"control":    "th_\x1b[31m" + ulid26[:20],
		"nul":        "th_" + ulid26[:5] + "\x00" + ulid26[6:],
		"not a ULID": "th_" + strings.Repeat("U", 26),
	}
	for name, v := range targets {
		for _, col := range []string{"target", "change_id"} {
			t.Run(col+"/"+name, func(t *testing.T) {
				t.Parallel()
				ctx := context.Background()
				f, _, _ := fixed(t)
				f.approveRespond(t, false)
				conn, err := f.db(t).Conn(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer conn.Close()
				if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
					t.Fatal(err)
				}
				if _, err := conn.ExecContext(ctx, `UPDATE outbox SET `+col+` = ?`, v); err != nil {
					return // a constraint refused it: as good
				}
				_, _ = f.publish.Send(ctx)
				if ws := f.hub.writesOf(); len(ws) != 0 {
					t.Errorf("sent after %s = %q: %+v", col, v, ws)
				}
			})
		}
	}
}

// The same for the merge.
func TestAttackIDsMergeRowsMalformed(t *testing.T) {
	t.Parallel()
	for name, v := range malformedChangeIDs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f := mergeable(t)
			f.approveMerge(t, "")
			conn, err := f.db(t).Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
				t.Fatal(err)
			}
			if _, err := conn.ExecContext(ctx, `UPDATE outbox SET change_id = ?`, v); err != nil {
				return
			}
			_, _ = f.publish.Send(ctx)
			f.noMerge(t)
			if c := f.changeState(t); c.State == "closed" {
				t.Errorf("change closed")
			}
		})
	}
}
