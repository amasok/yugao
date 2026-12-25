package store

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 40 (#387, openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 5・8 章): outbox made
// again with artifact_pr's put_artifact, events with artifact_pr. Every row and column
// stays as it was written (the payloads, the fingerprints, the signatures, the marks of the
// revocations, the indexes), a cursor kept before reads on, and the tables keep their
// rules.
func TestMigration40KeepsOutboxAndEvents(t *testing.T) {
	t.Parallel()
	if len(migrations) < 40 {
		t.Fatalf("%d migrations", len(migrations))
	}
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := openAt(39, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/a")); err != nil {
			return err
		}
		return tx.InsertChange(sampleChange(chg2, "feat/b"))
	}); err != nil {
		t.Fatal(err)
	}
	const opIn = `INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at, revoke_settled) VALUES `
	// One of every approval's kind, with what each column may hold: a payload with a
	// character JSON escapes, a NULL and a value in every column that takes NULL.
	for _, q := range []string{
		opIn + `('op_1','` + chg1 + `','apv_1','publish_pr',1,'push_branch',NULL,'{"a":"\u003cb\u003e 前"}','d1','user:tui','t1','U','me','done',1,'mk',2,'t2','{"number":3}','s1','t3','t4',1)`,
		opIn + `('op_2','` + chg1 + `','apv_1','publish_pr',2,'create_pr',NULL,'{"b":2}','d2','user:tui','t1','U','me','done',0,'mk2',0,NULL,NULL,'s2','t3','t4',1)`,
		opIn + `('op_3','` + chg1 + `','apv_1','publish_pr',3,'request_reviews',NULL,'{}','d3','user:tui','t1','U','me','discarded',0,NULL,0,NULL,NULL,'s3','t3','t4',0)`,
		opIn + `('op_4','` + chg1 + `','apv_2','merge_pr',1,'merge_pr',NULL,'{"c":3}','d4','user:web','t1','U','me','done',0,NULL,0,NULL,NULL,'s4','t3','t4',0)`,
		opIn + `('op_5','` + chg1 + `','apv_2','merge_pr',2,'delete_branch',NULL,'{}','d5','user:web','t1','U','me','failed',0,NULL,5,NULL,'{"message":"no"}','s5','t3','t4',0)`,
		opIn + `('op_6','` + chg2 + `','apv_3','respond_pr',2,'reply_thread','th_1','{}','d6','user:tui','t1','U','me','held',0,NULL,1,NULL,NULL,'s6','t3','t4',0)`,
		opIn + `('op_7','` + chg2 + `','apv_4','review_pr',1,'submit_review',NULL,'{}','d7','user:tui','t1','U','me','pending',0,NULL,0,NULL,NULL,'s7','t3','t4',0)`,
		opIn + `('op_8','` + chg2 + `','apv_5','edit_pr',1,'update_pr',NULL,'{"after_body":"a\nb"}','d8','user:tui','t1','U','me','sending',1,NULL,1,'t2',NULL,'','t3','t4',0)`,
		`INSERT INTO events (at, kind, change_id, approval, count, by) VALUES ('2026-01-01T00:00:00Z','approval_sent','` + chg1 + `','merge_pr',1,'user')`,
		`INSERT INTO events (at, kind, change_id, approval, reason, count, by) VALUES ('2026-01-02T00:00:00Z','approval_failed','` + chg1 + `','edit_pr','held',2,'user')`,
		`INSERT INTO events (at, kind, change_id, message, by) VALUES ('2026-01-03T00:00:00Z','user_message','` + chg1 + `','` + msgA + `','user')`,
		`INSERT INTO events (at, kind, change_id, request, request_kind, by) VALUES ('2026-01-04T00:00:00Z','agent_request','` + chg2 + `','req_1','fix','user')`,
		`INSERT INTO events (at, kind, change_id, by) VALUES ('2026-01-05T00:00:00Z','merged','` + chg2 + `','user')`,
		`INSERT INTO events (at, kind, change_id, count, by) VALUES ('2026-01-06T00:00:00Z','thread_handed','` + chg2 + `',1,'agent')`,
		`DELETE FROM events WHERE seq = 6`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	for _, q := range []string{
		opIn + `('op_9','` + chg1 + `','apv_9','artifact_pr',1,'put_artifact',NULL,'{}','d','user:tui','t','U','me','pending',0,NULL,0,NULL,NULL,'s','t','t',0)`,
		`INSERT INTO events (at, kind, change_id, approval, by) VALUES ('x','approval_queued','` + chg1 + `','artifact_pr','user')`,
	} {
		if _, err := s.db.Exec(q); err == nil {
			t.Fatalf("the store before 40 took:\n%s", q)
		}
	}
	queries := []string{`SELECT * FROM outbox ORDER BY id`, `SELECT * FROM events ORDER BY seq`, `SELECT * FROM event_meta`,
		`SELECT seq FROM sqlite_sequence WHERE name = 'events'`,
		`SELECT name, replace(sql, '"', '') AS sql FROM sqlite_master WHERE type = 'index' AND tbl_name IN ('outbox', 'events') AND sql IS NOT NULL ORDER BY name`,
		`SELECT hex(payload) || '/' || hex(digest) || '/' || hex(signature) || '/' || typeof(payload) AS bytes FROM outbox ORDER BY id`,
		`SELECT * FROM approval_group_items`, `SELECT sql FROM sqlite_master WHERE name = 'approval_group_items'`}
	var before []string
	for _, q := range queries {
		before = append(before, rowsDump(t, s, q))
	}
	if strings.Count(before[0], "\n") != 8 || strings.Count(before[1], "\n") != 5 || !strings.Contains(before[4], "outbox_unsettled") ||
		!strings.Contains(before[0], "revoke_settled=1") {
		t.Fatalf("the store before has not what is to be kept:\n%s\n%s\n%s", before[0], before[1], before[4])
	}
	// The operations as the store reads them (the approval's kind, the payload, the signature).
	var opsBefore []outbox.Op
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		opsBefore, err = tx.ops(`WHERE change_id = ? ORDER BY id`, chg1) // (OpsOfChange reads a table made since)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s.Close()

	if s, err = openAt(40, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v := userVersion(t, s); v != 40 {
		t.Fatalf("user_version = %d", v)
	}
	for i, q := range queries {
		if got := rowsDump(t, s, q); got != before[i] {
			t.Errorf("%s:\n%s\nwant\n%s", q, got, before[i])
		}
	}
	var opsAfter []outbox.Op
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		opsAfter, err = tx.ops(`WHERE change_id = ? ORDER BY id`, chg1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(opsAfter) != 5 || len(opsBefore) != 5 {
		t.Fatalf("%d operations read, were %d", len(opsAfter), len(opsBefore))
	}
	for i := range opsAfter {
		if string(outbox.SignedMessage(opsAfter[i])) != string(outbox.SignedMessage(opsBefore[i])) || opsAfter[i].Signature != opsBefore[i].Signature ||
			opsAfter[i].Digest != opsBefore[i].Digest || opsAfter[i].State != opsBefore[i].State {
			t.Errorf("%s reads otherwise: %+v, was %+v", opsAfter[i].ID, opsAfter[i], opsBefore[i])
		}
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND (name LIKE 'outbox%' OR name LIKE 'events%')`).Scan(&n); err != nil || n != 2 {
		t.Errorf("%d tables named outbox… and events…, %v (the two made again only)", n, err)
	}

	// The next event goes on from the last seq given (6, though its row is gone).
	if _, err := s.db.Exec(`INSERT INTO events (at, kind, change_id, approval, by) VALUES ('x','approval_queued','` + chg1 + `','artifact_pr','user')`); err != nil {
		t.Fatal(err)
	}
	if got := rowsDump(t, s, `SELECT max(seq) AS hi FROM events`); got != "hi=7|\n" {
		t.Errorf("next seq: %q", got)
	}
	// The new pair is taken, by the TUI's user only, and in no other approval; the rules stay.
	if _, err := s.db.Exec(opIn + `('op_9','` + chg1 + `','apv_9','artifact_pr',1,'put_artifact',NULL,'{}','d','user:tui','t','U','me','pending',0,NULL,0,NULL,NULL,'s','t','t',0)`); err != nil {
		t.Errorf("put_artifact of artifact_pr: %v", err)
	}
	for name, row := range map[string]string{
		"put_artifact approved in the browser": `('op_a','` + chg1 + `','apv_a','artifact_pr',1,'put_artifact',NULL,'{}','d','user:web','t','U','me','pending',0,NULL,0,NULL,NULL,'s','t','t',0)`,
		"put_artifact approved by an agent":    `('op_a','` + chg1 + `','apv_a','artifact_pr',1,'put_artifact',NULL,'{}','d','agent:cli','t','U','me','pending',0,NULL,0,NULL,NULL,'s','t','t',0)`,
		"put_artifact of edit_pr":              `('op_a','` + chg1 + `','apv_a','edit_pr',1,'put_artifact',NULL,'{}','d','user:tui','t','U','me','pending',0,NULL,0,NULL,NULL,'s','t','t',0)`,
		"put_artifact of respond_pr":           `('op_a','` + chg1 + `','apv_a','respond_pr',1,'put_artifact',NULL,'{}','d','user:tui','t','U','me','pending',0,NULL,0,NULL,NULL,'s','t','t',0)`,
		"update_pr of artifact_pr":             `('op_a','` + chg1 + `','apv_a','artifact_pr',1,'update_pr',NULL,'{}','d','user:tui','t','U','me','pending',0,NULL,0,NULL,NULL,'s','t','t',0)`,
		"merge_pr of artifact_pr":              `('op_a','` + chg1 + `','apv_a','artifact_pr',1,'merge_pr',NULL,'{}','d','user:tui','t','U','me','pending',0,NULL,0,NULL,NULL,'s','t','t',0)`,
		"an approval's kind not known":         `('op_a','` + chg1 + `','apv_a','other_pr',1,'put_artifact',NULL,'{}','d','user:tui','t','U','me','pending',0,NULL,0,NULL,NULL,'s','t','t',0)`,
		"a state not known":                    `('op_a','` + chg1 + `','apv_a','artifact_pr',1,'put_artifact',NULL,'{}','d','user:tui','t','U','me','gone',0,NULL,0,NULL,NULL,'s','t','t',0)`,
		"a second operation of one seq":        `('op_a','` + chg1 + `','apv_9','artifact_pr',1,'put_artifact',NULL,'{}','d','user:tui','t','U','me','pending',0,NULL,0,NULL,NULL,'s','t','t',0)`,
		"a change that is not there":           `('op_a','chg_none','apv_a','artifact_pr',1,'put_artifact',NULL,'{}','d','user:tui','t','U','me','pending',0,NULL,0,NULL,NULL,'s','t','t',0)`,
	} {
		if _, err := s.db.Exec(opIn + row); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	if _, err := s.db.Exec(`INSERT INTO events (at, kind, change_id, approval, by) VALUES ('x','approval_queued','` + chg1 + `','other_pr','user')`); err == nil {
		t.Error("an event of an approval not known was taken")
	}
	// A group still takes no artifact_pr.
	if _, err := s.db.Exec(`INSERT INTO approval_groups (id, reason, created_by, created_at) VALUES ('grp_aaaaaaaaaaaaaaaaaaaa','r','agent:cli','t')`); err != nil {
		t.Fatal(err)
	}
	const item = `INSERT INTO approval_group_items (group_id, n, change_id, kind, digest, head_oid) VALUES ('grp_aaaaaaaaaaaaaaaaaaaa', 1, '` + chg1 + `', `
	digest := `'` + strings.Repeat("a", 64) + `'`
	if _, err := s.db.Exec(item + `'artifact_pr', ` + digest + `, 'h')`); err == nil {
		t.Error("a group took an item of artifact_pr")
	}
	if _, err := s.db.Exec(item + `'edit_pr', ` + digest + `, 'h')`); err != nil {
		t.Errorf("a group's item of edit_pr: %v", err)
	}
}

// An operation to put an artifact goes into the store and comes back as it was signed, and
// one without its payload, or of another approval's kind, is not written.
func TestArtifactOpRoundTrip(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
		t.Fatal(err)
	}
	ops, err := outbox.NewArtifactApproval(outbox.ArtifactApproval{ChangeID: chg1, ApprovalID: "apv_1", ID: "op_1", By: actor.UserTUI, At: t0,
		Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
		Artifact: outbox.ArtifactPayload{Owner: "Octo", Name: "Hello", Number: 7, PRNodeID: "PR_7", ViewerDBID: 42, ArtifactName: "テスト report.v2",
			Type: review.ArtifactMarkdown, HasBefore: true, BeforeNumber: 2, BeforeSHA: strings.Repeat("c", 64), BeforeCommit: strings.Repeat("a", 40),
			AfterBody: "# 結果 <b>\n\n- ok & done\n<!-- note -->", CommitOID: strings.Repeat("b", 40), ProposedBy: "agent:mcp:claude-code"}})
	if err != nil {
		t.Fatal(err)
	}
	o := ops[0]
	o.Signature = "sig"
	signed := string(outbox.SignedMessage(o))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertOp(o) }); err != nil {
		t.Fatal(err)
	}
	var got []outbox.Op
	if err := s.View(ctx, func(tx *Tx) error {
		var err error
		got, err = tx.OpsOfChange(review.ChangeID(chg1))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Artifact == nil || *got[0].Artifact != *o.Artifact || got[0].ApprovalKind != outbox.ApprovalArtifact ||
		got[0].Kind != outbox.KindPutArtifact || string(outbox.SignedMessage(got[0])) != signed || got[0].Digest != o.Digest ||
		got[0].Edit != nil || got[0].Respond != nil || got[0].Merge != nil || got[0].Review != nil {
		t.Errorf("read %+v", got)
	}
	for name, change := range map[string]func(o *outbox.Op){
		"without its payload":       func(o *outbox.Op) { o.Artifact = nil },
		"of an approval to rewrite": func(o *outbox.Op) { o.ApprovalKind = outbox.ApprovalEdit },
		"of the kind of a rewrite":  func(o *outbox.Op) { o.Kind = outbox.KindUpdatePR },
		"approved in the browser":   func(o *outbox.Op) { o.ApprovedBy = actor.UserWeb },
	} {
		x := o
		x.ID, x.ApprovalID = "op_x", "apv_x"
		change(&x)
		if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertOp(x) }); err == nil {
			t.Errorf("an operation %s was written", name)
		}
	}
}
