package webui

import (
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// The browser's picks, attacked (#168 d, design-web.md 9 章), on the fixture's publish_pr
// screen (the review and respond screens need a pull request of another person, which this
// fixture does not have; internal/wire's web_picks tests cover them).

func (f *fixture) beginAt(rev int, id string) (int, beginOut, []byte) {
	f.t.Helper()
	f.now.add(RefreshGap)
	code, body := f.post("/api/approve/begin", beginRevs([]string{id}, map[string]int{id: rev}))
	var out beginOut
	_ = json.Unmarshal(body, &out)
	return code, out, body
}

// Another request picks while the page still sees rev N: begin at N takes the screen out
// ("選びが変わりました") and makes no challenge; begin at N+1 draws what the server applied.
func TestPickFromElsewhereLeavesTheStalePageOut(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	seen := f.screenOf(id) // the page's view at rev 0
	want := !*draftOf(seen)
	if code, out := f.pick(id, 0, map[string]any{"what": "draft", "on": want}); code != http.StatusOK {
		t.Fatalf("pick = %d %+v", code, out)
	}
	code, b, raw := f.beginAt(seen.Rev, id)
	if code != http.StatusOK || b.Session != "" || b.Challenge != "" || len(b.Items) != 0 ||
		len(b.Excluded) != 1 || b.Excluded[0].Message != ja(msgPicked) {
		t.Fatalf("begin at the stale rev = %d %s", code, raw)
	}
	// The page asking for a rev that does not exist yet (ahead) is no better.
	if code, b, raw := f.beginAt(seen.Rev+7, id); code != http.StatusOK || b.Session != "" || len(b.Items) != 0 {
		t.Fatalf("begin ahead = %d %s", code, raw)
	}
	code, b, raw = f.beginAt(1, id)
	if code != http.StatusOK || len(b.Items) != 1 || b.Items[0].Rev != 1 || b.Items[0].Draft == nil || *b.Items[0].Draft != want ||
		b.Items[0].ApprovalFP != f.screenOf(id).ApprovalFP {
		t.Fatalf("begin at the new rev = %d %s", code, raw)
	}
}

// begin takes no values from the page: a body with a draft (or fingerprint) of its own is
// refused or ignored; what is sent is the server's.
func TestBeginTakesNoValuesFromThePage(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	server := *draftOf(f.screenOf(id))
	f.now.add(RefreshGap)
	code, body := f.post("/api/approve/begin", map[string]any{
		"screens": []map[string]any{{"id": id, "rev": 0, "draft": !server, "approval_fp": "x", "fingerprint": "x"}},
	})
	var b beginOut
	_ = json.Unmarshal(body, &b)
	if code == http.StatusOK && len(b.Items) == 1 {
		if b.Items[0].Draft == nil || *b.Items[0].Draft != server {
			t.Fatalf("the page's draft reached the item: %s", body)
		}
		if code, fo := f.finish(b); code != http.StatusOK || len(fo.Results) != 1 || !fo.Results[0].Approved {
			t.Fatalf("finish = %d %+v", code, fo)
		}
		if cs := f.pulls.Creates(); len(cs) != 1 || cs[0].Draft != server {
			t.Fatalf("creates = %+v, server's draft %v", cs, server)
		}
	}
}

// A pick between begin and finish is the same as finish after a pick: nothing approved,
// and not even with a second begin's session left (its screens are of the new rev).
func TestPickBetweenBeginAndFinishApprovesNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	code, b := f.begin(id)
	if code != http.StatusOK || b.Session == "" {
		t.Fatalf("begin = %d %+v", code, b)
	}
	f.now.add(RefreshGap)
	if code, out := f.pick(id, 0, map[string]any{"what": "draft", "on": !*draftOf(f.screenOf(id))}); code != http.StatusOK {
		t.Fatalf("pick = %d %+v", code, out)
	}
	// The answer to the old challenge, twice.
	for i := 0; i < 2; i++ {
		if code, out := f.finish(b); code == http.StatusOK && len(out.Results) > 0 && out.Results[0].Approved {
			t.Fatalf("finish %d approved: %+v", i, out)
		}
	}
	if len(f.pulls.Creates()) != 0 || len(f.ops()) != 0 {
		t.Error("something was sent or queued")
	}
}

// refresh after begin: the answer of that begin approves nothing (the ids change).
func TestFinishAfterRefreshApprovesNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	code, b := f.begin(id)
	if code != http.StatusOK || b.Session == "" {
		t.Fatalf("begin = %d %+v", code, b)
	}
	f.now.add(RefreshGap)
	if code, body := f.post("/api/screens/refresh", map[string]any{}); code != http.StatusOK {
		t.Fatalf("refresh = %d %s", code, body)
	}
	if code, out := f.finish(b); code == http.StatusOK && len(out.Results) > 0 && out.Results[0].Approved {
		t.Fatalf("finish after refresh approved: %+v", out)
	}
	if len(f.pulls.Creates()) != 0 || len(f.ops()) != 0 {
		t.Error("something was sent or queued")
	}
}

// pick, GET /api/screens and begin side by side: every answer is whole JSON, and a screen
// the list shows at rev r has the draft and the fingerprint the pick that made rev r
// answered with (no mixing of one rev's fingerprint with another's content).
func TestPickWithListAndBeginRace(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	type view struct {
		fp    string
		draft bool
	}
	var mu sync.Mutex
	made := map[int]view{}
	first := f.screenOf(id)
	made[0] = view{first.ApprovalFP, *draftOf(first)}
	var seen []screenJSON
	var wg sync.WaitGroup
	done := make(chan struct{})
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				default:
				}
				code, b := f.req(f.hc, f.srv, http.MethodGet, "/api/screens", nil)
				if code != http.StatusOK {
					t.Errorf("screens = %d %s", code, b)
					return
				}
				var out screensJSON
				if err := json.Unmarshal(b, &out); err != nil {
					t.Errorf("broken JSON: %v", err)
					return
				}
				mu.Lock()
				for _, sc := range out.Screens {
					if sc.ID == id {
						seen = append(seen, sc)
					}
				}
				mu.Unlock()
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-done:
				return
			default:
			}
			f.now.add(RefreshGap)
			code, body := f.post("/api/approve/begin", beginRevs([]string{id}, nil))
			if code != http.StatusOK && code != http.StatusTooManyRequests && code != http.StatusConflict {
				t.Errorf("begin = %d %s", code, body)
				return
			}
			if !json.Valid(body) {
				t.Errorf("broken JSON: %s", body)
				return
			}
		}
	}()
	rev := 0
	for i := 0; i < 12; i++ {
		f.now.add(RefreshGap)
		on := i%2 == 0
		code, out := f.pick(id, rev, map[string]any{"what": "draft", "on": on})
		if code != http.StatusOK || out.Screen.Rev != rev+1 {
			t.Errorf("pick %d at %d = %d %+v", i, rev, code, out)
			break
		}
		rev = out.Screen.Rev
		mu.Lock()
		made[rev] = view{out.Screen.ApprovalFP, *draftOf(out.Screen)}
		mu.Unlock()
	}
	close(done)
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	for _, sc := range seen {
		w, ok := made[sc.Rev]
		d := draftOf(sc)
		if !ok || d == nil || w.fp != sc.ApprovalFP || w.draft != *d {
			t.Fatalf("list at rev %d: fp %q draft %v; pick made %+v (%v)", sc.Rev, sc.ApprovalFP, d, w, ok)
		}
	}
}

// The agent changes its proposal after the human picked: the human's pick stays, the
// screen's first values move, and the screen is taken out at begin ("中身が変わりました").
func TestAgentProposalAfterThePickIsNotApproved(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.pulls.AddUser("octocat")
	f.pulls.AddUser("hubot")
	if _, err := f.s.Review.ProposeReviewers(bg, actor.AgentCLI, f.change, []string{"@octocat", "@hubot"}); err != nil {
		t.Fatal(err)
	}
	f.now.add(RefreshGap)
	if code, body := f.post("/api/screens/refresh", map[string]any{}); code != http.StatusOK {
		t.Fatalf("refresh = %d %s", code, body)
	}
	id := f.approvable(readmodel.ScreenPublish)
	sc := f.screenOf(id)
	if sc.Screen.Choices == nil || len(sc.Screen.Choices.Reviewers) != 2 {
		t.Fatalf("choices = %+v", sc.Screen.Choices)
	}
	off := sc.Screen.Choices.Reviewers[0]
	code, out := f.pick(id, sc.Rev, map[string]any{"what": "reviewer", "key": off.Key, "on": false})
	if code != http.StatusOK {
		t.Fatalf("pick = %d %+v", code, out)
	}
	selected := func(s screenJSON) []string {
		var ks []string
		for _, r := range s.Screen.Choices.Reviewers {
			if r.Selected {
				ks = append(ks, r.Key)
			}
		}
		return ks
	}
	before := selected(out.Screen)
	if slices.Contains(before, off.Key) {
		t.Fatalf("the pick did not take: %v", before)
	}
	// The agent changes its proposal.
	if _, err := f.s.Review.ProposeReviewers(bg, actor.AgentCLI, f.change, []string{"@hubot"}); err != nil {
		t.Fatal(err)
	}
	// The human's pick is not rewritten by the list.
	if got := selected(f.screenOf(id)); !slices.Equal(got, before) {
		t.Errorf("the list's selection moved: %v -> %v", before, got)
	}
	code, b, raw := f.beginAt(out.Screen.Rev, id)
	if code != http.StatusOK || b.Session != "" || len(b.Items) != 0 || len(b.Excluded) != 1 {
		t.Fatalf("begin after the agent's proposal = %d %s", code, raw)
	}
	if len(f.pulls.Creates()) != 0 || len(f.ops()) != 0 {
		t.Error("something was sent or queued")
	}
}

// A pick of a reviewer the screen does not have, a key of another shape, and a pick on
// another kind's value are 400 and leave the rev.
func TestPickBadKeysAre400(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	for _, p := range []map[string]any{
		{"what": "reviewer", "key": "rv:U_nobody", "on": true},
		{"what": "reviewer", "key": "", "on": true},
		{"what": "item", "key": "reply:th_x", "on": true},
		{"what": "resolve", "key": "reply:th_x", "on": true},
		{"what": "event", "value": "REQUEST_CHANGES"},
		{"what": "send_mode", "value": "pending"},
		{"what": "method", "value": "squash"},
		{"what": "", "key": "", "value": ""},
	} {
		f.now.add(RefreshGap)
		if code, out := f.pick(id, 0, p); code != http.StatusBadRequest {
			t.Errorf("pick %v = %d %+v", p, code, out)
		}
	}
	if got := f.screenOf(id); got.Rev != 0 {
		t.Fatalf("rev moved: %+v", got)
	}
}

// Malformed bodies: not JSON, a trailing second value, a huge body; none picks.
func TestPickMalformedBodies(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	big := make([]byte, 2<<20)
	for i := range big {
		big[i] = 'a'
	}
	for name, b := range map[string][]byte{
		"not json": []byte(`{"screen_id":`),
		"two":      []byte(`{"screen_id":"` + id + `","rev":0,"pick":{"what":"draft","on":true}}{"x":1}`),
		"big":      append([]byte(`{"screen_id":"`), big...),
		"array":    []byte(`[]`),
		"rev str":  []byte(`{"screen_id":"` + id + `","rev":"0","pick":{"what":"draft","on":true}}`),
	} {
		f.now.add(RefreshGap)
		code, body := f.req(f.hc, f.srv, http.MethodPost, "/api/screens/pick", b)
		if code == http.StatusOK {
			t.Errorf("%s = %d %s", name, code, body)
		}
	}
	if got := f.screenOf(id); got.Rev != 0 {
		t.Fatalf("rev moved: %+v", got)
	}
}
