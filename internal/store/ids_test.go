package store

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// A row whose id is not of its form (written over by another process, say) is read as an
// error, never as a value of review's id types (C13, #154); the id itself is not in the
// error.
func TestReadingAMalformedIDIsRefused(t *testing.T) {
	t.Parallel()
	const bad = "evil\x1b[31m"
	for _, tc := range []struct {
		name  string
		write func(tx *Tx) error
		read  func(tx *Tx) error
		want  error
	}{
		{"a change", func(tx *Tx) error {
			return tx.InsertChange(sampleChange("chg_"+bad, "feat/bad"))
		}, func(tx *Tx) error {
			_, err := tx.Changes()
			return err
		}, review.ErrBadChangeID},
		{"a thread", func(tx *Tx) error {
			return tx.InsertThread(review.Thread{ID: review.ThreadID("th_" + bad), ChangeID: chg1, State: review.ThreadOpen,
				CreatedBy: actor.AgentCLI, CreatedAt: t0, UpdatedAt: t0})
		}, func(tx *Tx) error {
			_, err := tx.Threads(chg1)
			return err
		}, review.ErrBadThreadID},
		{"a comment", func(tx *Tx) error {
			return tx.InsertComment(review.Comment{ID: review.CommentID("cm_" + bad), ThreadID: th1, Author: actor.AgentCLI,
				State: review.SentLocal, Body: "x", CreatedAt: t0, UpdatedAt: t0})
		}, func(tx *Tx) error {
			_, err := tx.Comments(th1)
			return err
		}, review.ErrBadCommentID},
		{"a comment of the change", func(tx *Tx) error {
			return tx.InsertComment(review.Comment{ID: review.CommentID("cm_" + bad), ThreadID: th1, Author: actor.AgentCLI,
				State: review.SentLocal, Body: "x", CreatedAt: t0, UpdatedAt: t0})
		}, func(tx *Tx) error {
			_, err := tx.CommentsOfChange(chg1)
			return err
		}, review.ErrBadCommentID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
			err := s.Update(ctx, func(tx *Tx) error {
				if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
					return err
				}
				if err := tx.InsertThread(review.Thread{ID: th1, ChangeID: chg1, State: review.ThreadOpen, CreatedBy: actor.AgentCLI,
					CreatedAt: t0, UpdatedAt: t0}); err != nil {
					return err
				}
				return tc.write(tx)
			})
			if err != nil {
				t.Fatal(err)
			}
			err = s.Update(ctx, tc.read)
			if !errors.Is(err, tc.want) {
				t.Fatalf("read = %v, want %v", err, tc.want)
			}
			if strings.Contains(err.Error(), "evil") {
				t.Errorf("the id read is in the error: %q", err)
			}
		})
	}
}
