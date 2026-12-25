package webui

import (
	"encoding/json"
	"net/http"
	"sync"
	"testing"
)

// Attacks on the merge of a GitHub stack approved in the browser.

// Numbers of layers that are no number of them change nothing.
func TestAttackStackBadLayersOverHTTP(t *testing.T) {
	t.Parallel()
	f := stackedWeb(t)
	sc := f.mergeScreen(2)
	for _, p := range []map[string]any{
		{"what": "layers", "value": "0"},
		{"what": "layers", "value": "-1"},
		{"what": "layers", "value": "+2"},
		{"what": "layers", "value": "02"},
		{"what": "layers", "value": " 2"},
		{"what": "layers", "value": "4"},
		{"what": "layers", "value": "11"},
		{"what": "layers", "value": "99999999999999999999"},
		{"what": "layers", "value": 2},
		{"what": "layers", "value": "1", "key": "x"},
		{"what": "layers", "value": "1", "on": true},
	} {
		f.now.add(RefreshGap) // (past the limit of picks a second)
		if code, out := f.pick(sc.ID, sc.Rev, p); code != http.StatusBadRequest {
			t.Errorf("%v = %d %+v", p, code, out)
		}
	}
	if got := f.mergeScreen(2); got.ApprovalFP != sc.ApprovalFP || got.Rev != sc.Rev {
		t.Errorf("the screen changed: %+v", got)
	}
}

// A layer committed to between the dialog and the passkey's answer: nothing is asked.
func TestAttackStackLayerMovedAfterBegin(t *testing.T) {
	t.Parallel()
	f := stackedWeb(t)
	b := f.beginAt(f.mergeScreen(2))
	f.repo.Git("checkout", "-q", "feat/x")
	f.repo.Write("late.txt", "a\n")
	f.repo.Commit("late")
	f.repo.Git("checkout", "-q", "main")
	code, fo := f.finish(b)
	if len(f.hub.Asks()) != 0 {
		t.Fatalf("asked %+v (%d %+v)", f.hub.Asks(), code, fo)
	}
	for _, r := range fo.Results {
		if r.Approved {
			t.Errorf("approved: %+v", r)
		}
	}
}

// The passkey's one answer sent twice at once, and another approval while GitHub is at the
// first: GitHub is asked once.
func TestAttackStackAskedOnce(t *testing.T) {
	t.Parallel()
	f := stackedWeb(t)
	above := f.mergeScreen(3)
	b := f.beginAt(f.mergeScreen(2))
	body, err := json.Marshal(f.key.answer(f.srv.Origin(), b))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 3 {
		req := f.newReq(f.srv, http.MethodPost, "/api/approve/finish", body)
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := f.hc.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			resp.Body.Close()
		}()
	}
	wg.Wait()
	if len(f.hub.Asks()) != 1 {
		t.Fatalf("asked %+v", f.hub.Asks())
	}
	if again := f.beginAt(above); again.Session != "" {
		if _, fo := f.finish(again); len(fo.Results) > 0 && fo.Results[0].Approved {
			t.Errorf("approved while #1 and #2 wait: %+v", fo)
		}
	}
	if len(f.hub.Asks()) != 1 {
		t.Errorf("asked %+v", f.hub.Asks())
	}
}

// Stopping the server while a merge is followed ends the following, between two looks and
// during one.
func TestAttackStackStopWhileFollowed(t *testing.T) {
	t.Parallel()
	t.Run("between looks", func(t *testing.T) {
		t.Parallel()
		f := stackedWeb(t)
		if code, fo := f.finish(f.beginAt(f.mergeScreen(2))); code != http.StatusOK || !fo.Results[0].Waiting {
			t.Fatalf("finish = %d %+v", code, fo)
		}
		<-f.looks
		f.srv.Close()
		<-f.ended
		if f.hub.Gets() != 0 {
			t.Errorf("looked %d times", f.hub.Gets())
		}
	})
	t.Run("during a look", func(t *testing.T) {
		t.Parallel()
		f := stackedWeb(t)
		if code, fo := f.finish(f.beginAt(f.mergeScreen(2))); code != http.StatusOK || !fo.Results[0].Waiting {
			t.Fatalf("finish = %d %+v", code, fo)
		}
		in, release := make(chan struct{}), make(chan struct{})
		var once sync.Once
		f.hub.OnGet(func(int) {
			once.Do(func() { close(in) })
			<-release
		})
		t.Cleanup(func() { close(release) })
		wait := <-f.looks
		close(wait)
		<-in
		f.srv.Close()
		<-f.ended
		if len(f.hub.Asks()) != 1 || len(deletedOf(f.fixture)) != 0 {
			t.Errorf("asked %+v, deleted %v", f.hub.Asks(), deletedOf(f.fixture))
		}
	})
}
