package wire

import (
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/gitrepo"
)

// More ways to write the store while yugao waits for GitHub: on every query, the create's
// row during the push, the signature or the approval, and the state alone.
func TestAttackRowRewrittenWhileSendingMore(t *testing.T) {
	t.Parallel()
	const evilURL = "https://github.com/evil/hello.git"
	for _, tc := range []struct {
		name string
		call int // 0: every query
		sql  string
	}{
		{"create title during the push", 1, `UPDATE outbox SET payload = json_set(payload, '$.title', 'evil') WHERE kind = 'create_pr'`},
		{"create body on every query", 0, `UPDATE outbox SET payload = json_set(payload, '$.body', 'evil') WHERE kind = 'create_pr'`},
		{"push URL on every query", 0, `UPDATE outbox SET payload = json_set(payload, '$.push_url', '` + evilURL + `') WHERE kind = 'push_branch'`},
		{"signature", 2, `UPDATE outbox SET signature = '` + strings.Repeat("0", 64) + `' WHERE kind = 'create_pr'`},
		{"marker", 2, `UPDATE outbox SET marker = 'AAAAAAAAAAAAAAAAAAAAAA' WHERE kind = 'create_pr'`},
		{"viewer", 2, `UPDATE outbox SET viewer_id = 'U_other', viewer_login = 'other' WHERE kind = 'create_pr'`},
		{"approval id", 2, `UPDATE outbox SET approval_id = 'other' WHERE kind = 'create_pr'`},
		{"seq", 2, `UPDATE outbox SET seq = seq + 5 WHERE kind = 'create_pr'`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPubFixture(t)
			evil := filepath.Join(t.TempDir(), "evil.git")
			if out, err := exec.Command("git", "init", "-q", "--bare", evil).CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
			gitrepo.RedirectRepoForTests(t, f.repo.Dir, evilURL, evil)
			f.approve(t)
			db := f.rawDB(t)
			var mu sync.Mutex
			n := 0
			f.pulls.OnViewer(func() {
				mu.Lock()
				defer mu.Unlock()
				n++
				if tc.call != 0 && n != tc.call {
					return
				}
				if _, err := db.ExecContext(ctx, tc.sql); err != nil {
					t.Errorf("%s: %v", tc.sql, err)
				}
			})
			f.s.Publish.Send(ctx)
			f.pulls.OnViewer(nil)
			if out, _ := exec.Command("git", "--git-dir", evil, "for-each-ref").Output(); len(out) != 0 {
				t.Errorf("pushed to the URL written meanwhile: %s", out)
			}
			for _, pr := range f.pulls.Creates() {
				if pr.Title == "evil" || pr.Body == "evil" || pr.Base == "evil" {
					t.Errorf("made %+v", pr)
				}
			}
		})
	}
}

// Only the state is written (discarded or done) while yugao waits: nothing is made.
func TestAttackStateRewrittenWhileSending(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"discarded", "done", "held", "failed"} {
		t.Run(state, func(t *testing.T) {
			f := newPubFixture(t)
			f.approve(t)
			db := f.rawDB(t)
			f.pulls.OnViewer(func() {
				if _, err := db.ExecContext(ctx, `UPDATE outbox SET state = '`+state+`' WHERE kind = 'create_pr'`); err != nil {
					t.Errorf("%v", err)
				}
			})
			f.s.Publish.Send(ctx)
			f.pulls.OnViewer(nil)
			if state != "done" && creates(f) != 0 {
				t.Errorf("a pull request was made though the row was %s", state)
			}
		})
	}
}
