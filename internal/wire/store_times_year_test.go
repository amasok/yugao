package wire

import (
	"encoding/json"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/readmodel"
)

// A time of the store whose year in UTC is outside 1..9999 (written with a zone, by one who
// can write the store's folder) does not stop the list of approvals: JSON can still be made
// of it, by the CLI and by list_approvals, whichever column holds it.
func TestApprovalListStoreTimeYearOutOfJSON(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	db := w.rawDB(t)
	mustExec(t, db, `INSERT INTO review_proposals (change_id, event, send_mode, reason, head_oid, proposed_by, proposed_at)
  SELECT id, 'COMMENT', '', 'r', head_oid, 'agent:cli', ? FROM changes WHERE role = 'theirs'`, markTime)
	m := w.openMCP(t)
	l, err := OpenApprovalList(ctx, w.repo.Dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	cs := connectMCP(t, &mcpserver.Server{Agent: m.Agent(), ApprovalList: l, Version: "test"})
	cols := map[string][]string{
		"changes":          {"created_at", "updated_at"},
		"threads":          {"created_at", "updated_at"},
		"comments":         {"created_at"},
		"gh_replies":       {"created_at", "updated_at", "accepted_at"},
		"review_proposals": {"proposed_at"},
		"pr_snapshots":     {"synced_at"},
	}
	for table, cs2 := range cols {
		for _, col := range cs2 {
			for _, at := range []string{"9999-12-31T23:00:00-05:00", "0000-01-01T00:00:00+05:00"} {
				name := table + "." + col + " " + at
				var n int
				if err := db.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); err != nil {
					t.Fatal(err)
				}
				tx, err := db.Begin()
				if err != nil {
					t.Fatal(err)
				}
				if _, err := tx.Exec(`CREATE TEMP TABLE IF NOT EXISTS was (id, v)`); err != nil {
					t.Fatal(err)
				}
				if _, err := tx.Exec(`DELETE FROM was`); err != nil {
					t.Fatal(err)
				}
				if _, err := tx.Exec(`INSERT INTO was SELECT rowid, ` + col + ` FROM ` + table); err != nil {
					t.Fatal(err)
				}
				if _, err := tx.Exec(`UPDATE `+table+` SET `+col+` = ?`, at); err != nil {
					t.Fatal(err)
				}
				if err := tx.Commit(); err != nil {
					t.Fatal(err)
				}
				got, err := l.ListAt(ctx, "", 2, "")
				if err != nil {
					t.Errorf("%s: %v", name, err)
				} else if _, err := json.Marshal(got); err != nil {
					t.Errorf("%s: the CLI's --json: %v", name, err)
				}
				res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "list_approvals", Arguments: map[string]any{"schema_version": 2}})
				if err != nil || res.IsError {
					b, _ := json.Marshal(res)
					t.Errorf("%s: list_approvals: %v %s", name, err, b)
				} else {
					var tool readmodel.ApprovalList
					if err := json.Unmarshal([]byte(res.Content[0].(*mcpsdk.TextContent).Text), &tool); err != nil {
						t.Errorf("%s: list_approvals: %v", name, err)
					}
				}
				mustExec(t, db, `UPDATE `+table+` SET `+col+` = (SELECT v FROM was WHERE id = `+table+`.rowid)`)
			}
		}
	}
}
