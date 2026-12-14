package wire

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// approval show, only read (openspec/changes/archive/2026-12-07-approval-show design.md, tasks 2.2・2.3).

func showApproval(t *testing.T, dir, ref string) readmodel.Approval {
	t.Helper()
	s, err := OpenApproval(ctx, dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.Show(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func screenOf(t *testing.T, a readmodel.Approval, kind string) readmodel.ApprovalScreen {
	t.Helper()
	for _, s := range a.Screens {
		if s.Kind == kind {
			return s
		}
	}
	t.Fatalf("no %s in %+v", kind, a.Screens)
	return readmodel.ApprovalScreen{}
}

func sendOf(s readmodel.ApprovalScreen, op string) *readmodel.ApprovalSend {
	for i := range s.Sends {
		if s.Sends[i].Op == op {
			return &s.Sends[i]
		}
	}
	return nil
}

// The screen to publish is the one the TUI opens, read without writing anything or asking
// GitHub.
func TestApprovalShowPublish(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	git := filepath.Join(f.repo.Dir, ".git")
	before := fileSums(t, git)
	from := len(f.fake.Queries())
	a := showApproval(t, f.repo.Dir, "feat/x")
	if fileSums(t, git) != before {
		t.Error(".git changed")
	}
	if ops, _ := queriesOf(f, from); len(ops) != 0 {
		t.Errorf("GitHub was asked: %v", ops)
	}
	if a.Status != readmodel.ApprovalOK || a.SchemaVersion != 1 || a.Change == nil || a.Change.Role != "mine" ||
		a.Change.Head != "feat/x" || a.Recorded != nil || len(a.Screens) != 1 {
		t.Fatalf("approval = %+v", a)
	}
	s := screenOf(t, a, readmodel.ScreenPublish)
	pv := f.prepare(t)
	if !s.Opens || s.TUIKey != "P" || s.CheckedOnGitHub == nil || *s.CheckedOnGitHub || s.Repo.String() != string(pv.Repo) || s.Push == nil {
		t.Fatalf("screen = %+v", s)
	}
	p := s.Push
	if p.HeadOID != pv.HeadOID || p.BaseOID != pv.BaseOID || p.Head.String() != string(pv.Head) || p.Base.String() != string(pv.Base) || p.PushURL.String() != string(pv.PushURL) ||
		len(p.Commits) != len(pv.Commits) || p.Commits[0].OID != pv.Commits[0].OID {
		t.Errorf("push = %+v, preview %+v", p, pv)
	}
	create := sendOf(s, "create_pr")
	if create == nil || create.Text == nil || create.Text.Title.String() != string(pv.Title) || create.Text.Body.String() != string(pv.Body) ||
		create.AuthorKind != "unknown" || create.External == nil || *create.External {
		t.Errorf("create = %+v", create)
	}
	if sendOf(s, "push_branch") == nil {
		t.Error("no push")
	}
}

// A repository without a store: nodata, and no .git/yugao is made.
func TestApprovalShowMakesNoStore(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	a := showApproval(t, r.Dir, "")
	if a.Status != readmodel.ApprovalNoData || len(a.Screens) != 0 || a.Change != nil {
		t.Fatalf("approval = %+v", a)
	}
	if _, err := os.Lstat(filepath.Join(r.Dir, ".git", "yugao")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf(".git/yugao was made: %v", err)
	}
}

// Outside a repository it refuses (exit 1).
func TestApprovalShowOutside(t *testing.T) {
	t.Parallel()
	if _, err := OpenApproval(ctx, t.TempDir(), WithEnv(tenv(t))); !errors.Is(err, ErrApprovalOutside) {
		t.Fatalf("err = %v", err)
	}
}

// An older store is not migrated: status older, its version kept.
func TestApprovalShowMigratesNothing(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.quiesce(t)
	db := f.rawDB(t)
	if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version = %d", store.Version()-1)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	git := filepath.Join(f.repo.Dir, ".git")
	before := fileSums(t, git)
	a := showApproval(t, f.repo.Dir, "feat/x")
	if a.Status != readmodel.ApprovalOlder || a.Reason == "" {
		t.Fatalf("approval = %+v", a)
	}
	if fileSums(t, git) != before {
		t.Error(".git changed")
	}
}

// The approval recorded: its fingerprints are the store's, its signature not checked, and
// the overview shows the same fingerprint (design.md 5 章).
func TestApprovalShowRecorded(t *testing.T) {
	t.Parallel()
	f := published(t)
	ov, err := f.s.Query.Overview(ctx, user, f.change)
	if err != nil {
		t.Fatal(err)
	}
	a := showApproval(t, f.repo.Dir, "feat/x")
	r := a.Recorded
	if r == nil || r.Kind != "publish_pr" || r.SignatureChecked || len(r.Fingerprint) != 64 || r.Fingerprint != ov.OutboxFingerprint {
		t.Fatalf("recorded = %+v, overview %q", r, ov.OutboxFingerprint)
	}
	if len(r.Ops) != len(ov.Outbox) || r.Ops[0].Op != "push_branch" || r.Ops[0].State != "done" || len(r.Ops[0].Fingerprint) != 64 {
		t.Errorf("ops = %+v", r.Ops)
	}
	b, _ := json.Marshal(a)
	if strings.Contains(string(b), "signature\":\"") || strings.Contains(string(b), "pull/1\"") {
		t.Errorf("a signature or the URL is out: %s", b)
	}
	// Published: the screens to respond and to merge, read from the store's copy.
	if len(a.Screens) != 2 || a.Screens[0].Kind != readmodel.ScreenRespond || a.Screens[1].Kind != readmodel.ScreenMerge {
		t.Errorf("screens = %+v", a.Screens)
	}
}

// The head read again is not written, yet the reply links the fix commit not yet linked,
// as the TUI's screen does once it reads the head again (design.md 3.1).
func TestApprovalShowRefreshesWithoutWriting(t *testing.T) {
	t.Parallel()
	f, line, _ := fixed(t)
	f.sync(t)
	// A second fix after the agent asked: its trailer is not linked yet.
	f.repo.Write("a.go", "1\n2\n3\n// two\n")
	fix2 := f.repo.Commit("fix: note\n\nYugao-Thread: " + line.ID)
	before, err := f.s.Query.Thread(ctx, user, line.ID)
	if err != nil {
		t.Fatal(err)
	}
	a := showApproval(t, f.repo.Dir, "feat/x")
	after, err := f.s.Query.Thread(ctx, user, line.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.FixCommits) != len(before.FixCommits) {
		t.Fatalf("the links were written: %+v → %+v", before.FixCommits, after.FixCommits)
	}
	s := screenOf(t, a, readmodel.ScreenRespond)
	reply := sendOf(s, "reply_thread")
	if !s.Opens || reply == nil || reply.Text == nil || !strings.Contains(reply.Text.Body.String(), fix2[:7]) {
		t.Fatalf("screen = %+v, reply %+v", s, reply)
	}
	if reply.AuthorKind != "agent" || reply.Author.String() != string(mcp) || reply.External == nil || *reply.External {
		t.Errorf("reply's writer = %+v", reply)
	}
	pv := f.prepareRespond(t)
	if len(pv.Replies) != 1 || pv.Replies[0].Body != reply.Text.Body.String() {
		t.Errorf("the TUI's reply = %+v, approval show's %q", pv.Replies, reply.Text.Body)
	}
	if s.Push == nil || s.Push.HeadOID != pv.LocalOID || !s.Push.Estimated {
		t.Errorf("push = %+v, TUI's head %s", s.Push, pv.LocalOID)
	}
}

// Secrets in the settings that run on push are not printed: no value, no hash.
// A push URL with a password closes the publish screen (it is not the remote's), and the
// password is in neither the reasons nor anywhere else.
func TestApprovalShowHidesPushURLSecret(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.repo.Git("config", "remote.origin.pushurl", "https://u:PUSHSECRET@github.com/octo/hello.git")
	a := showApproval(t, f.repo.Dir, "feat/x")
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "PUSHSECRET") {
		t.Errorf("push URL secret is out: %s", b)
	}
	if s := screenOf(t, a, readmodel.ScreenPublish); s.Opens || len(s.WhyNot) == 0 {
		t.Errorf("screen = %+v", s)
	}
}

func TestApprovalShowHidesPushSecrets(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.repo.Git("config", "http.proxy", "http://u:pass@proxy:8080")
	f.repo.Git("config", "credential.helper", "!f(){ echo password=ghp_x; }; f")
	f.repo.Git("config", "url.https://u:TOKEN@github.com/.insteadOf", "https://example.invalid/")
	a := showApproval(t, f.repo.Dir, "feat/x")
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"pass", "ghp_x", "TOKEN"} {
		if strings.Contains(string(b), secret) {
			t.Errorf("%q is out: %s", secret, b)
		}
	}
	s := screenOf(t, a, readmodel.ScreenPublish)
	if !s.Opens || s.Push == nil {
		t.Fatalf("screen = %+v", s)
	}
	n := 0
	for _, r := range s.Push.PushRuns {
		if r.Kind == "config" && (r.HasValue == nil || !*r.HasValue) && strings.HasPrefix(r.Name.String(), "http.proxy") {
			t.Errorf("run = %+v", r)
		}
		if r.Kind == "config" {
			n++
		}
	}
	if n == 0 {
		t.Errorf("no settings: %+v", s.Push.PushRuns)
	}
}
