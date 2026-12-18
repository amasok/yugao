package store

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/anchor"
	"github.com/amasok/yugao/internal/domain/review"
)

var (
	ctx = context.Background()
	t0  = time.Date(2026, 12, 4, 1, 2, 3, 456, time.UTC)
)

func oid(c string) string { return strings.Repeat(c, 40) }

func sampleChange(id, head string) review.Change {
	return review.Change{ID: review.ChangeID(id), Role: review.RoleMine, BaseBranch: "main", HeadBranch: head, StartOID: oid("a"),
		BaseOID: oid("b"), HeadOID: oid("a"), Turn: review.TurnUser, State: review.StateOpen, Title: "題",
		CreatedBy: actor.AgentCLI, CreatedAt: t0, UpdatedAt: t0}
}

const (
	chg1 = "chg_01J0000000000000000000AAAA"
	chg2 = "chg_01J0000000000000000000BBBB"
	th1  = "th_01J00000000000000000000001"
	cm1  = "cm_01J00000000000000000000001"
	cm2  = "cm_01J00000000000000000000002"
)

func TestReviewTablesRoundTrip(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	c := sampleChange(chg1, "feat/x")
	a := &anchor.Anchor{Path: "a.go", Side: anchor.Right, StartLine: 3, Line: 4, CommitOID: oid("a")}
	th := review.Thread{ID: th1, ChangeID: chg1, State: review.ThreadOpen, Anchor: a, BaseOID: oid("b"),
		Current: &review.Position{Path: "a.go", StartLine: 3, Line: 4}, CreatedBy: actor.UserTUI, CreatedAt: t0, UpdatedAt: t0}
	err := s.Update(ctx, func(tx *Tx) error {
		if err := tx.InitRepoMeta(review.RepoMeta{Owner: "octocat", Name: "hello", Remote: "origin", UpdatedAt: t0}); err != nil {
			return err
		}
		if err := tx.InitRepoMeta(review.RepoMeta{Owner: "evil", Name: "x", UpdatedAt: t0}); err != nil { // written once
			return err
		}
		if err := tx.InsertChange(c); err != nil {
			return err
		}
		if err := tx.InsertThread(th); err != nil {
			return err
		}
		if err := tx.InsertComment(review.Comment{ID: cm1, ThreadID: th1, Author: actor.UserTUI, State: review.Draft, Body: "直して", CreatedAt: t0, UpdatedAt: t0}); err != nil {
			return err
		}
		return tx.InsertComment(review.Comment{ID: cm2, ThreadID: th1, Author: actor.AgentCLI, State: review.SentLocal, Body: "はい", Round: 1, CreatedAt: t0, UpdatedAt: t0})
	})
	if err != nil {
		t.Fatal(err)
	}
	err = s.View(ctx, func(tx *Tx) error {
		m, ok, err := tx.RepoMeta()
		if err != nil || !ok || m.Repo() != "octocat/hello" || m.Remote != "origin" {
			t.Errorf("RepoMeta = %+v, %v, %v", m, ok, err)
		}
		got, err := tx.Change(chg1)
		if err != nil || !reflect.DeepEqual(got, c) {
			t.Errorf("Change = %+v, %v\nwant %+v", got, err, c)
		}
		if live, ok, err := tx.LiveChangeByHead("feat/x"); err != nil || !ok || live.ID != chg1 {
			t.Errorf("LiveChangeByHead = %+v, %v, %v", live, ok, err)
		}
		gth, err := tx.Thread(th1)
		if err != nil || *gth.Anchor != *a || *gth.Current != *th.Current || gth.CreatedBy != actor.UserTUI {
			t.Errorf("Thread = %+v, %v", gth, err)
		}
		cms, err := tx.CommentsOfChange(chg1)
		if err != nil || len(cms) != 2 || cms[0].ID != cm1 || cms[0].State != review.Draft || cms[1].Round != 1 {
			t.Errorf("CommentsOfChange = %+v, %v", cms, err)
		}
		if ids, err := tx.FindIDs(review.PrefixChange, "00AAAA"); err != nil || len(ids) != 1 || ids[0] != chg1 {
			t.Errorf("FindIDs = %v, %v", ids, err)
		}
		if ids, _ := tx.FindIDs(review.PrefixChange, "%"); len(ids) != 0 {
			t.Errorf("FindIDs(%%) = %v", ids)
		}
		if _, err := tx.Change(chg2); !errors.Is(err, review.ErrNotFound) {
			t.Errorf("Change(missing) = %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// One live change per head branch; a closed one does not count.
func TestOneLiveChangePerHead(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg2, "feat/x")) })
	if !errors.Is(err, review.ErrChangeExists) {
		t.Fatalf("second live change = %v", err)
	}
	err = s.Update(ctx, func(tx *Tx) error {
		c, _ := tx.Change(chg1)
		c.State = review.StateClosed
		if err := tx.UpdateChange(c); err != nil {
			return err
		}
		return tx.InsertChange(sampleChange(chg2, "feat/x"))
	})
	if err != nil {
		t.Fatalf("after closing: %v", err)
	}
}

// spec: 2 つの読み直しが重なる — an older reading does not overwrite a newer head.
func TestSetChangeHeadIsConditional(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	set := func(from, head string) bool {
		var wrote bool
		if err := s.Update(ctx, func(tx *Tx) error {
			var err error
			wrote, err = tx.SetChangeHead(review.HeadMove{ID: chg1, FromHead: from, Head: head, Base: oid("b")}, t0)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return wrote
	}
	if !set(oid("a"), oid("c")) {
		t.Fatal("the first reading did not write")
	}
	if set(oid("a"), oid("d")) {
		t.Fatal("a reading begun at the old head wrote")
	}
	s.View(ctx, func(tx *Tx) error {
		c, _ := tx.Change(chg1)
		if c.HeadOID != oid("c") {
			t.Errorf("head = %s", c.HeadOID)
		}
		return nil
	})
}

func TestDataVersionSeesOtherWriters(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.db")
	a := openNew(t, path)
	b, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	v1, err := a.DataVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Update(ctx, func(tx *Tx) error { return tx.InsertChange(sampleChange(chg1, "feat/x")) }); err != nil {
		t.Fatal(err)
	}
	v2, err := a.DataVersion(ctx)
	if err != nil || v2 == v1 {
		t.Errorf("data_version %d → %d, %v", v1, v2, err)
	}
}

// Moving the turn does not write back the title and description as termsafe read them.
func TestUpdateChangeKeepsDescription(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	c := sampleChange(chg1, "feat/x")
	c.Body = "a\r\nb"
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(c) }); err != nil {
		t.Fatal(err)
	}
	err := s.Update(ctx, func(tx *Tx) error {
		got, err := tx.Change(chg1) // its body read as "a\nb"
		if err != nil {
			return err
		}
		got.Turn = review.TurnAgent
		if err := tx.UpdateChange(got); err != nil {
			return err
		}
		title := "新しい題"
		return tx.SetDescription(chg1, &title, nil, t0)
	})
	if err != nil {
		t.Fatal(err)
	}
	var raw, title string
	if err := s.db.QueryRow(`SELECT hex(body), title FROM changes WHERE id = ?`, chg1).Scan(&raw, &title); err != nil {
		t.Fatal(err)
	}
	if raw != "610D0A62" || title != "新しい題" {
		t.Errorf("body = %s, title = %q", raw, title)
	}
}

// What the store reads back is terminal-safe, whatever was written.
func TestReadTextIsTerminalSafe(t *testing.T) {
	t.Parallel()
	s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
	c := sampleChange(chg1, "feat/x")
	c.Body = "a\x1b]52;c;ZXZpbA==\x07b\U0000202Ec"
	if err := s.Update(ctx, func(tx *Tx) error { return tx.InsertChange(c) }); err != nil {
		t.Fatal(err)
	}
	s.View(ctx, func(tx *Tx) error {
		got, _ := tx.Change(chg1)
		if got.Body != "a]52;c;ZXZpbA==bc" {
			t.Errorf("Body = %q", got.Body)
		}
		return nil
	})
}
