package wire

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
)

// rowEdits are the store's rows written after the screen opened: a column of changes or
// repo_meta and the value written to it.
var rowEdits = map[string]struct{ table, column, value string }{
	"head":  {"changes", "head_branch", "feat/other"},
	"base":  {"changes", "base_branch", "dev"},
	"owner": {"repo_meta", "owner", "evil"},
	"name":  {"repo_meta", "name", "other"},
}

// rowsOf is every row of table, as one string.
func (f *pubFixture) rowsOf(t *testing.T, table string) string {
	t.Helper()
	rows, err := f.rawDB(t).QueryContext(ctx, `SELECT * FROM `+table+` ORDER BY rowid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "%q\n", vals)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// rowEditCases runs each of rowEdits on one fixture. Each case checks that the rows are as
// the fixture made them, then approve opens the screen, calls write (which writes the
// row) and approves; the approval must be refused with ErrChanged and queue nothing. The
// column is put back after the case.
func rowEditCases(t *testing.T, f *pubFixture, approve func(t *testing.T, write func()) error) {
	t.Helper()
	made := f.rowsOf(t, "changes") + f.rowsOf(t, "repo_meta")
	for name, e := range rowEdits {
		t.Run(name, func(t *testing.T) {
			if now := f.rowsOf(t, "changes") + f.rowsOf(t, "repo_meta"); now != made {
				t.Fatalf("the rows are not as made:\nmade %s\nnow  %s", made, now)
			}
			db := f.rawDB(t)
			type cell struct {
				rowid int64
				value any
			}
			var orig []cell
			rows, err := db.QueryContext(ctx, `SELECT rowid, `+e.column+` FROM `+e.table)
			if err != nil {
				t.Fatal(err)
			}
			for rows.Next() {
				var c cell
				if err := rows.Scan(&c.rowid, &c.value); err != nil {
					t.Fatal(err)
				}
				orig = append(orig, c)
			}
			rows.Close()
			if len(orig) == 0 {
				t.Fatalf("no rows in %s", e.table)
			}
			t.Cleanup(func() {
				for _, c := range orig {
					if _, err := db.ExecContext(ctx, `UPDATE `+e.table+` SET `+e.column+` = ? WHERE rowid = ?`, c.value, c.rowid); err != nil {
						t.Error(err)
					}
				}
			})
			before := f.states(t)
			err = approve(t, func() { f.exec(t, `UPDATE `+e.table+` SET `+e.column+` = '`+e.value+`'`) })
			if !errors.Is(err, app.ErrChanged) {
				t.Errorf("approve = %v", err)
			}
			if got := f.states(t); got != before {
				t.Errorf("ops %q -> %q", before, got)
			}
		})
	}
	if now := f.rowsOf(t, "changes") + f.rowsOf(t, "repo_meta"); now != made {
		t.Errorf("the rows were not put back:\nmade %s\nnow  %s", made, now)
	}
}

// The merge and the respond approvals compared with the store's rows written after the
// screen opened (#51): nothing is queued.
func TestAttackMergeApproveRowChangedAfterOpening(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	rowEditCases(t, f, func(t *testing.T, write func()) error {
		pv := f.prepareMerge(t)
		write()
		_, err := f.s.Publish.ApproveMerge(ctx, user, pv)
		return err
	})
}

func TestAttackRespondApproveRowChangedAfterOpening(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	rowEditCases(t, f, func(t *testing.T, write func()) error {
		pv := f.prepareRespond(t)
		write()
		_, err := f.s.Publish.ApproveRespond(ctx, user, pv)
		return err
	})
}
