package app

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// rowsPeeker reads like storePeeker but reports status for every repository, rows kept.
type rowsPeeker struct {
	storePeeker
	status string
}

func (p rowsPeeker) Peek(ctx context.Context, key string) (readmodel.CrossRepo, error) {
	r, err := p.storePeeker.Peek(ctx, key)
	r.Status = p.status
	return r, err
}

// A repository not read as OK is not synced, whatever rows it came back with.
func TestAttackCrossSyncSkipsReposNotOK(t *testing.T) {
	t.Parallel()
	for _, st := range []string{readmodel.CrossUnreadable, readmodel.CrossMissing} {
		c := newCrossSync(t, "repo")
		c.cross = NewCross(c.reg, rowsPeeker{storePeeker{c.fixes}, st}, c.others, c.syncers, c.fixes["repo"].clock)
		if res := c.sync(t); res.Tried != 0 || c.asked() != 0 || len(c.syncers.opened) != 0 {
			t.Errorf("%s: sync %+v, asked %d, opened %v", st, res, c.asked(), c.syncers.opened)
		}
	}
}

// A rate limit received is noted on the change that met it.
func TestAttackCrossSyncRateLimitNote(t *testing.T) {
	t.Parallel()
	c := newCrossSync(t, "repo")
	f := c.fixes["repo"]
	f.gh.err = &review.RateLimitedError{Until: f.clock.Now().Add(0)}
	c.sync(t)
	notes := c.cross.SyncNotes()
	if len(notes) != 1 || notes[0].ChangeID == "" || notes[0].Text == "" {
		t.Errorf("notes = %+v", notes)
	}
}
