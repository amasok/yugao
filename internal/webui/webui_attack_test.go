package webui

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on `yugao web` (design-web.md 5・8 章, design.md 4〜6 章): what a hostile page, a
// racing TUI or agent, and a replayed answer must not get approved.

func (f *fixture) createsCount() int { return len(f.pulls.Creates()) }

// beginBody is begin's valid body.
func beginBody(ids ...string) []byte {
	b, _ := json.Marshal(beginIDs(ids...))
	return b
}

// noRedirect is a browser that keeps its cookie and does not follow the token's redirect.
func noRedirect() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, Timeout: time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// The start's token moves into a cookie once, even when many requests race for it, and
// only at "/" with a matching Host.
func TestAttackTokenOnce(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	srv := f.start(Options{Publish: f.s.Publish, Credentials: f.creds, Now: f.now.Now})
	token := strings.TrimPrefix(srv.URL(), srv.Origin()+"/?t=")
	// Not at another path, not with another Host, not empty, not wrong: no cookie, and the
	// token is still good afterwards.
	for _, c := range []struct {
		name, path, host string
		want             int
	}{
		{"asset path", "/app.js?t=" + token, "", http.StatusForbidden},
		{"api path", "/api/screens?t=" + token, "", http.StatusForbidden},
		{"ip host", "/?t=" + token, "127.0.0.1:" + itoa(srv.Port()), http.StatusMisdirectedRequest},
		{"empty", "/?t=", "", http.StatusForbidden},
		{"wrong", "/?t=" + token + "x", "", http.StatusForbidden},
		{"prefix", "/?t=" + token[:len(token)-1], "", http.StatusForbidden},
	} {
		r, _ := http.NewRequest(http.MethodGet, srv.Origin()+c.path, nil)
		if c.host != "" {
			r.Host = c.host
		}
		resp, err := noRedirect().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != c.want || len(resp.Cookies()) != 0 {
			t.Errorf("%s: %d cookies %v", c.name, resp.StatusCode, resp.Cookies())
		}
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	got := map[int]int{}
	for range 24 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := noRedirect().Get(srv.URL())
			if err != nil {
				t.Error(err)
				return
			}
			resp.Body.Close()
			mu.Lock()
			got[resp.StatusCode]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	// The token's page is a 200 that moves by itself (design-open.md 3 章), no 303.
	if got[http.StatusOK] != 1 || got[http.StatusForbidden] != 23 {
		t.Errorf("token used by %v", got)
	}
}

// The cookie must be the one of this server: another port's name or a wrong value is not.
func TestAttackCookie(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for _, c := range []*http.Cookie{
		{Name: "yugao_1", Value: "x"},
		{Name: f.srv.cookieName(), Value: ""},
		{Name: f.srv.cookieName(), Value: f.srv.cookie + "x"},
		{Name: f.srv.cookieName(), Value: f.srv.token}, // the start's token is not the cookie
		{Name: f.srv.cookieName(), Value: f.srv.csrf},  // nor is the CSRF token
	} {
		r, _ := http.NewRequest(http.MethodGet, f.srv.Origin()+"/api/screens", nil)
		r.AddCookie(c)
		resp, err := (&http.Client{}).Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("cookie %v: %d", c, resp.StatusCode)
		}
	}
}

// More ways around the POST guards, on every POST endpoint; a good request still passes.
func TestAttackGuardVariants(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	body := beginBody(id)
	port := itoa(f.srv.Port())
	type tc struct {
		name string
		edit func(*http.Request)
		want int
	}
	cases := []tc{
		{"two origins", func(r *http.Request) { r.Header.Add("Origin", "http://evil.example") }, 403},
		{"two same origins", func(r *http.Request) { r.Header.Add("Origin", f.srv.Origin()) }, 403},
		{"origin with slash", func(r *http.Request) { r.Header.Set("Origin", f.srv.Origin()+"/") }, 403},
		{"origin https", func(r *http.Request) { r.Header.Set("Origin", "https://localhost:"+port) }, 403},
		{"sec-fetch none", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "none") }, 403},
		{"two sec-fetch", func(r *http.Request) { r.Header.Add("Sec-Fetch-Site", "same-origin") }, 403},
		{"empty sec-fetch", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "") }, 403},
		{"type jsonp", func(r *http.Request) { r.Header.Set("Content-Type", "application/jsonp") }, 403},
		{"type prefix", func(r *http.Request) { r.Header.Set("Content-Type", "application/json2") }, 403},
		{"type form", func(r *http.Request) { r.Header.Set("Content-Type", "application/x-www-form-urlencoded") }, 403},
		{"type multipart", func(r *http.Request) { r.Header.Set("Content-Type", "multipart/form-data; boundary=x") }, 403},
		{"type garbage", func(r *http.Request) { r.Header.Set("Content-Type", ";;;") }, 403},
		{"csrf cookie value", func(r *http.Request) { r.Header.Set("X-Yugao-CSRF", f.srv.cookie) }, 403},
		{"csrf empty", func(r *http.Request) { r.Header.Set("X-Yugao-CSRF", "") }, 403},
		{"host upper", func(r *http.Request) { r.Host = "LOCALHOST:" + port }, 421},
		{"host dot", func(r *http.Request) { r.Host = "localhost.:" + port }, 421},
		{"host no port", func(r *http.Request) { r.Host = "localhost" }, 421},
		{"host userinfo", func(r *http.Request) { r.Host = "evil@localhost:" + port }, 421},
		{"head", func(r *http.Request) { r.Method = http.MethodHead }, 405},
		{"put", func(r *http.Request) { r.Method = http.MethodPut }, 405},
		{"delete", func(r *http.Request) { r.Method = http.MethodDelete }, 405},
		// Allowed: a charset, a capital letter, a missing Sec-Fetch-Site (an old client).
		{"charset ok", func(r *http.Request) { r.Header.Set("Content-Type", "Application/JSON; charset=utf-8") }, 200},
		{"no sec-fetch ok", func(r *http.Request) { r.Header.Del("Sec-Fetch-Site") }, 200},
	}
	for _, path := range []string{"/api/approve/begin", "/api/approve/finish", "/api/screens/refresh"} {
		for _, c := range cases {
			b := body
			if path == "/api/screens/refresh" {
				b = []byte(`{}`)
			}
			if path == "/api/approve/finish" {
				b = []byte(`{"session":"x"}`)
			}
			want := c.want
			if want == 200 {
				// What a good request gets differs by endpoint; it is not a guard's refusal.
				code, _ := f.req(f.hc, f.srv, http.MethodPost, path, b, c.edit)
				if code == 403 || code == 421 || code == 405 {
					t.Errorf("%s %s: refused by a guard: %d", path, c.name, code)
				}
				f.now.add(RefreshGap)
				continue
			}
			code, out := f.req(f.hc, f.srv, http.MethodPost, path, b, c.edit)
			if code != want {
				t.Errorf("%s %s: %d %s, want %d", path, c.name, code, out, want)
			}
		}
	}
	// A guard's refusal makes no challenge: a finish finds no session approved.
	if len(f.ops()) != 0 || f.createsCount() != 0 {
		t.Error("something was approved")
	}
	// GET on the POST endpoints and POST on the GET endpoints.
	for _, p := range []string{"/api/approve/begin", "/api/approve/finish", "/api/screens/refresh"} {
		if code, _ := f.req(f.hc, f.srv, http.MethodGet, p, nil); code != http.StatusMethodNotAllowed {
			t.Errorf("GET %s = %d", p, code)
		}
	}
	for _, p := range []string{"/", "/app.js", "/app.css", "/api/screens", "/api/results/x"} {
		if code, _ := f.req(f.hc, f.srv, http.MethodPost, p, []byte(`{}`)); code != http.StatusMethodNotAllowed {
			t.Errorf("POST %s = %d", p, code)
		}
	}
}

// Other paths: nothing but the five files and the API, even with a good cookie.
func TestAttackPaths(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for _, p := range []string{"/index.html", "/assets/app.js", "/app.js/", "/api", "/api/", "/api/approve", "/api/approve/begin/",
		"/api/results/", "/api/results", "/api/results/none", "/api/results/../screens", "/../go.mod", "/.git/config", "/%2e%2e/go.mod",
		"//api/screens"} {
		code, b := f.req(f.hc, f.srv, http.MethodGet, p, nil)
		if code == http.StatusOK {
			t.Errorf("GET %s = 200 %.60s", p, b)
		}
	}
	// A host mismatch is refused even without a cookie, before anything else.
	r, _ := http.NewRequest(http.MethodGet, f.srv.Origin()+"/", nil)
	r.Host = "evil.example"
	resp, err := (&http.Client{}).Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMisdirectedRequest {
		t.Errorf("evil host = %d", resp.StatusCode)
	}
}

// The page: no inline script or handler, no innerHTML, the CSRF token filled in once.
func TestAttackPageIsStatic(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	code, page := f.req(f.hc, f.srv, http.MethodGet, "/", nil)
	if code != 200 || bytes.Contains(page, []byte(csrfPlaceholder)) || !bytes.Contains(page, []byte(f.csrf)) {
		t.Fatalf("page %d", code)
	}
	for _, bad := range []string{"<script>", " onclick", " onload", " onerror", "javascript:", "<style", "style=", "<iframe"} {
		if strings.Contains(strings.ToLower(string(page)), bad) {
			t.Errorf("index.html has %q", bad)
		}
	}
	if strings.Count(string(page), f.csrf) != 1 {
		t.Errorf("the CSRF token is in the page %d times", strings.Count(string(page), f.csrf))
	}
	js, _ := os.ReadFile("assets/app.js")
	for _, bad := range []string{".innerHTML", ".outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function", "srcdoc", "localStorage", "sessionStorage"} {
		if bytes.Contains(js, []byte(bad)) {
			t.Errorf("app.js has %q", bad)
		}
	}
	// The CSRF token is not in the JS or CSS (cacheable assets).
	for _, p := range []string{"/app.js", "/app.css"} {
		_, b := f.req(f.hc, f.srv, http.MethodGet, p, nil)
		if bytes.Contains(b, []byte(f.csrf)) {
			t.Errorf("%s holds the CSRF token", p)
		}
	}
}

// The body: MaxBody exactly passes, one more byte does not; odd JSON is refused.
func TestAttackBodies(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	exact := beginBody(id)
	exact = append(exact, bytes.Repeat([]byte(" "), MaxBody-len(exact))...)
	if code, b := f.req(f.hc, f.srv, http.MethodPost, "/api/approve/begin", exact); code != 200 {
		t.Errorf("exactly MaxBody = %d %s", code, b)
	}
	over := append(append([]byte{}, exact...), ' ')
	if code, _ := f.req(f.hc, f.srv, http.MethodPost, "/api/approve/begin", over); code != 400 {
		t.Errorf("MaxBody+1 = %d", code)
	}
	for _, c := range []struct{ name, body string }{
		{"empty", ``}, {"null", `null`}, {"array", `[]`}, {"string", `"x"`}, {"screens number", `{"screens":5}`},
		{"screens object", `{"screens":{"a":1}}`}, {"screens has number", `{"screens":[1]}`}, {"screens null item", `{"screens":[null]}`},
		{"empty screens", `{"screens":[]}`}, {"no screens", `{}`}, {"upper-case key twice", `{"SCREENS":[{"id":"a"}],"x":1}`},
		{"truncated", `{"screens":[{"id":"a"`}, {"two docs", `{"screens":[{"id":"a"}]} {"screens":[{"id":"a"}]}`},
		{"garbage tail", `{"screens":[{"id":"a"}]}x`}, {"nul", "{\"screens\":[{\"id\":\"a\x00\"}]}"}, {"rev string", `{"screens":[{"id":"a","rev":"0"}]}`},
		{"old ids", `{"screen_ids":["a"]}`},
	} {
		code, b := f.req(f.hc, f.srv, http.MethodPost, "/api/approve/begin", []byte(c.body))
		if code != 400 && code != 409 { // 409: an id not in the list
			t.Errorf("%s: %d %s", c.name, code, b)
		}
		if code == 200 {
			t.Errorf("%s accepted", c.name)
		}
	}
	// finish and refresh read the same way.
	for _, c := range []struct{ path, body string }{
		{"/api/approve/finish", `{"session":"s","extra":1}`},
		{"/api/approve/finish", `{"session":5}`},
		{"/api/approve/finish", `null `},
		{"/api/screens/refresh", `{"x":1}`},
		{"/api/screens/refresh", `[]`},
		{"/api/approve/finish", `{"session":"` + strings.Repeat("a", MaxBody) + `"}`},
	} {
		if code, _ := f.req(f.hc, f.srv, http.MethodPost, c.path, []byte(c.body)); code != 400 {
			t.Errorf("%s %.40s = %d", c.path, c.body, code)
		}
	}
}

// A challenge lasts ChallengeTTL to the nanosecond; a clock that went back is not
// "just now".
func TestAttackChallengeClock(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	_, b := f.begin(id)
	f.now.add(ChallengeTTL + time.Nanosecond)
	if code, out := f.finish(b); code == 200 || out.Error != ja(msgNoSession) {
		t.Errorf("one nanosecond late = %d %+v", code, out)
	}
	_, b = f.begin(id)
	f.now.add(-time.Hour)
	if code, out := f.finish(b); code == 200 || out.Error != ja(msgNoSession) {
		t.Errorf("clock went back = %d %+v", code, out)
	}
	if len(f.ops()) != 0 {
		t.Error("approved")
	}
	// And exactly at the TTL it still works.
	_, b = f.begin(id)
	f.now.add(ChallengeTTL)
	if code, out := f.finish(b); code != 200 || len(out.Results) != 1 || !out.Results[0].Approved {
		t.Errorf("at the TTL = %d %+v", code, out)
	}
}

// A failed finish (a bad signature, bad base64, an unknown key, another challenge's
// answer) burns the challenge: the right answer after it approves nothing.
func TestAttackFailedFinishBurnsChallenge(t *testing.T) {
	t.Parallel()
	breakers := map[string]func(f *fixture, b beginOut) finishRequest{
		"signature": func(f *fixture, b beginOut) finishRequest {
			r := f.key.answer(f.srv.Origin(), b)
			r.Signature = r.Signature[:len(r.Signature)-4] + "AAAA"
			return r
		},
		"base64": func(f *fixture, b beginOut) finishRequest {
			r := f.key.answer(f.srv.Origin(), b)
			r.ClientDataJSON = "!!!"
			return r
		},
		"empty": func(f *fixture, b beginOut) finishRequest { return finishRequest{Session: b.Session} },
		"unknown key": func(f *fixture, b beginOut) finishRequest {
			other := newSoftKey(f.t)
			return other.answer(f.srv.Origin(), b)
		},
		"credential id": func(f *fixture, b beginOut) finishRequest {
			r := f.key.answer(f.srv.Origin(), b)
			r.CredentialID = "AAAA"
			return r
		},
		"other challenge": func(f *fixture, b beginOut) finishRequest {
			c := b
			c.Challenge = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
			r := f.key.answer(f.srv.Origin(), c)
			r.Session = b.Session
			return r
		},
	}
	// Each breaker has its own server, so they run side by side (#149).
	for name, mk := range breakers {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			id := f.approvable(readmodel.ScreenPublish)
			_, b := f.begin(id)
			code, body := f.post("/api/approve/finish", mk(f, b))
			if code != 400 {
				t.Fatalf("broken finish = %d %s", code, body)
			}
			if code, out := f.finish(b); code == 200 || out.Error != ja(msgNoSession) {
				t.Errorf("right answer after = %d %+v", code, out)
			}
			if len(f.ops()) != 0 || f.createsCount() != 0 {
				t.Error("approved")
			}
			// A fresh begin works again: the server is not stuck busy.
			_, b2 := f.begin(id)
			if code, out := f.finish(b2); code != 200 || !out.Results[0].Approved {
				t.Errorf("after: %d %+v", code, out)
			}
		})
	}
}

// An answer signed for one challenge is not good for another begin's, and the sign count
// of an answer already used does not pass again.
func TestAttackReplay(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	_, b1 := f.begin(id)
	a1 := f.key.answer(f.srv.Origin(), b1)
	_, b2 := f.begin(id)
	// The first challenge was dropped by the second begin.
	if code, body := f.post("/api/approve/finish", a1); code != 400 || !bytes.Contains(body, []byte(ja(msgNoSession))) {
		t.Errorf("a dropped challenge's answer = %d %s", code, body)
	}
	_, b2 = f.begin(id)
	a1.Session = b2.Session
	if code, body := f.post("/api/approve/finish", a1); code != 400 {
		t.Errorf("an answer of another challenge = %d %s", code, body)
	}
	if len(f.ops()) != 0 {
		t.Fatal("approved")
	}
	// A real approval, then the same bytes again for a new challenge.
	_, b3 := f.begin(id)
	a3 := f.key.answer(f.srv.Origin(), b3)
	if code, body := f.post("/api/approve/finish", a3); code != 200 {
		t.Fatalf("finish = %d %s", code, body)
	}
	n := f.createsCount()
	f.hcRefresh()
	id = f.approvableAny()
	if id == "" {
		return // nothing left to approve: the replay has nothing to hit
	}
	_, b4 := f.begin(id)
	a3.Session = b4.Session
	if code, body := f.post("/api/approve/finish", a3); code == 200 {
		t.Errorf("an old answer approved again: %s", body)
	}
	if f.createsCount() != n {
		t.Error("sent again")
	}
}

func (f *fixture) hcRefresh() {
	f.now.add(RefreshGap)
	f.post("/api/screens/refresh", map[string]any{})
}

func (f *fixture) approvableAny() string {
	for _, s := range f.screens().Screens {
		if s.WebApprovable {
			return s.ID
		}
	}
	return ""
}

// A second begin drops the first challenge; ids from before an approval do not work after.
func TestAttackStaleIDs(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	_, b1 := f.begin(id)
	_, b2 := f.begin(id)
	if code, out := f.finish(b1); code == 200 {
		t.Errorf("a dropped challenge finished: %+v", out)
	}
	if code, out := f.finish(b2); code != 200 || !out.Results[0].Approved {
		t.Fatalf("the latest challenge must finish: %d %+v", code, out)
	}
	// The set was dropped with the approval: the same id is not in a list any more.
	if code, _ := f.begin(id); code != http.StatusConflict {
		t.Errorf("an id after the approval = %d", code)
	}
	// After a refresh the old id is unknown.
	f.hcRefresh()
	if code, _ := f.begin(id); code != http.StatusConflict {
		t.Errorf("an old id after a refresh = %d", code)
	}
}

// begin before the list was ever read approves nothing and makes no challenge.
func TestAttackBeginBeforeList(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	srv := f.start(Options{Publish: f.s.Publish, Credentials: f.creds, Now: f.now.Now})
	hc, csrf := f.login(srv)
	f2 := *f
	f2.csrf = csrf
	code, b := f2.req(hc, srv, http.MethodPost, "/api/approve/begin", beginBody("a"))
	if code != http.StatusConflict {
		t.Errorf("begin before the list = %d %s", code, b)
	}
}

// The TUI approves between begin and finish: the browser's approval makes no second
// approval, and what the TUI approved is sent once.
func TestAttackTUIApprovesFirst(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	_, b := f.begin(id)
	pv, err := f.s.Publish.Prepare(bg, actor.UserTUI, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Publish.Approve(bg, actor.UserTUI, app.ApproveInputOf(pv)); err != nil {
		t.Fatal(err)
	}
	n := len(f.ops())
	code, out := f.finish(b)
	if code == 200 && len(out.Results) == 1 && out.Results[0].Approved {
		t.Errorf("approved twice: %+v", out)
	}
	if len(f.ops()) != n {
		t.Errorf("operations %d -> %d", n, len(f.ops()))
	}
	ov, err := f.s.Query.Overview(bg, actor.AgentCLI, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if ov.OutboxByWeb {
		t.Error("the TUI's approval is shown as the browser's")
	}
	if f.createsCount() > 1 {
		t.Errorf("created %d pull requests", f.createsCount())
	}
}

// Many finishes at once on one challenge: one approval, one pull request.
func TestAttackConcurrentFinish(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	_, b := f.begin(id)
	req, _ := json.Marshal(f.key.answer(f.srv.Origin(), b))
	var wg sync.WaitGroup
	var mu sync.Mutex
	approved, others := 0, 0
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, _ := http.NewRequest(http.MethodPost, f.srv.Origin()+"/api/approve/finish", bytes.NewReader(req))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", f.srv.Origin())
			r.Header.Set("X-Yugao-CSRF", f.csrf)
			resp, err := f.hc.Do(r)
			if err != nil {
				t.Error(err)
				return
			}
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			var out finishOut
			_ = json.Unmarshal(body, &out)
			mu.Lock()
			defer mu.Unlock()
			if resp.StatusCode == 200 && len(out.Results) == 1 && out.Results[0].Approved {
				approved++
			} else {
				others++
			}
		}()
	}
	wg.Wait()
	if approved != 1 || others != 9 {
		t.Errorf("approved %d, refused %d", approved, others)
	}
	if f.createsCount() != 1 {
		t.Errorf("created %d pull requests", f.createsCount())
	}
	// The answer is written before the approval's goroutine lets go: busy ends soon after it.
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		f.srv.mu.Lock()
		busy := f.srv.busy
		f.srv.mu.Unlock()
		if !busy {
			return
		}
		if time.Now().After(end) {
			t.Fatal("still busy after the approval")
		}
	}
}

// busy: another approval is in progress; begin and finish say so and approve nothing.
func TestAttackBusy(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	_, b := f.begin(id)
	f.srv.mu.Lock()
	f.srv.busy = true
	f.srv.mu.Unlock()
	if code, out := f.begin(id); code != http.StatusConflict || out.Error != ja(msgBusy) {
		t.Errorf("begin while busy = %d %+v", code, out)
	}
	if code, out := f.finish(b); code != http.StatusConflict || out.Error != ja(msgBusy) {
		t.Errorf("finish while busy = %d %+v", code, out)
	}
	if f.createsCount() != 0 || len(f.ops()) != 0 {
		t.Error("approved while busy")
	}
}

// A body the browser may not see in full cannot be chosen: begin refuses it (6.2).
func TestAttackCutBodyNotWeb(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	body := strings.Repeat("長い本文 ", readmodel.MaxApprovalBody)
	if _, err := f.s.Review.UpdateDescription(bg, actor.AgentCLI, "", f.change, nil, &body); err != nil {
		t.Fatal(err)
	}
	f.hcRefresh()
	var sj *screenJSON
	for _, s := range f.screens().Screens {
		if s.Screen.Kind == readmodel.ScreenPublish {
			s := s
			sj = &s
		}
	}
	if sj == nil {
		t.Fatal("no publish screen")
	}
	if sj.WebApprovable || len(sj.WhyNotWeb) == 0 {
		t.Fatalf("a cut body is approvable: %+v", sj.WhyNotWeb)
	}
	if code, out := f.begin(sj.ID); code != http.StatusBadRequest || out.Error != ja(msgNotWebable) {
		t.Errorf("begin = %d %+v", code, out)
	}
	if len(f.ops()) != 0 {
		t.Error("approved")
	}
}

// The agent grows a body past the cut after the list was read: begin leaves it out.
func TestAttackBodyGrowsAfterList(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	body := strings.Repeat("長い本文 ", readmodel.MaxApprovalBody)
	if _, err := f.s.Review.UpdateDescription(bg, actor.AgentCLI, "", f.change, nil, &body); err != nil {
		t.Fatal(err)
	}
	code, b := f.begin(id)
	if code != 200 || b.Session != "" || len(b.Excluded) != 1 || b.Excluded[0].Message != ja(msgChanged) {
		t.Errorf("begin = %d %+v", code, b)
	}
}

// Two screens of two changes with one passkey touch: one changed after begin is refused
// and the other is approved and sent.
func TestAttackTwoScreensOneChanges(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.repo.Switch("main")
	f.repo.Feature("feat/y", "b.go", "x\ny\n")
	c2, err := f.s.Review.StartReview(bg, actor.AgentCLI, app.StartInput{Head: "feat/y", Title: "b を足す", Body: "b.go"})
	if err != nil {
		t.Fatal(err)
	}
	f.hcRefresh()
	ids := map[string]string{}
	for _, s := range f.screens().Screens {
		if s.Screen.Kind == readmodel.ScreenPublish && s.WebApprovable {
			ids[s.Change] = s.ID
		}
	}
	if len(ids) != 2 || ids[f.change] == "" || ids[string(c2.ID)] == "" {
		t.Fatalf("screens = %+v", ids)
	}
	_, b := f.begin(ids[f.change], ids[string(c2.ID)])
	if len(b.Items) != 2 || b.Session == "" {
		t.Fatalf("begin = %+v", b)
	}
	title := "別の題"
	if _, err := f.s.Review.UpdateDescription(bg, actor.AgentCLI, "", string(c2.ID), &title, nil); err != nil {
		t.Fatal(err)
	}
	code, out := f.finish(b)
	if code != 200 || len(out.Results) != 2 {
		t.Fatalf("finish = %d %+v", code, out)
	}
	approved := map[string]bool{}
	for _, r := range out.Results {
		approved[r.ID] = r.Approved
		if !r.Approved && !strings.Contains(r.Message, ja(msgChanged)) {
			t.Errorf("refused without the reason: %+v", r)
		}
	}
	if !approved[ids[f.change]] || approved[ids[string(c2.ID)]] {
		t.Fatalf("approved = %v", approved)
	}
	if cs := f.pulls.Creates(); len(cs) != 1 || cs[0].Head != "feat/x" {
		t.Errorf("creates = %+v", cs)
	}
	ov2, err := f.s.Query.Overview(bg, actor.AgentCLI, string(c2.ID))
	if err != nil {
		t.Fatal(err)
	}
	if len(ov2.Outbox) != 0 {
		t.Errorf("the changed screen has operations: %+v", ov2.Outbox)
	}
	ov1, _ := f.s.Query.Overview(bg, actor.AgentCLI, f.change)
	if !ov1.OutboxByWeb {
		t.Error("the approved one is not recorded as the browser's")
	}
}

// A change made after the list but before begin leaves that screen out of the challenge;
// the other is still approved.
func TestAttackTwoScreensOneExcludedAtBegin(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.repo.Switch("main")
	f.repo.Feature("feat/y", "b.go", "x\ny\n")
	c2, err := f.s.Review.StartReview(bg, actor.AgentCLI, app.StartInput{Head: "feat/y", Title: "b を足す", Body: "b.go"})
	if err != nil {
		t.Fatal(err)
	}
	f.hcRefresh()
	ids := map[string]string{}
	for _, s := range f.screens().Screens {
		if s.Screen.Kind == readmodel.ScreenPublish && s.WebApprovable {
			ids[s.Change] = s.ID
		}
	}
	title := "後から変えた題"
	if _, err := f.s.Review.UpdateDescription(bg, actor.AgentCLI, "", f.change, &title, nil); err != nil {
		t.Fatal(err)
	}
	_, b := f.begin(ids[f.change], ids[string(c2.ID)])
	if len(b.Items) != 1 || b.Items[0].Change != string(c2.ID) || len(b.Excluded) != 1 || b.Excluded[0].ID != ids[f.change] {
		t.Fatalf("begin = %+v", b)
	}
	code, out := f.finish(b)
	if code != 200 || len(out.Results) != 1 || !out.Results[0].Approved {
		t.Fatalf("finish = %d %+v", code, out)
	}
	if cs := f.pulls.Creates(); len(cs) != 1 || cs[0].Head != "feat/y" {
		t.Errorf("creates = %+v", cs)
	}
}

// What was approved reaches the fake GitHub as it was shown, recorded as user:web.
func TestAttackRecordedAsWebAndSent(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	_, b := f.begin(f.approvable(readmodel.ScreenPublish))
	if code, out := f.finish(b); code != 200 || !out.Results[0].Approved {
		t.Fatalf("finish = %d %+v", code, out)
	}
	cs := f.pulls.Creates()
	if len(cs) != 1 || cs[0].Title != "二を英語に" || cs[0].Head != "feat/x" {
		t.Fatalf("creates = %+v", cs)
	}
	ov, _ := f.s.Query.Overview(bg, actor.AgentCLI, f.change)
	if !ov.OutboxByWeb {
		t.Error("not recorded as user:web")
	}
	for _, o := range ov.Outbox {
		if o.State != "sent" && o.State != "done" {
			t.Logf("operation %s is %s", o.Kind, o.State)
		}
	}
}

// Only a POST that passes the guards keeps the server awake: refused ones do not.
func TestAttackIdleIgnoresRefusedPosts(t *testing.T) {
	t.Parallel()
	// The idle's timer is a fakeTimers (faketimer_test.go): the login and the POSTs may
	// take longer than 700ms on a loaded machine (#149).
	const idle = 700 * time.Millisecond
	ft := &fakeTimers{}
	f := newFixture(t, withFakeIdle(ft, idle))
	for range 7 {
		ft.advance(idle / 7)
		if ft.firedCount() != 0 {
			break
		}
		r, _ := http.NewRequest(http.MethodPost, f.srv.Origin()+"/api/screens/refresh", strings.NewReader(`{}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", f.srv.Origin()) // no CSRF token
		resp, err := f.hc.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			t.Fatal("a POST with no CSRF token was taken")
		}
	}
	if ft.firedCount() != 1 {
		t.Fatal("refused POSTs kept the server alive")
	}
	select {
	case <-f.srv.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the idle server did not stop")
	}
}

// Stopping the server through its context drops what it held and answers nothing more.
func TestAttackStops(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	ctx, cancel := context.WithCancel(bg)
	srv, err := Start(ctx, Options{Publish: f.s.Publish, Credentials: f.creds, Now: f.now.Now})
	if err != nil {
		t.Fatal(err)
	}
	hc, _ := f.login(srv)
	cancel()
	select {
	case <-srv.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("did not stop")
	}
	if resp, err := hc.Get(srv.Origin() + "/api/screens"); err == nil {
		resp.Body.Close()
		t.Errorf("answered after it stopped: %d", resp.StatusCode)
	}
	srv.Close() // twice is fine
	if _, err := Start(bg, Options{}); err == nil {
		t.Error("started without a Publish")
	}
	if _, err := Start(bg, Options{Publish: f.s.Publish}); err == nil {
		t.Error("started without credentials")
	}
}

// A key with no passkey left (removed while the page is open) gives no challenge.
func TestAttackBeginWithoutPasskey(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	_ = f.creds.Remove(f.key.id)
	code, b := f.begin(id)
	if code != http.StatusConflict || b.Session != "" || b.Challenge != "" {
		t.Errorf("begin = %d %+v", code, b)
	}
}
