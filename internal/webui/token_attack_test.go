package webui

import (
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Attacks on the one-time tokens of a path (openspec/changes/archive/2026-12-15-web-anywhere design-open.md
// 3 章): one use, the query's shape, the path's spelling, the table's bound, the idle stop.

// Making tokens, however often, must not keep an unused server alive: design-open.md's
// table says it stops after 15 minutes of no use "even if tokens are made all the while".
// A token every 30 seconds (the socket takes 10 a minute) must not push the stop forever.
func TestTokenAttackIssuingForeverDoesNotKeepTheServerAlive(t *testing.T) {
	t.Parallel()
	ft := &fakeTimers{}
	c := newCross(t, withFakeIdle(ft, IdleTimeout))
	// The login was the last use. Make a token every 30 seconds for an hour.
	for i := 1; i <= 120 && ft.firedCount() == 0; i++ {
		ft.advance(30 * time.Second)
		c.now.add(30 * time.Second)
		if ft.firedCount() > 0 {
			break
		}
		if _, err := c.srv.IssueToken(tokenTestPath); err != nil {
			t.Fatal(err)
		}
	}
	if ft.firedCount() == 0 {
		t.Fatal("the server never stopped: tokens made every 30 s kept it alive for an hour of no use")
	}
	// It stops by 15 minutes and 90 seconds after the last use.
	if got := passed(ft); got > IdleTimeout+TokenKeep {
		t.Errorf("stopped after %v of no use, want at most %v", got, IdleTimeout+TokenKeep)
	}
}

// passed is the fake time that went by.
func passed(ft *fakeTimers) time.Duration {
	ft.mu.Lock()
	defer ft.mu.Unlock()
	return ft.now
}

// A refused request (a path that is not a screen's, a form, the rate) makes no token and
// does not put the stop off.
func TestTokenAttackRefusedRequestsDoNotKeepTheServerAlive(t *testing.T) {
	t.Parallel()
	ft := &fakeTimers{}
	c := newCross(t, withFakeIdle(ft, IdleTimeout))
	ft.advance(IdleTimeout - 10*time.Second)
	c.now.add(IdleTimeout - 10*time.Second)
	if _, err := c.srv.IssueToken("/api/screens"); err == nil {
		t.Fatal("a token of /api/screens")
	}
	for range socketCallsPerMinute {
		if _, err := c.srv.SocketRequest(t.Context(), SocketOpURL, "/c/acme/api/"+crossChange); ErrorCode(err) != CodeBadPath {
			t.Fatalf("bad path: %v", err)
		}
	}
	if _, err := c.srv.SocketRequest(t.Context(), SocketOpURL, "/"); ErrorCode(err) != CodeBusy {
		t.Fatalf("11th: %v", err)
	}
	if _, err := c.srv.SocketRequest(t.Context(), "approve", "/"); ErrorCode(err) != CodeBadRequest {
		t.Fatalf("bad op: %v", err)
	}
	c.srv.gate.tokenMu.Lock()
	n := len(c.srv.gate.order)
	c.srv.gate.tokenMu.Unlock()
	if n != 0 {
		t.Errorf("%d tokens were made by refused requests", n)
	}
	ft.advance(10 * time.Second)
	if ft.firedCount() != 1 {
		t.Errorf("a refused request put the idle stop off (fired %d)", ft.firedCount())
	}
}

// A token used by many at once works for exactly one (-race).
func TestTokenAttackConcurrentUseWorksOnce(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	for range 5 {
		tok, err := c.srv.IssueToken(tokenTestPath)
		if err != nil {
			t.Fatal(err)
		}
		var ok atomic.Int32
		var wg sync.WaitGroup
		for range 24 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				resp, err := freshClient(t).Get(c.srv.Origin() + tokenTestPath + "?t=" + tok)
				if err != nil {
					t.Error(err)
					return
				}
				resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					ok.Add(1)
				}
			}()
		}
		wg.Wait()
		if ok.Load() != 1 {
			t.Fatalf("a token worked %d times", ok.Load())
		}
	}
}

// However many are made at once, the table holds at most 16 and its two parts agree.
func TestTokenAttackTableBoundUnderConcurrentIssue(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	var wg sync.WaitGroup
	for range 64 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 8 {
				if _, err := c.srv.IssueToken(tokenTestPath); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	g := c.srv.gate
	g.tokenMu.Lock()
	defer g.tokenMu.Unlock()
	if len(g.order) != maxTokens || len(g.tokens) != maxTokens {
		t.Errorf("order %d, tokens %d, want %d", len(g.order), len(g.tokens), maxTokens)
	}
	for _, h := range g.order {
		if _, ok := g.tokens[h]; !ok {
			t.Fatal("an ordered token is not in the table")
		}
	}
}

// A used token leaves the order too (the table does not fill with the dead).
func TestTokenAttackUsedTokensLeaveTheOrder(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	for range 40 {
		tok, _ := c.srv.IssueToken(tokenTestPath)
		if code, _, _ := getStatus(t, freshClient(t), c.srv, tokenTestPath+"?t="+tok); code != http.StatusOK {
			t.Fatalf("use = %d", code)
		}
	}
	c.srv.gate.tokenMu.Lock()
	defer c.srv.gate.tokenMu.Unlock()
	if len(c.srv.gate.order) != 0 || len(c.srv.gate.tokens) != 0 {
		t.Errorf("order %d, tokens %d after every token was used", len(c.srv.gate.order), len(c.srv.gate.tokens))
	}
}

// The query's shape and the path's spelling: refused, never a cookie, never the page.
func TestTokenAttackQueryAndPathShapes(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	for _, tc := range []struct{ name, path, query string }{
		{"duplicate t", tokenTestPath, "t=%s&t=%s"},
		{"duplicate t, other value", tokenTestPath, "t=%s&t=x"},
		{"other value first", tokenTestPath, "t=x&t=%s"},
		{"semicolon", tokenTestPath, "t=%s;x=1"},
		{"another key too", tokenTestPath, "t=%s&x=1"},
		{"another key first", tokenTestPath, "x=1&t=%s"},
		{"key in capitals", tokenTestPath, "T=%s"},
		{"empty t", tokenTestPath, "t="},
		{"lower-case escape", "/c/acme%2fapi/" + crossChange, "t=%s"},
		{"unescaped scope", "/c/acme/api/" + crossChange, "t=%s"},
		{"trailing slash", tokenTestPath + "/", "t=%s"},
		{"api path", "/api/screens", "t=%s"},
		{"root", "/", "t=%s"},
		{"double slash", "//c/acme%2Fapi/" + crossChange, "t=%s"},
	} {
		tok, err := c.srv.IssueToken(tokenTestPath)
		if err != nil {
			t.Fatal(err)
		}
		q := tc.query
		if strings.Contains(q, "%s") {
			q = strings.Replace(strings.Replace(q, "%s", tok, 1), "%s", tok, 1)
		}
		code, body, resp := getStatus(t, freshClient(t), c.srv, tc.path+"?"+q)
		if code == http.StatusOK || len(resp.Cookies()) != 0 || strings.Contains(body, "refresh") {
			t.Errorf("%s: %d, %d cookies, %q", tc.name, code, len(resp.Cookies()), body)
		}
	}
}

// A token is not the start's token: on / it does not match a path-less lookup, and the
// start's token, once used, is no token of a screen's path either.
func TestTokenAttackStartTokenIsOfSlashOnly(t *testing.T) {
	t.Parallel()
	c := newCross(t, func(o *Options) {})
	// The fixture logged in with the start's token already: it works on no path now.
	for _, p := range []string{"/", tokenTestPath, "/api/screens"} {
		if code, _, _ := getStatus(t, freshClient(t), c.srv, p+"?t="+c.srv.token); code != http.StatusForbidden {
			t.Errorf("the used start's token on %s = %d", p, code)
		}
	}
	// With none made, an empty token never matches (`yugao web --serve`).
	srv, err := Start(t.Context(), Options{Repos: c.src, Credentials: c.count, NoStartToken: true})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	for _, p := range []string{"/", tokenTestPath} {
		for _, q := range []string{"?t=", "?t=%20", "?t=0"} {
			if code, _, resp := getStatus(t, freshClient(t), srv, p+q); code != http.StatusForbidden || len(resp.Cookies()) != 0 {
				t.Errorf("%s%s = %d, %d cookies", p, q, code, len(resp.Cookies()))
			}
		}
	}
}

// A token is for a GET only: a POST with it in the query is not a way in, and it is not
// used up by it.
func TestTokenAttackOnlyAGetUsesIt(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	tok, _ := c.srv.IssueToken(tokenTestPath)
	for _, m := range []string{http.MethodPost, http.MethodHead, http.MethodPut} {
		req, _ := http.NewRequest(m, c.srv.Origin()+tokenTestPath+"?t="+tok, nil)
		resp, err := freshClient(t).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK || len(resp.Cookies()) != 0 {
			t.Errorf("%s: %d, %d cookies", m, resp.StatusCode, len(resp.Cookies()))
		}
	}
	if code, _, _ := getStatus(t, freshClient(t), c.srv, tokenTestPath+"?t="+tok); code != http.StatusOK {
		t.Errorf("the token after the others = %d", code)
	}
}
