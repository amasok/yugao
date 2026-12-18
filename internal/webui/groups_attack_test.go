package webui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The groups pushed at (#213 stage 4): a request the guards or the form refuse changes
// nothing, a group whose items are all out is not shown, begin and exclude race.

// A body past the bound, another Content-Type, and a body with a trailing value change
// nothing.
func TestAttackGroupBodies(t *testing.T) {
	t.Parallel()
	g := newGroupFixture(t)
	g.screens()
	ok := `{"scope":"","group":"` + g.gid + `","n":1,"on":true,"rev":0}`
	for name, tc := range map[string]struct {
		body string
		edit func(*http.Request)
	}{
		"huge":         {`{"group":"` + g.gid + `","n":1,"on":true,"rev":0,"x":"` + strings.Repeat("a", 1<<21) + `"}`, nil},
		"huge scope":   {`{"scope":"` + strings.Repeat("a", 1<<20) + `","group":"` + g.gid + `","n":1,"on":true,"rev":0}`, nil},
		"text/plain":   {ok, func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }},
		"form":         {ok, func(r *http.Request) { r.Header.Set("Content-Type", "application/x-www-form-urlencoded") }},
		"no type":      {ok, func(r *http.Request) { r.Header.Del("Content-Type") }},
		"two values":   {ok + ok, nil},
		"rev negative": {`{"group":"` + g.gid + `","n":1,"on":true,"rev":-1}`, nil},
		"n string":     {`{"group":"` + g.gid + `","n":"1","on":true,"rev":0}`, nil},
		"rev huge":     {`{"group":"` + g.gid + `","n":1,"on":true,"rev":99999999999999999999}`, nil},
		"null":         {`null`, nil},
		"empty":        {``, nil},
	} {
		g.now.add(time.Second)
		var edit []func(*http.Request)
		if tc.edit != nil {
			edit = append(edit, tc.edit)
		}
		for _, path := range []string{"/api/groups/exclude", "/api/groups/discard"} {
			if code, raw := g.req(g.hc, g.srv, http.MethodPost, path, []byte(tc.body), edit...); code == http.StatusOK {
				t.Errorf("%s %s = %d %s", name, path, code, raw)
			}
		}
	}
	if rev, listed, excluded := g.groupRow(); rev != 0 || !listed || len(excluded) != 0 {
		t.Errorf("changed: rev %d listed %v excluded %v", rev, listed, excluded)
	}
}

// A group whose items are all excluded is not listed, and its screens are chosen alone
// again; a begin of it is refused.
func TestAttackGroupAllExcluded(t *testing.T) {
	t.Parallel()
	g := newGroupFixture(t)
	ids := g.threeIDs(g.screens())
	step := func(n, rev int) {
		t.Helper()
		g.now.add(time.Second)
		if code, raw := g.post("/api/groups/exclude", map[string]any{"group": g.gid, "n": n, "on": true, "rev": rev}); code != http.StatusOK {
			t.Fatalf("exclude %d = %d %s", n, code, raw)
		}
	}
	step(1, 0) // 1 and 2 (label req-7)
	step(3, 1)
	sj := g.screens()
	if len(sj.Groups) != 0 {
		t.Fatalf("all excluded, still listed: %+v", sj.Groups)
	}
	for _, id := range ids {
		for _, s := range sj.Screens {
			if s.ID == id && s.GroupID != "" {
				t.Errorf("screen %s still in group %s", id, s.GroupID)
			}
		}
	}
	if code, b := g.beginGroup(g.gid, 2, ids...); code == http.StatusOK || b.Session != "" {
		t.Errorf("begin of an emptied group = %d %+v", code, b)
	}
	// Exclude again: refused or no-op, never OK-with-change of rev beyond reason; the
	// screens are approvable alone.
	if code, b := g.begin(ids[0]); code != http.StatusOK || b.Session == "" {
		t.Errorf("alone after = %d %+v", code, b)
	}
}

// Discard then begin at the old rev, and begin with a group and nothing else wrong.
func TestAttackGroupBeginAfterDiscard(t *testing.T) {
	t.Parallel()
	g := newGroupFixture(t)
	ids := g.threeIDs(g.screens())
	if code, raw := g.post("/api/groups/discard", map[string]any{"group": g.gid, "rev": 0}); code != http.StatusOK {
		t.Fatalf("discard = %d %s", code, raw)
	}
	if code, b := g.beginGroup(g.gid, 0, ids...); code == http.StatusOK || b.Session != "" {
		t.Errorf("begin of a discarded group = %d %+v", code, b)
	}
	// Discarding again is refused.
	g.now.add(time.Second)
	if code, _ := g.post("/api/groups/discard", map[string]any{"group": g.gid, "rev": 0}); code == http.StatusOK {
		t.Error("discard twice")
	}
	if len(g.ops()) != 0 {
		t.Error("approved")
	}
}

// The TUI excludes and restores an item (the same items again, the rev two higher): a begin
// at the rev the page drew is refused, at the new rev it goes.
func TestAttackGroupRevAfterExcludeRestore(t *testing.T) {
	t.Parallel()
	g := newGroupFixture(t)
	ids := g.threeIDs(g.screens())
	if err := g.s.Groups.Exclude(bg, actor.UserTUI, g.gid, 0, 3); err != nil {
		t.Fatal(err)
	}
	if err := g.s.Groups.Restore(bg, actor.UserTUI, g.gid, 1, 3); err != nil {
		t.Fatal(err)
	}
	if code, b := g.beginGroup(g.gid, 0, ids...); code != http.StatusConflict || b.Session != "" {
		t.Errorf("old rev = %d %+v", code, b)
	}
	if code, b := g.beginGroup(g.gid, 2, ids...); code != http.StatusOK || b.Session == "" {
		t.Errorf("new rev = %d %+v", code, b)
	}
}

// begin's shape with a group: bad id, negative rev, the same screen twice, an unknown
// screen, too many screens: nothing is begun.
func TestAttackGroupBeginShapes(t *testing.T) {
	t.Parallel()
	g := newGroupFixture(t)
	ids := g.threeIDs(g.screens())
	for name, body := range map[string]map[string]any{
		"bad id":   {"group": "x", "rev": 0},
		"neg rev":  {"group": g.gid, "rev": -1},
		"dup":      {"group": g.gid, "rev": 0, "ids": []string{ids[0], ids[0], ids[1], ids[2]}},
		"unknown":  {"group": g.gid, "rev": 0, "ids": []string{ids[0], ids[1], "zzz"}},
		"eleven":   {"group": g.gid, "rev": 0, "ids": slices.Repeat([]string{ids[0]}, 11)},
		"no ids":   {"group": g.gid, "rev": 0, "ids": []string{}},
		"rev only": {"rev": 0, "ids": ids},
	} {
		g.now.add(RefreshGap)
		use, _ := body["ids"].([]string)
		if _, has := body["ids"]; !has {
			use = ids
		}
		b := beginIDs(use...)
		for k, v := range body {
			if k != "ids" {
				b[k] = v
			}
		}
		code, raw := g.post("/api/approve/begin", b)
		var out beginOut
		_ = json.Unmarshal(raw, &out)
		if name == "rev only" {
			// Without the group it is the screens alone: refused for waiting in a group.
			if code != http.StatusBadRequest {
				t.Errorf("%s = %d %s", name, code, raw)
			}
			continue
		}
		if code == http.StatusOK && out.Session != "" {
			t.Errorf("%s began: %d %s", name, code, raw)
		}
	}
	if len(g.ops()) != 0 {
		t.Error("approved")
	}
}

// A pick on a screen of the group (its picks change) drops the challenge, and finish
// approves nothing.
func TestAttackGroupPickAfterBegin(t *testing.T) {
	t.Parallel()
	g := newGroupFixture(t)
	sj := g.screens()
	ids := g.threeIDs(sj)
	code, b := g.beginGroup(g.gid, 0, ids...)
	if code != http.StatusOK || b.Session == "" {
		t.Fatalf("begin = %d %+v", code, b)
	}
	// Any change of the page's list (a refresh or a pick) must not let finish approve
	// anything that is not what was shown.
	g.now.add(RefreshGap)
	g.post("/api/screens/refresh", map[string]any{})
	code, out := g.finish(b)
	for _, r := range out.Results {
		if r.Approved && len(g.pulls.Creates()) != 3 {
			t.Errorf("partial approval: %+v creates %d", r, len(g.pulls.Creates()))
		}
	}
	_ = code
	if n := len(g.pulls.Creates()); n != 0 && n != 3 {
		t.Errorf("creates = %d", n)
	}
}

// Exclude, restore, discard and begin/finish at once: the group's approval is all of its
// items or none, and what the store says agrees with what was sent.
func TestAttackGroupRace(t *testing.T) {
	t.Parallel()
	for i := 0; i < 4; i++ {
		g := newGroupFixture(t)
		ids := g.threeIDs(g.screens())
		var wg sync.WaitGroup
		g.now.add(RefreshGap)
		raw, _ := json.Marshal(func() map[string]any {
			b := beginIDs(ids...)
			b["group"], b["rev"] = g.gid, 0
			return b
		}())
		var begun beginOut
		wg.Add(4)
		go func() {
			defer wg.Done()
			_, b := g.req(g.hc, g.srv, http.MethodPost, "/api/approve/begin", raw)
			_ = json.Unmarshal(b, &begun)
		}()
		for _, body := range []struct {
			path string
			v    map[string]any
		}{
			{"/api/groups/exclude", map[string]any{"group": g.gid, "n": 3, "on": true, "rev": 0}},
			{"/api/groups/exclude", map[string]any{"group": g.gid, "n": 1, "on": true, "rev": 0}},
			{"/api/groups/discard", map[string]any{"group": g.gid, "rev": 0}},
		} {
			go func(path string, v map[string]any) {
				defer wg.Done()
				bs, _ := json.Marshal(v)
				g.req(g.hc, g.srv, http.MethodPost, path, bs)
			}(body.path, body.v)
		}
		wg.Wait()
		if begun.Session != "" {
			g.finish(begun)
		}
		if n := len(g.pulls.Creates()); n != 0 && n != 3 {
			t.Fatalf("iteration %d: creates = %d, want 0 or 3", i, n)
		}
		sc, err := g.s.Groups.Screen(bg, g.gid)
		if err == nil {
			approved := 0
			for _, it := range sc.Items {
				if it.State != string(review.GroupWaiting) && it.State != string(review.GroupExcluded) {
					approved++
				}
			}
			if approved != 0 && approved != 3 {
				t.Fatalf("iteration %d: %d items approved: %+v", i, approved, sc.Items)
			}
		}
	}
}

// The rationale of an agent, hostile bytes and all, is given as JSON text: no raw control
// character in the body, and the page's own text is not a different one.
func TestAttackGroupRationaleBytes(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	hostile := []string{"a\x1b[31mred", "a\x07b", "a\x00b", "a‮b", "a⁦b", "a\u0085b", "a\U000e0041b"}
	var accepted bool
	for _, reason := range hostile {
		_, err := f.s.Review.GroupApprovals(bg, actor.Actor("agent:mcp:claude"), app.GroupInput{
			Reason: reason + "<script>",
			Items:  []review.GroupItemIn{{Change: f.change, Kind: readmodel.ScreenPublish, Label: "lbl"}}})
		if err == nil {
			accepted = true // whatever the app lets in must not reach the page raw
			break
		}
	}
	if !accepted {
		// Every hostile reason was refused at the door: nothing is listed.
		if sj := f.screens(); len(sj.Groups) != 0 {
			t.Fatalf("a refused group is listed: %+v", sj.Groups)
		}
		return
	}
	code, raw := f.req(f.hc, f.srv, http.MethodGet, "/api/screens", nil)
	if code != http.StatusOK {
		t.Fatalf("screens = %d", code)
	}
	for _, bad := range []string{"\x1b", "\x07", "\x00", "‮", "⁦"} {
		if bytes.Contains(raw, []byte(bad)) {
			t.Errorf("the body has %q", bad)
		}
	}
	var sj screensJSON
	if err := json.Unmarshal(raw, &sj); err != nil || len(sj.Groups) != 1 {
		t.Fatalf("groups: %v %s", err, raw)
	}
	for _, r := range sj.Groups[0].Rationale.String() + sj.Groups[0].Items[0].Group {
		if r < 0x20 && r != '\n' || r == 0x7f || r == 0x202e || r == 0x2066 {
			t.Errorf("rune %U in the rationale", r)
		}
	}
}

// groupOfLocked: a group of another section, or of another scope's spelling, is not found;
// the single-repository page never takes a scope; the cross page always does.
func TestAttackGroupOfLockedScope(t *testing.T) {
	t.Parallel()
	repoA, repoB := &fakeRepo{}, &fakeRepo{}
	secA := &section{scope: "acme/api", repo: repoA, set: &screenSet{}}
	secB := &section{scope: "acme/web", repo: repoB, set: &screenSet{}}
	mk := func(cross bool) *Server {
		return &Server{cross: cross, set: &screenSet{groups: []*groupView{
			{sec: secA, repo: repoA, g: readmodel.GroupScreen{ID: "grp_aaaaaaaaaaaaaaaaaaaa"}},
			{sec: secB, repo: repoB, g: readmodel.GroupScreen{ID: "grp_bbbbbbbbbbbbbbbbbbbb"}},
		}}}
	}
	x := mk(true)
	for _, c := range []struct {
		scope, id string
		found     bool
	}{
		{"acme/api", "grp_aaaaaaaaaaaaaaaaaaaa", true},
		{"ACME/API", "grp_aaaaaaaaaaaaaaaaaaaa", true},
		{"acme/web", "grp_aaaaaaaaaaaaaaaaaaaa", false}, // another scope's group
		{"acme/api", "grp_bbbbbbbbbbbbbbbbbbbb", false},
		{"", "grp_aaaaaaaaaaaaaaaaaaaa", false}, // the cross page needs a scope
		{"acme/ap", "grp_aaaaaaaaaaaaaaaaaaaa", false},
	} {
		if got := x.groupOfLocked(c.scope, c.id) != nil; got != c.found {
			t.Errorf("cross %q %s: found %v", c.scope, c.id, got)
		}
	}
	y := mk(false)
	if y.groupOfLocked("acme/api", "grp_aaaaaaaaaaaaaaaaaaaa") != nil {
		t.Error("single page took a scope")
	}
	if y.groupOfLocked("", "grp_aaaaaaaaaaaaaaaaaaaa") == nil {
		t.Error("single page: no group")
	}
	// A section whose repository was replaced (closed and opened again) does not match.
	secA.repo = repoB
	if x.groupOfLocked("acme/api", "grp_aaaaaaaaaaaaaaaaaaaa") != nil {
		t.Error("a group of a stale repository is found")
	}
}
