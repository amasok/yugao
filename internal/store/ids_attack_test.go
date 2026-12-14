package store

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// Every read that makes an id of review's id types refuses a row whose id is not of its
// form, for each shape, and never puts the value in the error (C13, #154).

var badIDTails = map[string]string{
	"empty":     "",
	"short":     "01J0",
	"lower":     "01j00000000000000000000001",
	"long":      "01J000000000000000000000019",
	"letter U":  "01J0000000000000000000000U",
	"newline":   "01J0000000000000000000001\n",
	"escape":    "\x1b[31mEVIL000000000000000000",
	"nul":       "01J000000\x00000000000000000",
	"multibyte": "あいうえお",
}

func TestAttackReadsRefuseEveryShapeOfAMalformedID(t *testing.T) {
	t.Parallel()
	for name, tail := range badIDTails {
		for _, kind := range []string{"chg_", "th_", "cm_", "wrongprefix_", ""} {
			t.Run(name+"/"+kind, func(t *testing.T) {
				t.Parallel()
				badChange := review.ChangeID(kind + tail)
				badThread := review.ThreadID(kind + tail)
				s := openNew(t, filepath.Join(t.TempDir(), "s.db"))
				check := func(what string, err, want error) {
					t.Helper()
					if !errors.Is(err, want) {
						t.Errorf("%s: err = %v, want %v", what, err, want)
						return
					}
					// "evil" is in the escape shape; the others are in the message by their text.
					if tail != "" && strings.Contains(err.Error(), tail) {
						t.Errorf("%s: the id read is in the error: %q", what, err)
					}
				}
				// chg1/th1 are good; the thread and the change with the bad id are rows too.
				err := s.Update(ctx, func(tx *Tx) error {
					if err := tx.InsertChange(sampleChange(chg1, "feat/x")); err != nil {
						return err
					}
					if err := tx.InsertChange(sampleChange(string(badChange), "feat/bad")); err != nil {
						return err
					}
					if err := tx.InsertThread(review.Thread{ID: th1, ChangeID: chg1, State: review.ThreadOpen,
						CreatedBy: actor.AgentCLI, CreatedAt: t0, UpdatedAt: t0}); err != nil {
						return err
					}
					if err := tx.InsertThread(review.Thread{ID: badThread, ChangeID: chg1, State: review.ThreadOpen,
						CreatedBy: actor.AgentCLI, CreatedAt: t0, UpdatedAt: t0}); err != nil {
						return err
					}
					if err := tx.InsertReply(review.GHReply{ID: "rp_1", ChangeID: chg1, ThreadID: badThread, Body: "x",
						WrittenBy: actor.AgentCLI, CreatedAt: t0, UpdatedAt: t0}); err != nil {
						return err
					}
					if err := tx.InsertFixLink(review.FixLink{ThreadID: badThread, OID: oid("a"), Source: review.LinkTrailer,
						LinkedBy: actor.AgentCLI, LinkedAt: t0}); err != nil {
						return err
					}
					return tx.InsertRound(review.Round{ChangeID: badChange, Number: 1, HandedOffAt: t0, HandedOffOID: oid("a")})
				})
				if err != nil {
					t.Skipf("the row cannot be written (a constraint): %v", err)
				}
				_ = s.Update(ctx, func(tx *Tx) error {
					_, err := tx.Change(badChange)
					check("Change", err, review.ErrBadChangeID)
					_, err = tx.Changes()
					check("Changes", err, review.ErrBadChangeID)
					_, err = tx.Thread(badThread)
					check("Thread", err, review.ErrBadThreadID)
					_, err = tx.Threads(chg1)
					check("Threads", err, review.ErrBadThreadID)
					_, _, err = tx.LiveReply(badThread)
					check("LiveReply", err, review.ErrBadThreadID)
					_, err = tx.RepliesOfChange(chg1)
					check("RepliesOfChange", err, review.ErrBadThreadID)
					_, err = tx.FixLinks(badThread)
					check("FixLinks", err, review.ErrBadThreadID)
					_, err = tx.FixLinksOfChange(chg1)
					check("FixLinksOfChange", err, review.ErrBadThreadID)
					_, _, err = tx.OpenRound(badChange)
					check("OpenRound", err, review.ErrBadChangeID)
					return nil
				})
			})
		}
	}
}
