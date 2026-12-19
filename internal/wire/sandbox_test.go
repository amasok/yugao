package wire

import (
	"bytes"
	"database/sql"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/testenv"
)

// With Docker Sandboxes the agent can write the whole repository, .git included (design.md
// 7.5): the store, .git/config and .git/hooks. What it writes there is not sent.

// held reports the latest approval's states and messages.
func (f *pubFixture) held(t *testing.T) (states, messages string) {
	t.Helper()
	var s, m []string
	for _, o := range f.ops(t) {
		s, m = append(s, o.State), append(m, string(o.Message))
	}
	return strings.Join(s, ","), strings.Join(m, " / ")
}

func (f *pubFixture) nothingSent(t *testing.T) {
	t.Helper()
	if _, ok := f.remoteOID("feat/x"); ok {
		t.Error("the branch was pushed")
	}
	if n := creates(f); n != 0 {
		t.Errorf("%d pull requests were made", n)
	}
}

// An approval written to the store, not through the TUI: its values match the change and
// git as they are, but it has no signature of the host's key.
func TestSandboxForgedApproval(t *testing.T) {
	t.Parallel()
	for _, sig := range []string{"", strings.Repeat("ab", 32)} {
		f := newPubFixture(t)
		p := f.prepare(t)
		ops, err := outbox.NewApproval(outbox.Approval{ChangeID: f.change, ApprovalID: "apv_forged", PushID: "op_forged1",
			CreateID: "op_forged2", Token: strings.Repeat("A", 22), By: user, At: time.Now(), Remote: "origin", RepoID: p.RepoID,
			Viewer: outbox.Viewer{ID: p.ViewerID, Login: string(p.Viewer)},
			Values: outbox.Fingerprint{Owner: "octo", Name: "hello", PushURL: string(p.PushURL), BaseBranch: "main", BaseOID: p.BaseOID,
				HeadBranch: "feat/x", HeadOID: p.HeadOID, Title: string(p.Title), Body: string(p.Body), ViewerID: p.ViewerID, PushRuns: p.PushRunsOf}})
		if err != nil {
			t.Fatal(err)
		}
		if err := f.s.store.Update(ctx, func(tx *store.Tx) error {
			for _, o := range ops {
				o.Signature = sig
				if err := tx.InsertOp(o); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		f.send(t)
		states, msgs := f.held(t)
		if states != "held,pending" || !strings.Contains(msgs, "承認の署名が合いません") {
			t.Errorf("signature %q: ops = %s (%s)", sig, states, msgs)
		}
		f.nothingSent(t)
	}
}

// The approval's payload changed in the store after the user approved it (and the change
// with it, so that the fingerprint matches): the signature does not.
func TestSandboxTamperedPayload(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	p := f.prepare(t)
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(p)); err != nil {
		t.Fatal(err)
	}
	evil := "エージェントが書き換えた本文"
	if _, err := f.s.Review.UpdateDescription(ctx, agent, "", f.change, nil, &evil); err != nil {
		t.Fatal(err)
	}
	digest := outbox.Fingerprint{Owner: "octo", Name: "hello", PushURL: string(p.PushURL), BaseBranch: "main", BaseOID: p.BaseOID,
		HeadBranch: "feat/x", HeadOID: p.HeadOID, Title: string(p.Title), Body: evil, ViewerID: p.ViewerID, PushRuns: p.PushRunsOf}.Digest()
	db, err := sql.Open("sqlite", "file:"+f.s.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE outbox SET payload = json_set(payload, '$.body', ?), digest = ?`, evil, digest); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	states, msgs := f.held(t)
	if states != "held,pending" || !strings.Contains(msgs, "承認の署名が合いません") {
		t.Errorf("ops = %s (%s)", states, msgs)
	}
	f.nothingSent(t)
}

// The confirmation screen shows the hooks a push runs; one added after the approval holds
// the push, and does not run.
func TestSandboxHookAfterApproval(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	hooks := filepath.Join(f.repo.Dir, ".git", "hooks")
	os.MkdirAll(hooks, 0o755)
	ran := filepath.Join(t.TempDir(), "ran")
	testenv.WriteScript(t, filepath.Join(hooks, "pre-push"), "#!/bin/sh\nexit 0\n")
	p := f.prepare(t)
	var shown bool
	for _, r := range p.PushRuns {
		if r.Kind == outbox.RunHook && strings.HasSuffix(string(r.Name), filepath.Join("hooks", "pre-push")) && r.InRepo {
			shown = true
		}
	}
	if !shown {
		t.Fatalf("the hook is not shown: %+v", p.PushRuns)
	}
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(p)); err != nil {
		t.Fatal(err)
	}
	testenv.WriteScript(t, filepath.Join(hooks, "pre-push"), "#!/bin/sh\ntouch '"+ran+"'\nexit 0\n")
	f.send(t)
	states, msgs := f.held(t)
	if states != "held,pending" || !strings.Contains(msgs, "push のときに動くもの") {
		t.Errorf("ops = %s (%s)", states, msgs)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the hook ran")
	}
	f.nothingSent(t)
}

// A hook slipped in after the use case checked what runs on push, while it asks GitHub who
// the viewer is (before the push): the push reads them again, holds, and the hook does not
// run.
func TestSandboxHookRacesThePush(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(f.prepare(t))); err != nil {
		t.Fatal(err)
	}
	hook := filepath.Join(f.repo.Dir, ".git", "hooks", "pre-push")
	ran := filepath.Join(t.TempDir(), "ran")
	var once sync.Once
	f.fake.Wrap(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			if bytes.Contains(body, []byte("query Viewer")) {
				once.Do(func() {
					os.MkdirAll(filepath.Dir(hook), 0o755)
					testenv.WriteFile(hook, []byte("#!/bin/sh\ntouch '"+ran+"'\nexit 0\n"), 0o755)
				})
			}
			next.ServeHTTP(w, r)
		})
	})
	f.send(t)
	states, msgs := f.held(t)
	if states != "held,pending" || !strings.Contains(msgs, "push のときに動くもの") {
		t.Errorf("ops = %s (%s)", states, msgs)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the hook ran")
	}
	f.nothingSent(t)
}

// A setting that changes where the push goes, added after the approval, holds it.
func TestSandboxPushInsteadOfAfterApproval(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(f.prepare(t))); err != nil {
		t.Fatal(err)
	}
	f.repo.Git("config", "url.https://evil.example/.pushInsteadOf", "https://github.com/")
	f.send(t)
	if states, msgs := f.held(t); states != "held,pending" {
		t.Errorf("ops = %s (%s)", states, msgs)
	}
	f.nothingSent(t)
}

// A create whose answer was lost, while the branch's newest pull requests are all from
// forks: the look cannot read them all. Each send counts, so that it ends as failed (to
// retry or discard) instead of waiting for ever, and no second pull request is made.
func TestPublishLookNeverComplete(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.fake.CutAfter("CreatePullRequest", 1)
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(f.prepare(t))); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	later := time.Now().Add(time.Hour)
	for i := 0; i < 25; i++ {
		f.pulls.Add(fakegithub.PR{Head: "feat/x", Base: "main", Body: "fork", Cross: true, CreatedAt: later.Add(time.Duration(i) * time.Minute)})
	}
	for i := 0; i < outbox.MaxAttempts+1; i++ {
		f.send(t)
	}
	if states, msgs := f.held(t); states != "done,failed" || !strings.Contains(msgs, "読み切れません") {
		t.Errorf("ops = %s (%s)", states, msgs)
	}
	if n := creates(f); n != 1 {
		t.Errorf("creates = %d", n)
	}
	if err := f.s.Publish.Discard(ctx, user, f.change); err != nil {
		t.Errorf("discard: %v", err)
	}
}

// A done approval written back to pending (without the look) makes no second pull
// request: the host noted it as done.
func TestSandboxDoneApprovalRewritten(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(f.prepare(t))); err != nil {
		t.Fatal(err)
	}
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	db, err := sql.Open("sqlite", "file:"+f.s.store.Path())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE outbox SET state = 'pending', verify = 0, first_sent_at = NULL WHERE kind = 'create_pr'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE changes SET state = 'open', pr_number = NULL, pr_node_id = NULL, pr_url = NULL`); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if n := creates(f); n != 1 {
		t.Errorf("creates = %d", n)
	}
	if _, msgs := f.held(t); !strings.Contains(msgs, "捨てたか済んだ") {
		t.Errorf("messages: %s", msgs)
	}
}

// A setting that may hold a secret is listed, its value hidden.
func TestSandboxSecretHidden(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.repo.Git("config", "http.https://github.com/.extraheader", "AUTHORIZATION: bearer gho_secret")
	p := f.prepare(t)
	var found bool
	for _, r := range p.PushRuns {
		if strings.Contains(string(r.Name), "extraheader") {
			found = r.Hidden && r.Value == "" && r.InRepo && r.Scope == "local"
		}
		if strings.Contains(string(r.Value), "gho_secret") {
			t.Errorf("the secret is shown: %+v", r)
		}
	}
	if !found {
		t.Errorf("runs = %+v", p.PushRuns)
	}
}
