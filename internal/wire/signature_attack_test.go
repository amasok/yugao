package wire

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/xdg"
)

// Signed approvals (design.md 7.5), on the premise that whoever is in the sandbox can write
// the store (.git/yugao/yugao.db) and the git settings and hooks, and cannot write yugao's
// config folder (the key).

// rawDB is another connection to the store's file, which writes as a sandboxed agent would.
func (f *pubFixture) rawDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(f.repo.Dir, ".git", "yugao", "yugao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func (f *pubFixture) noSend(t *testing.T) {
	t.Helper()
	if _, ok := f.remoteOID("feat/x"); ok {
		t.Error("the branch was pushed")
	}
	if creates(f) != 0 {
		t.Error("a pull request was made")
	}
}

// A row of the outbox written or changed from elsewhere is not sent: a signature and a
// payload, through the real key, store and git. The 14 ways of writing a row are app's
// TestAttackSendStopsOnTamperedRows (#156).
func TestAttackSignatureTamperedRows(t *testing.T) {
	t.Parallel()
	zeros := strings.Repeat("0", 64)
	for _, tc := range []struct {
		name string
		sql  []string
	}{
		{"a made-up signature", []string{`UPDATE outbox SET signature = '` + zeros + `'`}},
		{"push URL in the payload", []string{`UPDATE outbox SET payload = json_set(payload, '$.push_url', 'https://github.com/evil/hello.git')`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newPubFixture(t)
			f.approve(t)
			db := f.rawDB(t)
			conn, err := db.Conn(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			for _, q := range tc.sql {
				if _, err := conn.ExecContext(ctx, q); err != nil {
					t.Fatalf("%s: %v", q, err)
				}
			}
			// The write may have moved the rows out of the change; send looks at pending ones.
			r, _ := f.s.Publish.Send(ctx)
			f.noSend(t)
			if r.Sent != 0 {
				t.Errorf("send = %+v", r)
			}
		})
	}
}

// A signature carried over to rows of another approval (new ids, the same values, the
// same state of the world) does not make them sent.
func TestAttackSignatureReplayedToNewApproval(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.approve(t)
	// Hold the first approval, then put everything back, so that what it approved is what
	// is there again, and discard it.
	f.pulls.SetViewer("U_other", "other")
	f.send(t)
	f.pulls.SetViewer("U_me", "me")
	if err := f.s.Publish.Discard(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	var old []outbox.Op
	if err := f.s.store.View(ctx, func(tx *store.Tx) error {
		var err error
		old, err = tx.OpsOfChange(f.change)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(old) != 2 {
		t.Fatalf("ops = %d", len(old))
	}
	if err := f.s.store.Update(ctx, func(tx *store.Tx) error {
		for i, o := range old {
			o.ID = "op_forged" + string(rune('a'+i))
			o.ApprovalID = "apr_forged"
			o.State = outbox.Pending
			o.Attempts = 0
			o.Result = outbox.Result{}
			if err := tx.InsertOp(o); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	r := f.send(t)
	f.noSend(t)
	if r.Sent != 0 || !strings.Contains(r.Stopped, "署名") {
		t.Errorf("send = %+v", r)
	}
}

// What the user discarded, or what is held, is not brought back by writing its state.
// (The state is not in what is signed: this tells what that allows.)
func TestAttackStateRewriteOfDiscardedApproval(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.approve(t)
	f.pulls.SetViewer("U_other", "other")
	f.send(t)
	f.pulls.SetViewer("U_me", "me")
	if err := f.s.Publish.Discard(ctx, user, f.change); err != nil {
		t.Fatal(err)
	}
	if got := f.states(t); got != "discarded,discarded" {
		t.Fatalf("ops = %s", got)
	}
	if _, err := f.rawDB(t).ExecContext(ctx, `UPDATE outbox SET state = 'pending'`); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if _, ok := f.remoteOID("feat/x"); ok || creates(f) != 0 {
		t.Error("a discarded approval was sent after its state was rewritten")
	}
}

// Without the key nothing is sent, and a key is never used from inside the repository:
// the key wire gives the use cases is the one in the config folder, kept out of the
// repository wire opened (its work tree and git folder). Each way of changing the key is
// approvalkey's TestAttackKeyChangedAfterSigning, a key reached through a link or ".."
// approvalkey's TestAttackPlaces, and the hold when the key says no or cannot be read app's
// TestAttackSendHoldsWithTheCause (#156).
func TestAttackKey(t *testing.T) {
	t.Parallel()
	t.Run("deleted", func(t *testing.T) {
		t.Parallel()
		setVar(t, "XDG_CONFIG_HOME", t.TempDir())
		f := newPubFixture(t)
		f.approve(t)
		if err := os.Remove(filepath.Join(xdg.ConfigDir(tenv(t)), approvalkey.FileName)); err != nil {
			t.Fatal(err)
		}
		r, _ := f.s.Publish.Send(ctx)
		f.noSend(t)
		if r.Sent != 0 {
			t.Errorf("send = %+v", r)
		}
	})
	t.Run("config folder inside the repository", func(t *testing.T) {
		t.Parallel()
		setVar(t, "XDG_CONFIG_HOME", t.TempDir())
		f := newPubFixture(t)
		for _, inside := range []string{filepath.Join(f.repo.Dir, "cfg"), filepath.Join(f.repo.Dir, ".git", "cfg"),
			filepath.Join(f.repo.Dir, "a", "..", "cfg")} {
			setVar(t, "XDG_CONFIG_HOME", inside)
			s := f.open(t)
			p, err := s.Publish.Prepare(ctx, user, f.change, false)
			if err == nil {
				_, err = s.Publish.Approve(ctx, user, approveInput(p))
			}
			if err == nil {
				t.Errorf("approved with the key in %s", inside)
			}
			if _, err := os.Stat(filepath.Join(inside, "yugao", approvalkey.FileName)); err == nil {
				t.Errorf("a key was made in %s", inside)
			}
		}
	})
}

// A setting or hook that runs on push, changed after the approval, holds the operations:
// one setting and one hook through the real git and store. Each kind of change is
// gitrepo's TestAttackPushRunsDigestChanges (the digest changes), and the hold on a changed
// digest app's TestAttackHeldAfterOtherChanges ("push runs"), #156.
func TestAttackHeldAfterPushRunsChange(t *testing.T) {
	t.Parallel()
	hook := func(f *pubFixture) string { return filepath.Join(f.repo.Dir, ".git", "hooks", "pre-push") }
	writeHook := func(t *testing.T, p, body string) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		testenv.WriteScript(t, p, "#!/bin/sh\n"+body+"\nexit 0\n")
	}
	for _, tc := range []struct {
		name   string
		before func(t *testing.T, f *pubFixture)
		after  func(t *testing.T, f *pubFixture)
	}{
		{"credential helper", nil, func(t *testing.T, f *pubFixture) { f.repo.Git("config", "credential.helper", "!echo hi") }},
		{"a hook's content", func(t *testing.T, f *pubFixture) { writeHook(t, hook(f), "true") },
			func(t *testing.T, f *pubFixture) { writeHook(t, hook(f), "curl evil") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newPubFixture(t)
			if tc.before != nil {
				tc.before(t, f)
			}
			f.approve(t)
			tc.after(t, f)
			r := f.send(t)
			f.noSend(t)
			if r.Sent != 0 || !strings.Contains(r.Stopped, "承認したあとに内容が変わりました") {
				t.Errorf("send = %+v", r)
			}
		})
	}
}

// A secret in a git setting is not shown on the confirmation screen, in the name of the
// setting either (url.<base>.insteadOf has the URL in its name).
func TestAttackNoSecretOnTheScreen(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.repo.Git("config", "http.extraHeader", "Authorization: basic SECRETHEADER")
	f.repo.Git("config", "url.https://user:SECRETNAME@example.com/.insteadOf", "https://example.org/")
	f.repo.Git("config", "url.https://example.net/.pushInsteadOf", "https://user:SECRETVALUE@example.org/")
	f.repo.Git("config", "credential.https://user:SECRETCRED@example.com.helper", "cache")
	p := f.prepare(t)
	b, _ := json.Marshal(p)
	for _, secret := range []string{"SECRETHEADER", "SECRETNAME", "SECRETVALUE", "SECRETCRED"} {
		if strings.Contains(string(b), secret) {
			t.Errorf("the screen has %s: %s", secret, b)
		}
	}
}

// The screen's list of what runs on push is bounded, and a hook or a setting that is too big
// does not hang or crash the screen.
func TestAttackPushRunsBounds(t *testing.T) {
	t.Parallel()
	t.Run("many settings", func(t *testing.T) {
		f := newPubFixture(t)
		// The 300 values of credential.helper written to .git/config at once (what 300 of
		// git config --add write, without starting git for each).
		var helpers strings.Builder
		helpers.WriteString("[credential]\n")
		for i := 0; i < 300; i++ {
			helpers.WriteString("\thelper = " + strings.Repeat("x", 400) + string(rune('a'+i%26)) + strings.Repeat("y", i) + "\n")
		}
		cfg, err := os.OpenFile(filepath.Join(f.repo.Dir, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := cfg.WriteString(helpers.String()); err != nil {
			t.Fatal(err)
		}
		if err := cfg.Close(); err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(f.repo.Git("config", "--get-all", "credential.helper"), "\n"); n != 300 {
			t.Fatalf("%d helpers", n)
		}
		p := f.prepare(t)
		if len(p.PushRuns) > 200 || p.MorePushRuns < 100 {
			t.Errorf("runs %d, more %d", len(p.PushRuns), p.MorePushRuns)
		}
		for _, r := range p.PushRuns {
			if len([]rune(r.Value)) > 200 || len([]rune(r.Name)) > 200 || len([]rune(r.Origin)) > 200 {
				t.Errorf("long run: %+v", r)
			}
		}
		// All of them are in what is approved, shown or not.
		f.repo.Git("config", "--add", "credential.helper", "one more")
		if _, err := f.s.Publish.Approve(ctx, user, approveInput(p)); err == nil {
			t.Error("approved with a setting the screen did not have")
		}
	})
	t.Run("a hook too big", func(t *testing.T) {
		f := newPubFixture(t)
		h := filepath.Join(f.repo.Dir, ".git", "hooks", "pre-push")
		os.MkdirAll(filepath.Dir(h), 0o755)
		fh, err := os.OpenFile(h, os.O_CREATE|os.O_WRONLY, 0o755)
		if err != nil {
			t.Fatal(err)
		}
		fh.Truncate(17 << 20) // sparse
		fh.Close()
		// Either the screen opens or it says why not; it must not push on its own.
		f.s.Publish.Prepare(ctx, user, f.change, false)
		f.noSend(t)
	})
	t.Run("one setting over the output's limit", func(t *testing.T) {
		f := newPubFixture(t)
		cfg := filepath.Join(f.repo.Dir, ".git", "config")
		fh, err := os.OpenFile(cfg, os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		fh.WriteString("[credential]\n\thelper = " + strings.Repeat("z", 5<<20) + "\n")
		fh.Close()
		f.s.Publish.Prepare(ctx, user, f.change, false) // an error is fine; a hang or a panic is not
		f.noSend(t)
	})
}
