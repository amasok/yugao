package store

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
)

// Attack tests of link_proposals and web_approvals' kind (#169 a).

const (
	chg3 = "chg_01J0000000000000000000CCCC"
	chg4 = "chg_01J0000000000000000000DDDD"
	chg5 = "chg_01J0000000000000000000EEEE"
	chg6 = "chg_01J0000000000000000000FFFF"
)

func linkFP(c string) string { return strings.Repeat(c, 64) }

func seedLink(t *testing.T, s *Store, ids ...string) {
	t.Helper()
	err := s.Update(ctx, func(tx *Tx) error {
		for i, id := range ids {
			if err := tx.InsertChange(sampleChange(id, "feat/b"+string(rune('a'+i)))); err != nil {
				return err
			}
			if err := tx.PutLinkProposal(sampleLinkProposal(id)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func readLink(t *testing.T, s *Store, id string) (review.LinkProposal, bool) {
	t.Helper()
	var p review.LinkProposal
	var ok bool
	var err error
	if e := s.View(ctx, func(tx *Tx) error { p, ok, err = tx.LinkProposal(review.ChangeID(id)); return err }); e != nil {
		t.Fatal(e)
	}
	return p, ok
}

// An approved proposal is a record: it is not replaced, not deleted, not approved twice,
// and nothing about it changes by the attempts.
func TestAttackApprovedLinkProposalIsFrozen(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	seedLink(t, s, chg1)
	approved := t0.Add(time.Minute)
	if err := s.Update(ctx, func(tx *Tx) error {
		return tx.ApproveLinkProposal(chg1, "apv_1", actor.UserTUI, approved, linkFP("a"))
	}); err != nil {
		t.Fatal(err)
	}
	before, _ := readLink(t, s, chg1)
	if !before.Approved() || before.Fingerprint != linkFP("a") || before.ApprovalID != "apv_1" || before.ApprovedBy != actor.UserTUI {
		t.Fatalf("%+v", before)
	}

	// A second approval, by the same or another user, with another fingerprint.
	for _, by := range []actor.Actor{actor.UserTUI, actor.UserWeb} {
		err := s.Update(ctx, func(tx *Tx) error {
			return tx.ApproveLinkProposal(chg1, "apv_2", by, approved.Add(time.Hour), linkFP("b"))
		})
		if !errors.Is(err, review.ErrNoLinkProposal) {
			t.Errorf("second approval by %s: %v", by, err)
		}
	}
	// A replacement, as an agent would put it, pointing at another pull request.
	other := sampleLinkProposal(chg1)
	other.Number, other.NodeID, other.HeadBranch = 99, "PR_99", "feat/evil"
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutLinkProposal(other) }); err == nil {
		t.Error("an approved proposal was replaced")
	}
	// A delete.
	if err := s.Update(ctx, func(tx *Tx) error { return tx.DeleteLinkProposal(chg1) }); err != nil {
		t.Errorf("delete of an approved proposal is not an error: %v", err)
	}
	after, ok := readLink(t, s, chg1)
	if !ok || after != before {
		t.Errorf("the record changed\nbefore %+v\nafter  %+v", before, after)
	}
	// An approved proposal is not live.
	var live []review.LinkProposal
	if err := s.View(ctx, func(tx *Tx) (err error) { live, err = tx.LiveLinkProposalsOfPR(42); return }); err != nil {
		t.Fatal(err)
	}
	if len(live) != 0 {
		t.Errorf("approved is live: %+v", live)
	}
}

// A failed Put in a transaction takes the rest of it back (the row is not half written).
func TestAttackLinkProposalPutRollsBack(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	seedLink(t, s, chg1)
	_ = s.Update(ctx, func(tx *Tx) error {
		return tx.ApproveLinkProposal(chg1, "apv_1", actor.UserTUI, t0, linkFP("a"))
	})
	err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg2, "feat/other")); err != nil {
			return err
		}
		if err := tx.PutLinkProposal(sampleLinkProposal(chg2)); err != nil {
			return err
		}
		return tx.PutLinkProposal(sampleLinkProposal(chg1)) // refused: approved
	})
	if err == nil {
		t.Fatal("no error")
	}
	if _, ok := readLink(t, s, chg2); ok {
		t.Error("the first put of a failed transaction stayed")
	}
}

// An unapproved proposal is replaced as a whole (one row a change), never merged.
func TestAttackLinkProposalReplaceWholly(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	seedLink(t, s, chg1)
	p, _ := readLink(t, s, chg1)
	p.Repo, p.Number, p.NodeID, p.HeadBranch, p.BaseBranch = "octo/other", 7, "PR_7", "feat/z", "develop"
	p.HeadOID, p.Author, p.Title, p.ProposedBy, p.ProposedAt = oid("c"), "you", "t2", actor.AgentCLI, t0.Add(time.Hour)
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutLinkProposal(p) }); err != nil {
		t.Fatal(err)
	}
	got, _ := readLink(t, s, chg1)
	if got.Repo != p.Repo || got.Number != 7 || got.NodeID != "PR_7" || got.HeadBranch != "feat/z" || got.BaseBranch != "develop" ||
		got.HeadOID != oid("c") || got.Author != "you" || got.Title != "t2" || got.ProposedBy != actor.AgentCLI || !got.ProposedAt.Equal(p.ProposedAt) {
		t.Errorf("%+v", got)
	}
	var n int
	if err := s.db.QueryRow(`SELECT count(*) FROM link_proposals`).Scan(&n); err != nil || n != 1 {
		t.Errorf("%d rows (%v)", n, err)
	}
}

// A proposal needs its change; a change that is gone leaves no proposal behind.
func TestAttackLinkProposalNeedsChange(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutLinkProposal(sampleLinkProposal(chg1)) }); err == nil {
		t.Error("a proposal of a change that is not there")
	}
	// Approving a change that has none.
	if err := s.Update(ctx, func(tx *Tx) error {
		return tx.ApproveLinkProposal("chg_01HZZZZZZZZZZZZZZZZZZZZZZZ", "apv_1", actor.UserTUI, t0, linkFP("a"))
	}); !errors.Is(err, review.ErrNoLinkProposal) {
		t.Errorf("%v", err)
	}
	// Deleting one that is not there is not an error.
	if err := s.Update(ctx, func(tx *Tx) error { return tx.DeleteLinkProposal(chg1) }); err != nil {
		t.Error(err)
	}
}

// Two approvals of one proposal at once: exactly one wins.
func TestAttackLinkProposalConcurrentApproval(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	seedLink(t, s, chg1)
	const n = 8
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			by := actor.UserTUI
			if i%2 == 1 {
				by = actor.UserWeb
			}
			errs[i] = s.Update(ctx, func(tx *Tx) error {
				return tx.ApproveLinkProposal(chg1, "apv_"+string(rune('a'+i)), by, t0.Add(time.Duration(i)*time.Second), linkFP(string(rune('0'+i))))
			})
		}()
	}
	wg.Wait()
	won := 0
	for i, err := range errs {
		switch {
		case err == nil:
			won++
		case errors.Is(err, review.ErrNoLinkProposal):
		default:
			t.Errorf("approval %d: %v", i, err)
		}
	}
	if won != 1 {
		t.Fatalf("%d approvals won", won)
	}
	p, _ := readLink(t, s, chg1)
	// The row is one approval's whole: id, writer and fingerprint are the same one's.
	i := int(p.ApprovalID[len("apv_")] - 'a')
	if p.Fingerprint != linkFP(string(rune('0'+i))) || (i%2 == 1) != (p.ApprovedBy == actor.UserWeb) {
		t.Errorf("a mixed approval: %+v", p)
	}
}

// Proposals of a pull request: only the open, unapproved ones of that number, oldest first.
func TestAttackLiveLinkProposalsOfPR(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	ids := []string{chg1, chg2, chg3, chg4}
	for i, id := range ids {
		c := sampleChange(id, "feat/q"+string(rune('a'+i)))
		switch id {
		case chg2:
			c.State = review.StateClosed
		case chg3:
			c.State = review.StatePublished
		}
		p := sampleLinkProposal(id)
		p.ProposedAt = t0.Add(time.Duration(len(ids)-i) * time.Minute) // chg4 is the oldest
		if id == chg4 {
			p.Number, p.NodeID = 43, "PR_43"
		}
		if err := s.Update(ctx, func(tx *Tx) error {
			if err := tx.InsertChange(c); err != nil {
				return err
			}
			return tx.PutLinkProposal(p)
		}); err != nil {
			t.Fatal(err)
		}
	}
	// A fifth: open, same number, approved.
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg5, "feat/qe")); err != nil {
			return err
		}
		if err := tx.PutLinkProposal(sampleLinkProposal(chg5)); err != nil {
			return err
		}
		return tx.ApproveLinkProposal(chg5, "apv_5", actor.UserWeb, t0, linkFP("5"))
	}); err != nil {
		t.Fatal(err)
	}
	get := func(n int) []review.LinkProposal {
		var l []review.LinkProposal
		if err := s.View(ctx, func(tx *Tx) (err error) { l, err = tx.LiveLinkProposalsOfPR(n); return }); err != nil {
			t.Fatal(err)
		}
		return l
	}
	if l := get(42); len(l) != 1 || string(l[0].ChangeID) != chg1 {
		t.Errorf("42: %+v", l)
	}
	if l := get(43); len(l) != 1 || string(l[0].ChangeID) != chg4 {
		t.Errorf("43: %+v", l)
	}
	for _, n := range []int{0, -1, 44, 1_000_000_000} {
		if l := get(n); len(l) != 0 {
			t.Errorf("%d: %+v", n, l)
		}
	}
	// Two open ones of the same number come oldest first.
	if err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InsertChange(sampleChange(chg6, "feat/qf")); err != nil {
			return err
		}
		p := sampleLinkProposal(chg6)
		p.ProposedAt = t0.Add(-time.Hour)
		return tx.PutLinkProposal(p)
	}); err != nil {
		t.Fatal(err)
	}
	if l := get(42); len(l) != 2 || string(l[0].ChangeID) != chg6 || string(l[1].ChangeID) != chg1 {
		t.Errorf("order: %+v", l)
	}
	// Closing the change makes its proposal not live without touching the row.
	if err := s.Update(ctx, func(tx *Tx) error {
		_, err := tx.tx.ExecContext(tx.ctx, `UPDATE changes SET state = 'closed' WHERE id = ?`, chg6)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if l := get(42); len(l) != 1 || string(l[0].ChangeID) != chg1 {
		t.Errorf("after closing: %+v", l)
	}
	if _, ok := readLink(t, s, chg6); !ok {
		t.Error("the row went")
	}
}

// What is written as the title is what a screen gets back, without anything a terminal acts
// on, for each way to hide it; the other values are read through the driver the same way.
func TestAttackLinkProposalReadsSafe(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	seedLink(t, s, chg1)
	evil := "x\x1b[2J\x1b]52;c;ZXZpbA==\x07‮⁦\U000e0041\u0085y"
	if _, err := s.db.Exec(`UPDATE link_proposals SET title = ?, author = ?, head_branch = ?, repo = ?`, evil, evil, evil, "octo/"+evil); err != nil {
		t.Fatal(err)
	}
	p, ok := readLink(t, s, chg1)
	if !ok {
		t.Fatal("gone")
	}
	for name, v := range map[string]string{"title": p.Title, "author": p.Author, "head": p.HeadBranch, "repo": p.Repo} {
		if strings.ContainsAny(v, "\x1b\x07‮⁦\u0085") || strings.ContainsRune(v, 0xE0041) {
			t.Errorf("%s %q", name, v)
		}
	}
	// By the live reader too.
	var live []review.LinkProposal
	if err := s.View(ctx, func(tx *Tx) (err error) { live, err = tx.LiveLinkProposalsOfPR(42); return }); err != nil {
		t.Fatal(err)
	}
	if len(live) != 1 || strings.ContainsAny(live[0].Title, "\x1b\x07‮") {
		t.Errorf("%+v", live)
	}
}

// A proposed_by with a hidden character is read as no proposal, never as the clean name
// left after the driver drops the character (another agent's): by LinkProposal and by
// the live reader (as review_proposals', #168).
func TestAttackLinkProposalHiddenWriterIsNone(t *testing.T) {
	t.Parallel()
	for name, q := range map[string]string{
		"ctl":  `UPDATE link_proposals SET proposed_by = 'agent:mcp:clau' || char(27) || 'de'`,
		"bidi": `UPDATE link_proposals SET proposed_by = 'agent:mcp:clau' || char(8238) || 'de'`,
		"tag":  `UPDATE link_proposals SET proposed_by = 'agent:mcp:clau' || char(917569) || 'de'`,
		"C1":   `UPDATE link_proposals SET proposed_by = 'agent:c' || char(155) || 'li'`,
		// Only an agent proposes: a user named as the writer is none too.
		"user": `UPDATE link_proposals SET proposed_by = 'user:tui'`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
			seedLink(t, s, chg1)
			if _, err := s.db.Exec(q); err != nil {
				t.Fatal(err)
			}
			if got, ok := readLink(t, s, chg1); ok {
				t.Errorf("read %+v", got)
			}
			var live []review.LinkProposal
			if err := s.View(ctx, func(tx *Tx) (err error) { live, err = tx.LiveLinkProposalsOfPR(42); return }); err != nil {
				t.Fatal(err)
			}
			if len(live) != 0 {
				t.Errorf("live = %+v", live)
			}
		})
	}
	// A clean writer is read as it is.
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	seedLink(t, s, chg1)
	if _, err := s.db.Exec(`UPDATE link_proposals SET proposed_by = 'agent:mcp:claude'`); err != nil {
		t.Fatal(err)
	}
	if got, ok := readLink(t, s, chg1); !ok || got.ProposedBy != "agent:mcp:claude" {
		t.Errorf("clean: %v %+v", ok, got)
	}
}

// The CHECKs hold for the writes of the store too (the title in characters, not bytes).
func TestAttackLinkProposalStoreWritesAtTheLimits(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	p := sampleLinkProposal(chg1)
	p.Title = strings.Repeat("題", review.MaxPRTitle)
	p.HeadBranch = strings.Repeat("a", 255)
	p.Author = strings.Repeat("a", 39)
	p.NodeID = strings.Repeat("N", 100)
	p.Repo = "octo/" + strings.Repeat("r", 100)
	p.Number = review.MaxPRNumber
	p.HeadOID = oid64()
	if err := s.Update(ctx, func(tx *Tx) error { return tx.PutLinkProposal(p) }); err != nil {
		t.Fatal(err)
	}
	got, _ := readLink(t, s, chg1)
	got.ProposedAt = p.ProposedAt
	if got != p {
		t.Errorf("%+v", got)
	}
	// Past a limit, the write fails and the row stays as it was.
	for name, edit := range map[string]func(*review.LinkProposal){
		"title":  func(p *review.LinkProposal) { p.Title = strings.Repeat("題", review.MaxPRTitle+1) },
		"head":   func(p *review.LinkProposal) { p.HeadBranch = strings.Repeat("a", 256) },
		"author": func(p *review.LinkProposal) { p.Author = strings.Repeat("a", 40) },
		"number": func(p *review.LinkProposal) { p.Number = review.MaxPRNumber + 1 },
		"oid":    func(p *review.LinkProposal) { p.HeadOID = strings.Repeat("a", 41) },
		"writer": func(p *review.LinkProposal) { p.ProposedBy = "" },
	} {
		q := p
		edit(&q)
		if err := s.Update(ctx, func(tx *Tx) error { return tx.PutLinkProposal(q) }); err == nil {
			t.Errorf("%s: written", name)
		}
	}
	if again, _ := readLink(t, s, chg1); again != got {
		t.Error("the row changed")
	}
}

func oid64() string { return strings.Repeat("e", 64) }

// Web approvals: the same approval cannot be kept twice, whatever its kind, and the
// kind and fingerprint read back are the ones written.
func TestAttackWebApprovalKinds(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	w := func(id, kind, fp string) outbox.WebApproval {
		return outbox.WebApproval{ApprovalID: id, Kind: kind, Fingerprint: fp, CredentialID: "Y3JlZA", ChallengeInput: "aW4",
			ClientDataJSON: "e30", AuthenticatorData: "YXV0aA", Signature: "c2ln", CreatedAt: t0}
	}
	put := func(in outbox.WebApproval) error {
		return s.Update(ctx, func(tx *Tx) error { return tx.InsertWebApproval(in) })
	}
	if err := put(w("apv_1", outbox.WebKindLinkPR, linkFP("a"))); err != nil {
		t.Fatal(err)
	}
	// The same id again, as the other kind or the same: refused, the first stays.
	if err := put(w("apv_1", outbox.WebKindOutbox, "")); err == nil {
		t.Error("an approval kept twice as another kind")
	}
	if err := put(w("apv_1", outbox.WebKindLinkPR, linkFP("b"))); err == nil {
		t.Error("an approval kept twice with another fingerprint")
	}
	var got outbox.WebApproval
	if err := s.View(ctx, func(tx *Tx) (err error) { got, _, err = tx.WebApproval("apv_1"); return }); err != nil {
		t.Fatal(err)
	}
	if got.Kind != outbox.WebKindLinkPR || got.Fingerprint != linkFP("a") {
		t.Errorf("%+v", got)
	}
	// A fingerprint of the wrong form for a link_pr, by case, length and characters.
	for i, fp := range []string{strings.ToUpper(linkFP("a")), linkFP("a")[:63], linkFP("a") + "a", linkFP("g"), linkFP("a")[:63] + "\n", " " + linkFP("a")[:63]} {
		if err := put(w("apv_x"+string(rune('a'+i)), outbox.WebKindLinkPR, fp)); err == nil {
			t.Errorf("fingerprint %q kept", fp)
		}
	}
	// A kind of the other's spelling.
	for _, k := range []string{"LINK_PR", "link-pr", "outbox ", "link_pr\n", "approve_link"} {
		if err := put(w("apv_k", k, "")); err == nil {
			t.Errorf("kind %q kept", k)
		}
		if err := put(w("apv_k", k, linkFP("a"))); err == nil {
			t.Errorf("kind %q with a fingerprint kept", k)
		}
	}
	// The table itself refuses an outbox approval with a fingerprint and a link_pr without
	// one are NOT stopped by it (only the store's write is): that is a gap to know of.
	if _, err := s.db.Exec(`INSERT INTO web_approvals (approval_id, kind, fingerprint, credential_id, challenge_input, client_data_json,
  authenticator_data, signature, created_at) VALUES ('apv_raw', 'link_pr', NULL, 'a', 'a', 'a', 'a', 'a', ?)`, fmtTime(t0)); err == nil {
		t.Log("web_approvals accepts a link_pr row without a fingerprint when written outside the store")
	}
}
