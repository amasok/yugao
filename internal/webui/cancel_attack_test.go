package webui

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
)

// Pressing, cancelling and pressing again as fast as the gap lets: in any RefreshGap (the
// start in, the end out) at most two begins get through (issue #83).
//
// Each step has its own server and clock, so the steps run side by side: a begin that
// gets through makes its screen again with some twenty git commands, and the time of the
// test is that of waiting on them (#149).
func TestAttackCancelSpamBeginsAtMostTwoPerGap(t *testing.T) {
	t.Parallel()
	for _, step := range []time.Duration{0, time.Millisecond, time.Second, RefreshGap - time.Nanosecond, RefreshGap} {
		t.Run(step.String(), func(t *testing.T) {
			t.Parallel()
			cancelSpam(t, step)
		})
	}
}

// cancelSpam presses, cancels and presses again every step, and fails when more than two
// begins got through in a RefreshGap.
func cancelSpam(t *testing.T, step time.Duration) {
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	f.now.add(RefreshGap)
	var passes []time.Time
	for i := 0; i < 60; i++ {
		// try twice at each moment: a cancel then a begin, as a page that is pressed again would
		for j := 0; j < 3; j++ {
			code, body := f.post("/api/approve/begin", map[string]any{"screen_ids": []string{id}})
			if code != http.StatusOK {
				break
			}
			passes = append(passes, f.now.Now())
			var b beginOut
			_ = json.Unmarshal(body, &b)
			f.post("/api/approve/cancel", map[string]any{"session": b.Session})
		}
		f.now.add(step)
		if step == 0 && i >= 3 {
			break
		}
	}
	for i := range passes {
		n := 0
		for _, p := range passes[i:] {
			if p.Sub(passes[i]) < RefreshGap {
				n++
			}
		}
		if n > 2 {
			t.Fatalf("step %v: %d begins within %v from %v", step, n, RefreshGap, passes[i])
		}
	}
	if len(passes) == 0 {
		t.Fatalf("step %v: no begin passed", step)
	}
}

// A cancel with no session, a session that is not there, a broken body, or a wrong type
// answers without freeing anything and without crashing.
func TestAttackCancelOddInputsFreeNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	if code, _ := f.begin(id); code != http.StatusOK {
		t.Fatal("begin")
	}
	for _, body := range []any{
		map[string]any{},
		map[string]any{"session": ""},
		map[string]any{"session": 5},
		map[string]any{"session": nil},
		map[string]any{"session": string(make([]byte, 1<<16))},
		[]int{1},
	} {
		code, _ := f.post("/api/approve/cancel", body)
		if code != http.StatusOK && code != http.StatusBadRequest && code != http.StatusRequestEntityTooLarge {
			t.Errorf("cancel %v = %d", body, code)
		}
	}
	if code, _ := f.post("/api/approve/begin", map[string]any{"screen_ids": []string{id}}); code != http.StatusTooManyRequests {
		t.Errorf("an odd cancel freed the gap: begin = %d", code)
	}
}

// The cancel is a POST through the gate: a GET, a missing CSRF header and a cancel with no
// session cookie are refused and free nothing.
func TestAttackCancelIsGated(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	code, b := f.begin(id)
	if code != http.StatusOK {
		t.Fatal("begin")
	}
	c, _ := f.req(f.hc, f.srv, http.MethodGet, "/api/approve/cancel", nil)
	if c == http.StatusOK {
		t.Errorf("GET cancel = %d", c)
	}
	raw, _ := json.Marshal(map[string]any{"session": b.Session})
	c, _ = f.req(f.hc, f.srv, http.MethodPost, "/api/approve/cancel", raw, func(r *http.Request) { r.Header.Del("X-Yugao-CSRF") })
	if c == http.StatusOK {
		t.Errorf("cancel without CSRF = %d", c)
	}
	c, _ = f.req(f.hc, f.srv, http.MethodPost, "/api/approve/cancel", raw, func(r *http.Request) { r.Header.Set("Origin", "http://evil.example") })
	if c == http.StatusOK {
		t.Errorf("cancel from another Origin = %d", c)
	}
	if c, _ := f.post("/api/approve/begin", map[string]any{"screen_ids": []string{id}}); c != http.StatusTooManyRequests {
		t.Errorf("a refused cancel freed the gap: begin = %d", c)
	}
	if c, out := f.finish(b); c != http.StatusOK || !out.Done {
		t.Errorf("the session was lost by refused cancels: %d %+v", c, out)
	}
}

// A cancel of a session already finished does not free the gap.
func TestAttackCancelAfterFinishFreesNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	_, b := f.begin(id)
	if c, out := f.finish(b); c != http.StatusOK || !out.Done {
		t.Fatalf("finish %d %+v", c, out)
	}
	f.post("/api/approve/cancel", map[string]any{"session": b.Session})
	if c, _ := f.post("/api/approve/begin", map[string]any{"screen_ids": []string{id}}); c == http.StatusOK {
		t.Errorf("begin after a cancel of a finished session = %d", c)
	}
}
