package store

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 47 (#413, openspec/changes/archive/2026-12-26-stack-add-one design-agent.md 5 章): the table
// stack_proposals, empty, and no other table changed.
func TestMigration47AddsStackProposals(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := openAt(46, path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/a")) }); err != nil {
		t.Fatal(err)
	}
	queries := []string{`SELECT * FROM changes`,
		`SELECT name, sql FROM sqlite_master WHERE tbl_name <> 'stack_proposals' ORDER BY name`}
	var before []string
	for _, q := range queries {
		before = append(before, rowsDump(t, s, q))
	}
	s.Close()
	if s, err = openAt(47, path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for i, q := range queries {
		if after := rowsDump(t, s, q); after != before[i] {
			t.Errorf("%s:\n%s\nwas\n%s", q, after, before[i])
		}
	}
	if v := userVersion(t, s); v != 47 {
		t.Errorf("user_version = %d", v)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM stack_proposals`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d rows, %v", n, err)
	}
	// The table keeps only the three choices, an agent's, of a change there is.
	for _, row := range []string{
		`('` + chg1 + `','clear','main','','agent:cli','t')`,
		`('` + chg1 + `','none','main','','user:tui','t')`,
		`('` + chg2 + `','none','main','','agent:cli','t')`,
	} {
		if _, err := s.db.Exec(`INSERT INTO stack_proposals VALUES ` + row); err == nil {
			t.Errorf("taken: %s", row)
		}
	}
}

func stackProposalOf(choice string) review.StackProposal {
	return review.StackProposal{ChangeID: chg1, Choice: choice, BaseBranch: "feat/a", Under: chg2, ProposedBy: actor.AgentCLI, ProposedAt: t0.Add(time.Hour)}
}

func readStackProposal(t *testing.T, s *Store) (p review.StackProposal, ok bool) {
	t.Helper()
	if err := s.View(ctx, func(tx *Tx) (err error) {
		p, ok, err = tx.StackProposal(chg1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return p, ok
}

// A store with the changes chg1 (on feat/a) and chg2 (feat/a), and a proposal of chg1.
func withStackProposal(t *testing.T) *Store {
	t.Helper()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error {
		c := sampleChange(chg1, "feat/b")
		c.BaseBranch = "feat/a"
		if err := tx.InsertChange(c); err != nil {
			return err
		}
		if err := tx.InsertChange(sampleChange(chg2, "feat/a")); err != nil {
			return err
		}
		return tx.PutStackProposal(stackProposalOf(review.StackAdd))
	}); err != nil {
		t.Fatal(err)
	}
	return s
}

// One a change: put again it is replaced, taken away it is gone, and either is told by the
// change's time (what the list of a group is read again for).
func TestStackProposal(t *testing.T) {
	t.Parallel()
	s := withStackProposal(t)
	updated := func() (at time.Time) {
		t.Helper()
		if err := s.View(ctx, func(tx *Tx) error {
			c, err := tx.Change(chg1)
			at = c.UpdatedAt
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return at
	}
	if got, ok := readStackProposal(t, s); !ok || got != stackProposalOf(review.StackAdd) || !updated().Equal(got.ProposedAt) {
		t.Errorf("%v %+v, changed at %v", ok, got, updated())
	}
	p := stackProposalOf(review.StackNone)
	p.Under, p.ProposedBy, p.ProposedAt = "", actor.AgentMCP("claude"), t0.Add(2*time.Hour)
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutStackProposal(p) }); err != nil {
		t.Fatal(err)
	}
	if got, ok := readStackProposal(t, s); !ok || got != p {
		t.Errorf("replaced: %v %+v", ok, got)
	}
	bad := p
	bad.Choice = review.StackClear
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutStackProposal(bad) }); err == nil {
		t.Error("clear was written")
	}
	for range 2 { // (none there: nothing)
		if err := s.Update(ctx, func(tx *Tx) error { return tx.ClearStackProposal(chg1, t0.Add(3*time.Hour)) }); err != nil {
			t.Fatal(err)
		}
	}
	if got, ok := readStackProposal(t, s); ok || !updated().Equal(t0.Add(3*time.Hour)) {
		t.Errorf("taken away: %+v, changed at %v", got, updated())
	}
}

// The link of the change to a pull request, made or found, takes the proposal away in the
// same transaction; the change below's does not.
func TestStackProposalGoesWithThePullRequest(t *testing.T) {
	t.Parallel()
	for name, link := range map[string]func(*Tx, review.ChangeID) error{
		"made": func(tx *Tx, id review.ChangeID) error {
			return tx.SetPublished(review.PRCreated{ChangeID: id, Number: 7, NodeID: "PR_7", URL: "u"}, t0)
		},
		"linked": func(tx *Tx, id review.ChangeID) error {
			return tx.SetPRLink(review.SignedPRLink{ChangeID: id, Number: 7, NodeID: "PR_7", URL: "u", Sig: "sig"}, t0)
		},
	} {
		s := withStackProposal(t)
		if err := s.Update(ctx, func(tx *Tx) error { return link(tx, chg2) }); err != nil {
			t.Fatal(err)
		}
		if _, ok := readStackProposal(t, s); !ok {
			t.Errorf("%s: gone with the one below", name)
		}
		if err := s.Update(ctx, func(tx *Tx) error { return link(tx, chg1) }); err != nil {
			t.Fatal(err)
		}
		if got := rowsDump(t, s, `SELECT * FROM stack_proposals`); got != "" {
			t.Errorf("%s: left: %s", name, got)
		}
	}
}

// A row someone else wrote is read as none when not of its form, whatever is in it.
func TestStackProposalOfAnotherForm(t *testing.T) {
	t.Parallel()
	s := withStackProposal(t)
	was := rowsDump(t, s, `SELECT * FROM stack_proposals`)
	for _, set := range []string{
		`choice = 'send it now'`, `choice = 'add' || char(0) || 'x'`, `choice = x'ff'`, `choice = 1`,
		`base_branch = ''`, `base_branch = 'a b'`, `base_branch = 'feat/a' || char(27) || '[2J'`,
		`base_branch = 'a' || replace(hex(zeroblob(200000)), '00', 'aa')`,
		`under_change = ''`, `under_change = 'chg_x'`, `under_change = under_change || 'x'`,
		`proposed_by = 'user:tui'`, `proposed_by = 'agent:mcp:' || char(10)`, `proposed_by = x'6167656e743a00'`,
		`proposed_at = 'soon'`, `proposed_at = ''`,
	} {
		conn, err := s.db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range []string{`PRAGMA ignore_check_constraints = ON`, `SAVEPOINT x`, `UPDATE stack_proposals SET ` + set} {
			if _, err := conn.ExecContext(ctx, q); err != nil {
				t.Fatalf("%s: %v", set, err)
			}
		}
		if _, err := conn.ExecContext(ctx, `RELEASE x`); err != nil {
			t.Fatal(err)
		}
		if got, ok := readStackProposal(t, s); ok {
			t.Errorf("%s: read as %s", set, strings.ToValidUTF8(string(got.Choice), "?"))
		}
		if _, err := conn.ExecContext(ctx, `DELETE FROM stack_proposals`); err != nil {
			t.Fatal(err)
		}
		conn.Close()
		if err := s.Update(ctx, func(tx *Tx) error { return tx.PutStackProposal(stackProposalOf(review.StackAdd)) }); err != nil {
			t.Fatal(err)
		}
	}
	if got := rowsDump(t, s, `SELECT * FROM stack_proposals`); got != was {
		t.Errorf("not as it was: %s", got)
	}
}
