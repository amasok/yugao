package webui

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the cleanup approved in the browser (#258, openspec/changes/archive/2026-12-23-pr-followup
// design-merge.md 2・3 章).

func decodeBegin(t *testing.T, body []byte) (b beginOut) {
	t.Helper()
	if err := json.Unmarshal(body, &b); err != nil {
		t.Fatalf("begin = %s", body)
	}
	return b
}

func marshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// What an agent in a sandbox may write (.git/config) is not approved in the browser: the
// base cannot be chosen there, by the screen or by a pick of its own, and it does not move.
func TestCleanupBaseWithASettingOfTheRepository(t *testing.T) {
	t.Parallel()
	f, head, _ := mergeableWeb(t)
	before := f.repo.OID("main")
	f.repo.Git("config", "core.sshCommand", "ssh -o ProxyCommand=false")
	f.now.add(RefreshGap)
	if code, body := f.post("/api/screens/refresh", map[string]any{}); code != http.StatusOK {
		t.Fatalf("refresh = %d %s", code, body)
	}
	id := f.approvable(readmodel.ScreenMerge)
	sc := f.screenOf(id)
	for _, c := range sc.Screen.Choices.Cleanup {
		if c.Key == "base" && (c.CanPick || c.Selected) {
			t.Errorf("base may be chosen: %+v", c)
		}
	}
	if code, out := f.pick(id, 0, map[string]any{"what": "cleanup", "key": "base", "on": true}); code != http.StatusBadRequest {
		t.Errorf("pick = %d %+v", code, out)
	}
	_, b := f.begin(id)
	code, out := f.finish(b)
	if code != http.StatusOK || !out.Results[0].Approved {
		t.Fatalf("finish = %d %+v", code, out)
	}
	if f.repo.OID("main") != before {
		t.Error("main moved")
	}
	if ds := f.pulls.Deletions(); len(ds) != 1 || ds[0].BeforeOID != head {
		t.Errorf("deletions = %+v", ds)
	}
}

// A pick may name only a step the screen shows and may choose.
func TestCleanupBadPicks(t *testing.T) {
	t.Parallel()
	f, _, _ := mergeableWeb(t)
	id := f.approvable(readmodel.ScreenMerge)
	sc := f.screenOf(id)
	for name, p := range map[string]map[string]any{
		"unknown":         {"what": "cleanup", "key": "everything", "on": true},
		"empty":           {"what": "cleanup", "key": "", "on": false},
		"a path":          {"what": "cleanup", "key": "../../etc", "on": true},
		"with a value":    {"what": "cleanup", "key": "branch", "value": "/tmp", "on": true},
		"no worktree":     {"what": "cleanup", "key": "worktree", "on": true},
		"no fix worktree": {"what": "cleanup", "key": "fix", "on": false},
	} {
		f.now.add(time.Second) // the picks a second are limited
		if code, out := f.pick(id, 0, p); code != http.StatusBadRequest {
			t.Errorf("%s: %d %+v", name, code, out)
		}
	}
	if got := f.screenOf(id); got.ApprovalFP != sc.ApprovalFP || got.Rev != sc.Rev {
		t.Errorf("a refused pick changed the screen: %d %s", got.Rev, got.ApprovalFP)
	}
}

// Everything picked out: the merge is approved and nothing is cleaned up.
func TestCleanupAllPickedOut(t *testing.T) {
	t.Parallel()
	f, head, _ := mergeableWeb(t)
	before := f.repo.OID("main")
	id := f.approvable(readmodel.ScreenMerge)
	rev := 0
	for _, key := range []string{"gh_branch", "base", "branch"} {
		code, out := f.pick(id, rev, map[string]any{"what": "cleanup", "key": key, "on": false})
		if code != http.StatusOK {
			t.Fatalf("%s: %d %+v", key, code, out)
		}
		rev = out.Screen.Rev
	}
	f.now.add(RefreshGap)
	_, body := f.post("/api/approve/begin", beginRevs([]string{id}, map[string]int{id: rev}))
	b := decodeBegin(t, body)
	code, fo := f.finish(b)
	if code != http.StatusOK || !fo.Results[0].Approved || fo.Results[0].Cleanup != "" {
		t.Fatalf("finish = %d %+v", code, fo)
	}
	if len(f.pulls.Deletions()) != 0 || f.repo.OID("main") != before || f.repo.OID("feat/x") != head {
		t.Error("something was cleaned up")
	}
}

// The server is stopped while a merge is being approved and cleaned up: nothing is left
// half done that a later run of the cleanup cannot finish, and nothing races (-race).
func TestCleanupWhileStopping(t *testing.T) {
	t.Parallel()
	f, _, made := mergeableWeb(t)
	f.srv.Close()
	f.srv = f.start(Options{Publish: f.s.Publish, Groups: f.s.Groups, Credentials: f.creds, Now: f.now.Now,
		Cleanup: f.s.Cleanup, CleanupPoll: time.Millisecond})
	f.hc, f.csrf = f.login(f.srv)
	_, b := f.begin(f.approvable(readmodel.ScreenMerge))
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		for end := time.Now().Add(10 * time.Second); len(f.pulls.Merges()) == 0 && time.Now().Before(end); {
			time.Sleep(100 * time.Microsecond)
		}
		f.srv.Close()
	}()
	resp, err := f.hc.Do(f.newReq(f.srv, http.MethodPost, "/api/approve/finish", marshal(t, f.key.answer(f.srv.Origin(), b))))
	if err == nil {
		resp.Body.Close()
	}
	<-closed
	if len(f.pulls.Merges()) == 0 {
		t.Skip("stopped before the merge")
	}
	// Whatever was left, another run of the same process finishes it.
	sent, err := f.s.Publish.Send(bg)
	if err != nil {
		t.Fatal(err)
	}
	cleaned, err := f.s.Cleanup.Run(bg, web)
	if err != nil {
		t.Fatal(err)
	}
	if f.repo.OID("main") != made {
		t.Errorf("main was not fast-forwarded: sent %+v, cleaned %+v", sent, cleaned)
	}
}
