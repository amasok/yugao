package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Attack tests of migration 15 and the review proposals' store (#168 a,
// openspec/changes/archive/2026-12-15-review-proposal-web-picks design.md 2・3.4・11 章).

// dumpAll is every row of every table the store has (but those in skip), one block a table.
func dumpAll(t *testing.T, s *Store, skip ...string) string {
	t.Helper()
	rows, err := s.db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	rows.Close()
	var b strings.Builder
	for _, n := range names {
		if strings.Contains(" "+strings.Join(skip, " ")+" ", " "+n+" ") {
			continue
		}
		fmt.Fprintf(&b, "== %s\n%s", n, rowsDump(t, s, `SELECT * FROM `+n))
	}
	return b.String()
}

// Every row a store of version 14 has stays the same in 15, and the foreign keys hold.
func TestMigration15KeepsEveryRowAttack(t *testing.T) {
	t.Parallel()
	all := migrations
	o := under(all[:14])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		if err := tx.InsertChange(theirsRow("chg_01J0000000000000000000BBBB")); err != nil {
			return err
		}
		for _, o := range sampleOps(t, "apv_1", actor.UserTUI) {
			if err := tx.InsertOp(o); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO web_approvals (approval_id, credential_id, challenge_input, client_data_json,
  authenticator_data, signature, created_at) VALUES ('apv_1', 'Y3JlZA', 'aW4', 'e30', 'YXV0aA', 'c2ln', ?)`, fmtTime(t0)); err != nil {
		t.Fatal(err)
	}
	before := dumpAll(t, s)
	if strings.Count(before, "\n") < 6 {
		t.Fatalf("too little to compare: %q", before)
	}
	s.Close()

	o.migs = all[:15] // 15 alone: the later ones add columns of their own
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := dumpAll(t, s, "review_proposals"); got != before {
		t.Errorf("rows changed by 15:\n%s\n--- was\n%s", got, before)
	}
	if got := rowsDump(t, s, `SELECT count(*) AS n FROM review_proposals`); got != "n=0|\n" {
		t.Errorf("proposals at first: %q", got)
	}
	if got := rowsDump(t, s, `PRAGMA foreign_key_check`); got != "" {
		t.Errorf("foreign keys: %q", got)
	}
	// Opened again, nothing more is done.
	s.Close()
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := dumpAll(t, s, "review_proposals"); got != before {
		t.Error("rows changed by opening again")
	}
	// A build of 14 refuses the store of 15 (it would not know the table).
	s.Close()
	o.migs = all[:14]
	if s2, err := o.openPath(ctx, path); !errors.Is(err, ErrNewerSchema) {
		if err == nil {
			s2.Close()
		}
		t.Errorf("a build of 14 on 15: %v", err)
	}
}

// A proposal not of a proposal's form is not written by the store, whatever the field.
func TestPutReviewProposalRefusesBadFormsAttack(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(theirsRow(chg1)) }); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*review.ReviewProposal){
		"user:tui":     func(p *review.ReviewProposal) { p.ProposedBy = actor.UserTUI },
		"user:web":     func(p *review.ReviewProposal) { p.ProposedBy = actor.UserWeb },
		"AGENT:x":      func(p *review.ReviewProposal) { p.ProposedBy = "AGENT:x" },
		"agent: only":  func(p *review.ReviewProposal) { p.ProposedBy = "agent:" },
		"empty writer": func(p *review.ReviewProposal) { p.ProposedBy = "" },
		"bad event":    func(p *review.ReviewProposal) { p.Event = "DISMISS" },
		"bad mode":     func(p *review.ReviewProposal) { p.SendMode = "later" },
		"both empty":   func(p *review.ReviewProposal) { p.Event, p.SendMode = "", "" },
		"short head":   func(p *review.ReviewProposal) { p.HeadOID = "abc" },
		"empty head":   func(p *review.ReviewProposal) { p.HeadOID = "" },
		"zero time":    func(p *review.ReviewProposal) { p.ProposedAt = time.Time{} },
		"reason 1025":  func(p *review.ReviewProposal) { p.Reason = strings.Repeat("x", 1025) },
		"reason NUL":   func(p *review.ReviewProposal) { p.Reason = "a\x00b" },
		"reason UTF-8": func(p *review.ReviewProposal) { p.Reason = "a\xc0\x80" },
		"other change": func(p *review.ReviewProposal) { p.ChangeID = "chg_nothing" },
	} {
		p := sampleReviewProposal(t, chg1)
		edit(&p)
		if err := s.Update(ctx, func(tx *Tx) error { return tx.PutReviewProposal(p) }); err == nil {
			t.Errorf("%s: written", name)
		}
	}
	if got := rowsDump(t, s, `SELECT count(*) AS n FROM review_proposals`); got != "n=0|\n" {
		t.Errorf("rows after the refusals: %q", got)
	}
	// A refusal in a transaction does not take the earlier rows with it, and a good one still goes.
	p := sampleReviewProposal(t, chg1)
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutReviewProposal(p) }); err != nil {
		t.Fatal(err)
	}
	bad := p
	bad.ProposedBy = actor.UserWeb
	bad.Reason = "overwrite"
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutReviewProposal(bad) }); err == nil {
		t.Error("a user's proposal replaced the agent's")
	}
	if got, ok := readReviewProposal(t, s, chg1); !ok || got != p {
		t.Errorf("after a refused replace: %v %+v", ok, got)
	}
}

// The reason of 1,024 bytes of multi-byte characters goes back and forth whole; one byte
// more is not taken by the store or by the table.
func TestReviewProposalReasonBoundaryAttack(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(theirsRow(chg1)) }); err != nil {
		t.Fatal(err)
	}
	for _, reason := range []string{
		strings.Repeat("x", 1024),
		strings.Repeat("あ", 341) + "x", // 1,024 bytes
		strings.Repeat("😀", 256),       // 1,024 bytes
		"",
	} {
		p := sampleReviewProposal(t, chg1)
		p.Reason = reason
		if err := s.Update(ctx, func(tx *Tx) error { return tx.PutReviewProposal(p) }); err != nil {
			t.Fatalf("%d bytes: %v", len(reason), err)
		}
		if got, ok := readReviewProposal(t, s, chg1); !ok || got.Reason != reason {
			t.Errorf("%d bytes: %v %d", len(reason), ok, len(got.Reason))
		}
	}
	for _, reason := range []string{strings.Repeat("x", 1025), strings.Repeat("あ", 342), strings.Repeat("😀", 256) + "x"} {
		p := sampleReviewProposal(t, chg1)
		p.Reason = reason
		if err := s.Update(ctx, func(tx *Tx) error { return tx.PutReviewProposal(p) }); err == nil {
			t.Errorf("%d bytes taken", len(reason))
		}
	}
}

// Rows written to the DB by someone else, of a form the CHECKs allow but a proposal has
// not: read as none, or with the reason made safe; never an error that stops the screen.
func TestReviewProposalHostileRowsAttack(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(theirsRow(chg1)) }); err != nil {
		t.Fatal(err)
	}
	put := func() {
		p := sampleReviewProposal(t, chg1)
		if err := s.Update(ctx, func(tx *Tx) error { return tx.PutReviewProposal(p) }); err != nil {
			t.Fatal(err)
		}
	}
	for name, q := range map[string]string{
		"zero time":     `UPDATE review_proposals SET proposed_at = '0001-01-01T00:00:00Z'`,
		"empty time":    `UPDATE review_proposals SET proposed_at = ''`,
		"integer time":  `UPDATE review_proposals SET proposed_at = 0`,
		"upper head":    `UPDATE review_proposals SET head_oid = upper(head_oid)`,
		"long head":     `UPDATE review_proposals SET head_oid = head_oid || 'a'`,
		"head with NUL": `UPDATE review_proposals SET head_oid = substr(head_oid, 1, 39) || char(0)`,
		"agent:cli sp":  `UPDATE review_proposals SET proposed_by = 'agent:cli '`,
		"agent:mcp:ctl": `UPDATE review_proposals SET proposed_by = 'agent:mcp:a' || char(27) || 'b'`,
		"agent:mcp:sp":  `UPDATE review_proposals SET proposed_by = 'agent:mcp:a b'`,
		// What is left after the driver drops the hidden character would be another
		// agent's clean name: read as none, never as that agent (#168 low).
		"agent:mcp:bidi": `UPDATE review_proposals SET proposed_by = 'agent:mcp:clau' || char(8238) || 'de'`,
		"agent:mcp:tag":  `UPDATE review_proposals SET proposed_by = 'agent:mcp:clau' || char(917569) || 'de'`,
		"agent:cli C1":   `UPDATE review_proposals SET proposed_by = 'agent:c' || char(155) || 'li'`,
	} {
		put()
		if _, err := s.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got, ok := readReviewProposal(t, s, chg1); ok {
			t.Errorf("%s: read %+v", name, got)
		}
	}
	// What the table lets in as a reason, a NUL and bad UTF-8, is not handed on as it is.
	for name, q := range map[string]string{
		"NUL":      `UPDATE review_proposals SET reason = 'a' || char(0) || 'b'`,
		"bad utf8": `UPDATE review_proposals SET reason = CAST(x'61ff62' AS TEXT)`,
		"bidi":     `UPDATE review_proposals SET reason = 'a' || char(8238) || char(8294) || 'b'`,
		"tag":      `UPDATE review_proposals SET reason = 'a' || char(917569) || 'b'`,
		"C1":       `UPDATE review_proposals SET reason = 'a' || char(155) || '[2J'`,
		"escape":   `UPDATE review_proposals SET reason = 'a' || char(27) || '[2J'`,
	} {
		put()
		if _, err := s.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, ok := readReviewProposal(t, s, chg1)
		if !ok {
			continue // none is as safe
		}
		for _, r := range got.Reason {
			if r == 0 || r == 0x1b || r == 0x9b || r == 0x202e || r == 0x2066 || r >= 0xe0000 && r <= 0xe007f {
				t.Errorf("%s: %q read with %U", name, got.Reason, r)
			}
		}
	}
}

// Agents put at the same moment: one row, and it is one of them whole (never the kind of
// one and the reason of another).
func TestReviewProposalConcurrentPutsAttack(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(theirsRow(chg1)) }); err != nil {
		t.Fatal(err)
	}
	const n = 12
	want := map[string]review.ReviewProposal{}
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		p := sampleReviewProposal(t, chg1)
		p.ProposedBy = actor.AgentMCP(fmt.Sprintf("a%d", i))
		p.Reason = fmt.Sprintf("reason %d", i)
		p.Event = []string{review.EventComment, review.EventApprove, review.EventRequestChanges}[i%3]
		p.SendMode = []string{review.SendModeSubmit, review.SendModePending}[i%2]
		want[string(p.ProposedBy)] = p
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- s.Update(ctx, func(tx *Tx) error { return tx.PutReviewProposal(p) })
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("put: %v", err)
		}
	}
	got, ok := readReviewProposal(t, s, chg1)
	if !ok || got != want[string(got.ProposedBy)] {
		t.Errorf("mixed row: %v %+v", ok, got)
	}
	if rows := rowsDump(t, s, `SELECT count(*) AS n FROM review_proposals`); rows != "n=1|\n" {
		t.Errorf("rows: %q", rows)
	}
}
