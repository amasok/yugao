package webui

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// The browser's picks (#168, openspec/changes/archive/2026-12-15-review-proposal-web-picks design-web.md 3・5・9
// 章), on the fixture's publish_pr screen: its draft is picked.

type pickOut struct {
	Screen screenJSON `json:"screen"`
	Error  string     `json:"error"`
}

func (f *fixture) pick(id string, rev int, p map[string]any) (int, pickOut) {
	f.t.Helper()
	code, b := f.post("/api/screens/pick", map[string]any{"screen_id": id, "rev": rev, "pick": p})
	var out pickOut
	_ = json.Unmarshal(b, &out)
	return code, out
}

func (f *fixture) screenOf(id string) screenJSON {
	f.t.Helper()
	for _, s := range f.screens().Screens {
		if s.ID == id {
			return s
		}
	}
	f.t.Fatalf("no screen %s", id)
	return screenJSON{}
}

func draftOf(sc screenJSON) *bool {
	for _, sd := range sc.Screen.Sends {
		if sd.Draft != nil {
			return sd.Draft
		}
	}
	return nil
}

// A pick makes the screen again with a new rev and fingerprint; begin with that rev puts
// the picked value in its item and the approval sends it.
func TestPickDraftIsApprovedAndSent(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	before := f.screenOf(id)
	d := draftOf(before)
	if d == nil || before.Rev != 0 || before.Screen.Choices == nil || before.Screen.Choices.Draft == nil {
		t.Fatalf("screen = %+v", before)
	}
	want := !*d
	code, out := f.pick(id, 0, map[string]any{"what": "draft", "on": want})
	if code != http.StatusOK || out.Screen.Rev != 1 || out.Screen.ID != id {
		t.Fatalf("pick = %d %+v", code, out)
	}
	if got := draftOf(out.Screen); got == nil || *got != want || out.Screen.ApprovalFP == before.ApprovalFP || !out.Screen.WebApprovable {
		t.Fatalf("picked screen = %+v", out.Screen)
	}
	if got := f.screenOf(id); got.Rev != 1 || got.ApprovalFP != out.Screen.ApprovalFP {
		t.Fatalf("list = %+v", got)
	}
	// The page at rev 0 is left out: the picks changed since it drew the screen.
	f.now.add(RefreshGap)
	code, b0 := 0, beginOut{}
	{
		c, body := f.post("/api/approve/begin", beginRevs([]string{id}, map[string]int{id: 0}))
		code = c
		_ = json.Unmarshal(body, &b0)
	}
	if code != http.StatusOK || b0.Session != "" || len(b0.Items) != 0 || len(b0.Excluded) != 1 || b0.Excluded[0].Message != ja(msgPicked) {
		t.Fatalf("begin at the old rev = %d %+v", code, b0)
	}
	f.now.add(RefreshGap)
	c, body := f.post("/api/approve/begin", beginRevs([]string{id}, map[string]int{id: 1}))
	var b beginOut
	_ = json.Unmarshal(body, &b)
	if c != http.StatusOK || b.Session == "" || len(b.Items) != 1 || b.Items[0].Draft == nil || *b.Items[0].Draft != want ||
		b.Items[0].Rev != 1 || b.Items[0].Sends == 0 {
		t.Fatalf("begin = %d %s", c, body)
	}
	code, fo := f.finish(b)
	if code != http.StatusOK || len(fo.Results) != 1 || !fo.Results[0].Approved {
		t.Fatalf("finish = %d %+v", code, fo)
	}
	cs := f.pulls.Creates()
	if len(cs) != 1 || cs[0].Draft != want {
		t.Fatalf("creates = %+v", cs)
	}
}

// A challenge made before a pick is dropped by it: its answer approves nothing.
func TestPickDropsTheSession(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	code, b := f.begin(id)
	if code != http.StatusOK || b.Session == "" {
		t.Fatalf("begin = %d %+v", code, b)
	}
	d := draftOf(f.screenOf(id))
	if code, out := f.pick(id, 0, map[string]any{"what": "draft", "on": !*d}); code != http.StatusOK {
		t.Fatalf("pick = %d %+v", code, out)
	}
	// The session itself is gone (not only refused by the rev's check at finish).
	if code, out := f.finish(b); code != http.StatusBadRequest || out.Error != ja(msgNoSession) {
		t.Fatalf("finish after a pick = %d %+v", code, out)
	}
	if len(f.pulls.Creates()) != 0 || len(f.ops()) != 0 {
		t.Error("approved the screen of the picks before")
	}
}

// The session kept, the screen's rev moved (as a pick between the check and the session's
// use would): finish does not approve it.
func TestFinishComparesTheRev(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	code, b := f.begin(id)
	if code != http.StatusOK || b.Session == "" {
		t.Fatalf("begin = %d %+v", code, b)
	}
	s := f.srv
	s.mu.Lock()
	for _, sec := range s.sections {
		if sec.set != nil && sec.set.byID[id] != nil {
			nb := *sec.set.byID[id]
			nb.rev++
			sec.set = sec.set.with(&nb)
		}
	}
	s.mergeLocked()
	s.mu.Unlock()
	code, out := f.finish(b)
	if code != http.StatusOK || len(out.Results) != 1 || out.Results[0].Approved {
		t.Fatalf("finish = %d %+v", code, out)
	}
	if len(f.pulls.Creates()) != 0 || len(f.ops()) != 0 {
		t.Error("approved a screen whose picks moved")
	}
}

// A refresh drops the session (and the picks): its answer approves nothing.
func TestRefreshDropsTheSession(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	if code, _ := f.pick(id, 0, map[string]any{"what": "draft", "on": true}); code != http.StatusOK {
		t.Fatalf("pick = %d", code)
	}
	code, b := f.begin(id)
	if code != http.StatusOK || b.Session == "" {
		// begin at rev 0 after a pick: left out. Begin at its rev.
		f.now.add(RefreshGap)
		_, body := f.post("/api/approve/begin", beginRevs([]string{id}, map[string]int{id: 1}))
		_ = json.Unmarshal(body, &b)
	}
	if b.Session == "" {
		t.Fatalf("no session: %+v", b)
	}
	f.now.add(RefreshGap)
	if code, body := f.post("/api/screens/refresh", map[string]any{}); code != http.StatusOK {
		t.Fatalf("refresh = %d %s", code, body)
	}
	for _, sc := range f.screens().Screens {
		if sc.Rev != 0 {
			t.Errorf("a pick survived the refresh: %+v", sc)
		}
	}
	if code, out := f.finish(b); code != http.StatusBadRequest || out.Error != ja(msgNoSession) {
		t.Fatalf("finish after a refresh = %d %+v", code, out)
	}
	if len(f.pulls.Creates()) != 0 {
		t.Error("approved after a refresh")
	}
}

// What the pick refuses: an old rev, a pick the screen does not have, a screen not in the
// list, the guards, and more than PickRate a second. None changes the picks.
func TestPickRefusals(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	body := func(rev int, p map[string]any) []byte {
		b, _ := json.Marshal(map[string]any{"screen_id": id, "rev": rev, "pick": p})
		return b
	}
	ok := map[string]any{"what": "draft", "on": true}
	for _, tc := range []struct {
		name string
		b    []byte
		edit func(*http.Request)
		want int
	}{
		{"no csrf", body(0, ok), func(r *http.Request) { r.Header.Del("X-Yugao-CSRF") }, http.StatusForbidden},
		{"other origin", body(0, ok), func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") }, http.StatusForbidden},
		{"text/plain", body(0, ok), func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, http.StatusForbidden},
		{"old rev", body(5, ok), nil, http.StatusConflict},
		{"not in the list", []byte(`{"screen_id":"nope","rev":0,"pick":{"what":"draft","on":true}}`), nil, http.StatusConflict},
		{"event on publish", body(0, map[string]any{"what": "event", "value": "APPROVE"}), nil, http.StatusBadRequest},
		{"unknown what", body(0, map[string]any{"what": "body", "value": "x"}), nil, http.StatusBadRequest},
		{"a fingerprint", []byte(`{"screen_id":"` + id + `","rev":0,"pick":{"what":"draft","on":true},"fingerprint":"x"}`), nil, http.StatusBadRequest},
	} {
		if code, b := f.req(f.hc, f.srv, http.MethodPost, "/api/screens/pick", tc.b, func(r *http.Request) {
			if tc.edit != nil {
				tc.edit(r)
			}
		}); code != tc.want {
			t.Errorf("%s = %d %s", tc.name, code, b)
		}
		f.now.add(RefreshGap) // past the rate
	}
	if got := f.screenOf(id); got.Rev != 0 {
		t.Fatalf("a refused pick changed the picks: %+v", got)
	}
	// PickRate a second.
	rev := 0
	for i := 0; i < PickRate; i++ {
		code, out := f.pick(id, rev, map[string]any{"what": "draft", "on": i%2 == 0})
		if code != http.StatusOK {
			t.Fatalf("pick %d = %d %+v", i, code, out)
		}
		rev = out.Screen.Rev
	}
	if code, _ := f.pick(id, rev, ok); code != http.StatusTooManyRequests {
		t.Errorf("pick past the rate = %d", code)
	}
	// While an approval runs, a pick is refused.
	f.srv.mu.Lock()
	f.srv.busy = true
	f.srv.mu.Unlock()
	f.now.add(RefreshGap)
	if code, _ := f.pick(id, rev, ok); code != http.StatusConflict {
		t.Errorf("pick while busy = %d", code)
	}
	f.srv.mu.Lock()
	f.srv.busy = false
	f.srv.mu.Unlock()
}

// The cross-repo web reads its sections again (yugao web open, open_in_tui's web: true): a pick
// after it is kept by the server, and begin takes it at its new rev.
func TestCrossPickAfterSectionsReadAgain(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	c.api.pub.draft = true
	idAPI, _ := c.openBoth()
	if err := c.srv.readSections(bg); err != nil {
		t.Fatal(err)
	}
	code, out := c.pick(idAPI, 0, map[string]any{"what": "draft", "on": true})
	if code != http.StatusOK || out.Screen.Rev != 1 {
		t.Fatalf("pick = %d %+v", code, out)
	}
	if got := c.screenOf("acme/api"); got.ID != idAPI || got.Rev != 1 {
		t.Fatalf("the list after the pick = %+v", got)
	}
	c.now.add(RefreshGap)
	_, body := c.post("/api/approve/begin", beginRevs([]string{idAPI}, map[string]int{idAPI: 1}))
	var b beginOut
	_ = json.Unmarshal(body, &b)
	if b.Session == "" || len(b.Items) != 1 || len(b.Excluded) != 0 {
		t.Fatalf("begin at the new rev = %s", body)
	}
}

// A screen with nothing to pick (link_pr; edit_pr is the same) refuses a pick.
func TestPickOnLinkScreenIsRefused(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	c.api.pub.link = true
	idAPI, _ := c.openBoth()
	if code, out := c.pick(idAPI, 0, map[string]any{"what": "draft", "on": true}); code != http.StatusBadRequest {
		t.Fatalf("pick on link_pr = %d %+v", code, out)
	}
	if got := c.screenOf("acme/api"); got.Rev != 0 {
		t.Errorf("the refused pick moved the rev: %+v", got)
	}
}
