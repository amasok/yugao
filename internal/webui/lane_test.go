package webui

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The web list narrowed to a lane (#221 openspec/changes/archive/2026-12-19-approval-lane design-ui.md 3 章).

// /l/<lane> is the page, taken as /c/ is: GET only, no query, a lane of its form, cut
// from the escaped path.
func TestLanePathServesThePage(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if code, body := f.req(f.hc, f.srv, http.MethodGet, "/l/prj-security", nil); code != http.StatusOK ||
		!strings.Contains(string(body), `id="lane-select"`) {
		t.Fatalf("/l/prj-security = %d", code)
	}
	for _, p := range []string{"/l/..", "/l/a%2Fb", "/l/a/b", "/l/", "/l/-x", "/l/a?x=1", "/l/%2E%2E", "/l/a%41",
		"/l/" + strings.Repeat("z", 65)} {
		if code, _ := f.req(f.hc, f.srv, http.MethodGet, p, nil); code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", p, code)
		}
	}
	if code, _ := f.req(f.hc, f.srv, http.MethodPost, "/l/prj-security", []byte("{}")); code != http.StatusMethodNotAllowed {
		t.Errorf("POST /l/prj-security = %d", code)
	}
	// Without the cookie, the guard refuses it as every other path.
	if code, _, _ := getStatus(t, freshClient(t), f.srv, "/l/prj-security"); code == http.StatusOK {
		t.Errorf("no cookie = %d", code)
	}
}

// A token is made for /l/<lane> and works only there, moving the browser to it.
func TestLaneToken(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	tok, err := c.srv.IssueToken("/l/prj-a")
	if err != nil {
		t.Fatal(err)
	}
	if code, _, _ := getStatus(t, freshClient(t), c.srv, "/?t="+tok); code != http.StatusForbidden {
		t.Errorf("used on / = %d", code)
	}
	tok, _ = c.srv.IssueToken("/l/prj-a")
	if code, _, _ := getStatus(t, freshClient(t), c.srv, "/l/prj-b?t="+tok); code != http.StatusForbidden {
		t.Errorf("used on another lane = %d", code)
	}
	tok, _ = c.srv.IssueToken("/l/prj-a")
	code, body, _ := getStatus(t, freshClient(t), c.srv, "/l/prj-a?t="+tok)
	if code != http.StatusOK || !strings.Contains(body, `url=/l/prj-a"`) {
		t.Fatalf("its own path = %d %q", code, body)
	}
	for _, p := range []string{"/l/a%2Fb", "/l/..", "/l/", "/l/a?t=x", "/l/a/b"} {
		if _, err := c.srv.IssueToken(p); err == nil {
			t.Errorf("IssueToken(%q) = nil", p)
		}
	}
}

// The page reads the lane from its path as the server checks it, narrows the screens and
// the groups by it, draws the band and the way back to all, folds a section with none,
// lets go of what was picked and the challenge when the lane changes, keeps the list a
// screen came from in history.state, and draws a lane by textContent only.
func TestPageNarrowsByLane(t *testing.T) {
	t.Parallel()
	read := func(name string) string {
		b, err := assets.ReadFile("assets/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	js, page := read("app.js"), read("index.html")
	for _, want := range []string{
		`/^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/`, // review.ValidLane
		`parseLanePath(location.pathname)`, `stateLane(history.state)`,
		`laneOK(sc.lane)`, `laneOK(g.lane)`, `laneOK(s.lane)`,
		`" で絞っています"`, `" 件) ・ ほかに "`, `"(レーンなし) "`, `"(全部) "`,
		`" は、この絞りでは 0 件です)"`,
		"picked.clear();", "giveUp(pending)", `$("confirm").close()`,
		`history.pushState({ lane: l }, "", lanePathOf(l))`, `history.pushState({ lane: lane }, "", own)`,
		`addEventListener("popstate"`,
		// A screen of another lane is not chosen, and one open is closed when the lane
		// changes; a screen is pushed to the history only when pressed.
		`pickBox.disabled = !sc.web_approvable || !!sc.group_id || !laneOK(sc.lane);`,
		`if (current && !laneOK(current.lane)) { $("detail").hidden = true; current = null; }`,
		`if (byUser && own && location.pathname !== own)`, `show(sc, true)`, `history.replaceState(`,
		`el("span", sc.lane, "lane")`, `"  レーン " + sc.lane`, `(g.lane ? g.lane + "  " : "")`,
		// While an approval runs the lane is not changed: its controls are not pressable,
		// setLane does nothing, and back or forward puts the path back.
		"function setLane(l, push) {\n    if (approving) return;",
		`$("lane-select").disabled = on;`, `$("lane-all").disabled = on;`,
		"addEventListener(\"popstate\", (ev) => {\n      // While an approval runs the page stays as it is: its path is put back.\n      if (approving) {",
	} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js has no %s", want)
		}
	}
	for _, want := range []string{`id="lane-box"`, `id="lane-band"`, `id="lane-select"`, `id="lane-all"`, "全部を見る"} {
		if !strings.Contains(page, want) {
			t.Errorf("index.html has no %s", want)
		}
	}
	if strings.Contains(js, "innerHTML") {
		t.Error("the page draws HTML")
	}
}

// The socket makes a token of /l/<lane> without opening a section; the web of one
// repository refuses it.
func TestLaneSocket(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t)
	serveSockets(t, c, se.dirs)
	u, err := RequestURL(context.Background(), se.rtEnv, "/l/prj-a")
	if err != nil {
		t.Fatal(err)
	}
	pu, err := url.Parse(u)
	if err != nil || pu.Path != "/l/prj-a" || !strings.HasPrefix(pu.RawQuery, "t=") {
		t.Fatalf("url %s %v", u, err)
	}
	if code, _, _ := getStatus(t, freshClient(t), c.srv, "/l/prj-a?"+pu.RawQuery); code != http.StatusOK {
		t.Errorf("use = %d", code)
	}
	if c.section("acme/api").Open || c.section("acme/web").Open {
		t.Error("a section was opened for a lane")
	}
	for _, p := range []string{"/l/a%2Fb", "/l/..", "/l/a/b"} {
		_, err := RequestURL(context.Background(), se.rtEnv, p)
		var sock *SocketError
		if !errors.As(err, &sock) || sock.Code != CodeBadPath {
			t.Errorf("%s: %v", p, err)
		}
	}
	f := newFixture(t)
	if _, err := f.srv.SocketRequest(context.Background(), SocketOpURL, "/l/prj-a"); ErrorCode(err) != CodeNotRegistered {
		t.Errorf("one repository: %v", err)
	}
}

// /api/screens gives each screen its change's lane when it waits in no group; the server
// narrows nothing (the page does).
func TestScreensCarryTheChangeLane(t *testing.T) {
	t.Parallel()
	c := newCross(t)
	c.api.pub.lane = "prj-a"
	c.openBoth()
	if s := c.screenOf("acme/api"); s.Lane != "prj-a" {
		t.Errorf("acme/api lane = %q", s.Lane)
	}
	if s := c.screenOf("acme/web"); s.Lane != "" {
		t.Errorf("acme/web lane = %q", s.Lane)
	}
	if n := len(c.screens().Screens); n != 2 {
		t.Errorf("screens = %d", n)
	}
}

// A screen that waits in a group shows the group's lane (review.ItemLane), and each group
// carries its own.
func TestScreensCarryTheirGroupLane(t *testing.T) {
	t.Parallel()
	g := newGroupFixture(t) // a group (no lane) of x, y, w; z outside
	sj := g.screens()
	if len(sj.Groups) != 1 || sj.Groups[0].Lane != "" || screenOf(t, sj, g.change).Lane != "" {
		t.Fatalf("groups = %+v", sj.Groups)
	}
	// A group of its own lane: its waiting screens show it.
	out, err := g.s.Review.GroupApprovals(bg, actor.Actor("agent:mcp:claude"), app.GroupInput{Reason: "z と x",
		Lane: "prj-g", Items: []review.GroupItemIn{{Change: g.z, Kind: readmodel.ScreenPublish}}})
	if err != nil {
		t.Fatalf("group: %v", err)
	}
	g.now.add(RefreshGap)
	if code, b := g.post("/api/screens/refresh", map[string]any{}); code != http.StatusOK {
		t.Fatalf("refresh = %d %s", code, b)
	}
	sj = g.screens()
	if z := screenOf(t, sj, g.z); z.Lane != "prj-g" || z.GroupID != out.GroupID {
		t.Errorf("z in prj-g = %q %q", z.Lane, z.GroupID)
	}
	found := false
	for _, gr := range sj.Groups {
		if gr.ID == out.GroupID {
			found = gr.Lane == "prj-g"
		}
	}
	if !found {
		t.Errorf("groups = %+v", sj.Groups)
	}
	if len(sj.Screens) < 4 {
		t.Errorf("the server narrowed the screens: %d", len(sj.Screens))
	}
}
