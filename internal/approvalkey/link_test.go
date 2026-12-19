package approvalkey

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The MCP server signs the link of another person's pull request only (v2 with theirs),
// never one's own (v1), and makes no key (openspec/changes/archive/2026-12-06-review-others design.md 1.3).
func TestSignTheirsOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	v := NewLinkVerifier(NewOutsideRepo(path))
	theirs := []byte("yugao-pr-link-v2\x00octo/hello\x002\x00PR_2\x00theirs")
	if _, err := v.SignTheirs(theirs); !errors.Is(err, ErrNoKey) {
		t.Fatalf("no key: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("the verifier made a key")
	}
	k := NewOutsideRepo(path)
	for _, msg := range []string{"yugao-pr-link-v1\x00octo/hello\x001", "yugao-pr-link-v2\x00octo/hello\x002", "yugao-pr-link-v2\x00\x00theirs", ""} {
		if _, err := k.SignTheirs([]byte(msg)); !errors.Is(err, ErrNotTheirs) {
			t.Errorf("key %q: %v", msg, err)
		}
	}
	sig, err := k.SignTheirs(theirs)
	if err != nil {
		t.Fatal(err)
	}
	v = NewLinkVerifier(NewOutsideRepo(path))
	if _, err := v.SignTheirs([]byte("yugao-pr-link-v1\x00octo/hello\x001")); !errors.Is(err, ErrNotTheirs) {
		t.Errorf("v1 = %v", err)
	}
	got, err := v.SignTheirs(theirs)
	if err != nil || got != sig {
		t.Errorf("verifier's = %q, %v; key's %q", got, err, sig)
	}
	if ok, err := v.VerifyLink(theirs, sig); !ok || err != nil {
		t.Errorf("verify = %v, %v", ok, err)
	}
}

// The link's signature is made with a key derived from the approvals' key: it checks with
// the verifier, it is not an approval's signature, and the verifier makes no key
// (openspec/changes/archive/2026-12-04-review-response design.md 2.5).
func TestLinkSignature(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	v := NewLinkVerifier(NewOutsideRepo(path))
	if _, err := v.VerifyLink([]byte("m"), "x"); !errors.Is(err, ErrNoKey) {
		t.Fatalf("no key: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("the verifier made a key")
	}
	k := NewOutsideRepo(path)
	sig, err := k.SignLink([]byte("link"))
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := NewLinkVerifier(NewOutsideRepo(path)).VerifyLink([]byte("link"), sig); err != nil || !ok {
		t.Errorf("verify = %v, %v", ok, err)
	}
	if ok, _ := k.VerifyLink([]byte("other"), sig); ok {
		t.Error("another message verified")
	}
	approval, err := k.Sign([]byte("link"))
	if err != nil {
		t.Fatal(err)
	}
	if approval == sig {
		t.Error("the link's signature is the approval's")
	}
	if ok, _ := k.Verify([]byte("link"), sig); ok {
		t.Error("a link's signature passed as an approval")
	}
	if ok, _ := k.VerifyLink([]byte("link"), approval); ok {
		t.Error("an approval's signature passed as a link's")
	}
}

// The agents' syncs: 30 an hour, counted in a file, times ahead of now counted as now.
func TestAgentSyncs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", AgentSyncFile)
	a := NewAgentSyncs(path, NoRepo())
	for i := range AgentSyncsPerHour {
		if err := a.Take(); err != nil {
			t.Fatalf("sync %d: %v", i+1, err)
		}
	}
	var lim *ErrAgentSyncLimit
	if err := NewAgentSyncs(path, NoRepo()).Take(); !errors.As(err, &lim) || lim.RetryAfter <= 0 || lim.RetryAfter > time.Hour {
		t.Fatalf("31st: %v", err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("file = %v, %v", fi, err)
	}
	// Times far ahead (written to stop the agents for ever) count as now: an hour later
	// they are gone.
	ahead := make([]time.Time, AgentSyncsPerHour)
	for i := range ahead {
		ahead[i] = time.Now().Add(1000 * time.Hour)
	}
	b, _ := json.Marshal(map[string]any{"times": ahead})
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := NewAgentSyncs(path, NoRepo()).Take(); !errors.As(err, &lim) {
		t.Fatalf("30 times ahead: %v", err)
	}
	a = NewAgentSyncs(path, NoRepo())
	a.now = func() time.Time { return time.Now().Add(61 * time.Minute) }
	if err := a.Take(); err != nil {
		t.Errorf("an hour later: %v", err)
	}
}

// TestAgentSyncsN checks that n readings are checked and taken at once: none are taken
// when they do not all fit, and the wait is until enough of them leave the hour.
func TestAgentSyncsN(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", AgentSyncFile)
	base := time.Now()
	a := NewAgentSyncs(path, NoRepo())
	for i := range 20 {
		a.now = func() time.Time { return base.Add(time.Duration(i) * time.Minute) }
		if err := a.Take(); err != nil {
			t.Fatal(err)
		}
	}
	a.now = func() time.Time { return base.Add(30 * time.Minute) }
	if err := a.CheckN(10); err != nil {
		t.Errorf("10 of the 10 left: %v", err)
	}
	var lim *ErrAgentSyncLimit
	// 12 need 2 of the 20 to leave: the second (at 1 minute) leaves at 61 minutes.
	if err := a.TakeN(12); !errors.As(err, &lim) || lim.RetryAfter != 31*time.Minute {
		t.Fatalf("12 of the 10 left: %v", err)
	}
	if err := a.CheckN(11); !errors.As(err, &lim) || lim.RetryAfter != 30*time.Minute {
		t.Fatalf("check 11: %v", err)
	}
	if err := a.TakeN(10); err != nil {
		t.Fatalf("take 10: %v", err)
	}
	if err := a.Check(); !errors.As(err, &lim) {
		t.Errorf("after 30: %v", err)
	}
	if err := NewAgentSyncs(filepath.Join(t.TempDir(), AgentSyncFile), NoRepo()).CheckN(AgentSyncsPerHour + 1); !errors.As(err, &lim) || lim.RetryAfter != time.Hour {
		t.Errorf("more than the hour's: %v", err)
	}
}
