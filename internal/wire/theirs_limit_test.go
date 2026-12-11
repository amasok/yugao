package wire

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
)

// fillTheirs writes n open changes of other people's pull requests straight into the
// store (numbers from 100 up, ids from first up), as another process would have.
func fillTheirs(t *testing.T, db *sql.DB, first, n int) {
	t.Helper()
	ts := time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z")
	for i := first; i < first+n; i++ {
		id := fmt.Sprintf("chg_01J00000000000000000%06d", i)
		if _, err := db.Exec(`INSERT INTO changes (id, role, base_branch, head_branch, start_oid, base_oid, head_oid, turn, round, state,
 title, body, pr_number, pr_node_id, pr_url, created_by, created_at, updated_at, pr_link_sig)
 VALUES (?, 'theirs', 'main', 'x', ?, ?, ?, 'user', 1, 'open', 't', '', ?, 'PR_x', 'u', 'user:tui', ?, ?, 's')`,
			id, strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("a", 40), 100+i, ts, ts); err != nil {
			t.Fatalf("raw insert: %v", err)
		}
	}
}

// One under review.MaxOpenTheirs open changes: the next one still starts (#43 item 13).
func TestTheirsLimitOneUnder(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	fillTheirs(t, w.rawDB(t), 0, review.MaxOpenTheirs-1)
	c, _, err := w.s.Sync.StartTheirs(ctx, user, 2, nil)
	if err != nil {
		t.Fatalf("start at %d open: %v", review.MaxOpenTheirs-1, err)
	}
	if c.PRNumber != 2 {
		t.Errorf("change = %+v", c)
	}
}

// Another process fills the store up to review.MaxOpenTheirs while this one asks GitHub:
// the count is taken again where the change is written, and the start is refused there
// (#43 item 13).
func TestTheirsLimitReachedWhileFetching(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	db := w.rawDB(t)
	fillTheirs(t, db, 0, review.MaxOpenTheirs-1)
	var filled atomic.Bool
	base := w.fake.Client()
	hooked := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		// The first question to GitHub comes after the first count was read.
		if filled.CompareAndSwap(false, true) {
			fillTheirs(t, db, review.MaxOpenTheirs-1, 1)
		}
		return base.Transport.RoundTrip(r)
	})}
	s, err := Open(ctx, w.repo.Dir, WithEnv(tenv(t)), WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(w.fake.URL+"/graphql"), github.WithHTTPClient(hooked))
	}), WithWriteGap(time.Millisecond))

	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if _, _, err := s.Sync.StartTheirs(ctx, user, 2, nil); !errors.Is(err, review.ErrTooManyTheirs) {
		t.Fatalf("err = %v (filled while asking GitHub: %v)", err, filled.Load())
	}
	if !filled.Load() {
		t.Fatal("GitHub was not asked: the store was not filled in between")
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM changes WHERE role = 'theirs' AND pr_number = 2`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("a change of #2 was written past the limit (%d)", n)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
