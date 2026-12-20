package webui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/webauthn"
)

// The server's words follow Options.Lang, not i18n's default (openspec/changes/archive/2026-12-20-i18n
// design.md 4.5): these tests leave the default as it is (Japanese) and give the server
// English, so a word the server takes from the default shows up here.

// syncBuf is a log both the server and the test touch.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func noJapanese(t *testing.T, what, s string) {
	t.Helper()
	if s == "" {
		t.Errorf("%s is empty", what)
	}
	if i18n.HasJapanese(s) {
		t.Errorf("%s has Japanese: %q", what, s)
	}
}

func TestEnglishServerScreensAndErrors(t *testing.T) {
	t.Parallel()
	log := &syncBuf{}
	f := newFixture(t, func(o *Options) { o.Lang = i18n.En; o.Log = log })

	// The page and the first JSON: the page has no words of its own, the JSON names the
	// language the page draws in.
	code, page := f.req(f.hc, f.srv, http.MethodGet, "/", nil)
	if code != http.StatusOK || i18n.HasJapanese(string(page)) || bytes.Contains(page, []byte(`lang="ja"`)) {
		t.Errorf("page = %d %s", code, page)
	}
	sc := f.screens()
	if sc.Lang != "en" {
		t.Errorf("lang = %q", sc.Lang)
	}
	for _, s := range sc.Screens {
		for _, w := range s.WhyNotWeb {
			noJapanese(t, "why_not_web", w)
		}
	}

	errOf := func(b []byte) string {
		var out struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(b, &out)
		return out.Error
	}
	// begin: nothing chosen, a screen not there, the same twice.
	for name, body := range map[string]any{
		"none":    beginIDs(),
		"unknown": beginIDs("nope"),
		"twice":   beginIDs(f.approvable("publish_pr"), f.approvable("publish_pr")),
	} {
		f.now.add(RefreshGap)
		code, b := f.post("/api/approve/begin", body)
		if code == http.StatusOK {
			t.Errorf("begin %s = %d %s", name, code, b)
		}
		noJapanese(t, "begin "+name, errOf(b))
	}
	// finish with no session.
	if code, out := f.finish(beginOut{Session: "x", Challenge: "eA"}); code != http.StatusBadRequest {
		t.Errorf("finish = %d %+v", code, out)
	} else {
		noJapanese(t, "finish", out.Error)
	}
	// A pick on a screen not there, and a group not there.
	code, b := f.post("/api/screens/pick", map[string]any{"screen_id": "nope", "rev": 0,
		"pick": map[string]any{"what": "draft", "on": true}})
	if code == http.StatusOK {
		t.Errorf("pick = %d %s", code, b)
	}
	noJapanese(t, "pick", errOf(b))
	code, b = f.post("/api/groups/exclude", map[string]any{"group": "nope", "n": 1, "on": true, "rev": 0})
	if code == http.StatusOK {
		t.Errorf("group = %d %s", code, b)
	}
	noJapanese(t, "group", errOf(b))

	// A POST the guard refuses: the browser gets the status only, the log says why in
	// English.
	if code, _ := f.req(f.hc, f.srv, http.MethodPost, "/api/approve/begin", []byte(`{}`), func(r *http.Request) {
		r.Header.Del("X-Yugao-CSRF")
	}); code != http.StatusForbidden {
		t.Errorf("no csrf = %d", code)
	}
	if !strings.Contains(log.String(), tGuardCSRF.In(i18n.En)) {
		t.Errorf("log = %q", log.String())
	}
	for _, line := range strings.Split(strings.TrimSpace(log.String()), "\n") {
		noJapanese(t, "log", line)
	}
}

// A screen the browser may not approve says why in the server's language.
func TestEnglishServerWhyNotWeb(t *testing.T) {
	t.Parallel()
	f := newFixture(t, func(o *Options) { o.Lang = i18n.En })
	body := strings.Repeat("long body ", readmodel.MaxApprovalBody)
	if _, err := f.s.Review.UpdateDescription(bg, actor.AgentCLI, "", f.change, nil, &body); err != nil {
		t.Fatal(err)
	}
	f.hcRefresh()
	n := 0
	for _, s := range f.screens().Screens {
		if s.Screen.Kind != readmodel.ScreenPublish {
			continue
		}
		n++
		if s.WebApprovable || !slices.Contains(s.WhyNotWeb, tWhyTruncated.In(i18n.En)) {
			t.Errorf("why_not_web = %q", s.WhyNotWeb)
		}
		for _, w := range s.WhyNotWeb {
			noJapanese(t, "why_not_web", w)
		}
		if code, out := f.begin(s.ID); code != http.StatusBadRequest || out.Error != msgNotWebable.In(i18n.En) {
			t.Errorf("begin = %d %+v", code, out)
		}
	}
	if n != 1 {
		t.Fatalf("%d publish screens", n)
	}
}

// The gist of a screen (the group's dialog) is in the given language.
func TestPointsInEnglish(t *testing.T) {
	t.Parallel()
	txt := termsafe.TextOf
	sc := readmodel.WebScreen{Link: &readmodel.WebLink{Title: txt("Fix it")}}
	sc.Sends = []readmodel.ApprovalSend{{Label: txt("PR #1"), Edit: &readmodel.ApprovalEdit{SetTitle: true, SetBody: true,
		Before: &readmodel.ApprovalText{Title: txt("old")}, After: &readmodel.ApprovalText{Title: txt("new")}}}}
	got := beginItem{}.withPoints(i18n.En, sc).Points
	want := []string{"PR title: Fix it", "PR #1: title old → new (body rewritten)"}
	if !slices.Equal(got, want) {
		t.Errorf("points = %q, want %q", got, want)
	}
	if ja := (beginItem{}).withPoints(i18n.Ja, sc).Points; len(ja) != 2 || !i18n.HasJapanese(ja[0]) {
		t.Errorf("points in Japanese = %q", ja)
	}
}

// The registration (the TUI's W) in English: begin names the language, and its refusals,
// the page and the error the TUI gets are English.
func TestEnglishRegistration(t *testing.T) {
	t.Parallel()
	key := newSoftKey(t)
	c := startReg(t, RegisterOptions{Lang: i18n.En, Registered: []webauthn.Credential{key.cred()}})
	code, page := c.do("GET", "/", nil)
	if code != http.StatusOK || i18n.HasJapanese(string(page)) {
		t.Errorf("page = %d %s", code, page)
	}
	b := c.begin()
	if b.Lang != "en" {
		t.Errorf("lang = %q", b.Lang)
	}
	c.key = key
	code, body := c.do("POST", "/api/register/create", c.createReq(b.Challenge))
	if code == http.StatusOK {
		t.Fatal("a registered key was taken again")
	}
	noJapanese(t, "create", string(body))
	if _, err := received(t, c.reg); err == nil {
		t.Fatal("received a key")
	} else {
		noJapanese(t, "received", i18n.Message(i18n.En, err))
	}
}

// Without a Lang the registration is Japanese, and begin says so.
func TestRegistrationBeginNamesJapanese(t *testing.T) {
	t.Parallel()
	c := startReg(t, RegisterOptions{})
	if b := c.begin(); b.Lang != "ja" {
		t.Errorf("lang = %q", b.Lang)
	}
}
