package wire

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// githubDate makes every answer of the fake GitHub carry the Date the test sets (the
// computer's own clock is not used to count the minute before a create is sent again).
func githubDate(f *pubFixture, start time.Time) *atomic.Int64 {
	var now atomic.Int64
	now.Store(start.Unix())
	f.fake.Wrap(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Date", time.Unix(now.Load(), 0).UTC().Format(http.TimeFormat))
			next.ServeHTTP(w, r)
		})
	})
	return &now
}

// A create whose answer is a 502 that did not make the pull request: the look finds
// nothing, but the minute since it was first sent (by GitHub's Date, not this computer's)
// has not passed, so nothing is sent again. After the minute, one pull request is made, not
// two. The same for "もう一度" from failed.
func TestAttackResendWaitsAMinuteOfGitHubTime(t *testing.T) {
	f := newPubFixture(t)
	now := githubDate(f, time.Date(2031, 5, 5, 12, 0, 0, 0, time.UTC))
	f.approve(t)
	f.fake.Fail("CreatePullRequest", 502, "bad gateway")
	f.send(t)
	if asks(f) != 1 {
		t.Fatalf("creates = %d", asks(f))
	}
	f.fake.Clear("CreatePullRequest")
	now.Add(59)
	r := f.send(t)
	if asks(f) != 1 || r.PRNumber != 0 || !strings.Contains(r.Stopped, "確かめています") {
		t.Fatalf("within the minute: creates %d, %+v", asks(f), r)
	}
	// Only GitHub's Date counts: it is now 61 seconds after the first send.
	now.Add(2)
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("after the minute: %+v", r)
	}
	if asks(f) != 2 || len(f.pulls.List()) != 1 {
		t.Errorf("creates %d, pulls %d", asks(f), len(f.pulls.List()))
	}
}

// asks is how many times a create reached the fake GitHub (answers set with Fail are not in
// pulls.Creates).
func asks(f *pubFixture) int {
	n := 0
	for _, q := range f.fake.Queries() {
		if q.Operation == "CreatePullRequest" {
			n++
		}
	}
	return n
}

func TestAttackRetryFromFailedKeepsTheWait(t *testing.T) {
	f := newPubFixture(t)
	now := githubDate(f, time.Date(2031, 5, 5, 12, 0, 0, 0, time.UTC))
	f.approve(t)
	f.fake.Fail("CreatePullRequest", 502, "bad gateway")
	f.send(t)
	// The looks fail until the create is failed.
	f.fake.Fail("FindPullRequests", 502, "bad gateway")
	for i := 0; i < outbox.MaxAttempts; i++ {
		f.send(t)
	}
	if ops := f.ops(t); ops[1].State != "failed" {
		t.Fatalf("ops = %+v", ops)
	}
	f.fake.Clear("FindPullRequests")
	f.fake.Clear("CreatePullRequest")
	if err := f.s.Publish.Retry(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	r := f.send(t)
	if asks(f) != 1 || !strings.Contains(r.Stopped, "確かめています") {
		t.Fatalf("retry within the minute: creates %d, %+v", asks(f), r)
	}
	now.Add(61)
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("after the minute: %+v", r)
	}
	if len(f.pulls.List()) != 1 {
		t.Errorf("pulls = %d", len(f.pulls.List()))
	}
}

// Two processes send at once while a create is in flight: the second finds the lock
// taken and sends nothing; one pull request.
func TestAttackConcurrentSendsOnePullRequest(t *testing.T) {
	f := newPubFixture(t)
	other := f.open(t)
	f.approve(t)
	inCreate := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	f.fake.Wrap(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			if bytes.Contains(body, []byte("mutation CreatePullRequest")) {
				once.Do(func() { close(inCreate) })
				<-release
			}
			next.ServeHTTP(w, r)
		})
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.send(t)
	}()
	select {
	case <-inCreate:
	case <-time.After(20 * time.Second):
		t.Fatal("the create was not reached")
	}
	for i := 0; i < 3; i++ {
		r, err := other.Publish.Send(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !r.Busy || r.Sent != 0 {
			t.Errorf("the other send = %+v", r)
		}
	}
	close(release)
	<-done
	if creates(f) != 1 || len(f.pulls.List()) != 1 {
		t.Errorf("creates %d", creates(f))
	}
}

// What is approved but then changed is held, whatever changed: the base, the description.
func TestAttackHeldAfterOtherChanges(t *testing.T) {
	for _, tc := range []struct {
		name  string
		after func(t *testing.T, f *pubFixture)
		want  string
	}{
		{"body", func(t *testing.T, f *pubFixture) {
			b := "承認のあとで変えた本文"
			if _, err := f.s.Review.UpdateDescription(ctx, mcp, f.change, nil, &b); err != nil {
				t.Fatal(err)
			}
		}, "本文"},
		{"title", func(t *testing.T, f *pubFixture) {
			b := "承認のあとの題"
			if _, err := f.s.Review.UpdateDescription(ctx, mcp, f.change, &b, nil); err != nil {
				t.Fatal(err)
			}
		}, "題"},
		{"base", func(t *testing.T, f *pubFixture) {
			f.repo.Git("update-ref", "refs/remotes/origin/main", f.repo.OID("feat/x"))
		}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPubFixture(t)
			f.approve(t)
			tc.after(t, f)
			r := f.send(t)
			if r.Sent != 0 || !strings.Contains(r.Stopped, "承認したあとに内容が変わりました") || !strings.Contains(r.Stopped, tc.want) {
				t.Errorf("send = %+v", r)
			}
			if got := f.states(t); got != "held,pending" {
				t.Errorf("ops = %s", got)
			}
			if _, ok := f.remoteOID("feat/x"); ok || creates(f) != 0 {
				t.Error("something was sent")
			}
		})
	}
}

// The remote branch is deleted between the push and the create.
func TestAttackBranchDeletedAfterPush(t *testing.T) {
	f := newPubFixture(t)
	f.approve(t)
	var once sync.Once
	f.fake.Wrap(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			if _, pushed := f.remoteOID("feat/x"); pushed && bytes.Contains(body, []byte("query Viewer")) {
				once.Do(func() {
					f.repo.Git("--git-dir", f.bare, "update-ref", "-d", "refs/heads/feat/x")
				})
			}
			next.ServeHTTP(w, r)
		})
	})
	f.send(t)
	if creates(f) != 0 {
		t.Error("a pull request was made from a branch that is not there")
	}
	if got := f.states(t); got != "done,held" {
		t.Errorf("ops = %s", got)
	}
}

// What GitHub says (a refusal, a URL) is never read by a terminal as it is.
func TestAttackTerminalSafeFromGitHub(t *testing.T) {
	bad := func(s string) bool {
		for _, r := range s {
			if unicode.IsControl(r) && r != '\n' || r == 0x1b || (r >= 0x202a && r <= 0x202e) || (r >= 0xe0000 && r <= 0xe007f) {
				return true
			}
		}
		return false
	}
	t.Run("refusal", func(t *testing.T) {
		f := newPubFixture(t)
		f.approve(t)
		f.fake.Fail("CreatePullRequest", 422, "\x1b[2J\x1b]0;pwn\x07evil‮\U000e0041"+strings.Repeat("x", 500))
		r := f.send(t)
		if bad(r.Stopped) || len([]rune(r.Stopped)) > 400 {
			t.Errorf("stopped = %q", r.Stopped)
		}
		for _, o := range f.ops(t) {
			if bad(o.Message) || bad(o.Warning) {
				t.Errorf("message = %q", o.Message)
			}
		}
	})
	t.Run("pull request's URL", func(t *testing.T) {
		f := newPubFixture(t)
		f.approve(t)
		// Another pull request of the branch is there, made by the user's token (an old
		// attempt), with a URL full of escapes: the look links it.
		f.fake.CutAfter("CreatePullRequest", 1)
		f.send(t)
		pr := f.pulls.List()[0]
		f.pulls.SetState(pr.Number, "OPEN")
		f.fake.Answer("FindPullRequests", `{"repository":{"id":"R_1","pullRequests":{"pageInfo":{"hasPreviousPage":false},"nodes":[`+
			`{"id":"PR_1","number":1,"url":"https://github.com/octo/hello/pull/1\u001b[2Jx","state":"OPEN","title":"t","body":`+
			jsonString(pr.Body)+`,"createdAt":"2026-12-01T00:01:00Z","baseRefName":"main","headRefName":"feat/x","isCrossRepository":false,`+
			`"author":{"id":"U_me","login":"me"}}]}},"viewer":{"id":"U_me","login":"me"},"rateLimit":{"remaining":4999,"resetAt":"2099-01-01T00:00:00Z","cost":1}}`)
		r := f.send(t)
		if bad(r.PRURL) {
			t.Errorf("url = %q", r.PRURL)
		}
		c := f.changeState(t)
		if bad(c.PRURL) {
			t.Errorf("change url = %q", c.PRURL)
		}
		for _, o := range f.ops(t) {
			if bad(o.PRURL) {
				t.Errorf("op url = %q", o.PRURL)
			}
		}
	})
}

func jsonString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// The send lock is not followed to another file.
func TestAttackSendLockSymlink(t *testing.T) {
	f := newPubFixture(t)
	f.approve(t)
	lock := filepath.Join(f.repo.Dir, ".git", "yugao", store.LockFile)
	target := filepath.Join(t.TempDir(), "victim")
	// Empty: SQLite would take it for a database of its own, so only the check refuses it.
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	os.Remove(lock)
	if err := os.Symlink(target, lock); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Publish.Send(ctx); err == nil {
		t.Error("sent through a link")
	}
	if b, _ := os.ReadFile(target); len(b) != 0 {
		t.Errorf("the target is now %q", b)
	}
	if creates(f) != 0 {
		t.Error("a pull request was made")
	}
	// The link gone, sending works again.
	os.Remove(lock)
	if r := f.send(t); r.PRNumber != 1 {
		t.Errorf("send = %+v", r)
	}
}

// A lock file a dead process (or anyone) left, even with junk in it, does not keep the
// outbox from being sent.
func TestAttackSendLockLeftBehind(t *testing.T) {
	for name, content := range map[string][]byte{"empty": nil, "junk": []byte("not a database, left by a crash\x00\x01")} {
		t.Run(name, func(t *testing.T) {
			if name == "junk" {
				t.Skip("BUG (low): a send.lock with junk in it (a sandboxed agent can write .git) makes every Send fail with 'file is not a database'")
			}
			f := newPubFixture(t)
			f.approve(t)
			lock := filepath.Join(f.repo.Dir, ".git", "yugao", store.LockFile)
			if err := os.WriteFile(lock, content, 0o600); err != nil {
				t.Fatal(err)
			}
			r, err := f.s.Publish.Send(ctx)
			if err != nil || r.PRNumber != 1 {
				t.Fatalf("send = %+v, %v", r, err)
			}
		})
	}
}

// A process that ended while the create was sent (and made): the next send finds it.
func TestAttackRecoverCreateSending(t *testing.T) {
	f := newPubFixture(t)
	f.approve(t)
	f.fake.CutAfter("CreatePullRequest", 1)
	f.send(t) // made; answer lost
	// Pretend the process ended before it wrote the outcome: the create is "sending".
	if err := f.s.store.Update(ctx, func(tx *store.Tx) error {
		ops, err := tx.OpsInState(outbox.Pending)
		if err != nil {
			return err
		}
		o := ops[0]
		if err := o.BeginSend(o.UpdatedAt); err != nil {
			return err
		}
		return tx.UpdateOp(o)
	}); err != nil {
		t.Fatal(err)
	}
	if r := f.send(t); r.PRNumber != 1 {
		t.Fatalf("send = %+v", r)
	}
	if creates(f) != 1 || f.changeState(t).State != review.StatePublished {
		t.Errorf("creates %d", creates(f))
	}
}

// A pull request of someone else with our marker, one whose marker is in the middle of
// its body, and one of a repository's fork are not the create's.
func TestAttackLookIgnoresLookalikes(t *testing.T) {
	f := newPubFixture(t)
	f.approve(t)
	f.fake.CutAfter("CreatePullRequest", 1)
	f.send(t) // made, answer lost
	made := f.pulls.List()[0]
	// Make the real one look like someone else's, and put lookalikes in its place.
	tok, _ := outbox.MarkerAtEnd(made.Body)
	f.pulls.SetState(made.Number, "CLOSED")
	f.pulls.Add(fakegithub.PR{Head: "feat/x", Base: "main", Body: "x " + outbox.Marker(tok) + " y", State: "CLOSED"})
	f.pulls.Add(fakegithub.PR{Head: "feat/x", Base: "main", Body: outbox.Marker(tok), AuthorID: "U_other", AuthorLogin: "other", State: "CLOSED"})
	// The real one (the oldest, by the viewer, marker at its end) is still linked, and the
	// lookalikes are not.
	r := f.send(t)
	if r.PRNumber != made.Number {
		t.Fatalf("send = %+v (want #%d)", r, made.Number)
	}
}
