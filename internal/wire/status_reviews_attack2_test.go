package wire

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/readmodel"
)

// In a folder, the state folder may be inside the folder (a folder of ~ holds
// ~/.local/state) but not inside a registered repository.
func TestAttackStatusReviewsFolderModeStateFolderPlace(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	// Inside the folder, outside every registered repository: ok.
	state := filepath.Join(x.folder, "state-home", "yugao")
	if r := x.read(t, x.folder, state); r.State != readmodel.ReviewsOK {
		t.Errorf("inside the folder: %+v", r)
	}
	// Inside a registered repository (its work tree, its .git): not used, not asked.
	for _, sub := range []string{"state", ".git/state"} {
		inside := filepath.Join(x.f.repo.Dir, sub, "yugao")
		n0 := x.asked()
		r := x.read(t, x.folder, inside)
		if r.State != readmodel.ReviewsUnavailable || x.asked() != n0 {
			t.Errorf("%s: %+v, asked %d", sub, r, x.asked()-n0)
		}
		if _, err := os.Lstat(gateFile(inside)); !os.IsNotExist(err) {
			t.Errorf("%s: a file was made in the repository: %v", sub, err)
		}
	}
}

// Without a token: every call says to log in, never waits, and reads at once after.
func TestAttackStatusReviewsNoTokenNeverWaits(t *testing.T) {
	t.Parallel()
	for name, cause := range map[string]error{"not logged in": outbox.ErrNotLoggedIn, "no gh": outbox.ErrNoGH} {
		t.Run(name, func(t *testing.T) {
			x := newReviewsFx(t)
			state := x.state(t)
			noToken := []Option{WithGitHubClient(func(context.Context) (*github.Client, error) { return nil, cause }),
				func(o *options) { o.stateDir = state }, WithStatusReviews()}
			for _, dir := range []string{x.folder, x.f.repo.Dir} {
				for i := 0; i < 3; i++ {
					s, err := OpenStatus(ctx, dir, append([]Option{WithEnv(tenv(t))}, noToken...)...)
					if err != nil {
						t.Fatal(err)
					}
					st, err := s.ReadWith(ctx, askReviews)
					if err != nil || st.Reviews == nil {
						t.Fatalf("%v %+v", err, st.Reviews)
					}
					r := st.Reviews
					if r.State != readmodel.ReviewsUnavailable || !strings.Contains(r.Reason, "gh auth login") || r.RetryAfterSec != 0 {
						t.Fatalf("%s call %d = %+v", dir, i, r)
					}
				}
			}
			// Logged in: read at once, the gap was not used up.
			if r := x.read(t, x.folder, state); r.State != readmodel.ReviewsOK {
				t.Errorf("after logging in = %+v", r)
			}
		})
	}
}
