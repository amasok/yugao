package webui

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on /l/<lane> in the web (#221 openspec/changes/archive/2026-12-19-approval-lane design-ui.md 3 章,
// 4 章の 7): the door that makes a token (IssueToken, the socket) and the door that takes
// it (the handler, takeToken) cut the path with the one rule.

var lanePathCorpus = []string{
	"/l/a", "/l/prj-security", "/l/A.b_c-9", "/l/" + strings.Repeat("z", 64), "/l/" + strings.Repeat("z", 65),
	"/l/..", "/l/.", "/l/.a", "/l/-a", "/l/_a", "/l/", "/l", "/l/a/", "/l/a/b", "/l//a", "//l/a", "/L/a", "/l/A",
	"/l/a%2Fb", "/l/a%2fb", "/l/%2E%2E", "/l/%2e%2e", "/l/a%41", "/l/a%20", "/l/a%00", "/l/a%0a", "/l/a%", "/l/%",
	"/l/a b", "/l/a;b", "/l/a,b", "/l/é", "/l/a%C3%A9", "/l/a\\b", "/l/*", "/l/a:b", "/l/a@b",
}

// The handler (with the cookie), IssueToken and the socket agree with ParseLanePath on
// every shape: a path is served, a token is made for it and the socket gives it a URL
// exactly when it is /l/<a lane>.
func TestLaneAttackDoorsAgree(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	for i, p := range lanePathCorpus {
		_, perr := readmodel.ParseLanePath(p)
		want := perr == nil
		// The handler. A client cannot send a bare % or a space: only what it can build.
		if _, uerr := url.Parse("http://localhost" + p); uerr == nil && !strings.Contains(p, " ") {
			code, _ := c.req(c.hc, c.srv, http.MethodGet, p, nil)
			if served := code == http.StatusOK; served != want {
				t.Errorf("GET %q = %d, ParseLanePath ok = %v", p, code, want)
			}
		}
		if _, err := c.srv.IssueToken(p); (err == nil) != want {
			t.Errorf("IssueToken(%q) = %v, want ok = %v", p, err, want)
		}
		if i%8 == 7 { // the socket answers ten a minute: a new server for each eight
			c = newCross(t)
		}
		_, serr := c.srv.SocketRequest(context.Background(), SocketOpURL, p)
		if want && serr != nil {
			t.Errorf("SocketRequest(%q) = %v", p, serr)
		}
		if !want && strings.HasPrefix(p, "/l/") && serr == nil {
			t.Errorf("SocketRequest(%q) made a URL", p)
		}
	}
}

// A token of one path works on that path and no other: not on /, not on another lane,
// not on a screen's /c/ path, not on /api, not on the same lane written with another
// spelling or with a trailing slash. A token of / or /c/ does not work on a lane's path.
func TestLaneAttackTokenIsOfItsPathOnly(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	paths := []string{"/", "/l/a", "/l/b", tokenTestPath, "/api/screens", "/l/a/", "/L/a", "/l/a%41", "//l/a", "/l/A", "/app.js"}
	for _, own := range []string{"/", "/l/a", tokenTestPath} {
		for _, use := range paths {
			tok, err := c.srv.IssueToken(own)
			if err != nil {
				t.Fatal(err)
			}
			code, _, _ := getStatus(t, freshClient(t), c.srv, use+"?t="+tok)
			if (use == own) != (code == http.StatusOK) {
				t.Errorf("token of %q used on %q = %d", own, use, code)
			}
		}
	}
}

// A token is dropped at its first use, good or not: used on a wrong path first, it does not
// work on the right one after.
func TestLaneAttackWrongUseBurnsTheToken(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	tok, _ := c.srv.IssueToken("/l/a")
	if code, _, _ := getStatus(t, freshClient(t), c.srv, "/l/b?t="+tok); code != http.StatusForbidden {
		t.Fatalf("wrong lane = %d", code)
	}
	if code, _, _ := getStatus(t, freshClient(t), c.srv, "/l/a?t="+tok); code != http.StatusForbidden {
		t.Errorf("the burned token on its own path = %d", code)
	}
}

// A token is used once even when many requests use it at the same time.
func TestLaneAttackConcurrentUseWorksOnce(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	tok, _ := c.srv.IssueToken("/l/prj-a")
	var ok atomic.Int32
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, _, _ := getStatus(t, freshClient(t), c.srv, "/l/prj-a?t="+tok)
			if code == http.StatusOK {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 1 {
		t.Errorf("%d uses worked", ok.Load())
	}
}

// A lane's token is good for TokenTTL and no longer, as every token.
func TestLaneAttackTokenExpires(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	tok, _ := c.srv.IssueToken("/l/prj-a")
	c.now.add(TokenTTL)
	if code, _, _ := getStatus(t, freshClient(t), c.srv, "/l/prj-a?t="+tok); code == http.StatusOK {
		t.Errorf("an expired token = %d", code)
	}
}

// The query's shape: a lane's path with another key, or t twice, is refused, with the
// token not moved into a cookie; the page itself takes no query.
func TestLaneAttackQueryShapes(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	for _, q := range []string{"t=%s&t=%s", "t=%s&x=1", "x=1&t=%s", "t=%s;x=1", "T=%s", "t="} {
		tok, _ := c.srv.IssueToken("/l/a")
		q = strings.Replace(strings.Replace(q, "%s", tok, 1), "%s", tok, 1)
		code, body, resp := getStatus(t, freshClient(t), c.srv, "/l/a?"+q)
		if code == http.StatusOK || len(resp.Cookies()) != 0 || strings.Contains(body, "refresh") {
			t.Errorf("?%s = %d, %d cookies", q, code, len(resp.Cookies()))
		}
	}
	for _, q := range []string{"?x=1", "?lane=other", "?t="} {
		if code, _ := c.req(c.hc, c.srv, http.MethodGet, "/l/a"+q, nil); code == http.StatusOK {
			t.Errorf("the page with %s = %d", q, code)
		}
	}
}

// Methods other than GET never serve the page, and without the cookie nothing does.
func TestLaneAttackMethods(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch, http.MethodHead} {
		if code, _ := c.req(c.hc, c.srv, m, "/l/a", []byte("{}")); code == http.StatusOK {
			t.Errorf("%s /l/a = %d", m, code)
		}
	}
	if code, _, _ := getStatus(t, freshClient(t), c.srv, "/l/a"); code == http.StatusOK {
		t.Errorf("no cookie = %d", code)
	}
	if code, _, _ := getStatus(t, c.hc, c.srv, "/l/a", func(r *http.Request) { r.Host = "evil.test" }); code == http.StatusOK {
		t.Errorf("a wrong Host = %d", code)
	}
}

// The page served for a lane's path is the one of / (no lane in the HTML: the page reads
// its path), so a lane never lands in the HTML the server sends.
func TestLaneAttackLaneIsNotEchoedInThePage(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	_, root := c.req(c.hc, c.srv, http.MethodGet, "/", nil)
	_, laned := c.req(c.hc, c.srv, http.MethodGet, "/l/zzz-marker", nil)
	// (but for the id each load of the page has: opened.go)
	root, laned = metaPage.ReplaceAll(root, nil), metaPage.ReplaceAll(laned, nil)
	if string(root) != string(laned) || strings.Contains(string(laned), "zzz-marker") {
		t.Error("the page of a lane differs from /, or echoes the lane")
	}
	// A refused path does not echo it either.
	code, body := c.req(c.hc, c.srv, http.MethodGet, "/l/%3Cscript%3E", nil)
	if code == http.StatusOK || strings.Contains(string(body), "script") {
		t.Errorf("a refused lane = %d %q", code, body)
	}
}

// The page has no way to turn a lane (or any value) into HTML or code, however it is
// reached: the whole script, not only the lane's lines.
func TestLaneAttackPageHasNoHTMLSinks(t *testing.T) {
	t.Parallel()
	b, err := assets.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function", "setAttribute(\"on",
		"createContextualFragment", "srcdoc", "location.href =", "location.assign", "location.replace"} {
		if strings.Contains(string(b), bad) {
			t.Errorf("app.js has %q", bad)
		}
	}
}

// A screen's lane survives a pick (the answer of POST /api/screens/pick carries the same
// lane as the list), and the server narrows nothing.
func TestLaneAttackPickKeepsTheLane(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	c.api.pub.lane = "prj-a"
	c.api.pub.draft = true
	c.openBoth()
	before := c.screenOf("acme/api")
	if before.Lane != "prj-a" {
		t.Fatalf("screen = %+v", before)
	}
	code, out := c.pick(before.ID, before.Rev, map[string]any{"what": "draft", "on": true})
	if code != http.StatusOK || out.Screen.Rev != before.Rev+1 {
		t.Fatalf("pick = %d %+v", code, out)
	}
	if out.Screen.Lane != "prj-a" {
		t.Errorf("the pick's answer lane = %q", out.Screen.Lane)
	}
	if after := c.screenOf("acme/api"); after.Rev != before.Rev+1 || after.Lane != "prj-a" {
		t.Errorf("after the pick: rev %d lane %q", after.Rev, after.Lane)
	}
	if other := c.screenOf("acme/web"); other.Lane != "" {
		t.Errorf("another section's lane = %q", other.Lane)
	}
}

// A group's lane wins over its screens' change lane (review.ItemLane), also after a pick
// elsewhere changed the set; and the group list carries its own lane.
func TestLaneAttackGroupLaneWinsOverChangeLane(t *testing.T) {
	t.Parallel()
	g := newGroupFixture(t)
	sj := g.screens()
	for _, s := range sj.Screens {
		if s.GroupID != "" && s.Lane != "" {
			t.Errorf("a grouped screen shows %q, its group has none", s.Lane)
		}
	}
	for _, gr := range sj.Groups {
		if gr.Lane != "" {
			t.Errorf("group lane = %q", gr.Lane)
		}
	}
}
