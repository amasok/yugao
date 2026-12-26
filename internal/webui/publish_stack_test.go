package webui

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Several layers published by one approval in the browser (openspec/changes/archive/2026-12-25-stacked-prs
// design-tui.md 6 章), through the real store and git and the fake GitHub.

type layersWeb struct {
	*fixture
	hub *fakegithub.StackMakes
	ids []string // the changes: feat/x (into main) and feat/y on it
}

func layeredWeb(t *testing.T, opts ...func(*Options)) *layersWeb {
	t.Helper()
	f := &layersWeb{fixture: newFixtureOf(t, nil, opts...)}
	f.hub = f.fake.ServeStackMakes(f.pulls)
	f.repo.Git("checkout", "-q", "-b", "feat/y", "feat/x")
	f.repo.Write("y.txt", "a\n")
	f.repo.Commit("add y")
	c, err := f.s.Review.StartReview(bg, actor.AgentCLI, app.StartInput{Head: "feat/y", Base: "feat/x", Title: "変更 y"})
	if err != nil {
		t.Fatal(err)
	}
	f.ids = []string{f.change, string(c.ID)}
	f.repo.Git("checkout", "-q", "main")
	f.now.add(RefreshGap)
	if code, body := f.post("/api/screens/refresh", map[string]any{}); code != http.StatusOK {
		t.Fatalf("refresh = %d %s", code, body)
	}
	return f
}

// screen is the screen to publish the topmost layer.
func (f *layersWeb) screen() screenJSON {
	f.t.Helper()
	for _, s := range f.screens().Screens {
		if s.Change == f.ids[1] && s.Screen.Kind == readmodel.ScreenPublish {
			return s
		}
	}
	f.t.Fatalf("no screen: %+v", f.screens())
	return screenJSON{}
}

func (f *layersWeb) beginNow(sc screenJSON) beginOut {
	f.t.Helper()
	f.now.add(RefreshGap)
	_, b, body := f.beginAt(sc.Rev, sc.ID)
	if b.Session == "" {
		f.t.Fatalf("begin = %s", body)
	}
	return b
}

// The page has each layer whole; what is picked of one is of that one, and the dialog, what
// is signed and what GitHub is asked for are the same.
func TestPublishLayersInThePage(t *testing.T) {
	t.Parallel()
	f := layeredWeb(t)
	sc := f.screen()
	ps := sc.Screen.Choices.Publish
	if !sc.WebApprovable || ps == nil || len(ps.Layers) != 2 || !ps.Stack || ps.Trunk != "main" || ps.Size != 2 {
		t.Fatalf("screen = %+v", sc)
	}
	for i, h := range []string{"feat/x", "feat/y"} {
		l := ps.Layers[i]
		if l.Change != f.ids[i] || l.Head.String() != h || l.Screen.Push == nil || l.Screen.Push.HeadOID != f.repo.OID(h) || len(l.Screen.Push.Commits) == 0 ||
			len(l.Screen.Sends) < 2 || l.Screen.Sends[1].Text == nil || l.Screen.Choices == nil || l.Screen.Choices.Draft == nil {
			t.Errorf("layer %d = %+v", i+1, l)
		}
	}
	code, out := f.pick(sc.ID, 0, map[string]any{"what": "draft", "on": true, "layer": f.ids[0]})
	if code != http.StatusOK || out.Screen.ApprovalFP == sc.ApprovalFP {
		t.Fatalf("pick = %d %+v", code, out)
	}
	if l := out.Screen.Screen.Choices.Publish.Layers; !*l[0].Screen.Choices.Draft || *l[1].Screen.Choices.Draft {
		t.Errorf("draft picked of the other layer: %+v", l)
	}
	for _, p := range []map[string]any{{"what": "draft", "on": true}, {"what": "draft", "on": true, "layer": "chg_none"}, {"what": "layers", "value": "1"}} {
		if code, _ := f.pick(sc.ID, 1, p); code != http.StatusBadRequest {
			t.Errorf("%v = %d", p, code)
		}
	}
	b := f.beginNow(out.Screen)
	it := b.Items[0]
	if it.Publish == nil || len(it.Publish.Layers) != 2 || !it.Publish.Stack || it.Sends != 4 || it.Draft != nil || !*it.Publish.Layers[0].Screen.Choices.Draft {
		t.Fatalf("begin = %+v", b)
	}
	code, fo := f.finish(b)
	if code != http.StatusOK || !fo.Results[0].Approved || !strings.Contains(fo.Results[0].Message, "送りました (PR #1, #2。GitHub の stack にしました)") {
		t.Fatalf("finish = %d %+v", code, fo)
	}
	prs := f.pulls.List()
	if len(prs) != 2 || prs[0].Head != "feat/x" || prs[1].Base != "feat/x" || !prs[0].Draft || prs[1].Draft {
		t.Errorf("made %+v", prs)
	}
	if asks := f.hub.Asks(); len(asks) != 1 || !slices.Equal(asks[0].Pulls, []int{1, 2}) {
		t.Errorf("stack asked %+v", asks)
	}
}

// Without the stack nothing asks for one.
func TestPublishLayersInThePageWithoutStack(t *testing.T) {
	t.Parallel()
	f := layeredWeb(t)
	code, out := f.pick(f.screen().ID, 0, map[string]any{"what": "stack", "on": false})
	if code != http.StatusOK || out.Screen.Screen.Choices.Publish.Stack {
		t.Fatalf("pick = %d %+v", code, out)
	}
	if _, fo := f.finish(f.beginNow(out.Screen)); !strings.Contains(fo.Results[0].Message, "送りました (PR #1, #2)") {
		t.Errorf("finish = %+v", fo)
	}
	if len(f.pulls.List()) != 2 || len(f.hub.Asks()) != 0 {
		t.Errorf("made %+v, asked %+v", f.pulls.List(), f.hub.Asks())
	}
}

// A layer below that changed since the page drew it is not approved, and one whose content
// is not all shown is not approved in the browser at all.
func TestPublishLayersChangedSinceShown(t *testing.T) {
	t.Parallel()
	f := layeredWeb(t)
	sc := f.screen()
	title := "べつの題"
	if _, err := f.s.Review.UpdateDescription(bg, actor.UserTUI, "", f.ids[0], &title, nil); err != nil {
		t.Fatal(err)
	}
	f.now.add(RefreshGap)
	if _, b, body := f.beginAt(sc.Rev, sc.ID); b.Session != "" || len(b.Excluded) != 1 {
		t.Fatalf("begin = %s", body)
	}
	body := strings.Repeat("長い本文\n", readmodel.MaxApprovalPRBody/8)
	if _, err := f.s.Review.UpdateDescription(bg, actor.UserTUI, "", f.ids[0], nil, &body); err != nil {
		t.Fatal(err)
	}
	f.now.add(RefreshGap)
	f.post("/api/screens/refresh", map[string]any{})
	if sc := f.screen(); sc.WebApprovable || !slices.Contains(sc.WhyNotWeb, ja(tWhyTruncated)) {
		t.Errorf("approvable %v: %q", sc.WebApprovable, sc.WhyNotWeb)
	}
	if len(f.pulls.List()) != 0 {
		t.Error("published")
	}
}

// The page draws every layer whole, and what the dialog's answer has.
func TestPageShowsThePublishStack(t *testing.T) {
	t.Parallel()
	js, err := assets.ReadFile("assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"showPublishStack(body, sc, ps)", "facts(d, sc, x.screen)", "picksBox(sc, x.screen, x.change)", `what: "stack"`, "ps.why",
		"it.publish_stack", "e.publish", `t("rv_pub")`, `t("rv_pub_no_stack")`, "showPublishOne(body, sc, ps)"} {
		if !strings.Contains(string(js), key) {
			t.Errorf("the page does not have %s", key)
		}
	}
}
