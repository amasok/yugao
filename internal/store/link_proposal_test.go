package store

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// Migration 14 (#169, openspec/changes/archive/2026-12-15-link-own-pr design.md 2 章): link_proposals, and
// web_approvals' kind and fingerprint.

func TestMigration14KeepsTheWebApprovals(t *testing.T) {
	t.Parallel()
	all := migrations
	if len(all) < 14 {
		t.Fatalf("%d migrations", len(all))
	}
	o := under(all[:13])
	path := filepath.Join(t.TempDir(), "s.db")
	s, err := o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO web_approvals (approval_id, credential_id, challenge_input, client_data_json,
  authenticator_data, signature, created_at) VALUES ('apv_1', 'Y3JlZA', 'aW4', 'e30', 'YXV0aA', 'c2ln', ?)`, fmtTime(t0)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`SELECT 1 FROM link_proposals`); err == nil {
		t.Fatal("link_proposals before 14")
	}
	s.Close()

	o.migs = all
	s, err = o.openPath(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if userVersion(t, s) != len(all) {
		t.Fatalf("user_version = %d", userVersion(t, s))
	}
	if got := rowsDump(t, s, `SELECT approval_id, kind, fingerprint FROM web_approvals`); got != "approval_id=apv_1|kind=outbox|fingerprint=<nil>|\n" {
		t.Errorf("the row before 14: %q", got)
	}
	var w outbox.WebApproval
	var ok bool
	if err := s.View(ctx, func(tx *Tx) error { w, ok, err = tx.WebApproval("apv_1"); return err }); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if w.Kind != outbox.WebKindOutbox || w.Fingerprint != "" || w.CredentialID != "Y3JlZA" || !w.CreatedAt.Equal(t0) {
		t.Errorf("%+v", w)
	}
	if got := rowsDump(t, s, `SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name = 'link_proposals' AND name = 'link_proposals_pr'`); got != "name=link_proposals_pr|\n" {
		t.Errorf("index: %q", got)
	}
	for name, q := range map[string]string{
		"another kind":   `UPDATE web_approvals SET kind = 'merge' WHERE approval_id = 'apv_1'`,
		"a short print":  `UPDATE web_approvals SET fingerprint = 'abc' WHERE approval_id = 'apv_1'`,
		"a missing kind": `UPDATE web_approvals SET kind = NULL WHERE approval_id = 'apv_1'`,
	} {
		if _, err := s.db.Exec(q); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

func sampleLinkProposal(id string) review.LinkProposal {
	p, err := review.NewLinkProposal(review.ChangeID(id), review.LinkProposalIn{
		Repo: "octo/hello", Number: 42, NodeID: "PR_42", HeadBranch: "feat/x", BaseBranch: "main", HeadOID: oid("a"),
		Author: "me", Title: "Fix it", By: actor.AgentMCP("claude-code"), At: t0,
	})
	if err != nil {
		panic(err)
	}
	return p
}

func TestLinkProposalRoundTrip(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	p := sampleLinkProposal(chg1)
	err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		return tx.PutLinkProposal(p)
	})
	if err != nil {
		t.Fatal(err)
	}
	read := func(id string) (review.LinkProposal, bool) {
		t.Helper()
		var got review.LinkProposal
		var ok bool
		if err := s.View(ctx, func(tx *Tx) error { got, ok, err = tx.LinkProposal(review.ChangeID(id)); return err }); err != nil {
			t.Fatal(err)
		}
		return got, ok
	}
	live := func(n int) []review.LinkProposal {
		t.Helper()
		var got []review.LinkProposal
		if err := s.View(ctx, func(tx *Tx) error { got, err = tx.LiveLinkProposalsOfPR(n); return err }); err != nil {
			t.Fatal(err)
		}
		return got
	}
	got, ok := read(chg1)
	if !ok || !got.ProposedAt.Equal(p.ProposedAt) {
		t.Fatalf("%v %+v", ok, got)
	}
	got.ProposedAt = p.ProposedAt
	if got != p {
		t.Errorf("read back\n%+v\nwant\n%+v", got, p)
	}
	if _, ok := read(chg2); ok {
		t.Error("a change with none has one")
	}
	if l := live(42); len(l) != 1 || l[0].ChangeID != chg1 {
		t.Errorf("live of 42: %+v", l)
	}
	if l := live(43); len(l) != 0 {
		t.Errorf("live of 43: %+v", l)
	}

	// Put again: replaced (the head's oid and title of a new reading).
	p.HeadOID, p.Title = oid("c"), "Fix it again"
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutLinkProposal(p) }); err != nil {
		t.Fatal(err)
	}
	if got, _ := read(chg1); got.HeadOID != oid("c") || got.Title != "Fix it again" {
		t.Errorf("not replaced: %+v", got)
	}

	// Approved: the record stays, it is no longer live, and it is not put, approved or
	// deleted again.
	fp := strings.Repeat("f", 64)
	if err := s.Update(ctx, func(tx *Tx) error { return tx.ApproveLinkProposal(chg1, "apv_1", actor.UserWeb, t0, fp) }); err != nil {
		t.Fatal(err)
	}
	got, _ = read(chg1)
	if !got.Approved() || got.ApprovalID != "apv_1" || got.ApprovedBy != actor.UserWeb || !got.ApprovedAt.Equal(t0) || got.Fingerprint != fp {
		t.Errorf("approved: %+v", got)
	}
	if l := live(42); len(l) != 0 {
		t.Errorf("an approved proposal is live: %+v", l)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.ApproveLinkProposal(chg1, "apv_2", actor.UserTUI, t0, fp) }); !errors.Is(err, review.ErrNoLinkProposal) {
		t.Errorf("approved twice: %v", err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutLinkProposal(sampleLinkProposal(chg1)) }); err == nil {
		t.Error("an approved proposal put again")
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.DeleteLinkProposal(chg1) }); err != nil {
		t.Fatal(err)
	}
	if got, ok := read(chg1); !ok || got.ApprovalID != "apv_1" {
		t.Errorf("the record is gone: %v %+v", ok, got)
	}
}

// A proposal of a change that is not open is not live; a proposal not approved is deleted.
func TestLinkProposalLiveAndDelete(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	closed := sampleChange(chg2, "feat/y")
	closed.State = review.StateClosed
	err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		if err := tx.InsertChange(closed); err != nil {
			return err
		}
		if err := tx.PutLinkProposal(sampleLinkProposal(chg1)); err != nil {
			return err
		}
		return tx.PutLinkProposal(sampleLinkProposal(chg2))
	})
	if err != nil {
		t.Fatal(err)
	}
	var l []review.LinkProposal
	if err := s.View(ctx, func(tx *Tx) error { l, err = tx.LiveLinkProposalsOfPR(42); return err }); err != nil {
		t.Fatal(err)
	}
	if len(l) != 1 || l[0].ChangeID != chg1 {
		t.Errorf("live: %+v", l)
	}
	// A closed change's proposal is not live: it is not approved either.
	if err := s.Update(ctx, func(tx *Tx) error {
		return tx.ApproveLinkProposal(chg2, "apv_2", actor.UserTUI, t0, strings.Repeat("f", 64))
	}); !errors.Is(err, review.ErrNoLinkProposal) {
		t.Errorf("a closed change's proposal approved: %v", err)
	}
	if err := s.Update(ctx, func(tx *Tx) error { return tx.DeleteLinkProposal(chg1) }); err != nil {
		t.Fatal(err)
	}
	var ok bool
	if err := s.View(ctx, func(tx *Tx) error { _, ok, err = tx.LinkProposal(chg1); return err }); err != nil || ok {
		t.Errorf("not deleted: %v %v", ok, err)
	}
	if err := s.Update(ctx, func(tx *Tx) error {
		return tx.ApproveLinkProposal(chg1, "apv_1", actor.UserTUI, t0, strings.Repeat("f", 64))
	}); !errors.Is(err, review.ErrNoLinkProposal) {
		t.Errorf("approved with none: %v", err)
	}
}

// The store refuses an approval the domain never writes.
func TestApproveLinkProposalRefuses(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		return tx.PutLinkProposal(sampleLinkProposal(chg1))
	})
	if err != nil {
		t.Fatal(err)
	}
	fp := strings.Repeat("f", 64)
	for name, f := range map[string]func(tx *Tx) error{
		"an agent":    func(tx *Tx) error { return tx.ApproveLinkProposal(chg1, "apv_1", actor.AgentCLI, t0, fp) },
		"github":      func(tx *Tx) error { return tx.ApproveLinkProposal(chg1, "apv_1", "github:me", t0, fp) },
		"no id":       func(tx *Tx) error { return tx.ApproveLinkProposal(chg1, "", actor.UserTUI, t0, fp) },
		"no time":     func(tx *Tx) error { return tx.ApproveLinkProposal(chg1, "apv_1", actor.UserTUI, time.Time{}, fp) },
		"short print": func(tx *Tx) error { return tx.ApproveLinkProposal(chg1, "apv_1", actor.UserTUI, t0, "abc") },
		"upper print": func(tx *Tx) error {
			return tx.ApproveLinkProposal(chg1, "apv_1", actor.UserTUI, t0, strings.Repeat("F", 64))
		},
		"put approved": func(tx *Tx) error {
			p := sampleLinkProposal(chg1)
			p.ApprovedBy = actor.UserTUI
			return tx.PutLinkProposal(p)
		},
		"put with print": func(tx *Tx) error { p := sampleLinkProposal(chg1); p.Fingerprint = fp; return tx.PutLinkProposal(p) },
	} {
		if err := s.Update(ctx, f); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

// A web approval's kind decides its fingerprint (#169, design.md 5.4).
func TestWebApprovalKinds(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	fp := strings.Repeat("e", 64)
	w := func(id, kind, print string) outbox.WebApproval {
		return outbox.WebApproval{ApprovalID: id, Kind: kind, Fingerprint: print, CredentialID: "Y3JlZA", ChallengeInput: "aW4",
			ClientDataJSON: "e30", AuthenticatorData: "YXV0aA", Signature: "c2ln", CreatedAt: t0}
	}
	for _, in := range []outbox.WebApproval{w("apv_1", "", ""), w("apv_2", outbox.WebKindOutbox, ""), w("apv_3", outbox.WebKindLinkPR, fp)} {
		if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertWebApproval(in) }); err != nil {
			t.Fatalf("%s: %v", in.ApprovalID, err)
		}
	}
	for id, want := range map[string][2]string{"apv_1": {"outbox", ""}, "apv_2": {"outbox", ""}, "apv_3": {"link_pr", fp}} {
		var got outbox.WebApproval
		var ok bool
		var err error
		if err := s.View(ctx, func(tx *Tx) error { got, ok, err = tx.WebApproval(id); return err }); err != nil || !ok {
			t.Fatal(id, ok, err)
		}
		if got.Kind != want[0] || got.Fingerprint != want[1] {
			t.Errorf("%s: %q %q", id, got.Kind, got.Fingerprint)
		}
	}
	for name, in := range map[string]outbox.WebApproval{
		"outbox with print":  w("apv_4", outbox.WebKindOutbox, fp),
		"link without print": w("apv_5", outbox.WebKindLinkPR, ""),
		"link short print":   w("apv_6", outbox.WebKindLinkPR, "abc"),
		"another kind":       w("apv_7", "merge", ""),
	} {
		if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertWebApproval(in) }); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

// The table refuses a proposal the domain never writes (design.md 2 章).
func TestLinkProposalTableChecks(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	ts, fp := fmtTime(t0), strings.Repeat("f", 64)
	type row struct {
		change, repo                  string
		number                        int
		node, head, base, oid, author string
		title, by                     string
		apID, apBy, apAt, print       any
	}
	ok := row{chg1, "octo/hello", 42, "PR_1", "feat/x", "main", oid("a"), "me", "t", "agent:cli", nil, nil, nil, nil}
	ins := func(r row) error {
		_, err := s.db.Exec(`INSERT INTO link_proposals (change_id, repo, pr_number, pr_node_id, head_branch, base_branch, head_oid, author,
  title, proposed_by, proposed_at, approval_id, approved_by, approved_at, fingerprint) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			r.change, r.repo, r.number, r.node, r.head, r.base, r.oid, r.author, r.title, r.by, ts, r.apID, r.apBy, r.apAt, r.print)
		if err == nil {
			_, _ = s.db.Exec(`DELETE FROM link_proposals`)
		}
		return err
	}
	edit := func(f func(*row)) row { r := ok; f(&r); return r }
	for name, r := range map[string]row{
		"no change":         edit(func(r *row) { r.change = "chg_none" }),
		"short repo":        edit(func(r *row) { r.repo = "ab" }),
		"number 0":          edit(func(r *row) { r.number = 0 }),
		"number too big":    edit(func(r *row) { r.number = 1000000001 }),
		"empty node":        edit(func(r *row) { r.node = "" }),
		"empty head":        edit(func(r *row) { r.head = "" }),
		"head of 256":       edit(func(r *row) { r.head = strings.Repeat("a", 256) }),
		"empty base":        edit(func(r *row) { r.base = "" }),
		"oid of 41":         edit(func(r *row) { r.oid = strings.Repeat("a", 41) }),
		"empty author":      edit(func(r *row) { r.author = "" }),
		"author of 40":      edit(func(r *row) { r.author = strings.Repeat("a", 40) }),
		"title of 257":      edit(func(r *row) { r.title = strings.Repeat("題", 257) }),
		"empty writer":      edit(func(r *row) { r.by = "" }),
		"approved by agent": edit(func(r *row) { r.apID, r.apBy, r.apAt, r.print = "apv_1", "agent:cli", ts, fp }),
		"only approved_by":  edit(func(r *row) { r.apBy = "user:tui" }),
		"no fingerprint":    edit(func(r *row) { r.apID, r.apBy, r.apAt = "apv_1", "user:tui", ts }),
		"no approval id":    edit(func(r *row) { r.apBy, r.apAt, r.print = "user:tui", ts, fp }),
		"only fingerprint":  edit(func(r *row) { r.print = fp }),
		"short fingerprint": edit(func(r *row) { r.apID, r.apBy, r.apAt, r.print = "apv_1", "user:tui", ts, "abc" }),
	} {
		if err := ins(r); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	for name, r := range map[string]row{
		"proposed":     ok,
		"approved":     edit(func(r *row) { r.apID, r.apBy, r.apAt, r.print = "apv_1", "user:web", ts, fp }),
		"title of 256": edit(func(r *row) { r.title = strings.Repeat("題", 256) }),
		"empty title":  edit(func(r *row) { r.title = "" }),
		"sha-256 oid":  edit(func(r *row) { r.oid = strings.Repeat("a", 64) }),
	} {
		if err := ins(r); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The title is GitHub's: read back through the store's driver, its control characters do
// not reach a screen.
func TestLinkProposalTitleReadSafe(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	p := sampleLinkProposal(chg1)
	p.Title = "a\x1b]8;;http://x\x07b‮c"
	err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
			return err
		}
		return tx.PutLinkProposal(p)
	})
	if err != nil {
		t.Fatal(err)
	}
	var got review.LinkProposal
	if err := s.View(ctx, func(tx *Tx) error { got, _, err = tx.LinkProposal(chg1); return err }); err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(got.Title, "\x1b\x07‮") {
		t.Errorf("title %q", got.Title)
	}
}
