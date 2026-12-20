package webui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the English web server (stage 15): the default language stays Japanese, the
// server is given English, so a word that does not follow Options.Lang shows up. What
// the fixtures write themselves (titles, bodies, the agent's rationale) is Japanese data
// and is cut out before looking.

// fixtureData is the Japanese the fixtures put in the stores: it is the agent's data, not
// the server's words.
var fixtureData = []string{"二を英語に", "a.go の 2 行目", groupReason, "の題", "本文"}

// serverWords is s with the fixtures' data cut out.
func serverWords(s string) string {
	for _, d := range fixtureData {
		s = strings.ReplaceAll(s, d, "")
		// JSON escapes the control characters and angle brackets of the rationale.
		if b, err := json.Marshal(d); err == nil {
			s = strings.ReplaceAll(s, strings.Trim(string(b), `"`), "")
		}
	}
	return s
}

// noJapaneseIn fails when the server's own words in raw (a response body) have Japanese.
func noJapaneseIn(t *testing.T, what string, raw []byte) {
	t.Helper()
	// Decode so that escapes (\u...) are looked at as the characters they are.
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		if i18n.HasJapanese(serverWords(string(raw))) {
			t.Errorf("%s has Japanese: %s", what, raw)
		}
		return
	}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			if i18n.HasJapanese(serverWords(x)) {
				t.Errorf("%s has Japanese: %q", what, x)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		case map[string]any:
			for k, e := range x {
				// A screen's own contents (readmodel.WebScreen) are app's, made in the
				// process's language (i18n's default, which cmd/yugao sets to the
				// server's): not the server's words, and the default here is Japanese.
				if k == "screen" {
					continue
				}
				walk(e)
			}
		}
	}
	walk(v)
}

// enGroupFixture is newGroupFixture with an English server.
func newEnglishGroupFixture(t *testing.T, log *syncBuf) *groupFixture {
	t.Helper()
	f := newFixture(t, func(o *Options) { o.Lang = i18n.En; o.Log = log })
	g := &groupFixture{fixture: f}
	start := func(branch, file string) string {
		f.repo.Git("checkout", "-q", "main")
		f.repo.Feature(branch, file, "x\n")
		c, err := f.s.Review.StartReview(bg, actor.AgentCLI, app.StartInput{Head: branch, Title: branch + " の題", Body: "本文"})
		if err != nil {
			t.Fatal(err)
		}
		return string(c.ID)
	}
	g.y, g.w, g.z = start("feat/y", "y.go"), start("feat/w", "w.go"), start("feat/z", "z.go")
	out, err := f.s.Review.GroupApprovals(bg, actor.Actor("agent:mcp:claude"), app.GroupInput{Reason: groupReason,
		Items: []review.GroupItemIn{
			{Change: f.change, Kind: readmodel.ScreenPublish, Label: "req-7"},
			{Change: g.y, Kind: readmodel.ScreenPublish, Label: "req-7"},
			{Change: g.w, Kind: readmodel.ScreenPublish}}})
	if err != nil {
		t.Fatal(err)
	}
	g.gid = out.GroupID
	return g
}

// Groups in an English server: the list, the refusals of a begin, the changes of a group
// and the results of its approval have no Japanese of the server's.
func TestEnglishAttackGroups(t *testing.T) {
	t.Parallel()
	log := &syncBuf{}
	g := newEnglishGroupFixture(t, log)
	code, raw := g.req(g.hc, g.srv, http.MethodGet, "/api/screens", nil)
	if code != http.StatusOK {
		t.Fatalf("screens = %d", code)
	}
	noJapaneseIn(t, "screens", raw)
	sj := g.screens()
	ids := g.threeIDs(sj)
	x, z := screenOf(t, sj, g.change), screenOf(t, sj, g.z)

	post := func(name, path string, body any) {
		t.Helper()
		g.now.add(RefreshGap)
		code, b := g.post(path, body)
		if code == http.StatusOK {
			t.Errorf("%s = %d %s", name, code, b)
		}
		noJapaneseIn(t, name, b)
	}
	begin := func(name string, gid string, rev int, ids ...string) {
		t.Helper()
		body := beginIDs(ids...)
		if gid != "" {
			body["group"], body["rev"] = gid, rev
		}
		post(name, "/api/approve/begin", body)
	}
	begin("alone in a group", "", 0, x.ID)
	begin("mixed", g.gid, 0, append(append([]string{}, ids...), z.ID)...)
	begin("one fewer", g.gid, 0, ids[:2]...)
	begin("old rev", g.gid, 1, ids...)
	begin("other group", "grp_01HZZZZZZZZZZZZZZZZZZZZZZZ", 0, ids...)
	begin("none", "", 0)

	for name, body := range map[string]map[string]any{
		"unknown group": {"group": "grp_01HZZZZZZZZZZZZZZZZZZZZZZZ", "n": 1, "on": true, "rev": 0},
		"bad id":        {"group": "x/../y", "n": 1, "on": true, "rev": 0},
		"n 0":           {"group": g.gid, "n": 0, "on": true, "rev": 0},
		"n 11":          {"group": g.gid, "n": 11, "on": true, "rev": 0},
		"old rev":       {"group": g.gid, "n": 1, "on": true, "rev": 9},
		"unknown field": {"group": g.gid, "n": 1, "on": true, "rev": 0, "by": "x"},
	} {
		post("exclude "+name, "/api/groups/exclude", body)
	}
	post("discard unknown", "/api/groups/discard", map[string]any{"group": "grp_01HZZZZZZZZZZZZZZZZZZZZZZZ", "rev": 0})
	post("discard old rev", "/api/groups/discard", map[string]any{"group": g.gid, "rev": 7})
	post("discard bad", "/api/groups/discard", map[string]any{"group": "x"})

	// Too often: the rate of changes.
	g.now.add(RefreshGap)
	for i := 0; i < 8; i++ {
		_, b := g.post("/api/groups/exclude", map[string]any{"group": g.gid, "n": 1, "on": i%2 == 0, "rev": 99})
		noJapaneseIn(t, "exclude fast", b)
	}

	// The group approved: results and the result of its approval.
	g.now.add(RefreshGap)
	sj = g.screens()
	ids = g.threeIDs(sj)
	var gr groupJSON
	for _, x := range sj.Groups {
		if x.ID == g.gid {
			gr = x
		}
	}
	g.now.add(RefreshGap)
	body := beginIDs(ids...)
	body["group"], body["rev"] = g.gid, gr.Rev
	code, b := g.post("/api/approve/begin", body)
	var out beginOut
	_ = json.Unmarshal(b, &out)
	noJapaneseIn(t, "group begin", b)
	if code != http.StatusOK || out.Session == "" {
		t.Fatalf("group begin = %d %s", code, b)
	}
	// Already approved items cannot be excluded.
	fcode, fout := g.finish(out)
	if fcode != http.StatusOK {
		t.Fatalf("finish = %d %+v", fcode, fout)
	}
	rb, _ := json.Marshal(fout)
	noJapaneseIn(t, "group results", rb)
	for _, r := range fout.Results {
		code, b := g.req(g.hc, g.srv, http.MethodGet, "/api/results/"+out.Session, nil)
		if code != http.StatusOK {
			t.Errorf("results %s = %d", r.ID, code)
		}
		noJapaneseIn(t, "GET results", b)
	}
	g.now.add(RefreshGap)
	post("exclude after approval", "/api/groups/exclude", map[string]any{"group": g.gid, "n": 1, "on": true, "rev": gr.Rev})
	post("discard after approval", "/api/groups/discard", map[string]any{"group": g.gid, "rev": gr.Rev})
	_, sj2 := g.req(g.hc, g.srv, http.MethodGet, "/api/screens", nil)
	noJapaneseIn(t, "screens after", sj2)

	for _, line := range strings.Split(strings.TrimSpace(log.String()), "\n") {
		if i18n.HasJapanese(serverWords(line)) {
			t.Errorf("log has Japanese: %q", line)
		}
	}
}

// A screen put in a group after the page read the list: its approval is refused, in
// English, in the result.
func TestEnglishAttackAloneInGroupResult(t *testing.T) {
	t.Parallel()
	f := newFixture(t, func(o *Options) { o.Lang = i18n.En })
	id := f.approvable(readmodel.ScreenPublish)
	if _, err := f.s.Review.GroupApprovals(bg, actor.Actor("agent:mcp:claude"), app.GroupInput{Items: []review.GroupItemIn{
		{Change: f.change, Kind: readmodel.ScreenPublish}}}); err != nil {
		t.Fatal(err)
	}
	code, b := f.begin(id)
	if code != http.StatusOK {
		t.Fatalf("begin = %d %+v", code, b)
	}
	_, out := f.finish(b)
	raw, _ := json.Marshal(out)
	noJapaneseIn(t, "result", raw)
	if len(out.Results) != 1 || !strings.HasPrefix(out.Results[0].Message, "not approved: ") {
		t.Errorf("out = %+v", out)
	}
}

// Single-repository server in English: the refusals of begin, finish, pick and refresh.
func TestEnglishAttackSingleRefusals(t *testing.T) {
	t.Parallel()
	log := &syncBuf{}
	f := newFixture(t, func(o *Options) { o.Lang = i18n.En; o.Log = log })
	id := f.approvable(readmodel.ScreenPublish)
	chk := func(name string, code int, b []byte) {
		t.Helper()
		if code == http.StatusOK {
			t.Errorf("%s = %d %s", name, code, b)
		}
		noJapaneseIn(t, name, b)
	}
	// Too soon: a second begin, a second refresh.
	f.now.add(RefreshGap)
	f.post("/api/approve/begin", beginIDs(id))
	code, b := f.post("/api/approve/begin", beginIDs(id))
	chk("begin too soon", code, b)
	f.now.add(RefreshGap)
	f.post("/api/screens/refresh", struct{}{})
	code, b = f.post("/api/screens/refresh", struct{}{})
	chk("refresh too soon", code, b)
	// Bodies of a bad shape.
	for _, p := range []string{"/api/approve/begin", "/api/approve/finish", "/api/approve/cancel", "/api/screens/pick",
		"/api/screens/refresh", "/api/groups/exclude", "/api/groups/discard"} {
		f.now.add(RefreshGap)
		code, b := f.req(f.hc, f.srv, http.MethodPost, p, []byte(`{"x":`))
		chk("bad shape "+p, code, b)
		code, b = f.req(f.hc, f.srv, http.MethodPost, p, []byte(`[]`))
		chk("array "+p, code, b)
	}
	// Too many screens.
	var many []string
	for i := 0; i < 40; i++ {
		many = append(many, "nope")
	}
	f.now.add(RefreshGap)
	code, b = f.post("/api/approve/begin", beginIDs(many...))
	chk("many", code, b)
	// A link screen's pick, a pick of nothing to pick, the rate of picks, old rev.
	for _, p := range []map[string]any{
		{"what": "event", "value": "APPROVE"},
		{"what": "body", "value": "x"},
		{"what": "draft", "on": true},
		{"what": "send_mode", "value": "weird"},
		{"what": "reviewers", "value": []string{"x"}},
	} {
		f.now.add(RefreshGap)
		code, b = f.post("/api/screens/pick", map[string]any{"screen_id": id, "rev": 5, "pick": p})
		chk("pick old rev", code, b)
		f.now.add(RefreshGap)
		code, b = f.post("/api/screens/pick", map[string]any{"screen_id": id, "rev": 0, "pick": p})
		if code != http.StatusOK {
			chk("pick", code, b)
		}
	}
	for i := 0; i < PickRate+3; i++ {
		_, b = f.post("/api/screens/pick", map[string]any{"screen_id": id, "rev": 99, "pick": map[string]any{"what": "draft", "on": true}})
		noJapaneseIn(t, "pick fast", b)
	}
	// Busy, with a session: finish says another approval runs.
	_, busyB := f.begin(id)
	f.srv.mu.Lock()
	f.srv.busy = true
	f.srv.mu.Unlock()
	code, fb0 := f.finish(busyB)
	rb0, _ := json.Marshal(fb0)
	chk("finish busy", code, rb0)
	f.srv.mu.Lock()
	f.srv.busy = false
	f.srv.mu.Unlock()
	// Busy.
	f.srv.mu.Lock()
	f.srv.busy = true
	f.srv.mu.Unlock()
	f.now.add(RefreshGap)
	code, b = f.post("/api/screens/pick", map[string]any{"screen_id": id, "rev": 0, "pick": map[string]any{"what": "draft", "on": true}})
	chk("pick busy", code, b)
	code, fb := f.finish(beginOut{Session: "x"})
	rb, _ := json.Marshal(fb)
	chk("finish no session", code, rb)
	f.srv.mu.Lock()
	f.srv.busy = false
	f.srv.mu.Unlock()
	// A finish with a broken answer, with a session.
	f.now.add(RefreshGap)
	_, bo := f.begin(id)
	for name, req := range map[string]map[string]any{
		"not base64": {"session": bo.Session, "credential_id": "!!", "client_data_json": "!!", "authenticator_data": "!!", "signature": "!!"},
		"empty":      {"session": bo.Session},
	} {
		f.now.add(RefreshGap)
		code, b = f.post("/api/approve/finish", req)
		chk("finish "+name, code, b)
		// The challenge is used once whatever comes of it: begin again.
		_, bo = f.begin(id)
	}
	// A signature of another challenge.
	ans := f.key.answer(f.srv.Origin(), bo)
	ans.Signature = "AAAA"
	code, b = f.post("/api/approve/finish", ans)
	chk("bad signature", code, b)
	// Results of what is not there.
	code, b = f.req(f.hc, f.srv, http.MethodGet, "/api/results/nope", nil)
	chk("results nope", code, b)
	code, b = f.req(f.hc, f.srv, http.MethodGet, "/api/results/", nil)
	chk("results empty", code, b)
	// Methods and paths the server does not have.
	for _, tc := range [][2]string{{http.MethodPut, "/api/screens"}, {http.MethodGet, "/api/approve/begin"},
		{http.MethodGet, "/api/nope"}, {http.MethodDelete, "/"}, {http.MethodGet, "/nope"}, {http.MethodPost, "/api/repos/open"}} {
		code, b := f.req(f.hc, f.srv, tc[0], tc[1], nil)
		if code != http.StatusOK {
			noJapaneseIn(t, tc[0]+" "+tc[1], b)
		}
	}
	// Guard refusals, each with the log line in English.
	bare := &http.Client{Timeout: time.Minute}
	for name, tc := range map[string]struct {
		hc   *http.Client
		edit func(*http.Request)
	}{
		"no cookie":    {bare, nil},
		"other origin": {f.hc, func(r *http.Request) { r.Header.Set("Origin", "http://localhost:1") }},
		"no csrf":      {f.hc, func(r *http.Request) { r.Header.Del("X-Yugao-CSRF") }},
		"other host":   {f.hc, func(r *http.Request) { r.Host = "evil.example" }},
		"form":         {f.hc, func(r *http.Request) { r.Header.Set("Content-Type", "application/x-www-form-urlencoded") }},
		"cross-site":   {f.hc, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }},
	} {
		var edit []func(*http.Request)
		if tc.edit != nil {
			edit = append(edit, tc.edit)
		}
		code, b := f.req(tc.hc, f.srv, http.MethodPost, "/api/approve/begin", []byte(`{}`), edit...)
		if code == http.StatusOK {
			t.Errorf("%s = %d", name, code)
		}
		noJapaneseIn(t, "guard "+name, b)
	}
	for _, line := range strings.Split(strings.TrimSpace(log.String()), "\n") {
		if i18n.HasJapanese(serverWords(line)) {
			t.Errorf("log has Japanese: %q", line)
		}
	}
}

// The English cross-repo server: sections that do not open, a version that changed, a
// refusal in the approval and a link's sync, all in English.
func TestEnglishAttackCross(t *testing.T) {
	t.Parallel()
	log := &syncBuf{}
	c := newCross(t, func(o *Options) { o.Lang = i18n.En; o.Log = log })
	// A section whose repository opens with a plain error, and one the source does not know.
	c.src.mu.Lock()
	c.src.openErr["acme/web"] = errors.New("boom")
	c.src.mu.Unlock()
	for _, scope := range []string{"acme/web", "acme/none", "../x"} {
		code, b := c.post("/api/repos/open", map[string]string{"scope": scope})
		_ = code
		noJapaneseIn(t, "open "+scope, b)
	}
	for _, body := range []string{`{}`, `{"scope":1}`, `[]`} {
		_, b := c.req(c.hc, c.srv, http.MethodPost, "/api/repos/open", []byte(body))
		noJapaneseIn(t, "open body "+body, b)
	}
	_, b := c.req(c.hc, c.srv, http.MethodGet, "/api/screens", nil)
	noJapaneseIn(t, "screens", b)

	c.src.mu.Lock()
	delete(c.src.openErr, "acme/web")
	c.src.mu.Unlock()
	idAPI, idWeb := c.openBoth()

	// Refusals of the repositories, each of an error the app makes.
	c.web.pub.approve = func() error { return app.ErrChanged }
	c.api.pub.approve = func() error { return app.ErrWebProof }
	_, bo := c.begin(idAPI, idWeb)
	_, out := c.finish(bo)
	raw, _ := json.Marshal(out)
	noJapaneseIn(t, "refused results", raw)

	for _, e := range []error{app.ErrNotInChallenge, review.ErrInGroup, review.ErrGroupChanged, app.ErrChangedSinceProof,
		app.ErrSendBusy, errors.New("plain"), app.ErrGroupNotFound, review.ErrGroupApproved, review.ErrGroupFull} {
		e := e
		c.web.pub.approve = func() error { return e }
		c.api.pub.approve = func() error { return e }
		_, bo = c.begin(idAPI, idWeb)
		_, out = c.finish(bo)
		raw, _ = json.Marshal(out)
		noJapaneseIn(t, "refused "+e.Error(), raw)
	}

	// Section's version changes: reasons of the sections are the server's words.
	c.web.pub.approve, c.api.pub.approve = nil, nil
	c.api.setChanged(readmodel.CrossOlder)
	c.web.setChanged(readmodel.CrossNewer)
	deadline := time.Now().Add(10 * time.Second)
	for !c.api.Closed() || !c.web.Closed() {
		if time.Now().After(deadline) {
			t.Fatal("not closed")
		}
		time.Sleep(5 * time.Millisecond)
	}
	for _, scope := range []string{"acme/api", "acme/web"} {
		sec := c.section(scope)
		rb, _ := json.Marshal(sec)
		noJapaneseIn(t, "section "+scope, rb)
		if sec.Reason == "" {
			t.Errorf("%s has no reason", scope)
		}
	}
	// Finish of a closed section.
	_, b = c.req(c.hc, c.srv, http.MethodGet, "/api/screens", nil)
	noJapaneseIn(t, "screens after", b)
	for _, line := range strings.Split(strings.TrimSpace(log.String()), "\n") {
		if i18n.HasJapanese(serverWords(line)) {
			t.Errorf("log has Japanese: %q", line)
		}
	}
}

// Closed between the begin and the finish, and the link's sync failing, in English.
func TestEnglishAttackCrossClosedAndLink(t *testing.T) {
	t.Parallel()
	c := newCross(t, func(o *Options) { o.Lang = i18n.En; o.VersionPoll = time.Hour })
	idAPI, idWeb := c.openBoth()
	_, bo := c.begin(idAPI, idWeb)
	c.api.Release("")
	_, out := c.finish(bo)
	raw, _ := json.Marshal(out)
	noJapaneseIn(t, "closed", raw)

	c2 := newCross(t, func(o *Options) { o.Lang = i18n.En; o.VersionPoll = time.Hour })
	c2.api.pub.link, c2.web.pub.link = true, true
	for _, serr := range []error{nil, errors.New("plain"), &app.LinkedSyncError{Err: errors.New("x")}, app.ErrSendBusy} {
		c2.api.pub.mu.Lock()
		c2.api.pub.syncErr = serr
		c2.api.pub.mu.Unlock()
		a, w := c2.openBoth()
		_, bo := c2.begin(a, w)
		_, out := c2.finish(bo)
		raw, _ := json.Marshal(out)
		noJapaneseIn(t, "link", raw)
		c2.now.add(RefreshGap)
		c2.post("/api/screens/refresh", struct{}{})
	}
	// A stale screen: the other repository's screen changed after it was shown.
	c3 := newCross(t, func(o *Options) { o.Lang = i18n.En })
	a, w := c3.openBoth()
	c3.web.pub.mu.Lock()
	c3.web.pub.version++
	c3.web.pub.mu.Unlock()
	_, bo = c3.begin(a, w)
	raw, _ = json.Marshal(bo)
	noJapaneseIn(t, "begin excluded", raw)
	_, out = c3.finish(bo)
	raw, _ = json.Marshal(out)
	noJapaneseIn(t, "finish stale", raw)
	// Pick on a link, a refreshed screen.
	for _, id := range []string{a, w} {
		c3.now.add(RefreshGap)
		_, b := c3.post("/api/screens/pick", map[string]any{"screen_id": id, "rev": 0, "pick": map[string]any{"what": "draft", "on": true}})
		noJapaneseIn(t, "pick", b)
	}
}

// The server stopped by a changed store version: what its page and its log say.
func TestEnglishAttackStoreVersionStop(t *testing.T) {
	t.Parallel()
	log := &syncBuf{}
	changed := make(chan struct{})
	f := newFixture(t, func(o *Options) {
		o.Lang = i18n.En
		o.Log = log
		o.VersionPoll = 10 * time.Millisecond
		o.VersionChanged = func(ctx context.Context) bool {
			select {
			case <-changed:
				return true
			default:
				return false
			}
		}
	})
	close(changed)
	select {
	case <-f.srv.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("did not stop")
	}
	for _, line := range strings.Split(strings.TrimSpace(log.String()), "\n") {
		if i18n.HasJapanese(serverWords(line)) {
			t.Errorf("log has Japanese: %q", line)
		}
	}
}
