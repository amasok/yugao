package webui

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// An agent's groups of approvals in the browser (#213 stage 4, openspec/changes/
// approval-groups design-ui.md 2 章, design-approve.md 2.3・3 章).

// groupReason holds HTML and a line break: the page is given it as text.
const groupReason = "依頼 #7 の 2 つです <img src=x onerror=alert(1)>\n2 行目 <script>alert(2)</script>"

// groupFixture is the fixture with three more changes (feat/y, feat/w, feat/z) and a group
// of the publish of feat/x and feat/y (one label) and of feat/w, its rationale
// groupReason; feat/z is outside.
type groupFixture struct {
	*fixture
	gid     string
	y, w, z string // the changes of feat/y, feat/w and feat/z
}

func newGroupFixture(t *testing.T, opts ...func(*Options)) *groupFixture {
	t.Helper()
	f := newFixture(t, opts...)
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
		t.Fatalf("group: %v", err)
	}
	g.gid = out.GroupID
	return g
}

// screenOf is the screen of change's publish in sj.
func screenOf(t *testing.T, sj screensJSON, change string) screenJSON {
	t.Helper()
	for _, s := range sj.Screens {
		if s.Change == change && s.Screen.Kind == readmodel.ScreenPublish {
			return s
		}
	}
	t.Fatalf("no screen of %s in %+v", change, sj.Screens)
	return screenJSON{}
}

// threeIDs are the screens of the group's items in sj.
func (g *groupFixture) threeIDs(sj screensJSON) []string {
	return []string{screenOf(g.t, sj, g.change).ID, screenOf(g.t, sj, g.y).ID, screenOf(g.t, sj, g.w).ID}
}

// beginGroup begins the approval of group gid at rev with the screens ids.
func (g *groupFixture) beginGroup(gid string, rev int, ids ...string) (int, beginOut) {
	g.t.Helper()
	g.now.add(RefreshGap)
	body := beginIDs(ids...)
	body["group"], body["rev"] = gid, rev
	code, b := g.post("/api/approve/begin", body)
	var out beginOut
	_ = json.Unmarshal(b, &out)
	return code, out
}

// groupRow reads the group's rev, whether it is listed and its items excluded.
func (g *groupFixture) groupRow() (rev int, listed bool, excluded []int) {
	g.t.Helper()
	sc, err := g.s.Groups.Screen(bg, g.gid)
	if err != nil {
		g.t.Fatal(err)
	}
	for _, it := range sc.Items {
		if it.State == string(review.GroupExcluded) {
			excluded = append(excluded, it.N)
		}
	}
	all, err := g.s.Groups.Listed(bg)
	if err != nil {
		g.t.Fatal(err)
	}
	return sc.Rev, slices.ContainsFunc(all, func(x readmodel.GroupScreen) bool { return x.ID == g.gid }), excluded
}

// The list shows the group, its waiting screens out of those to choose, its rationale as
// the agent's text; a screen that waits is not approved alone, and a group's approval is
// of its items only, all of them.
func TestGroupListAndBeginRefusals(t *testing.T) {
	t.Parallel()
	g := newGroupFixture(t)
	sj := g.screens()
	if len(sj.Groups) != 1 {
		t.Fatalf("groups = %+v", sj.Groups)
	}
	gr := sj.Groups[0]
	if gr.ID != g.gid || gr.Rev != 0 || !gr.WebApprovable || !slices.Equal(gr.Approvable, []int{1, 2, 3}) ||
		gr.CreatedBy.String() != "agent:mcp:claude" || len(gr.Items) != 3 {
		t.Fatalf("group = %+v", gr)
	}
	// The rationale is the agent's text as it is: HTML is not made into anything (the page
	// draws it with textContent only).
	if gr.Rationale.String() != groupReason {
		t.Errorf("rationale = %q", gr.Rationale)
	}
	ids := g.threeIDs(sj)
	x, z := screenOf(t, sj, g.change), screenOf(t, sj, g.z)
	if x.GroupID != g.gid || screenOf(t, sj, g.w).GroupID != g.gid || z.GroupID != "" {
		t.Fatalf("group ids: %+v", sj.Screens)
	}
	if gr.Items[0].ScreenID != ids[0] || gr.Items[1].ScreenID != ids[1] || gr.Items[0].Group != "req-7" || gr.Items[2].Group != "" {
		t.Errorf("items = %+v", gr.Items)
	}
	// Alone: refused before anything is made again.
	if code, b := g.begin(x.ID); code != http.StatusBadRequest || b.Error != ja(msgInGroup) || b.Session != "" {
		t.Errorf("alone = %d %+v", code, b)
	}
	// The group with another screen.
	if code, b := g.beginGroup(g.gid, 0, append(slices.Clone(ids), z.ID)...); code != http.StatusBadRequest || b.Error != ja(msgGroupMixed) {
		t.Errorf("mixed = %d %+v", code, b)
	}
	// Fewer than the group's approval takes.
	if code, b := g.beginGroup(g.gid, 0, ids[:2]...); code != http.StatusConflict || b.Error != ja(msgGroupChanged) {
		t.Errorf("one fewer = %d %+v", code, b)
	}
	// Another rev.
	if code, b := g.beginGroup(g.gid, 1, ids...); code != http.StatusConflict || b.Error != ja(msgGroupChanged) {
		t.Errorf("old rev = %d %+v", code, b)
	}
	// A group not of the list.
	if code, b := g.beginGroup("grp_01HZZZZZZZZZZZZZZZZZZZZZZZ", 0, ids...); code == http.StatusOK || b.Session != "" {
		t.Errorf("other group = %d %+v", code, b)
	}
	// The screen outside the group is approved alone as before.
	if code, b := g.begin(z.ID); code != http.StatusOK || b.Session == "" {
		t.Errorf("outside = %d %+v", code, b)
	}
	if len(g.ops()) != 0 {
		t.Error("approved")
	}
}

// One passkey's check approves the group's items, in one transaction, and sends them.
func TestGroupApprovedWithOnePasskey(t *testing.T) {
	t.Parallel()
	g := newGroupFixture(t)
	code, b := g.beginGroup(g.gid, 0, g.threeIDs(g.screens())...)
	if code != http.StatusOK || b.Session == "" || len(b.Items) != 3 {
		t.Fatalf("begin = %d %+v", code, b)
	}
	// The dialog's gist: each screen's title.
	if !slices.ContainsFunc(b.Items[0].Points, func(p string) bool { return strings.Contains(p, "二を英語に") }) {
		t.Errorf("points = %+v", b.Items[0].Points)
	}
	code, out := g.finish(b)
	if code != http.StatusOK || !out.Done || len(out.Results) != 3 {
		t.Fatalf("finish = %d %+v", code, out)
	}
	for _, r := range out.Results {
		if !r.Approved {
			t.Errorf("result = %+v", r)
		}
	}
	if g.key.count != 1 {
		t.Errorf("passkey checks = %d", g.key.count)
	}
	if cs := g.pulls.Creates(); len(cs) != 3 {
		t.Errorf("creates = %+v", cs)
	}
	sc, err := g.s.Groups.Screen(bg, g.gid)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range sc.Items {
		if it.State == string(review.GroupWaiting) {
			t.Errorf("item %d still waits", it.N)
		}
	}
}

// The TUI excludes an item between begin and finish: finish approves nothing.
func TestGroupChangedAfterBegin(t *testing.T) {
	t.Parallel()
	g := newGroupFixture(t)
	code, b := g.beginGroup(g.gid, 0, g.threeIDs(g.screens())...)
	if code != http.StatusOK || b.Session == "" {
		t.Fatalf("begin = %d %+v", code, b)
	}
	if err := g.s.Groups.Exclude(bg, actor.UserTUI, g.gid, 0, 3); err != nil {
		t.Fatal(err)
	}
	code, out := g.finish(b)
	if code != http.StatusOK || len(out.Results) != 3 {
		t.Fatalf("finish = %d %+v", code, out)
	}
	for _, r := range out.Results {
		if r.Approved || !strings.HasPrefix(r.Message, "承認していません") {
			t.Errorf("result = %+v", r)
		}
	}
	if len(g.ops()) != 0 || len(g.pulls.Creates()) != 0 {
		t.Error("approved")
	}
}

// The guards keep a request without the cookie, of another Origin or another CSRF token
// from excluding or discarding anything; the page's own excludes both items of the label,
// drops the challenge in progress, restores them, and discards the group.
func TestGroupExcludeAndDiscard(t *testing.T) {
	t.Parallel()
	g := newGroupFixture(t)
	ids := g.threeIDs(g.screens())
	ex := map[string]any{"scope": "", "group": g.gid, "n": 1, "on": true, "rev": 0}
	dc := map[string]any{"scope": "", "group": g.gid, "rev": 0}
	bare := &http.Client{Timeout: time.Minute}
	for _, path := range []string{"/api/groups/exclude", "/api/groups/discard"} {
		body := ex
		if strings.HasSuffix(path, "discard") {
			body = dc
		}
		raw, _ := json.Marshal(body)
		for name, tc := range map[string]struct {
			hc   *http.Client
			edit func(*http.Request)
		}{
			"no cookie":    {bare, nil},
			"other origin": {g.hc, func(r *http.Request) { r.Header.Set("Origin", "http://localhost:1") }},
			"other csrf":   {g.hc, func(r *http.Request) { r.Header.Set("X-Yugao-CSRF", "x") }},
			"no csrf":      {g.hc, func(r *http.Request) { r.Header.Del("X-Yugao-CSRF") }},
		} {
			var edit []func(*http.Request)
			if tc.edit != nil {
				edit = append(edit, tc.edit)
			}
			if code, b := g.req(tc.hc, g.srv, http.MethodPost, path, raw, edit...); code != http.StatusForbidden {
				t.Errorf("%s %s = %d %s", path, name, code, b)
			}
		}
		if code, _ := g.req(g.hc, g.srv, http.MethodGet, path, nil); code != http.StatusMethodNotAllowed {
			t.Errorf("GET %s = %d", path, code)
		}
	}
	if rev, listed, excluded := g.groupRow(); rev != 0 || !listed || len(excluded) != 0 {
		t.Fatalf("guarded requests changed the group: rev %d listed %v excluded %v", rev, listed, excluded)
	}
	// A challenge of the group in progress.
	code, b := g.beginGroup(g.gid, 0, ids...)
	if code != http.StatusOK || b.Session == "" {
		t.Fatalf("begin = %d %+v", code, b)
	}
	// The page's own exclude: both of req-7 go, their screens are chosen alone again.
	code, raw := g.post("/api/groups/exclude", ex)
	if code != http.StatusOK {
		t.Fatalf("exclude = %d %s", code, raw)
	}
	var after screensJSON
	if err := json.Unmarshal(raw, &after); err != nil {
		t.Fatal(err)
	}
	if screenOf(t, after, g.change).GroupID != "" || screenOf(t, after, g.y).GroupID != "" ||
		screenOf(t, after, g.w).GroupID != g.gid || len(after.Groups) != 1 || !slices.Equal(after.Groups[0].Approvable, []int{3}) {
		t.Errorf("after exclude: %+v %+v", after.Groups, after.Screens)
	}
	if rev, _, excluded := g.groupRow(); rev != 1 || !slices.Equal(excluded, []int{1, 2}) {
		t.Errorf("after exclude: rev %d excluded %v", rev, excluded)
	}
	// The challenge was dropped.
	if code, out := g.finish(b); code != http.StatusBadRequest || out.Error != ja(msgNoSession) {
		t.Errorf("finish after exclude = %d %+v", code, out)
	}
	// An old rev is refused, changing nothing.
	if code, raw := g.post("/api/groups/exclude", map[string]any{"group": g.gid, "n": 1, "on": false, "rev": 0}); code != http.StatusConflict {
		t.Errorf("old rev = %d %s", code, raw)
	}
	// Restored: both back, waiting in the group.
	if code, raw := g.post("/api/groups/exclude", map[string]any{"group": g.gid, "n": 2, "on": false, "rev": 1}); code != http.StatusOK {
		t.Fatalf("restore = %d %s", code, raw)
	}
	if rev, _, excluded := g.groupRow(); rev != 2 || len(excluded) != 0 {
		t.Errorf("after restore: rev %d excluded %v", rev, excluded)
	}
	// Discarded at an old rev: refused. At its rev: the group is listed no more, its
	// screens are chosen alone.
	if code, raw := g.post("/api/groups/discard", map[string]any{"group": g.gid, "rev": 1}); code != http.StatusConflict {
		t.Errorf("discard at an old rev = %d %s", code, raw)
	}
	code, raw = g.post("/api/groups/discard", map[string]any{"group": g.gid, "rev": 2})
	if code != http.StatusOK {
		t.Fatalf("discard = %d %s", code, raw)
	}
	after = screensJSON{}
	if err := json.Unmarshal(raw, &after); err != nil {
		t.Fatal(err)
	}
	if len(after.Groups) != 0 || screenOf(t, after, g.change).GroupID != "" {
		t.Errorf("after discard: %+v", after.Groups)
	}
	if _, listed, _ := g.groupRow(); listed {
		t.Error("the discarded group is listed")
	}
	if len(g.ops()) != 0 {
		t.Error("approved")
	}
}

// The TUI excludes items after the page read the list: the next read of the list has the
// group's new rev and the excluded screens out of it, without making the screens again,
// and the page's exclude at the new rev goes through.
func TestGroupReadAgainWithList(t *testing.T) {
	t.Parallel()
	g := newGroupFixture(t)
	before := g.screens()
	if err := g.s.Groups.Exclude(bg, actor.UserTUI, g.gid, 0, 1); err != nil {
		t.Fatal(err)
	}
	after := g.screens()
	if len(after.Groups) != 1 || after.Groups[0].Rev != 1 || !slices.Equal(after.Groups[0].Approvable, []int{3}) {
		t.Fatalf("groups = %+v", after.Groups)
	}
	if screenOf(t, after, g.change).GroupID != "" || screenOf(t, after, g.y).GroupID != "" || screenOf(t, after, g.w).GroupID != g.gid {
		t.Errorf("screens = %+v", after.Screens)
	}
	// The same screens (their ids), not made again.
	if screenOf(t, after, g.change).ID != screenOf(t, before, g.change).ID {
		t.Error("the screens were made again")
	}
	if code, raw := g.post("/api/groups/exclude", map[string]any{"group": g.gid, "n": 1, "on": false, "rev": 1}); code != http.StatusOK {
		t.Errorf("restore at the new rev = %d %s", code, raw)
	}
}

// A request of a group not of the list, or not of its form, changes nothing.
func TestGroupExcludeRefusesUnknown(t *testing.T) {
	t.Parallel()
	g := newGroupFixture(t)
	g.screens()
	for name, body := range map[string]map[string]any{
		"other group":   {"group": "grp_01HZZZZZZZZZZZZZZZZZZZZZZZ", "n": 1, "on": true, "rev": 0},
		"bad id":        {"group": "x/../y", "n": 1, "on": true, "rev": 0},
		"n 0":           {"group": g.gid, "n": 0, "on": true, "rev": 0},
		"n 11":          {"group": g.gid, "n": 11, "on": true, "rev": 0},
		"other scope":   {"scope": "octo/hello", "group": g.gid, "n": 1, "on": true, "rev": 0},
		"unknown field": {"group": g.gid, "n": 1, "on": true, "rev": 0, "by": "agent:cli"},
	} {
		g.now.add(time.Second) // past the rate of changes
		if code, raw := g.post("/api/groups/exclude", body); code == http.StatusOK {
			t.Errorf("%s = %d %s", name, code, raw)
		}
	}
	if rev, _, excluded := g.groupRow(); rev != 0 || len(excluded) != 0 {
		t.Errorf("changed: rev %d excluded %v", rev, excluded)
	}
}

// A screen put in a group after the page read the list is begun alone, but its approval is
// refused (ErrInGroup) with words that send the user to the group.
func TestAloneRefusedInGroup(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	id := f.approvable(readmodel.ScreenPublish)
	if _, err := f.s.Review.GroupApprovals(bg, actor.Actor("agent:mcp:claude"), app.GroupInput{Items: []review.GroupItemIn{
		{Change: f.change, Kind: readmodel.ScreenPublish}}}); err != nil {
		t.Fatal(err)
	}
	code, b := f.begin(id)
	if code != http.StatusOK || b.Session == "" {
		t.Fatalf("begin = %d %+v", code, b)
	}
	code, out := f.finish(b)
	if code != http.StatusOK || len(out.Results) != 1 || out.Results[0].Approved ||
		!strings.HasPrefix(out.Results[0].Message, "承認していません: "+ja(msgInGroup)) {
		t.Fatalf("finish = %d %+v", code, out)
	}
	if len(f.ops()) != 0 {
		t.Error("approved")
	}
}

// The page draws the rationale with textContent only, in a frame naming its writer and
// saying it is not checked, and leaves a waiting screen out of those to choose.
func TestPageDrawsRationaleAsText(t *testing.T) {
	t.Parallel()
	js, err := assets.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(js)
	for _, want := range []string{`t("rationale_head", g.created_by)`, `"/api/groups/exclude"`, `"/api/groups/discard"`,
		`if (sc.group_id || !laneOK(sc.lane)) continue;`, `group: g.id, rev: g.rev`} {
		if !strings.Contains(src, want) {
			t.Errorf("the page has no %s", want)
		}
	}
	if strings.Contains(src, "innerHTML") || strings.Contains(src, "insertAdjacentHTML") || strings.Contains(src, "outerHTML") {
		t.Error("the page draws text as HTML")
	}
}
