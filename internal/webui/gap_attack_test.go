package webui

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
)

// The idle stop is put off only by requests the gate let through, and begin / refresh
// each have their own RefreshGap, which a clock that went back does not hold up.

// The idle times of these tests are long next to one request, which takes longer when the
// tests run in parallel on few CPUs (-cpu 2 under -race: a GET of the screens took over two
// seconds), and the requests go on for twice as long. gapIdle is for the tests where the
// server should stop; putOffIdle, longer, for those where it must not.
const (
	gapIdle    = 2 * time.Second
	putOffIdle = 5 * time.Second
)

// refusedReq is f.req for a request the server may refuse by having stopped (it is idle):
// stopped is true when the request could not be made and the server is done.
func (f *fixture) refusedReq(hc *http.Client, method, path string, body []byte, edit ...func(*http.Request)) (code int, stopped bool) {
	f.t.Helper()
	r, err := http.NewRequest(method, f.srv.Origin()+path, bytes.NewReader(body))
	if err != nil {
		f.t.Fatal(err)
	}
	if method == http.MethodPost {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", f.srv.Origin())
		r.Header.Set("X-Yugao-CSRF", f.csrf)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	for _, e := range edit {
		e(r)
	}
	resp, err := hc.Do(r)
	if err != nil {
		select {
		case <-f.srv.Done():
			return 0, true
		case <-time.After(5 * time.Second):
			f.t.Fatal(err)
		}
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return resp.StatusCode, false
}

// GETs the gate refuses (no cookie, a wrong Host, a wrong cookie) do not put the idle
// stop off: someone who cannot log in cannot keep the server alive.
func TestAttackIdleNotPutOffByRefusedGets(t *testing.T) {
	t.Parallel()
	f := newFixture(t, func(o *Options) { o.Idle = gapIdle })
	stranger := &http.Client{Timeout: time.Minute}
	until := time.Now().Add(2 * gapIdle)
	var refused atomic.Int32
	for i := 0; time.Now().Before(until); i++ {
		select {
		case <-f.srv.Done():
			if refused.Load() == 0 {
				t.Fatal("stopped before any refused request was sent")
			}
			return
		default:
		}
		for _, path := range []string{"/api/screens", "/api/results/none"} {
			var edit []func(*http.Request)
			switch i % 3 {
			case 1:
				edit = append(edit, func(r *http.Request) { r.Host = "evil.example" })
			case 2:
				edit = append(edit, func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "yugao", Value: "wrong"}) })
			}
			code, stopped := f.refusedReq(stranger, http.MethodGet, path, nil, edit...)
			if stopped {
				if refused.Load() == 0 {
					t.Fatal("stopped before any refused request was sent")
				}
				return
			}
			if code == http.StatusOK {
				t.Fatalf("a stranger read %s", path)
			}
			refused.Add(1)
		}
		time.Sleep(100 * time.Millisecond)
	}
	select {
	case <-f.srv.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("refused GETs kept the server alive")
	}
}

// Each of the two GETs puts the idle stop off by itself (not only the two together).
func TestAttackIdlePutOffByEachGet(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"/api/screens", "/api/results/none"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, func(o *Options) { o.Idle = putOffIdle })
			until := time.Now().Add(2*putOffIdle + 500*time.Millisecond)
			for time.Now().Before(until) {
				f.req(f.hc, f.srv, http.MethodGet, path, nil)
				select {
				case <-f.srv.Done():
					t.Fatalf("stopped while %s was being read", path)
				case <-time.After(100 * time.Millisecond):
				}
			}
		})
	}
}

// A GET with another method, or a POST that the gate refuses, does not put it off either.
func TestAttackIdleNotPutOffByRefusedPosts(t *testing.T) {
	t.Parallel()
	f := newFixture(t, func(o *Options) { o.Idle = gapIdle })
	until := time.Now().Add(2 * gapIdle)
	for time.Now().Before(until) {
		select {
		case <-f.srv.Done():
			return
		default:
		}
		// no CSRF header, no Origin
		if _, stopped := f.refusedReq(f.hc, http.MethodPost, "/api/screens/refresh", []byte("{}"), func(r *http.Request) {
			r.Header.Del("X-Yugao-CSRF")
			r.Header.Del("Origin")
		}); stopped {
			return
		}
		// a method the route does not take
		if _, stopped := f.refusedReq(f.hc, http.MethodDelete, "/api/screens", nil); stopped {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	select {
	case <-f.srv.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("refused requests kept the server alive")
	}
}

// Touch ID cancelled and the button pressed again at once: the page's cancel lets the
// begin's gap go (issue #83), once in RefreshGap; a cancel of another session frees
// nothing; the cancelled session cannot be finished.
func TestAttackCancelLetsTheGapGoOnce(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	code, b := f.begin(id)
	if code != http.StatusOK || b.Session == "" {
		t.Fatalf("begin = %d %+v", code, b)
	}
	// Another session's cancel frees nothing.
	if code, _ := f.post("/api/approve/cancel", map[string]any{"session": "x"}); code != http.StatusOK {
		t.Fatalf("cancel = %d", code)
	}
	if code, _ := f.post("/api/approve/begin", map[string]any{"screen_ids": []string{id}}); code != http.StatusTooManyRequests {
		t.Errorf("begin after a wrong cancel = %d", code)
	}
	if code, _ := f.post("/api/approve/cancel", map[string]any{"session": b.Session}); code != http.StatusOK {
		t.Fatalf("cancel = %d", code)
	}
	if code, _ := f.finish(b); code == http.StatusOK {
		t.Error("a cancelled session was finished")
	}
	code, body := f.post("/api/approve/begin", map[string]any{"screen_ids": []string{id}})
	if code != http.StatusOK {
		t.Fatalf("begin right after the cancel = %d %s", code, body)
	}
	var again beginOut
	_ = json.Unmarshal(body, &again)
	// A second cancel within the gap does not free it again.
	f.post("/api/approve/cancel", map[string]any{"session": again.Session})
	if code, _ := f.post("/api/approve/begin", map[string]any{"screen_ids": []string{id}}); code != http.StatusTooManyRequests {
		t.Errorf("a third begin within the gap = %d", code)
	}
}

// begin and refresh have a gap each: one does not hold up the other.
func TestAttackBeginAndRefreshGapsAreSeparate(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if code, _ := f.post("/api/screens/refresh", struct{}{}); code != http.StatusOK {
		t.Fatalf("refresh = %d", code)
	}
	id := f.approvable(readmodel.ScreenPublish) // the ids are made again by the refresh
	if code, b := f.post("/api/approve/begin", map[string]any{"screen_ids": []string{id}}); code != http.StatusOK {
		t.Fatalf("begin right after a refresh = %d %s", code, b)
	}
	if code, _ := f.post("/api/screens/refresh", struct{}{}); code != http.StatusTooManyRequests {
		t.Errorf("a second refresh = %d", code)
	}
	if code, _ := f.post("/api/approve/begin", map[string]any{"screen_ids": []string{id}}); code != http.StatusTooManyRequests {
		t.Errorf("a second begin = %d", code)
	}
}

// Parallel begins: exactly one gets past the gap, the others are 429, and nothing races.
func TestAttackBeginParallelOnePasses(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	f.now.add(RefreshGap)
	const n = 16
	var wg sync.WaitGroup
	var ok, tooMany, other atomic.Int32
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			code, _ := f.post("/api/approve/begin", map[string]any{"screen_ids": []string{id}})
			switch code {
			case http.StatusOK:
				ok.Add(1)
			case http.StatusTooManyRequests:
				tooMany.Add(1)
			default:
				other.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if ok.Load() != 1 || tooMany.Load() != n-1 || other.Load() != 0 {
		t.Errorf("200=%d 429=%d other=%d", ok.Load(), tooMany.Load(), other.Load())
	}
}

// Parallel refreshes the same way.
func TestAttackRefreshParallelOnePasses(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.now.add(RefreshGap)
	const n = 16
	var wg sync.WaitGroup
	var ok, tooMany, other atomic.Int32
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			code, _ := f.post("/api/screens/refresh", struct{}{})
			switch code {
			case http.StatusOK:
				ok.Add(1)
			case http.StatusTooManyRequests:
				tooMany.Add(1)
			default:
				other.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if ok.Load() != 1 || tooMany.Load() != n-1 || other.Load() != 0 {
		t.Errorf("200=%d 429=%d other=%d", ok.Load(), tooMany.Load(), other.Load())
	}
}

// The clock going back does not refuse the refresh; the gap then counts from the new
// time, and a clock that goes forward past the gap lets the next one through.
func TestAttackRefreshClockBack(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.now.add(RefreshGap)
	if code, _ := f.post("/api/screens/refresh", struct{}{}); code != http.StatusOK {
		t.Fatalf("first refresh = %d", code)
	}
	for _, back := range []time.Duration{-time.Nanosecond, -time.Second, -24 * time.Hour, -100 * 365 * 24 * time.Hour} {
		f.now.add(back)
		if code, _ := f.post("/api/screens/refresh", struct{}{}); code != http.StatusOK {
			t.Errorf("refresh after the clock went back by %v = %d", back, code)
		}
		// counted from the new time
		if code, _ := f.post("/api/screens/refresh", struct{}{}); code != http.StatusTooManyRequests {
			t.Errorf("refresh right after = %d", code)
		}
	}
}

// The same for begin, and a begin whose choices were refused leaves the gap as it was.
func TestAttackBeginClockBackAndRefusedChoices(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	f.now.add(RefreshGap)
	for _, bad := range [][]string{{}, {"nope"}, {id, id}} {
		if code, _ := f.post("/api/approve/begin", map[string]any{"screen_ids": bad}); code == http.StatusOK || code == http.StatusTooManyRequests {
			t.Errorf("choices %v = %d", bad, code)
		}
	}
	if code, b := f.post("/api/approve/begin", map[string]any{"screen_ids": []string{id}}); code != http.StatusOK {
		t.Fatalf("begin after refused choices = %d %s", code, b)
	}
	f.now.add(-time.Second)
	if code, _ := f.post("/api/approve/begin", map[string]any{"screen_ids": []string{id}}); code != http.StatusOK {
		t.Errorf("begin after the clock went back = %d", code)
	}
	if code, _ := f.post("/api/approve/begin", map[string]any{"screen_ids": []string{id}}); code != http.StatusTooManyRequests {
		t.Errorf("begin right after that = %d", code)
	}
}

// A begin refused for the gap does not ask the store or the passkey again: it leaves the
// session of the begin before as it was.
func TestAttackBeginRefusedByGapKeepsSession(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	code, first := f.begin(id)
	if code != http.StatusOK {
		t.Fatalf("begin = %d", code)
	}
	if c, _ := f.post("/api/approve/begin", map[string]any{"screen_ids": []string{id}}); c != http.StatusTooManyRequests {
		t.Fatalf("second begin = %d", c)
	}
	if c, out := f.finish(first); c != http.StatusOK || !out.Done {
		t.Errorf("finish of the first session = %d %+v", c, out)
	}
	if n := f.createsCount(); n != 1 {
		t.Errorf("creates = %d", n)
	}
}
