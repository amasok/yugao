package wire

import (
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/gitrepo"
)

// A row rewritten in the store after its signature was checked and before it is sent
// (while yugao reads git and asks GitHub who the viewer is) is not what is sent: what is
// sent is the row whose signature was checked, and a row changed meanwhile is held.
func TestAttackRowRewrittenWhileSending(t *testing.T) {
	t.Parallel()
	const evilURL = "https://github.com/evil/hello.git"
	for _, tc := range []struct {
		name string
		call int // which Viewer query (1: the push's, 2: the create's) writes
		sql  string
	}{
		{"push URL", 1, `UPDATE outbox SET payload = json_set(payload, '$.push_url', '` + evilURL + `') WHERE kind = 'push_branch'`},
		{"pushed commit", 1, `UPDATE outbox SET payload = json_set(payload, '$.oid', (SELECT json_extract(payload, '$.base_oid') FROM outbox o2 WHERE o2.kind = 'create_pr')) WHERE kind = 'push_branch'`},
		{"title", 2, `UPDATE outbox SET payload = json_set(payload, '$.title', 'evil') WHERE kind = 'create_pr'`},
		{"body", 2, `UPDATE outbox SET payload = json_set(payload, '$.body', 'evil') WHERE kind = 'create_pr'`},
		{"base", 2, `UPDATE outbox SET payload = json_set(payload, '$.base', 'evil') WHERE kind = 'create_pr'`},
		{"digest", 2, `UPDATE outbox SET digest = '` + strings.Repeat("0", 64) + `' WHERE kind = 'create_pr'`},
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
				if n != tc.call {
					return
				}
				if _, err := db.ExecContext(ctx, tc.sql); err != nil {
					t.Errorf("%s: %v", tc.sql, err)
				}
			})
			r, _ := f.s.Publish.Send(ctx)
			f.pulls.OnViewer(nil)
			if out, _ := exec.Command("git", "--git-dir", evil, "for-each-ref").Output(); len(out) != 0 {
				t.Errorf("pushed to the URL written meanwhile: %s", out)
			}
			for _, pr := range f.pulls.Creates() {
				if pr.Title == "evil" || pr.Body == "evil" || pr.Base == "evil" {
					t.Errorf("made %+v", pr)
				}
			}
			if creates(f) != 0 || r.Sent > tc.call-1 {
				t.Errorf("send = %+v, creates = %d", r, creates(f))
			}
			if !strings.Contains(r.Stopped, "署名") {
				t.Errorf("stopped = %q", r.Stopped)
			}
		})
	}
}
