package webui

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/cookiejar"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// Approving in the browser (design-web.md 8 章「承認」): the screen chosen, signed with the
// passkey, is approved as user:web and sent to the fake GitHub.
func TestApprovesAndSends(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	code, b := f.begin(id)
	if code != http.StatusOK || b.Session == "" || len(b.Items) != 1 || b.RPID != "localhost" || len(b.AllowCredentials) != 1 {
		t.Fatalf("begin = %d %+v", code, b)
	}
	code, out := f.finish(b)
	if code != http.StatusOK || !out.Done || len(out.Results) != 1 || !out.Results[0].Approved || out.Results[0].SentState != "sent" {
		t.Fatalf("finish = %d %+v", code, out)
	}
	if cs := f.pulls.Creates(); len(cs) != 1 {
		t.Fatalf("creates = %+v", cs)
	}
	ops := f.ops()
	if len(ops) == 0 {
		t.Fatal("nothing approved")
	}
	ov, err := f.s.Query.Overview(bg, actor.AgentCLI, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if !ov.OutboxByWeb {
		t.Error("not recorded as the browser's approval")
	}
	// The results are kept for the browser that closed meanwhile.
	code, body := f.req(f.hc, f.srv, http.MethodGet, "/api/results/"+b.Session, nil)
	var again finishOut
	_ = json.Unmarshal(body, &again)
	if code != http.StatusOK || !again.Done || len(again.Results) != 1 || !again.Results[0].Approved {
		t.Errorf("results = %d %s", code, body)
	}
}

// finish is answered once: a second answer to the same challenge approves nothing.
func TestFinishOnce(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, b := f.begin(f.approvable(readmodel.ScreenPublish))
	if code, out := f.finish(b); code != http.StatusOK || !out.Results[0].Approved {
		t.Fatalf("finish = %d %+v", code, out)
	}
	n := len(f.ops())
	if code, out := f.finish(b); code == http.StatusOK || out.Error == "" {
		t.Errorf("second finish = %d %+v", code, out)
	}
	if len(f.ops()) != n {
		t.Error("approved twice")
	}
}

// The challenge lasts ChallengeTTL.
func TestChallengeExpires(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, b := f.begin(f.approvable(readmodel.ScreenPublish))
	f.now.add(ChallengeTTL + time.Second)
	if code, out := f.finish(b); code == http.StatusOK || out.Error != ja(msgNoSession) {
		t.Errorf("late finish = %d %+v", code, out)
	}
	if len(f.ops()) != 0 {
		t.Error("approved")
	}
}

// What the agent changes between begin and finish is not approved; what it changed after
// the list was read is left out at begin.
func TestChangedScreens(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	_, b := f.begin(id)
	title := "別の題"
	if _, err := f.s.Review.UpdateDescription(bg, actor.AgentCLI, "", f.change, &title, nil); err != nil {
		t.Fatal(err)
	}
	code, out := f.finish(b)
	if code != http.StatusOK || len(out.Results) != 1 || out.Results[0].Approved || out.Results[0].Message != "承認していません: "+ja(msgChanged) {
		t.Fatalf("finish = %d %+v", code, out)
	}
	if len(f.ops()) != 0 {
		t.Fatal("approved")
	}
	// The list read, then the agent changes the title again: begin leaves it out.
	id = f.approvable(readmodel.ScreenPublish)
	title = "三つ目の題"
	if _, err := f.s.Review.UpdateDescription(bg, actor.AgentCLI, "", f.change, &title, nil); err != nil {
		t.Fatal(err)
	}
	code, b = f.begin(id)
	if code != http.StatusOK || b.Session != "" || len(b.Excluded) != 1 || b.Excluded[0].Message != ja(msgChanged) {
		t.Fatalf("begin = %d %+v", code, b)
	}
}

// The guards (design-web.md 5 章): every refused request approves nothing.
func TestGuards(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	body, _ := json.Marshal(beginIDs(id))
	bare := &http.Client{Timeout: time.Minute}
	port := f.srv.Port()
	cases := []struct {
		name   string
		hc     *http.Client
		method string
		body   []byte
		edit   func(*http.Request)
		want   int
	}{
		{"ip host", f.hc, http.MethodPost, body, func(r *http.Request) { r.Host = "127.0.0.1:" + itoa(port) }, http.StatusMisdirectedRequest},
		{"other host", f.hc, http.MethodPost, body, func(r *http.Request) { r.Host = "evil.example" }, http.StatusMisdirectedRequest},
		{"other port host", f.hc, http.MethodPost, body, func(r *http.Request) { r.Host = "localhost:1" }, http.StatusMisdirectedRequest},
		{"no cookie", bare, http.MethodPost, body, nil, http.StatusForbidden},
		{"no origin", f.hc, http.MethodPost, body, func(r *http.Request) { r.Header.Del("Origin") }, http.StatusForbidden},
		{"other origin", f.hc, http.MethodPost, body, func(r *http.Request) { r.Header.Set("Origin", "http://localhost:1") }, http.StatusForbidden},
		{"ip origin", f.hc, http.MethodPost, body, func(r *http.Request) { r.Header.Set("Origin", "http://127.0.0.1:"+itoa(port)) }, http.StatusForbidden},
		{"null origin", f.hc, http.MethodPost, body, func(r *http.Request) { r.Header.Set("Origin", "null") }, http.StatusForbidden},
		{"no csrf", f.hc, http.MethodPost, body, func(r *http.Request) { r.Header.Del("X-Yugao-CSRF") }, http.StatusForbidden},
		{"other csrf", f.hc, http.MethodPost, body, func(r *http.Request) { r.Header.Set("X-Yugao-CSRF", "x") }, http.StatusForbidden},
		{"form", f.hc, http.MethodPost, body, func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, http.StatusForbidden},
		{"no type", f.hc, http.MethodPost, body, func(r *http.Request) { r.Header.Del("Content-Type") }, http.StatusForbidden},
		{"cross site", f.hc, http.MethodPost, body, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, http.StatusForbidden},
		{"same site", f.hc, http.MethodPost, body, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-site") }, http.StatusForbidden},
		{"get", f.hc, http.MethodGet, nil, nil, http.StatusMethodNotAllowed},
		{"too big", f.hc, http.MethodPost, append(append([]byte(`{"screens":[{"id":"`), bytes.Repeat([]byte("a"), MaxBody)...), []byte(`"}]}`)...), nil, http.StatusBadRequest},
		{"unknown field", f.hc, http.MethodPost, []byte(`{"screens":[{"id":"` + id + `","rev":0}],"fingerprint":"` + strings.Repeat("0", 64) + `"}`), nil, http.StatusBadRequest},
		{"unknown field in a screen", f.hc, http.MethodPost, []byte(`{"screens":[{"id":"` + id + `","rev":0,"fingerprint":"x"}]}`), nil, http.StatusBadRequest},
		{"old form", f.hc, http.MethodPost, []byte(`{"screen_ids":["` + id + `"]}`), nil, http.StatusBadRequest},
		{"trailing", f.hc, http.MethodPost, append(append([]byte{}, body...), []byte(`{}`)...), nil, http.StatusBadRequest},
	}
	for _, tc := range cases {
		edit := []func(*http.Request){}
		if tc.edit != nil {
			edit = append(edit, tc.edit)
		}
		code, b := f.req(tc.hc, f.srv, tc.method, "/api/approve/begin", tc.body, edit...)
		if code != tc.want {
			t.Errorf("%s: %d %s, want %d", tc.name, code, b, tc.want)
		}
	}
	// No session was made by any of them: a finish finds none.
	if code, out := f.finish(beginOut{Session: "x", Challenge: "eA"}); code != http.StatusBadRequest || out.Error != ja(msgNoSession) {
		t.Errorf("finish = %d %+v", code, out)
	}
	if len(f.ops()) != 0 {
		t.Error("approved")
	}
	// The token works once: a second browser does not get in with it.
	jar, _ := cookiejar.New(nil)
	other := &http.Client{Jar: jar, Timeout: time.Minute}
	resp, err := other.Get(f.srv.URL())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("second use of the token = %d", resp.StatusCode)
	}
	if code, _ := f.req(other, f.srv, http.MethodGet, "/api/screens", nil); code != http.StatusForbidden {
		t.Errorf("screens without the cookie = %d", code)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

// The headers of every answer (design-web.md 5 章), and no CORS.
func TestHeaders(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for _, path := range []string{"/", "/app.js", "/app.css", "/api/screens"} {
		r, _ := http.NewRequest(http.MethodGet, f.srv.Origin()+path, nil)
		r.Header.Set("Origin", "http://evil.example")
		resp, err := f.hc.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		h := resp.Header
		if resp.StatusCode != http.StatusOK || h.Get("Content-Security-Policy") != csp || h.Get("X-Content-Type-Options") != "nosniff" ||
			h.Get("Referrer-Policy") != "no-referrer" || h.Get("Cache-Control") != "no-store" ||
			h.Get("Cross-Origin-Opener-Policy") != "same-origin" || h.Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s: %d %v", path, resp.StatusCode, h)
		}
	}
}

// Two servers at once: each tab keeps its own cookie (named after the port).
func TestTwoServers(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	srv2 := f.start(Options{Publish: f.s.Publish, Credentials: f.creds, Now: f.now.Now})
	hc := f.hc // the browser that opened the first one opens the second
	resp, err := hc.Get(srv2.URL())
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login %d = %d", srv2.Port(), resp.StatusCode)
	}
	for _, s := range []*Server{f.srv, srv2} {
		if code, b := f.req(hc, s, http.MethodGet, "/api/screens", nil); code != http.StatusOK {
			t.Errorf("server %d: %d %s", s.Port(), code, b)
		}
	}
}

// It listens on the loopback only.
func TestListensOnLoopbackOnly(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if len(f.srv.lns) == 0 {
		t.Error("listens on nothing")
	}
	for _, ln := range f.srv.lns {
		ta, ok := ln.Addr().(*net.TCPAddr)
		if !ok || !ta.IP.IsLoopback() || ta.Port != f.srv.Port() {
			t.Errorf("listens on %v", ln.Addr())
		}
	}
	if !strings.HasPrefix(f.srv.URL(), "http://localhost:"+itoa(f.srv.Port())+"/?t=") {
		t.Errorf("url %s", f.srv.URL())
	}
}

// No POST for Idle stops the server (what puts it off: TestIdlePutOffByGets and the idle
// tests of gap_attack_test.go). This one runs on the wall clock
// (time.AfterFunc, the default): its server is not logged in, so nothing has to happen
// before the 300ms run out, however loaded the machine is.
func TestIdleStops(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	srv := f.start(Options{Publish: f.s.Publish, Credentials: f.creds, Now: f.now.Now, Idle: 300 * time.Millisecond})
	select {
	case <-srv.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the idle server did not stop")
	}
}

// Reading the page (GET of the screens and of a result) puts the idle stop off too: a
// user who only reads is not cut off (putOffIdle: gap_attack_test.go).
func TestIdlePutOffByGets(t *testing.T) {
	t.Parallel()
	idlePutOffByGets(t, "/api/screens", "/api/results/none")
}

// idlePutOffByGets reads paths in turn, each a moment before the idle stop is due, for
// longer than twice putOffIdle: the server must not stop. With no GET for putOffIdle after
// that, it stops. The idle's timer is a fakeTimers: a GET that took long on a loaded
// machine does not move it (#149).
func idlePutOffByGets(t *testing.T, paths ...string) {
	t.Helper()
	ft := &fakeTimers{}
	f := newFixture(t, withFakeIdle(ft, putOffIdle))
	const step = putOffIdle - time.Millisecond
	var read time.Duration
	for i := 0; read < 2*putOffIdle+500*time.Millisecond; i++ {
		path := paths[i%len(paths)]
		ft.advance(step)
		read += step
		mustNotHaveFired(t, ft, "before "+path+" was read")
		if code, b := f.req(f.hc, f.srv, http.MethodGet, path, nil); code == http.StatusForbidden {
			t.Fatalf("GET %s = %d %s", path, code, b)
		}
	}
	ft.advance(step)
	mustNotHaveFired(t, ft, "a moment before putOffIdle after the last GET")
	ft.advance(time.Millisecond)
	if ft.firedCount() != 1 {
		t.Fatal("the idle stop did not run putOffIdle after the last GET")
	}
	select {
	case <-f.srv.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the idle server did not stop")
	}
}

// A begin that gets past the choices' checks is once in RefreshGap; a refused choice is
// not counted, and a clock that went back does not refuse.
func TestBeginGap(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	if code, b := f.begin(id); code != http.StatusOK {
		t.Fatalf("begin = %d %+v", code, b)
	}
	code, b := f.post("/api/approve/begin", beginIDs(id))
	if code != http.StatusTooManyRequests || !bytes.Contains(b, []byte("5 秒に 1 回")) {
		t.Errorf("second begin = %d %s", code, b)
	}
	f.now.add(RefreshGap - time.Nanosecond)
	if code, _ := f.post("/api/approve/begin", beginIDs(id)); code != http.StatusTooManyRequests {
		t.Errorf("just before the gap = %d", code)
	}
	if code, _ := f.post("/api/approve/begin", beginIDs()); code != http.StatusBadRequest {
		t.Errorf("a refused choice = %d", code)
	}
	f.now.add(time.Nanosecond)
	if code, _ := f.post("/api/approve/begin", beginIDs(id)); code != http.StatusOK {
		t.Errorf("at the gap = %d", code)
	}
	f.now.add(-time.Hour)
	if code, _ := f.post("/api/approve/begin", beginIDs(id)); code != http.StatusOK {
		t.Errorf("after the clock went back = %d", code)
	}
}

// One screen of a change, at most MaxWebScreens, and only the browser-approvable ones.
func TestBeginRefusesChoices(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	if code, b := f.begin(id, id); code != http.StatusBadRequest || b.Error == "" {
		t.Errorf("twice = %d %+v", code, b)
	}
	if code, _ := f.begin(); code != http.StatusBadRequest {
		t.Errorf("none = %d", code)
	}
	many := make([]string, app.MaxWebScreens+1)
	for i := range many {
		many[i] = id
	}
	if code, _ := f.begin(many...); code != http.StatusBadRequest {
		t.Errorf("too many = %d", code)
	}
	if code, _ := f.begin("unknown"); code != http.StatusConflict {
		t.Errorf("unknown = %d", code)
	}
	// Two screens of one change (a reply and a merge): refused at begin.
	f.srv.mu.Lock()
	set := f.srv.set
	b0 := set.byID[id]
	dup := *b0
	dup.id = "dup"
	set.byID["dup"] = &dup
	set.order = append(set.order, &dup)
	notWeb := *b0
	notWeb.id, notWeb.approvable, notWeb.in.Change = "tui", false, "other"
	set.byID["tui"] = &notWeb
	f.srv.mu.Unlock()
	if code, b := f.begin(id, "dup"); code != http.StatusBadRequest || b.Error != "1 つの変更から選べるのは 1 画面だけです" {
		t.Errorf("one change twice = %d %+v", code, b)
	}
	if code, b := f.begin("tui"); code != http.StatusBadRequest || b.Error != ja(msgNotWebable) {
		t.Errorf("not web = %d %+v", code, b)
	}
	if len(f.ops()) != 0 {
		t.Error("approved")
	}
}

// A passkey whose sign count went back approves nothing, and says why.
func TestCopiedKey(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.creds.counts[string(f.key.id)] = 100
	_, b := f.begin(f.approvable(readmodel.ScreenPublish))
	if code, out := f.finish(b); code != http.StatusBadRequest || out.Error != ja(msgCopiedKey) {
		t.Errorf("finish = %d %+v", code, out)
	}
	if len(f.ops()) != 0 {
		t.Error("approved")
	}
}

// A key removed in the TUI after begin is refused at finish.
func TestRemovedKey(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, b := f.begin(f.approvable(readmodel.ScreenPublish))
	_ = f.creds.Remove(f.key.id)
	if code, out := f.finish(b); code != http.StatusBadRequest || out.Error != ja(msgBadProof) {
		t.Errorf("finish = %d %+v", code, out)
	}
	if len(f.ops()) != 0 {
		t.Error("approved")
	}
}

// An answer made for another origin (another local app's page) is refused.
func TestOtherOriginsAnswer(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, b := f.begin(f.approvable(readmodel.ScreenPublish))
	code, body := f.post("/api/approve/finish", f.key.answer("http://localhost:1", b))
	if code != http.StatusBadRequest || !bytes.Contains(body, []byte(ja(msgBadProof))) {
		t.Errorf("finish = %d %s", code, body)
	}
	// The challenge was used: the right answer now finds no session.
	if code, out := f.finish(b); code != http.StatusBadRequest || out.Error != ja(msgNoSession) {
		t.Errorf("finish after = %d %+v", code, out)
	}
	if len(f.ops()) != 0 {
		t.Error("approved")
	}
}

// The refresh is once in RefreshGap.
func TestRefreshGap(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if code, b := f.post("/api/screens/refresh", map[string]any{}); code != http.StatusOK {
		t.Fatalf("refresh = %d %s", code, b)
	}
	if code, _ := f.post("/api/screens/refresh", map[string]any{}); code != http.StatusTooManyRequests {
		t.Errorf("second refresh = %d", code)
	}
	f.now.add(RefreshGap)
	if code, _ := f.post("/api/screens/refresh", map[string]any{}); code != http.StatusOK {
		t.Errorf("refresh after the gap = %d", code)
	}
}

// What the browser may not approve (design.md 6.2).
func TestWhyNotWeb(t *testing.T) {
	t.Parallel()
	one, yes := 1, true
	open := func(s readmodel.ApprovalScreen) app.WebScreenIn {
		s.Opens = true
		return app.WebScreenIn{Screen: readmodel.WebScreen{ApprovalScreen: s}}
	}
	cases := map[string]app.WebScreenIn{
		"hidden":    open(readmodel.ApprovalScreen{HiddenItems: &one}),
		"truncated": open(readmodel.ApprovalScreen{Sends: []readmodel.ApprovalSend{{Text: &readmodel.ApprovalText{Truncated: true}}}}),
		"omitted":   open(readmodel.ApprovalScreen{Sends: []readmodel.ApprovalSend{{Text: &readmodel.ApprovalText{BodyOmitted: true}}}}),
		"items":     open(readmodel.ApprovalScreen{MoreItems: 1}),
		"commits":   open(readmodel.ApprovalScreen{Push: &readmodel.ApprovalPush{MoreCommits: 1}}),
		"runs":      open(readmodel.ApprovalScreen{Push: &readmodel.ApprovalPush{MorePushRuns: 1}}),
		"in repo":   open(readmodel.ApprovalScreen{Push: &readmodel.ApprovalPush{PushRuns: []readmodel.ApprovalPushRun{{InRepo: true}}}}),
	}
	// A rewrite: the page draws it (pr-edit c.7), but a cut before, after or diff is not
	// all shown.
	edit := func(e readmodel.ApprovalEdit) []readmodel.ApprovalSend {
		return []readmodel.ApprovalSend{{Op: "update_pr", Edit: &e}}
	}
	whole := open(readmodel.ApprovalScreen{Sends: edit(readmodel.ApprovalEdit{SetBody: true, Before: &readmodel.ApprovalText{},
		After: &readmodel.ApprovalText{}})})
	whole.Screen.GitHub = &readmodel.WebGitHub{BodyDiff: []readmodel.EditLine{{Op: "+", Text: "Refs: x"}}}
	if why := whyJa(whole); len(why) != 0 {
		t.Errorf("a rewrite shown whole: %v", why)
	}
	cut := func(why []string, word string) bool {
		for _, w := range why {
			if strings.Contains(w, word) {
				return true
			}
		}
		return false
	}
	if why := whyJa(open(readmodel.ApprovalScreen{Sends: edit(readmodel.ApprovalEdit{Before: &readmodel.ApprovalText{},
		After: &readmodel.ApprovalText{Truncated: true}})})); !cut(why, "truncated") {
		t.Errorf("a cut after: %v", why)
	}
	if why := whyJa(open(readmodel.ApprovalScreen{Sends: edit(readmodel.ApprovalEdit{Before: &readmodel.ApprovalText{Truncated: true},
		After: &readmodel.ApprovalText{}})})); !cut(why, "truncated") {
		t.Errorf("a cut before: %v", why)
	}
	diffCut := open(readmodel.ApprovalScreen{})
	diffCut.Screen.GitHub = &readmodel.WebGitHub{BodyDiffCut: true}
	if why := whyJa(diffCut); !cut(why, "body_diff_cut") {
		t.Errorf("a cut diff: %v", why)
	}
	usual := open(readmodel.ApprovalScreen{Push: &readmodel.ApprovalPush{PushRuns: []readmodel.ApprovalPushRun{{InRepo: true, Usual: true}}}})
	if why := whyJa(usual); len(why) != 0 {
		t.Errorf("a usual setting: %v", why)
	}
	held := open(readmodel.ApprovalScreen{Reapprove: &yes})
	held.SignatureHeld = true
	cases["signature held"] = held
	for name, in := range cases {
		if len(whyJa(in)) == 0 {
			t.Errorf("%s: approvable", name)
		}
	}
	zero := 0
	if why := whyJa(open(readmodel.ApprovalScreen{HiddenItems: &zero, Reapprove: &yes})); len(why) != 0 {
		t.Errorf("plain screen: %v", why)
	}
}
