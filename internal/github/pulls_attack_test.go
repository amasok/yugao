package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// shortClient is a client of h whose HTTP timeout is d.
func shortClient(t *testing.T, d time.Duration, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	hc := srv.Client()
	hc.Timeout = d
	return newClient(t, srv.URL, hc)
}

// The request was written and the server went silent: the time runs out, and a create
// may have been made (Unknown).
func TestAttackTimeoutAfterWrite(t *testing.T) {
	var arrived atomic.Int32
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	c := shortClient(t, 150*time.Millisecond, func(w http.ResponseWriter, r *http.Request) {
		arrived.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	_, err := c.CreatePullRequest(context.Background(), newPR())
	if err == nil || DeliveryOf(err) != Unknown {
		t.Errorf("err = %v (%v), want Unknown", err, DeliveryOf(err))
	}
	if arrived.Load() != 1 {
		t.Errorf("arrived = %d", arrived.Load())
	}
}

// The context's deadline runs out while the request is in flight: Unknown.
func TestAttackContextDeadlineAfterWrite(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	_, err := c.CreatePullRequest(ctx, newPR())
	if err == nil || DeliveryOf(err) != Unknown {
		t.Errorf("err = %v (%v), want Unknown", err, DeliveryOf(err))
	}
}

// The headers came and the body was cut short: Unknown.
func TestAttackBodyCutMidway(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		hj := w.(http.Hijacker)
		conn, buf, _ := hj.Hijack()
		fmt.Fprintf(buf, "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 5000\r\n\r\n{\"data\":{\"createPullRe")
		buf.Flush()
		conn.Close()
	})
	_, err := c.CreatePullRequest(context.Background(), newPR())
	if err == nil || DeliveryOf(err) != Unknown {
		t.Errorf("err = %v (%v), want Unknown", err, DeliveryOf(err))
	}
	// The same for a read, which is no create but is still not "not reached".
	if _, err := c.FindPullRequests(context.Background(), "octo", "hello", "feat/x", "main"); err == nil {
		t.Error("find read a cut answer")
	}
}

// A connection closed before an answer, with nothing said: the request was written, so
// Unknown (GitHub may have acted).
func TestAttackClosedAfterRequestRead(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = http.MaxBytesReader(w, r.Body, 1<<20).Read(make([]byte, 1<<20))
		conn, _, _ := w.(http.Hijacker).Hijack()
		conn.Close()
	})
	_, err := c.CreatePullRequest(context.Background(), newPR())
	if DeliveryOf(err) != Unknown {
		t.Errorf("err = %v (%v)", err, DeliveryOf(err))
	}
}

// A TLS handshake that fails never writes the request: NotReached.
func TestAttackTLSHandshakeFails(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()
	c, err := New(secret, WithEndpoint("https://"+ln.Addr().String()+"/graphql"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.CreatePullRequest(context.Background(), newPR())
	if err == nil || DeliveryOf(err) != NotReached {
		t.Errorf("err = %v (%v), want NotReached", err, DeliveryOf(err))
	}
}

// Each status and body says what design 7.3.6 says it does.
func TestAttackDeliveryByAnswer(t *testing.T) {
	typed := func(typ string) string {
		return `{"data":{"createPullRequest":null},"errors":[{"type":"` + typ + `","path":["createPullRequest"],"message":"no"}]}`
	}
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   Delivery
	}{
		{"200 typed error, null result", 200, typed("UNPROCESSABLE"), Refused},
		{"200 typed error only, no data", 200, `{"errors":[{"type":"FORBIDDEN","message":"no"}]}`, Refused},
		{"200 HTML", 200, `<html>bad gateway</html>`, Unknown},
		{"200 empty body", 200, ``, Unknown},
		{"200 data without the field", 200, `{"data":{}}`, Unknown},
		{"200 data of the wrong type", 200, `{"data":{"createPullRequest":"x"}}`, Unknown},
		{"200 pullRequest of the wrong type", 200, `{"data":{"createPullRequest":{"pullRequest":{"id":1,"number":"x","url":2}}}}`, Unknown},
		{"200 no data, error without a type", 200, `{"errors":[{"message":"Something went wrong while executing your query."}]}`, Unknown},
		{"200 error of another path only", 200, `{"data":{"createPullRequest":null},"errors":[{"type":"X","path":["viewer"],"message":"no"}]}`, Unknown},
		{"500 typed error", 500, typed("INTERNAL"), Unknown},
		{"502 HTML", 502, `<html>`, Unknown},
		{"503", 503, ``, Unknown},
		{"504", 504, `{"message":"timeout"}`, Unknown},
		{"400", 400, `{"message":"Problems parsing JSON"}`, Refused},
		{"404", 404, `{"message":"Not Found"}`, Refused},
		{"422", 422, `{"message":"Validation Failed"}`, Refused},
		{"401", 401, `{"message":"Bad credentials"}`, Refused},
		{"403 permission", 403, `{"message":"Resource not accessible by personal access token"}`, Refused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := serve(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			})
			_, err := c.CreatePullRequest(context.Background(), newPR())
			if err == nil || DeliveryOf(err) != tc.want {
				t.Errorf("err = %v (%v), want %v", err, DeliveryOf(err), tc.want)
			}
		})
	}
}

// A response of more than MaxResponse is an error that does not read it all; one of
// exactly MaxResponse is read.
func TestAttackHugeResponse(t *testing.T) {
	var sent atomic.Int64
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		chunk := []byte(strings.Repeat("a", 1<<20))
		for i := 0; i < 64; i++ {
			n, err := w.Write(chunk)
			sent.Add(int64(n))
			if err != nil {
				return
			}
		}
	})
	_, err := c.CreatePullRequest(context.Background(), newPR())
	if err == nil || err.Error() == "" {
		t.Fatal("no error")
	}
	if DeliveryOf(err) != Unknown {
		t.Errorf("delivery = %v", DeliveryOf(err))
	}
	if strings.Contains(err.Error(), "aaaa") {
		t.Errorf("the body is in the error")
	}
}

// What GitHub says in an error is terminal-safe and short, never has the token (not even
// split by control characters), and a fake URL in it is only text.
func TestAttackErrorTextFromGitHub(t *testing.T) {
	split := secret[:8] + "‮\x1b[31m" + secret[8:]
	for name, msg := range map[string]string{
		"escape":       "bad \x1b]52;c;ZXZpbA==\x07 thing \x1b[2J",
		"bidi and tag": "evil ‮⁦text\U000E0041​",
		"token":        "echo " + secret + " end",
		"split token":  "echo " + split + " end",
		"long":         strings.Repeat("あ", 5000),
		"newlines":     "line1\nline2\r\n\tline3",
	} {
		for _, status := range []int{200, 422, 500} {
			c := serve(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				b := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`, "\x1b", `\u001b`, "\x07", `\u0007`).Replace(msg)
				fmt.Fprintf(w, `{"message":"%s","errors":[{"type":"UNPROCESSABLE","message":"%s","path":["createPullRequest"]}],"data":{"createPullRequest":null}}`, b, b)
			})
			_, err := c.CreatePullRequest(context.Background(), newPR())
			if err == nil {
				t.Fatalf("%s/%d: no error", name, status)
			}
			s := err.Error()
			if !termsafe.Safe(s) || strings.ContainsAny(s, "\n\r\t") || strings.Contains(s, secret) {
				t.Errorf("%s/%d: error text %q", name, status, s)
			}
			if strings.Contains(s, secret[:8]+secret[8:]) || len([]rune(s)) > 300 {
				t.Errorf("%s/%d: error text %q", name, status, s)
			}
		}
	}
}

// A transport error does not carry the token (it is in a header, not the URL).
func TestAttackTransportErrorHasNoToken(t *testing.T) {
	f, _, c := fakePulls(t)
	f.Close()
	_, err := c.CreatePullRequest(context.Background(), newPR())
	if err == nil || strings.Contains(err.Error(), secret) || !termsafe.Safe(err.Error()) {
		t.Errorf("err = %v", err)
	}
}

// A redirect is not followed and the token does not leave: the create is not sent twice.
func TestAttackRedirectNotFollowed(t *testing.T) {
	var other atomic.Int32
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		other.Add(1)
		if r.Header.Get("Authorization") != "" {
			t.Errorf("the token reached another host")
		}
	}))
	t.Cleanup(evil.Close)
	for _, code := range []int{301, 302, 307, 308} {
		c := serve(t, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, evil.URL, code)
		})
		_, err := c.CreatePullRequest(context.Background(), newPR())
		if err == nil {
			t.Errorf("%d: no error", code)
		}
		if other.Load() != 0 {
			t.Fatalf("%d: followed", code)
		}
	}
}

// What a look reads from GitHub is cleaned: titles and bodies are terminal-safe, a forged
// login or id is dropped, a pull request with a fake URL fails the whole answer, and a
// fork's one, or one of another branch, is left out.
func TestAttackFindForms(t *testing.T) {
	node := func(id, url, title, body, login, aid string, cross bool, head string) string {
		b, _ := json.Marshal(map[string]any{"id": id, "number": 1, "url": url, "state": "OPEN", "title": title, "body": body,
			"createdAt": "2026-12-01T00:00:00Z", "baseRefName": "main", "headRefName": head, "isCrossRepository": cross,
			"author": map[string]any{"login": login, "id": aid}})
		return string(b)
	}
	answer := func(nodes ...string) string {
		return `{"viewer":{"id":"U_me","login":"me"},"repository":{"id":"R_1","pullRequests":{"pageInfo":{"hasPreviousPage":false},"nodes":[` + strings.Join(nodes, ",") + `]}}}`
	}
	ctx := context.Background()
	url1 := "https://github.com/octo/hello/pull/1"

	t.Run("control characters", func(t *testing.T) {
		f, _, c := fakePulls(t)
		f.Answer("FindPullRequests", answer(node("PR_1", url1, "t\x1b[31m‮evil", "b\x1b]0;x\x07⁦body", "me", "U_me", false, "feat/x")))
		got, err := c.FindPullRequests(ctx, "octo", "hello", "feat/x", "main")
		if err != nil || len(got.Pulls) != 1 {
			t.Fatalf("%v %+v", err, got)
		}
		if !termsafe.Safe(got.Pulls[0].Title) || !termsafe.Safe(got.Pulls[0].Body) {
			t.Errorf("not safe: %q %q", got.Pulls[0].Title, got.Pulls[0].Body)
		}
	})
	t.Run("forged author", func(t *testing.T) {
		f, _, c := fakePulls(t)
		f.Answer("FindPullRequests", answer(node("PR_1", url1, "t", "b", "me\x1b[0m", "U me", false, "feat/x")))
		got, err := c.FindPullRequests(ctx, "octo", "hello", "feat/x", "main")
		if err != nil || len(got.Pulls) != 1 || got.Pulls[0].AuthorID != "" || got.Pulls[0].AuthorLogin != "" {
			t.Errorf("%v %+v", err, got)
		}
	})
	t.Run("fake urls", func(t *testing.T) {
		for _, u := range []string{
			"https://evil.example/octo/hello/pull/1", "http://github.com/octo/hello/pull/1",
			"https://github.com/octo/hello/pull/1/files", "https://github.com/octo/hello/pull/1?x=1",
			"https://github.com/octo/hello/pull/01", "https://github.com@evil.example/octo/hello/pull/1",
			"https://github.com/octo/hello/issues/1", "javascript:alert(1)", "",
			"https://github.com/octo/hello/pull/1\x1b[31m", "https://github.com/octo/hello/pull/1#x",
		} {
			f, _, c := fakePulls(t)
			f.Answer("FindPullRequests", answer(node("PR_1", u, "t", "b", "me", "U_me", false, "feat/x")))
			if _, err := c.FindPullRequests(ctx, "octo", "hello", "feat/x", "main"); err == nil {
				t.Errorf("url %q accepted", u)
			}
		}
	})
	t.Run("fork and other branch are left out", func(t *testing.T) {
		f, _, c := fakePulls(t)
		f.Answer("FindPullRequests", answer(
			node("PR_1", url1, "t", "b", "me", "U_me", true, "feat/x"),
			node("PR_2", "https://github.com/octo/hello/pull/1", "t", "b", "me", "U_me", false, "other"),
			`null`))
		got, err := c.FindPullRequests(ctx, "octo", "hello", "feat/x", "main")
		if err != nil || len(got.Pulls) != 0 {
			t.Errorf("%v %+v", err, got)
		}
	})
	t.Run("more than asked for", func(t *testing.T) {
		f, _, c := fakePulls(t)
		var nodes []string
		for i := 0; i < FindPage+1; i++ {
			nodes = append(nodes, node("PR_1", url1, "t", "b", "me", "U_me", false, "feat/x"))
		}
		f.Answer("FindPullRequests", answer(nodes...))
		if _, err := c.FindPullRequests(ctx, "octo", "hello", "feat/x", "main"); err == nil {
			t.Error("accepted")
		}
	})
	t.Run("bad state", func(t *testing.T) {
		f, _, c := fakePulls(t)
		f.Answer("FindPullRequests", strings.Replace(answer(node("PR_1", url1, "t", "b", "me", "U_me", false, "feat/x")), `"OPEN"`, `"DRAFT"`, 1))
		if _, err := c.FindPullRequests(ctx, "octo", "hello", "feat/x", "main"); err == nil {
			t.Error("accepted")
		}
	})
	t.Run("repository not found", func(t *testing.T) {
		f, _, c := fakePulls(t)
		f.Answer("FindPullRequests", `{"viewer":{"id":"U_me","login":"me"},"repository":null}`)
		_, err := c.FindPullRequests(ctx, "octo", "hello", "feat/x", "main")
		if err == nil {
			t.Error("no error")
		}
	})
}

// A Date that is not a time is zero, not a failure and not this computer's clock.
func TestAttackViewerAtBadDate(t *testing.T) {
	for _, d := range []string{"", "yesterday", "Thu, 99 Dec 2026 99:99:99 GMT", strings.Repeat("9", 5000)} {
		c := serve(t, func(w http.ResponseWriter, r *http.Request) {
			if d != "" {
				w.Header()["Date"] = []string{d}
			} else {
				w.Header()["Date"] = nil
			}
			fmt.Fprint(w, `{"data":{"viewer":{"id":"U_me","login":"me"}}}`)
		})
		_, at, err := c.ViewerAt(context.Background())
		if err != nil || !at.IsZero() {
			t.Errorf("date %.20q: at %v, err %v", d, at, err)
		}
	}
}

// RepositoryID: a repository GitHub does not know is Refused; a forged id is not taken;
// bad names are refused before anything is sent.
func TestAttackRepositoryID(t *testing.T) {
	ctx := context.Background()
	f, _, c := fakePulls(t)
	if _, err := c.RepositoryID(ctx, "octo", "missing"); err == nil || DeliveryOf(err) != Refused {
		t.Errorf("missing: %v (%v)", err, DeliveryOf(err))
	}
	f.Answer("RepositoryID", `{"repository":{"id":"R 1; drop"}}`)
	if id, err := c.RepositoryID(ctx, "octo", "hello"); err == nil {
		t.Errorf("forged id taken: %q", id)
	}
	n := len(f.Queries())
	for _, o := range [][2]string{{"", "x"}, {"-a", "x"}, {"a", ".."}, {"a", "b/c"}, {"a", "b\x1b"}, {"a[bot]", "b"}, {strings.Repeat("a", 40), "b"}} {
		if _, err := c.RepositoryID(ctx, o[0], o[1]); DeliveryOf(err) != Refused || err == nil {
			t.Errorf("%q: %v", o, err)
		}
	}
	if len(f.Queries()) != n {
		t.Error("something was sent for a bad name")
	}
}

// Boundaries of what is sent: at the limit goes, over it does not and nothing is sent.
func TestAttackCreateBounds(t *testing.T) {
	ctx := context.Background()
	f, _, c := fakePulls(t)
	ok := newPR()
	ok.Title = strings.Repeat("あ", MaxTitle)
	ok.Body = strings.Repeat("a", MaxBody)
	if _, err := c.CreatePullRequest(ctx, ok); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
	n := len(f.Queries())
	for name, in := range map[string]NewPullRequest{
		"title 257":    func() NewPullRequest { p := newPR(); p.Head = "y"; p.Title = strings.Repeat("a", MaxTitle+1); return p }(),
		"body +1":      func() NewPullRequest { p := newPR(); p.Head = "y"; p.Body = strings.Repeat("a", MaxBody+1); return p }(),
		"body bad utf": func() NewPullRequest { p := newPR(); p.Head = "y"; p.Body = "\xff\xfe"; return p }(),
		"title nl":     func() NewPullRequest { p := newPR(); p.Head = "y"; p.Title = "a\nb"; return p }(),
		"title ws":     func() NewPullRequest { p := newPR(); p.Head = "y"; p.Title = "  "; return p }(),
		"title bidi":   func() NewPullRequest { p := newPR(); p.Head = "y"; p.Title = "a‮b"; return p }(),
		"head -x":      func() NewPullRequest { p := newPR(); p.Head = "-x"; return p }(),
		"head=base":    func() NewPullRequest { p := newPR(); p.Head = p.Base; return p }(),
		"head 256":     func() NewPullRequest { p := newPR(); p.Head = strings.Repeat("a", 256); return p }(),
		"repo id":      func() NewPullRequest { p := newPR(); p.Head = "y"; p.RepositoryID = "R_1\n"; return p }(),
	} {
		if _, err := c.CreatePullRequest(ctx, in); err == nil || DeliveryOf(err) != Refused {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if len(f.Queries()) != n {
		t.Error("a bad create was sent")
	}
}

// Two creates of the same head at once make one pull request; the other is "exists".
func TestAttackConcurrentCreates(t *testing.T) {
	_, p, c := fakePulls(t)
	var wg sync.WaitGroup
	var made, exists atomic.Int32
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := c.CreatePullRequest(context.Background(), newPR())
			switch {
			case err == nil:
				made.Add(1)
			case IsPullRequestExists(err) && DeliveryOf(err) == Refused:
				exists.Add(1)
			default:
				t.Errorf("err = %v", err)
			}
		}()
	}
	wg.Wait()
	if made.Load() != 1 || exists.Load() != 11 || len(p.List()) != 1 {
		t.Errorf("made %d, exists %d, pulls %d", made.Load(), exists.Load(), len(p.List()))
	}
}

// "Already exists" is told apart from a lookalike only by GitHub's words, but a 5xx is
// never read as a refusal, whatever it says.
func TestAttackExistsWordsIn5xx(t *testing.T) {
	f, _, c := fakePulls(t)
	f.Fail("CreatePullRequest", 502, "A pull request already exists for octo:feat/x.")
	_, err := c.CreatePullRequest(context.Background(), newPR())
	if IsPullRequestExists(err) || DeliveryOf(err) != Unknown {
		t.Errorf("err = %v (%v)", err, DeliveryOf(err))
	}
	f.Fail("CreatePullRequest", 502, "Draft pull requests are not supported")
	_, err = c.CreatePullRequest(context.Background(), newPR())
	if IsDraftUnsupported(err) {
		t.Error("draft words in a 502 taken")
	}
}

// A pull request found after a lost answer carries the marker the create sent, and the
// fake's CutAfter lets the find see it.
func TestAttackLostAnswerThenFind(t *testing.T) {
	f, _, c := fakePulls(t)
	f.CutAfter("CreatePullRequest", 1)
	_, err := c.CreatePullRequest(context.Background(), newPR())
	if DeliveryOf(err) != Unknown {
		t.Fatalf("err = %v (%v)", err, DeliveryOf(err))
	}
	got, err := c.FindPullRequests(context.Background(), "octo", "hello", "feat/x", "main")
	if err != nil || len(got.Pulls) != 1 || !strings.Contains(got.Pulls[0].Body, "yugao:op=") ||
		got.Pulls[0].AuthorID != got.Viewer.ID || !got.Complete {
		t.Errorf("%v %+v", err, got)
	}
	var _ = fakegithub.PR{}
}
