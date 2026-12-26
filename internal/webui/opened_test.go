package webui

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// Only the screens a page was given whole are approved from it (opened.go).

// approveInTUI approves pv as the TUI's user who looked at all of it.
func (f *fixture) approveInTUI(pv readmodel.Screen) {
	f.t.Helper()
	sel := app.SendSelection{Screens: []readmodel.Screen{pv}}
	_, err := f.s.Publish.ApproveAll(bg, actor.UserTUI, sel)
	var not *app.NotSeenError
	if errors.As(err, &not) {
		for _, x := range not.Items {
			if err := f.s.Review.MarkSendSeen(bg, actor.UserTUI, string(x.Change), x.Item, x.Digest); err != nil {
				f.t.Fatal(err)
			}
		}
		_, err = f.s.Publish.ApproveAll(bg, actor.UserTUI, sel)
	}
	if err != nil {
		f.t.Fatal(err)
	}
}

// refusal is what a begin or a finish that approves nothing answers.
type refusal struct {
	Error     string   `json:"error"`
	NotOpened []string `json:"not_opened"`
}

// beginAsIs begins ids as they are: nothing is opened first.
func (f *fixture) beginAsIs(hc *http.Client, ids ...string) (int, beginOut, refusal) {
	f.t.Helper()
	f.now.add(RefreshGap)
	f.asIs = true
	defer func() { f.asIs = false }()
	body, _ := json.Marshal(beginIDs(ids...))
	code, b := f.req(hc, f.srv, http.MethodPost, "/api/approve/begin", body)
	var out beginOut
	var no refusal
	_ = json.Unmarshal(b, &out)
	_ = json.Unmarshal(b, &no)
	return code, out, no
}

func (f *fixture) mustOpen(hc *http.Client, id string) screenJSON {
	f.t.Helper()
	code, b := f.openScreen(hc, f.srv, id)
	var out openScreenResponse
	if err := json.Unmarshal(b, &out); err != nil || code != http.StatusOK {
		f.t.Fatalf("open = %d %s", code, b)
	}
	return out.Screen
}

// notOpenedYet checks a begin of id on the page of hc is refused, naming it.
func (f *fixture) notOpenedYet(hc *http.Client, id, when string) {
	f.t.Helper()
	code, out, no := f.beginAsIs(hc, id)
	if code != http.StatusConflict || out.Session != "" || !slices.Equal(no.NotOpened, []string{id}) || !strings.Contains(no.Error, "feat/x") {
		f.t.Errorf("%s: %d %+v %+v", when, code, out, no)
	}
}

func TestOnlyWhatThePageOpenedIsBegun(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	f.notOpenedYet(f.hc, id, "in the list only")
	got := f.mustOpen(f.hc, id)
	if got.ID != id || !got.Screen.Opens || len(got.Screen.Sends) == 0 {
		t.Fatalf("given %+v", got)
	}
	// Another tab, another browser: each opens for itself.
	other, _ := f.login2()
	f.notOpenedYet(other, id, "opened on another page")
	if code, out, _ := f.beginAsIs(f.hc, id); code != http.StatusOK || out.Session == "" {
		t.Fatalf("opened: %d %+v", code, out)
	}
	// Loaded again, the page has nothing open.
	was, _ := f.pages.Load(f.hc)
	if now := f.reload(f.hc, f.srv); now == was {
		t.Fatal("the page loaded again is the same page")
	}
	f.notOpenedYet(f.hc, id, "loaded again")
	if got := f.ops(); len(got) != 0 {
		t.Errorf("queued %+v", got)
	}
}

// login2 is another page of the same browser user: another client with the server's cookie.
func (f *fixture) login2() (*http.Client, string) {
	f.t.Helper()
	hc := &http.Client{Jar: f.hc.Jar, Timeout: f.hc.Timeout}
	return hc, f.reload(hc, f.srv)
}

// What was opened and then changed is opened again: by a pick on another page, and by the
// screens being made again.
func TestWhatChangedSinceItWasOpenedIsNotBegun(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	f.mustOpen(f.hc, id)
	other, _ := f.login2()
	f.mustOpen(other, id)
	pick, _ := json.Marshal(map[string]any{"screen_id": id, "rev": 0, "pick": map[string]any{"what": "draft", "on": true}})
	if code, b := f.req(other, f.srv, http.MethodPost, "/api/screens/pick", pick); code != http.StatusOK {
		t.Fatalf("pick = %d %s", code, b)
	}
	begin := func(hc *http.Client) (int, []byte) {
		f.now.add(RefreshGap)
		f.asIs = true
		defer func() { f.asIs = false }()
		body, _ := json.Marshal(beginRevs([]string{id}, map[string]int{id: 1}))
		return f.req(hc, f.srv, http.MethodPost, "/api/approve/begin", body)
	}
	// The rev alone, without the contents, is not enough.
	if code, b := begin(f.hc); code != http.StatusConflict || !strings.Contains(string(b), "not_opened") {
		t.Errorf("picked on another page: %d %s", code, b)
	}
	if code, b := begin(other); code != http.StatusOK || !strings.Contains(string(b), `"session"`) {
		t.Errorf("the page that picked: %d %s", code, b)
	}
	f.now.add(RefreshGap)
	if code, b := f.post("/api/screens/refresh", struct{}{}); code != http.StatusOK {
		t.Fatalf("refresh = %d %s", code, b)
	}
	again := f.approvable(readmodel.ScreenPublish)
	f.notOpenedYet(f.hc, again, "made again")
}

// One screen not opened stops the others too, and says which.
func TestOneNotOpenedStopsThemAll(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	api, web := c.openBoth()
	c.mustOpen(c.hc, api)
	code, out, no := c.beginAsIs(c.hc, api, web)
	if code != http.StatusConflict || out.Session != "" || len(out.Items) != 0 || !slices.Equal(no.NotOpened, []string{web}) {
		t.Errorf("begin = %d %+v %+v", code, out, no)
	}
	c.mustOpen(c.hc, web)
	if code, out, _ := c.beginAsIs(c.hc, api, web); code != http.StatusOK || len(out.Items) != 2 {
		t.Errorf("both opened: %d %+v", code, out)
	}
}

// The approval is finished by the page that began it only, and the challenge is used up.
func TestFinishIsOfThePageThatBegan(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	f.mustOpen(f.hc, id)
	other, _ := f.login2()
	f.mustOpen(other, id)
	_, began, _ := f.beginAsIs(f.hc, id)
	body, _ := json.Marshal(f.key.answer(f.srv.Origin(), began))
	if code, b := f.req(other, f.srv, http.MethodPost, "/api/approve/finish", body); code != http.StatusConflict || !strings.Contains(string(b), "not_opened") {
		t.Errorf("another page: %d %s", code, b)
	}
	if code, _ := f.req(f.hc, f.srv, http.MethodPost, "/api/approve/finish", body); code != http.StatusBadRequest {
		t.Errorf("after it: %d", code)
	}
	if got := f.ops(); len(got) != 0 {
		t.Fatalf("queued %+v", got)
	}
	_, began, _ = f.beginAsIs(f.hc, id)
	if code, out := f.finish(began); code != http.StatusOK || len(out.Results) != 1 || !out.Results[0].Approved {
		t.Errorf("its own page: %d %+v", code, out)
	}
}

// A page forgotten, or none named, is told to load again; an unknown screen is not given.
func TestPagesForgottenLoadAgain(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	f.mustOpen(f.hc, id)
	if code, b := f.openScreen(f.hc, f.srv, "nope"); code != http.StatusConflict || strings.Contains(string(b), `"screen"`) {
		t.Errorf("an unknown screen: %d %s", code, b)
	}
	used, _ := f.login2()
	for range maxPages - 1 {
		f.login2()
		f.mustOpen(used, id) // (the page used last is kept)
	}
	if code, _, _ := f.beginAsIs(used, id); code != http.StatusOK {
		t.Errorf("a page in use was forgotten: %d", code)
	}
	code, _, no := f.beginAsIs(f.hc, id)
	if code != http.StatusConflict || !strings.Contains(no.Error, "ページを読み直して") {
		t.Errorf("a page forgotten: %d %+v", code, no)
	}
	body, _ := json.Marshal(beginIDs(id))
	for _, edit := range []func(*http.Request){
		func(r *http.Request) { r.Header.Del(pageHeader) },
		func(r *http.Request) { r.Header.Set(pageHeader, "") },
		func(r *http.Request) { r.Header.Add(pageHeader, "two") },
	} {
		f.asIs = true
		code, b := f.req(used, f.srv, http.MethodPost, "/api/approve/begin", body, edit)
		f.asIs = false
		if code != http.StatusConflict {
			t.Errorf("no page named: %d %s", code, b)
		}
	}
}
