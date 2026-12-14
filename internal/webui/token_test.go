package webui

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The one-time tokens of a path (openspec/changes/archive/2026-12-15-web-anywhere design-open.md 3 章).

const tokenTestPath = "/c/acme%2Fapi/" + crossChange

// noRedirectClient is a client of its own (no cookie yet) that does not follow redirects.
func freshClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar, Timeout: time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func getStatus(t *testing.T, hc *http.Client, srv *Server, path string, edit ...func(*http.Request)) (int, string, *http.Response) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.Origin()+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range edit {
		e(req)
	}
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp
}

// A token works once, on its path, and moves the browser to the path kept with it by a
// page of the same origin (no 303).
func TestTokenOnceOnItsPath(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	tok, err := c.srv.IssueToken(tokenTestPath)
	if err != nil {
		t.Fatal(err)
	}
	hc := freshClient(t)
	code, body, resp := getStatus(t, hc, c.srv, tokenTestPath+"?t="+tok)
	if code != http.StatusOK || !strings.Contains(body, `http-equiv="refresh"`) || !strings.Contains(body, "url="+tokenTestPath+`"`) {
		t.Fatalf("first use = %d %q", code, body)
	}
	if len(resp.Cookies()) != 1 || resp.Cookies()[0].SameSite != http.SameSiteStrictMode || !resp.Cookies()[0].HttpOnly {
		t.Fatalf("cookie %+v", resp.Cookies())
	}
	if code, _, _ := getStatus(t, freshClient(t), c.srv, tokenTestPath+"?t="+tok); code != http.StatusForbidden {
		t.Errorf("second use = %d", code)
	}
	// The cookie opens the page.
	if code, _, _ := getStatus(t, hc, c.srv, tokenTestPath); code != http.StatusOK {
		t.Errorf("the page with the cookie = %d", code)
	}
}

// A token used on another path is refused and gone: the unescaped scope is another path.
func TestTokenOtherPathRefusedAndGone(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	for _, other := range []string{"/c/acme/api/" + crossChange, "/", "/c/acme%2Fweb/" + crossChange, "/c/ACME%2Fapi/" + crossChange} {
		tok, err := c.srv.IssueToken(tokenTestPath)
		if err != nil {
			t.Fatal(err)
		}
		if code, _, _ := getStatus(t, freshClient(t), c.srv, other+"?t="+tok); code != http.StatusForbidden {
			t.Errorf("%s = %d", other, code)
		}
		if code, _, _ := getStatus(t, freshClient(t), c.srv, tokenTestPath+"?t="+tok); code != http.StatusForbidden {
			t.Errorf("after %s, its own path = %d", other, code)
		}
	}
}

// A token is good for 60 seconds.
func TestTokenExpires(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	tok, _ := c.srv.IssueToken(tokenTestPath)
	c.now.add(TokenTTL - time.Second)
	if code, _, _ := getStatus(t, freshClient(t), c.srv, tokenTestPath+"?t="+tok); code != http.StatusOK {
		t.Errorf("within 60 s = %d", code)
	}
	tok, _ = c.srv.IssueToken(tokenTestPath)
	c.now.add(TokenTTL)
	if code, _, _ := getStatus(t, freshClient(t), c.srv, tokenTestPath+"?t="+tok); code != http.StatusForbidden {
		t.Errorf("after 60 s = %d", code)
	}
}

// No more than 16 tokens are kept: the oldest goes.
func TestTokenTableBounded(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	const bound = 16 // design-open.md 3 章
	var toks []string
	for range bound + 1 {
		tok, err := c.srv.IssueToken(tokenTestPath)
		if err != nil {
			t.Fatal(err)
		}
		toks = append(toks, tok)
	}
	if code, _, _ := getStatus(t, freshClient(t), c.srv, tokenTestPath+"?t="+toks[0]); code != http.StatusForbidden {
		t.Errorf("the oldest = %d", code)
	}
	if code, _, _ := getStatus(t, freshClient(t), c.srv, tokenTestPath+"?t="+toks[bound]); code != http.StatusOK {
		t.Errorf("the newest = %d", code)
	}
}

// Only / and a screen's path take a token; a token's query is t alone.
func TestTokenPathsAndQuery(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	for _, p := range []string{"/api/screens", "/c/acme/api/" + crossChange, "/c/acme%2Fapi/x", "", "/c/acme%2Fapi/" + crossChange + "?x"} {
		if _, err := c.srv.IssueToken(p); err == nil {
			t.Errorf("IssueToken(%q) = nil", p)
		}
	}
	tok, _ := c.srv.IssueToken(tokenTestPath)
	if code, _, _ := getStatus(t, freshClient(t), c.srv, tokenTestPath+"?t="+tok+"&x=1"); code != http.StatusForbidden {
		t.Errorf("another query = %d", code)
	}
}

// A navigation from another site (a dashboard) gets the cookie on the token's GET, and the
// same-origin move after it carries the cookie.
func TestTokenFromAnotherSite(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	tok, _ := c.srv.IssueToken(tokenTestPath)
	hc := freshClient(t)
	code, body, _ := getStatus(t, hc, c.srv, tokenTestPath+"?t="+tok, func(r *http.Request) {
		r.Header.Set("Sec-Fetch-Site", "cross-site")
		r.Header.Set("Referer", "http://127.0.0.1:3000/")
	})
	if code != http.StatusOK || !strings.Contains(body, "url="+tokenTestPath) {
		t.Fatalf("token's GET = %d %q", code, body)
	}
	code, _, _ = getStatus(t, hc, c.srv, tokenTestPath, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-origin") })
	if code != http.StatusOK {
		t.Errorf("the move = %d", code)
	}
}

// The start's token too moves by a page (no 303), to /.
func TestStartTokenMovesByPage(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	// newCross logged in with the start's token: a second use is refused.
	if code, _, _ := getStatus(t, freshClient(t), c.srv, "/?t="+c.srv.token); code != http.StatusForbidden {
		t.Errorf("the start's token again = %d", code)
	}
	srv, err := Start(context.Background(), Options{Repos: c.src, Credentials: c.count, NoStartToken: true})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if srv.token != "" {
		t.Error("a start's token was made")
	}
	for _, q := range []string{"/?t=", "/?t=x"} {
		if code, _, _ := getStatus(t, freshClient(t), srv, q); code != http.StatusForbidden {
			t.Errorf("%s = %d", q, code)
		}
	}
}

// Making tokens is not using the server: it stops after 15 minutes still; but it does not
// stop within 90 seconds of a token made.
func TestTokenKeepsTheServerFor90Seconds(t *testing.T) {
	t.Parallel()
	ft := &fakeTimers{}
	c := newCross(t, withFakeIdle(ft, IdleTimeout))
	// The login used the start's token: the 15 minutes begin then.
	for range 5 {
		ft.advance(time.Minute)
		c.now.add(time.Minute)
		if _, err := c.srv.IssueToken(tokenTestPath); err != nil {
			t.Fatal(err)
		}
	}
	ft.advance(IdleTimeout - 5*time.Minute - 10*time.Second)
	c.now.add(IdleTimeout - 5*time.Minute - 10*time.Second)
	mustNotHaveFired(t, ft, "before the 15 minutes")
	if _, err := c.srv.IssueToken(tokenTestPath); err != nil {
		t.Fatal(err)
	}
	ft.advance(TokenKeep - time.Second)
	mustNotHaveFired(t, ft, "within 90 seconds of a token")
	ft.advance(time.Second)
	if ft.firedCount() != 1 {
		t.Fatalf("not stopped 90 s after the token (fired %d)", ft.firedCount())
	}
}

// Using a token is using the server.
func TestTokenUseIsUse(t *testing.T) {
	t.Parallel()
	ft := &fakeTimers{}
	c := newCross(t, withFakeIdle(ft, IdleTimeout))
	ft.advance(IdleTimeout - time.Minute)
	c.now.add(IdleTimeout - time.Minute)
	tok, _ := c.srv.IssueToken(tokenTestPath)
	if code, _, _ := getStatus(t, freshClient(t), c.srv, tokenTestPath+"?t="+tok); code != http.StatusOK {
		t.Fatal(code)
	}
	ft.advance(IdleTimeout - time.Second)
	mustNotHaveFired(t, ft, "after a token's use: "+strconv.Itoa(int(IdleTimeout/time.Second)))
}
