package webui

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// What a page may approve (opened.go), asked for in ways the page does not.

// asPage sends the request with value as the page's id, opening nothing first.
func (f *fixture) asPage(value, path string, v any) (int, []byte) {
	f.t.Helper()
	body, _ := json.Marshal(v)
	f.asIs = true
	defer func() { f.asIs = false }()
	return f.req(f.hc, f.srv, http.MethodPost, path, body, func(r *http.Request) { r.Header.Set(pageHeader, value) })
}

func TestAttackPageIDsThatAreNotThePages(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	v, _ := f.pages.Load(f.hc)
	own := v.(string)
	for name, value := range map[string]string{
		"cut":           own[:len(own)-1],
		"longer":        own + "A",
		"another case":  strings.ToUpper(own),
		"twice in one":  own + ", " + own,
		"the meta's":    pagePlaceholder,
		"the CSRF":      f.csrf,
		"very long":     strings.Repeat("a", 4<<10), // (past MaxHeaderBytes the HTTP server refuses it)
		"not ASCII":     "é" + own,
		"markup":        `"><script>`,
		"only a prefix": own[:1],
	} {
		code, b := f.asPage(value, "/api/screens/open", openScreenRequest{ScreenID: id})
		if code != http.StatusConflict || !strings.Contains(string(b), ja(msgPageGone)) || strings.Contains(string(b), `"screen"`) {
			t.Errorf("%s: open = %d %.200s", name, code, b)
		}
		f.now.add(RefreshGap)
		code, b = f.asPage(value, "/api/approve/begin", beginIDs(id))
		if code != http.StatusConflict || !strings.Contains(string(b), ja(msgPageGone)) || strings.Contains(string(b), `"session"`) {
			t.Errorf("%s: begin = %d %.200s", name, code, b)
		}
	}
	// Nothing of them opened the screen for the page.
	f.now.add(RefreshGap)
	f.notOpenedYet(f.hc, id, "after the refused opens")

	// A finish that names no page approves nothing and uses the challenge up.
	f.mustOpen(f.hc, id)
	code, began, _ := f.beginAsIs(f.hc, id)
	if code != http.StatusOK || began.Session == "" {
		t.Fatalf("begin = %d %+v", code, began)
	}
	answer := f.key.answer(f.srv.Origin(), began)
	if code, b := f.asPage(own+"A", "/api/approve/finish", answer); code != http.StatusConflict {
		t.Errorf("finish of no page: %d %s", code, b)
	}
	if code, _ := f.asPage(own, "/api/approve/finish", answer); code != http.StatusBadRequest {
		t.Errorf("finish again: %d", code)
	}
	if got := f.ops(); len(got) != 0 {
		t.Errorf("queued %+v", got)
	}
}

// A page forgotten between begin and finish approves nothing.
func TestAttackPageForgottenBeforeFinish(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	f.mustOpen(f.hc, id)
	_, began, _ := f.beginAsIs(f.hc, id)
	if began.Session == "" {
		t.Fatalf("begin = %+v", began)
	}
	for range maxPages {
		f.login2()
	}
	code, out := f.finish(began)
	if code != http.StatusConflict || len(out.Results) != 0 {
		t.Errorf("finish = %d %+v", code, out)
	}
	if got := f.ops(); len(got) != 0 {
		t.Errorf("queued %+v", got)
	}
}

// A pick's answer has the screen whole, but it does not open the screen for a page that had
// not opened it as it was before the pick.
func TestAttackPickDoesNotOpen(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	rev := 0
	pick := func(hc *http.Client, on bool) {
		t.Helper()
		f.now.add(RefreshGap)
		body, _ := json.Marshal(map[string]any{"screen_id": id, "rev": rev, "pick": map[string]any{"what": "draft", "on": on}})
		if code, b := f.req(hc, f.srv, http.MethodPost, "/api/screens/pick", body); code != http.StatusOK {
			t.Fatalf("pick = %d %s", code, b)
		}
		rev++
	}
	refused := func(hc *http.Client, when string) {
		t.Helper()
		f.now.add(RefreshGap)
		f.asIs = true
		defer func() { f.asIs = false }()
		body, _ := json.Marshal(beginRevs([]string{id}, map[string]int{id: rev}))
		code, b := f.req(hc, f.srv, http.MethodPost, "/api/approve/begin", body)
		if code != http.StatusConflict || !strings.Contains(string(b), "not_opened") {
			t.Errorf("%s: %d %s", when, code, b)
		}
	}
	pick(f.hc, true)
	refused(f.hc, "picked, never opened")

	other, _ := f.login2()
	f.mustOpen(f.hc, id)
	f.mustOpen(other, id)
	pick(other, false)
	pick(f.hc, true) // (of a rev this page was told, not one it was given)
	refused(f.hc, "picked on a screen given before another page's pick")
	if got := f.ops(); len(got) != 0 {
		t.Errorf("queued %+v", got)
	}
}

// A group is approved by the page that opened every item of it, and by no other.
func TestAttackGroupNeedsEveryItemOpenedOnThePage(t *testing.T) {
	t.Parallel()
	g := newGroupFixture(t)
	sj := g.screens()
	ids := g.threeIDs(sj)
	rev := sj.Groups[0].Rev
	other, _ := g.login2()
	for _, id := range ids {
		g.mustOpen(other, id)
	}
	g.mustOpen(g.hc, ids[0])
	g.mustOpen(g.hc, ids[1])
	begin := func() (int, beginOut, refusal) {
		t.Helper()
		g.asIs = true
		defer func() { g.asIs = false }()
		g.now.add(RefreshGap)
		body := beginIDs(ids...)
		body["group"], body["rev"] = g.gid, rev
		code, b := g.post("/api/approve/begin", body)
		var out beginOut
		var no refusal
		_ = json.Unmarshal(b, &out)
		_ = json.Unmarshal(b, &no)
		return code, out, no
	}
	code, out, no := begin()
	if code != http.StatusConflict || out.Session != "" || !slices.Equal(no.NotOpened, []string{ids[2]}) {
		t.Fatalf("one not opened: %d %+v %+v", code, out, no)
	}
	g.mustOpen(g.hc, ids[2])
	code, out, _ = begin()
	if code != http.StatusOK || out.Session == "" || len(out.Items) != len(ids) {
		t.Fatalf("all opened: %d %+v", code, out)
	}
	body, _ := json.Marshal(g.key.answer(g.srv.Origin(), out))
	if code, b := g.req(other, g.srv, http.MethodPost, "/api/approve/finish", body); code != http.StatusConflict ||
		!strings.Contains(string(b), "not_opened") {
		t.Errorf("finished by another page: %d %s", code, b)
	}
	if got := g.ops(); len(got) != 0 {
		t.Errorf("queued %+v", got)
	}
}

// Pages loaded, opening and beginning at once: what one opens is not another's.
func TestAttackPagesAtOnce(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	const n = maxPages - 2
	clients := make([]*http.Client, n)
	for i := range clients {
		clients[i], _ = f.login2()
	}
	send := func(hc *http.Client, path string, v any) (int, string) {
		body, _ := json.Marshal(v)
		page, _ := f.pages.Load(hc)
		resp, err := hc.Do(f.newReq(f.srv, http.MethodPost, path, body,
			func(r *http.Request) { r.Header.Set(pageHeader, page.(string)) }))
		if err != nil {
			t.Error(err)
			return 0, ""
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	f.now.add(RefreshGap)
	var wg sync.WaitGroup
	for _, hc := range clients {
		wg.Go(func() {
			if code, b := send(hc, "/api/screens/open", openScreenRequest{ScreenID: id}); code != http.StatusOK {
				t.Errorf("open = %d %s", code, b)
			}
		})
		wg.Go(func() {
			if code, b := send(f.hc, "/api/approve/begin", beginIDs(id)); code != http.StatusConflict ||
				!strings.Contains(b, "not_opened") {
				t.Errorf("a page that opened nothing: %d %s", code, b)
			}
		})
	}
	wg.Wait()
	for i, hc := range clients {
		f.now.add(RefreshGap)
		if code, b := send(hc, "/api/approve/begin", beginIDs(id)); code != http.StatusOK || !strings.Contains(b, `"session"`) {
			t.Errorf("page %d: %d %s", i, code, b)
		}
	}
	if got := f.ops(); len(got) != 0 {
		t.Errorf("queued %+v", got)
	}
}
