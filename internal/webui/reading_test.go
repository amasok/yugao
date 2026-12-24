//go:build unix

package webui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// How each entry of the package reads its one JSON value and counts its calls (#354): what
// is taken and what is refused, entry by entry.

// The body of a POST: one value of at most MaxBody bytes, no unknown key; a key of another
// case is the field, and of a key twice the last counts (encoding/json's reading).
func TestDecodeForms(t *testing.T) {
	t.Parallel()
	const refused = "refused"
	for in, want := range map[string]string{
		`{"scope":"a"}`:             "a",
		" {\"scope\":\"a\"} \n":     "a",
		`{"SCOPE":"a"}`:             "a",
		`{"scope":"a","scope":"b"}`: "b",
		`{"scope":"a"}` + strings.Repeat(" ", MaxBody-13): "a",
		`{"scope":"a"}` + strings.Repeat(" ", MaxBody-12): refused,
		`{"scope":"a","x":1}`:                             refused,
		`{"scope":"a"}{}`:                                 refused,
		`{"scope":"a"}]`:                                  refused,
		`{"scope":"a"`:                                    refused,
		`{"scope":1}`:                                     refused,
		``:                                                refused,
	} {
		var v struct {
			Scope string `json:"scope"`
		}
		err := decode(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", strings.NewReader(in)), &v)
		got := v.Scope
		if err != nil {
			got = refused
		}
		if got != want {
			t.Errorf("%.40q (%d bytes) = %q (%v), want %q", in, len(in), got, err, want)
		}
	}
}

// The socket's request: the same reading of its line.
func TestSocketRequestForms(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t, se.mark)
	p := serveSockets(t, c, se.dirs[:1]).Paths()[0]
	for in, code := range map[string]string{
		`{"v":1,"op":"url","path":"/"}`:            "",
		`{"v":1,"op":"url","PATH":"/"}`:            "",
		`{"v":1,"op":"url","path":"x","path":"/"}`: "",
		`{"v":1,"op":"url","path":"/","x":1}`:      CodeBadRequest,
		`{"v":1,"op":"url","path":1}`:              CodeBadRequest,
		`{"v":1,"op":"url","path":"/"} `:           "",
		`{"v":1,"op":"url","path":"/"} x`:          CodeBadRequest,
		`{"v":1,"op":"url","path":"/"}]`:           CodeBadRequest,
	} {
		line, _ := rawAsk(t, p, []byte(se.raw(in)+"\n"))
		if a := answerOf(t, line); a.Error != code || (a.URL != "") != (code == "") {
			t.Errorf("%s = %s", in, line)
		}
	}
	if n := tokenCount(c); n != 4 {
		t.Errorf("%d tokens were made, want 4", n)
	}
}

// The socket's answer, read by the opener: the same.
func TestSocketAnswerForms(t *testing.T) {
	t.Parallel()
	for in, code := range map[string]string{
		`{"v":1,"url":"http://localhost:1/?t=a"}`:   "",
		`{"v":1,"url":"http://localhost:1/?t=a"} `:  "",
		`{"v":1,"URL":"http://localhost:1/?t=a"}`:   "",
		`{"v":1,"url":"http://localhost:1/?t=a"}{}`: CodeBadAnswer,
		`{"v":1,"url":"http://localhost:1/?t=a"}}`:  CodeBadAnswer,
	} {
		se := newSockEnv(t)
		fakeServer(t, se.dirs[0], []byte(in+"\n"))
		if u, err := RequestURL(t.Context(), se.rtEnv, "/"); ErrorCode(err) != code || (err == nil) != (code == "") || (u != "") != (code == "") {
			t.Errorf("%s = %q %v", in, u, err)
		}
	}
}

// A clock set back, on each count of the web: the calls of before still count.
func TestRatesWithTheClockSetBack(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	ask := func() string {
		_, err := c.srv.SocketRequest(context.Background(), SocketOpURL, "/")
		return ErrorCode(err)
	}
	// Any body that decodes is counted; none is of a screen there.
	pick := func() int {
		code, _ := c.post("/api/screens/pick", map[string]any{"screen_id": "none"})
		return code
	}
	for i := range socketCallsPerMinute {
		if code := ask(); code != "" {
			t.Fatalf("request %d: %s", i, code)
		}
	}
	for i := range PickRate {
		if code := pick(); code != http.StatusConflict {
			t.Fatalf("pick %d = %d", i, code)
		}
	}
	for _, back := range []time.Duration{0, time.Nanosecond, time.Hour} {
		c.now.add(-back)
		if code := ask(); code != CodeBusy {
			t.Errorf("a request with the clock set back %s: %q", back, code)
		}
		if code := pick(); code != http.StatusTooManyRequests {
			t.Errorf("a pick with the clock set back %s: %d", back, code)
		}
	}
	// The time comes back: each window ends when it would have.
	c.now.add(time.Hour + time.Nanosecond + time.Second)
	if code := pick(); code != http.StatusConflict {
		t.Errorf("a pick a second after = %d", code)
	}
	if code := ask(); code != CodeBusy {
		t.Errorf("a request a second after: %q", code)
	}
	c.now.add(time.Minute - time.Second)
	if code := ask(); code != "" {
		t.Errorf("a request a minute after: %q", code)
	}
}
