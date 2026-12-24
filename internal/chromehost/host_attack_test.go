package chromehost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/await"
)

// Attacks on the host's frames, its bounds and its watch (chrome-ask stage 2).

type session struct {
	t    *testing.T
	in   *io.PipeWriter
	got  chan string
	done chan error
}

func startSession(t *testing.T, o Options) *session {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	o.In, o.Out = inR, outW
	s := &session{t: t, in: inW, got: make(chan string, 2000), done: make(chan error, 1)}
	go func() {
		err := Run(context.Background(), o)
		outW.Close()
		s.done <- err
	}()
	go func() {
		defer close(s.got)
		for {
			b, err := readBig(outR)
			if err != nil {
				return
			}
			s.got <- b
		}
	}()
	t.Cleanup(func() {
		inW.Close()
		select {
		case <-s.done:
		case <-time.After(10 * time.Second):
			t.Error("Run does not end once the input is closed")
		}
	})
	return s
}

func (s *session) send(m string) {
	s.t.Helper()
	if _, err := io.WriteString(s.in, frame(m)); err != nil {
		s.t.Fatal(err)
	}
}

func (s *session) next() string {
	s.t.Helper()
	select {
	case m := <-s.got:
		return m
	case <-time.After(10 * time.Second):
		s.t.Fatal("no message")
		return ""
	}
}

// quiet passes d (of a synctest bubble's clock) and fails when something was told in it.
func (s *session) quiet(d time.Duration) {
	s.t.Helper()
	synctest.Sleep(d)
	select {
	case m := <-s.got:
		s.t.Errorf("told %s", m)
	default:
	}
}

// Many requests in a row: each is answered once, under its own id.
func TestAttackFlood(t *testing.T) {
	f := &fakeRepo{}
	s := startSession(t, Options{Version: "1", Repos: f, Writes: f})
	const n = 500
	go func() {
		for i := 1; i <= n; i++ {
			if _, err := io.WriteString(s.in, frame(fmt.Sprintf(`{"id":%d,"cmd":"talks","repo":"acme/api","pr":7}`, i))); err != nil {
				return
			}
		}
	}()
	seen := map[int]bool{}
	for range n {
		var a struct {
			ID     int
			Result map[string]any
		}
		if err := json.Unmarshal([]byte(s.next()), &a); err != nil || a.Result == nil || seen[a.ID] {
			t.Fatalf("%d seen: %+v %v", len(seen), a, err)
		}
		seen[a.ID] = true
	}
}

// Requests made to confuse are all answered by a refusal, and the host goes on.
func TestAttackHostileRequests(t *testing.T) {
	f := &fakeRepo{}
	s := startSession(t, Options{Version: "1", Repos: f, Writes: f})
	mark := strings.Repeat("a", 32)
	for _, m := range []string{
		`{"id":1,"cmd":"check","repo":"acme/api","pr":7,"places":[null]}`,
		`{"id":1,"cmd":"check","repo":"acme/api","pr":7,"places":[{"rows":null}]}`,
		`{"id":1,"cmd":"ask","repo":"acme/api","pr":7,"place":null,"body":"x","mark":"` + mark + `"}`,
		`{"id":1,"cmd":"watch","prs":[null]}`,
		`{"id":1,"cmd":"watch","prs":{}}`,
		`{"id":1,"cmd":null}`,
		`{"id":1,"cmd":"talks","repo":"acme/api","pr":1e400}`,
		`{"id":1,"cmd":"talks","repo":"acme/api","pr":99999999999999999999}`,
		`{"id":1,"cmd":"talks","repo":"acme/api","pr":-7}`,
		`{"id":1,"cmd":"talks","repo":["acme/api"],"pr":7}`,
		`{"id":1,"cmd":"talks","repo":"acme/api","pr":7,"__proto__":{}}`,
		`{"id":1,"cmd":"hello","version":"1","cmd":"say"}`,
		`{"id":1,"cmd":"hello","version":"` + strings.Repeat("v", maxVersion+1) + `"}`,
		`{"id":1,"cmd":"hello","version":"1","x":` + strings.Repeat("[", 20000) + strings.Repeat("]", 20000) + `}`,
		`{"id":1,"cmd":"check","repo":"acme/api","pr":7,"places":[` + strings.Repeat(`{},`, maxPlaces) + `{}]}`,
		"\ufeff" + `{"id":1,"cmd":"hello","version":"1"}`,
	} {
		s.send(m)
		if got := s.next(); !strings.Contains(got, `"error":"bad_request"`) {
			t.Errorf("%.90s: %s", m, got)
		}
	}
	for _, id := range []string{"9007199254740993", "-1", "1.5", "true", "null"} {
		s.send(`{"id":` + id + `,"cmd":"hello","version":"1"}`)
		if got := s.next(); got != `{"id":0,"error":"bad_request"}` {
			t.Errorf("id %s: %s", id, got)
		}
	}
	s.send(`{"id":9007199254740992,"cmd":"hello","version":"1"}`)
	if got := s.next(); !strings.HasPrefix(got, `{"id":9007199254740992,`) {
		t.Errorf("the largest id: %s", got)
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

// An output that takes nothing ends the host though the input stays open, and nothing it
// started stays.
func TestAttackOutputGone(t *testing.T) {
	before := runtime.NumGoroutine()
	for range 20 {
		f := &fakeRepo{}
		r, w := io.Pipe()
		done := make(chan error, 1)
		go func() {
			done <- Run(context.Background(), Options{In: r, Out: failWriter{}, Repos: f, Writes: f, tick: time.Millisecond})
		}()
		for i := range 3 {
			go io.WriteString(w, frame(fmt.Sprintf(`{"id":%d,"cmd":"hello","version":"1"}`, i+1)))
		}
		select {
		case err := <-done:
			if err == nil {
				t.Error("ended with no error")
			}
		case <-time.After(10 * time.Second):
			t.Fatal("still running")
		}
		r.Close()
		w.Close()
	}
	if !await.Poll(func() bool { return runtime.NumGoroutine() <= before+5 }) {
		t.Errorf("%d goroutines, %d before", runtime.NumGoroutine(), before)
	}
}

// watched is a fakeRepo whose store's version and reads can be changed while the host runs.
type watched struct {
	fakeRepo
	version atomic.Int64
	lock    sync.Mutex
}

func (w *watched) Read(_ context.Context, repo string, fn func(Reader) error) error {
	w.lock.Lock()
	defer w.lock.Unlock()
	if !strings.EqualFold(repo, "acme/api") {
		return refuse(KindNotRegistered)
	}
	return fn(w)
}

func (w *watched) Version(context.Context) (string, error) {
	return fmt.Sprint(w.version.Load()), nil
}

func (w *watched) say(n int) {
	w.lock.Lock()
	defer w.lock.Unlock()
	w.messages = append(w.messages, say(fmt.Sprintf("m%d", n), "", "agent:mcp", "agent", "hi", n))
	w.version.Add(1)
}

func (w *watched) ChangeWatchers(context.Context, string) (readmodel.ChangeWatchers, error) {
	return readmodel.ChangeWatchers{}, nil
}

// One change is told once; a write that changes nothing shown is not; a pull request no
// more watched is not.
func TestAttackWatch(t *testing.T) { synctest.Test(t, attackWatch) }

func attackWatch(t *testing.T) {
	w := &watched{}
	s := startSession(t, Options{Version: "1", Repos: w, Writes: w, tick: 5 * time.Millisecond})
	s.send(`{"id":1,"cmd":"watch","prs":[{"repo":"ACME/api","pr":7},{"repo":"acme/API","pr":7}]}`)
	if got := s.next(); got != `{"id":1,"result":{"watching":1}}` {
		t.Fatal(got)
	}
	s.quiet(100 * time.Millisecond)
	w.say(1)
	if got := s.next(); got != `{"event":"changed","repo":"ACME/api","pr":7}` {
		t.Fatal(got)
	}
	s.quiet(100 * time.Millisecond)
	w.version.Add(1)
	s.quiet(100 * time.Millisecond)
	// Watching it again keeps what is known of it.
	s.send(`{"id":2,"cmd":"watch","prs":[{"repo":"acme/api","pr":7}]}`)
	s.next()
	s.quiet(100 * time.Millisecond)
	s.send(`{"id":3,"cmd":"watch","prs":[]}`)
	s.next()
	w.say(2)
	s.quiet(100 * time.Millisecond)
}

// What is known of a pull request stays when it is watched again, so that a change made
// just before is still told.
func TestAttackWatchAgainKeepsWhatIsKnown(t *testing.T) {
	var l watchList
	a, b := prRef{"acme/api", 7}, prRef{"acme/api", 8}
	l.set([]prRef{a})
	known := &sign{talks: "was"}
	l.saw(a, known)
	l.set([]prRef{b, {"ACME/API", 7}})
	for _, w := range l.byRepo()["acme/api"] {
		if w.ref.PR == 7 && (w.sign != known || !l.look(w, &sign{talks: "now"}, "2")) {
			t.Errorf("forgotten: %+v", w)
		}
		if w.ref.PR == 8 && w.sign != nil {
			t.Errorf("another's: %+v", w)
		}
	}
}

// A clock set back lets no more checks through (#354), and the wait told is no longer than the
// bound. (The host's own clock, time.Now, does not see the clock set: it is not held up.)
func TestAttackCheckClockBack(t *testing.T) {
	now := time.Unix(10000, 0)
	h := &host{o: Options{now: func() time.Time { return now }}}
	for range checksPerMinute {
		if err := h.takeCheck(); err != nil {
			t.Fatal(err)
		}
	}
	start := now
	for _, back := range []time.Duration{time.Nanosecond, time.Hour} {
		now = start.Add(-back)
		if err := h.takeCheck(); err == nil || refusalOf(err).Kind != KindRate || refusalOf(err).RetryAfter != time.Minute {
			t.Errorf("%s back: %v", back, err)
		}
	}
	now = start.Add(time.Minute - time.Nanosecond)
	if err := h.takeCheck(); err == nil || refusalOf(err).RetryAfter != time.Nanosecond {
		t.Errorf("just before the minute: %v", err)
	}
	now = start.Add(time.Minute)
	if err := h.takeCheck(); err != nil {
		t.Errorf("a minute after: %v", err)
	}
}

// How a message's JSON is read (#354): the command's own keys as they are spelt, those of
// what is inside of any case (encoding/json's), the last of a key twice.
func TestRequestKeys(t *testing.T) {
	for in, ok := range map[string]bool{
		`{"id":1,"cmd":"talks","repo":"acme/api","pr":7}`:                  true,
		`{"id":1,"cmd":"talks","repo":"x/y","repo":"acme/api","pr":7}`:     true,
		`{"id":1,"cmd":"talks","Repo":"acme/api","pr":7}`:                  false,
		`{"id":1,"cmd":"talks","repo":"acme/api","pr":7}]`:                 false,
		`{"id":1,"cmd":"watch","prs":[{"repo":"acme/api","pr":7}]}`:        true,
		`{"id":1,"cmd":"watch","prs":[{"Repo":"acme/api","PR":7}]}`:        true,
		`{"id":1,"cmd":"watch","prs":[{"repo":"acme/api","pr":7,"x":1}]}`:  false,
		`{"id":1,"cmd":"talks","repo":"acme/api","pr":7,"x":1}`:            false,
		`{"id":1,"cmd":"talks","repo":"acme/api","pr":7,"mark":"a","x":1}`: false,
	} {
		q, err := parse([]byte(in))
		if (err == nil) != ok || ok && q.Repo != "acme/api" && (len(q.PRs) != 1 || q.PRs[0].Repo != "acme/api") {
			t.Errorf("%s = %+v %v", in, q, err)
		}
	}
}
