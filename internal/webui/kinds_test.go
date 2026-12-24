package webui

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/testenv"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// Every kind of confirmation screen approved over HTTP, begin to finish, on the real use
// cases and the fake GitHub (#357: edit_pr was left out by every begin, because repoOf did
// not know its preview and the time GitHub was read was compared).

// publishedWeb is the fixture with its change published in the browser as pull request #1,
// whose head GitHub has.
func publishedWeb(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.approveKind(readmodel.ScreenPublish)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = f.repo.OID("feat/x") })
	return f
}

// approveKind approves the one approvable screen of kind with the passkey, and gives its
// result.
func (f *fixture) approveKind(kind string) result {
	f.t.Helper()
	return f.approveAt(kind, f.approvable(kind), 0)
}

// approveAt is approveKind for the screen id at the rev of its picks.
func (f *fixture) approveAt(kind, id string, rev int) result {
	f.t.Helper()
	code, b, raw := f.beginAt(rev, id)
	if code != http.StatusOK || b.Session == "" || len(b.Items) != 1 || b.Items[0].Kind != kind || len(b.Excluded) != 0 {
		f.t.Fatalf("begin %s = %d %s", kind, code, raw)
	}
	code, out := f.finish(b)
	if code != http.StatusOK || !out.Done || len(out.Results) != 1 || out.Results[0].Kind != kind || !out.Results[0].Approved {
		f.t.Fatalf("finish %s = %d %+v", kind, code, out)
	}
	return out.Results[0]
}

// sync reads the change's pull request from GitHub, as the TUI does.
func (f *fixture) sync(change string) {
	f.t.Helper()
	if _, err := f.s.Sync.SyncPR(bg, actor.UserTUI, change, app.SyncOptions{Force: true}); err != nil {
		f.t.Fatalf("sync: %v", err)
	}
}

// proposeBody is an agent's proposal of the pull request's body.
func (f *fixture) proposeBody(body string) {
	f.t.Helper()
	if _, err := f.s.Review.UpdateDescription(bg, actor.AgentCLI, "", f.change, nil, &body); err != nil {
		f.t.Fatalf("propose: %v", err)
	}
}

// editWeb is publishedWeb with an agent's rewrite of the body proposed, listed in the
// browser.
func editWeb(t *testing.T) *fixture {
	t.Helper()
	f := publishedWeb(t)
	f.sync(f.change)
	f.proposeBody("a.go の 2 行目\nRefs: #9")
	f.hcRefresh()
	return f
}

// notRewritten checks that no rewrite was queued nor reached GitHub.
func (f *fixture) notRewritten() {
	f.t.Helper()
	for _, o := range f.ops() {
		if o.Kind == "update_pr" {
			f.t.Errorf("queued %+v", o)
		}
	}
	if ups := f.pulls.Updates(); len(ups) != 0 {
		f.t.Errorf("updates = %+v", ups)
	}
}

func TestApproveEveryKind(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		kind string
		run  func(t *testing.T)
	}{
		{readmodel.ScreenPublish, func(t *testing.T) {
			f := newFixture(t)
			if r := f.approveKind(readmodel.ScreenPublish); r.SentState != "sent" || f.createsCount() != 1 {
				t.Errorf("result = %+v, %d created", r, f.createsCount())
			}
		}},
		{readmodel.ScreenRespond, approveRespondWeb},
		{readmodel.ScreenReview, approveReviewWeb},
		{readmodel.ScreenMerge, func(t *testing.T) {
			f, _, _ := mergeableWeb(t)
			if r := f.approveKind(readmodel.ScreenMerge); r.SentState != "sent" || len(f.pulls.Merges()) != 1 {
				t.Errorf("result = %+v, merges %+v", r, f.pulls.Merges())
			}
		}},
		{readmodel.ScreenEdit, func(t *testing.T) {
			f := editWeb(t)
			r := f.approveKind(readmodel.ScreenEdit)
			ups := f.pulls.Updates()
			if r.SentState != "sent" || len(ups) != 1 || ups[0].Title != nil || ups[0].Body == nil ||
				!strings.Contains(*ups[0].Body, "Refs: #9") {
				t.Errorf("result = %+v, updates %+v", r, ups)
			}
		}},
		{readmodel.ScreenLink, approveLinkWeb},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()
			tc.run(t)
		})
	}
}

// approveRespondWeb: the agent's draft of an answer to GitHub's thread, picked in the
// browser.
func approveRespondWeb(t *testing.T) {
	f := publishedWeb(t)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Threads = append(r.Threads, fakegithub.Thread{Path: "a.go", Line: 2,
			Comments: []fakegithub.Comment{{Author: "rev", Association: "MEMBER", Body: "2 のほうがよい"}}})
	})
	f.sync(f.change)
	if _, err := f.s.Review.HandOff(bg, actor.UserTUI, f.change); err != nil {
		t.Fatal(err)
	}
	ths, err := f.s.Query.Threads(bg, actor.UserTUI, f.change, app.ThreadFilter{State: "all", Origin: "github"})
	if err != nil || len(ths) != 1 {
		t.Fatalf("threads = %+v, %v", ths, err)
	}
	if _, err := f.s.Review.DraftReply(bg, actor.AgentCLI, ths[0].ID, "このままにします"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.s.Review.RequestReview(bg, actor.AgentCLI, "", f.change, "答えました"); err != nil {
		t.Fatal(err)
	}
	r := f.approvePicked(readmodel.ScreenRespond, app.KeyReply+ths[0].ID)
	if ws := f.pulls.Writes(); r.SentState != "sent" || len(ws) != 1 {
		t.Errorf("result = %+v, writes %+v", r, ws)
	}
}

// approvePicked approves the screen of kind with its row key picked in the browser.
func (f *fixture) approvePicked(kind, key string) result {
	f.t.Helper()
	f.hcRefresh()
	id := ""
	for _, s := range f.screens().Screens {
		if s.Screen.Kind == kind {
			id = s.ID
		}
	}
	code, out := f.pick(id, 0, map[string]any{"what": app.PickItem, "key": key, "on": true})
	if code != http.StatusOK || !out.Screen.WebApprovable {
		f.t.Fatalf("pick %s of %s = %d %+v", key, kind, code, out)
	}
	return f.approveAt(kind, id, out.Screen.Rev)
}

// approveReviewWeb: the agent's line comment on another person's pull request #2, picked in
// the browser.
func approveReviewWeb(t *testing.T) {
	f := newFixture(t)
	other := filepath.Join(t.TempDir(), "other")
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("clone", "-q", "-b", "main", f.bare, other)
	if err := os.WriteFile(filepath.Join(other, "b.go"), []byte("parser\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("-C", other, "add", "b.go")
	git("-C", other, "-c", "user.name=octocat", "-c", "user.email=octocat@example.invalid", "commit", "-q", "-m", "Fix parser")
	git("-C", other, "push", "-q", f.bare, "HEAD:refs/pull/2/head")
	f.pulls.Add(fakegithub.PR{Number: 2, Head: "fix", Base: "main", Title: "Fix parser", Body: "直しました",
		AuthorID: "U_octocat", AuthorLogin: "octocat", Cross: true})
	f.pulls.EditReview(2, func(r *fakegithub.ReviewData) {
		r.HeadOID, r.BaseOID, r.HeadRepo = git("-C", other, "rev-parse", "HEAD"), f.repo.OID("main"), "octocat/hello"
		r.AuthorAssociation = "CONTRIBUTOR"
		r.ChangedFiles, r.Additions, r.Commits = 1, 1, 1
	})
	c, _, err := f.s.Sync.StartTheirs(bg, actor.UserTUI, "", 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	id := string(c.ID)
	if _, err := f.s.Review.AddComment(bg, actor.UserTUI, app.CommentInput{Change: id, Body: "読んで"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Review.HandOff(bg, actor.UserTUI, id); err != nil {
		t.Fatal(err)
	}
	th, _, err := f.s.Review.DraftReplyAt(bg, actor.AgentCLI, app.DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: "名前が分かりにくい"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.s.Review.RequestReview(bg, actor.AgentCLI, "", id, "読みました"); err != nil {
		t.Fatal(err)
	}
	r := f.approvePicked(readmodel.ScreenReview, "line:"+string(th.ID))
	if ws := f.pulls.ReviewWrites(); r.SentState != "sent" || len(ws) != 1 || ws[0].Op != "SubmitReview" {
		t.Errorf("result = %+v, writes %+v", r, ws)
	}
}

// approveLinkWeb: an agent's proposal of linking feat/z to the user's own pull request #3,
// in the repository the user registered.
func approveLinkWeb(t *testing.T) {
	e := testenv.New(t)
	f := newFixtureOf(t, []wire.Option{wire.WithEnv(e)})
	fo, err := workspace.New(xdg.ConfigDir(e), filepath.Dir(f.repo.Dir))
	if err != nil {
		t.Fatal(err)
	}
	if err := fo.Add([]workspace.Repo{{Name: filepath.Base(f.repo.Dir), GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}
	f.approveKind(readmodel.ScreenPublish) // the user's approval makes the key the agent's start needs
	f.repo.Git("checkout", "-q", "main")
	head := f.repo.Feature("feat/z", "z.go", "z\n")
	f.pulls.Add(fakegithub.PR{Number: 3, Head: "feat/z", Base: "main", Title: "Fix cache"})
	f.pulls.EditReview(3, func(r *fakegithub.ReviewData) {
		r.HeadOID, r.BaseOID, r.HeadRepo, r.Commits = head, f.repo.OID("main"), "octo/hello", 1
	})
	m, err := wire.OpenMCP(bg, f.repo.Dir, wire.WithEnv(e), wire.WithGitHubClient(func(context.Context) (*github.Client, error) {
		return github.New("gho_test", github.WithEndpoint(f.fake.URL+"/graphql"), github.WithHTTPClient(f.fake.Client()))
	}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	c, _, err := m.Sync.StartTheirs(bg, actor.AgentMCP("claude"), "", 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.hcRefresh()
	r := f.approveKind(readmodel.ScreenLink)
	ov, err := f.s.Query.Overview(bg, actor.UserTUI, string(c.ID))
	if err != nil {
		t.Fatal(err)
	}
	if r.SentState != "" || ov.PRNumber != 3 || ov.State != string(review.StatePublished) {
		t.Errorf("result = %+v, change %s #%d", r, ov.State, ov.PRNumber)
	}
}

// otherText changes the pull request's body on GitHub, as another person does.
func (f *fixture) otherText() {
	f.pulls.SetText(1, "二を英語に", "ほかの人が書き換えた")
}

// A rewrite whose proposal or whose text on GitHub changed before begin is left out.
// Nothing is queued nor sent.
func TestEditChangedBeforeBegin(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(f *fixture){
		"proposal": func(f *fixture) { f.proposeBody("a.go の 2 行目\nRefs: #10") },
		"github":   (*fixture).otherText,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := editWeb(t)
			id := f.approvable(readmodel.ScreenEdit)
			change(f)
			code, b := f.begin(id)
			if code != http.StatusOK || b.Session != "" || len(b.Items) != 0 || len(b.Excluded) != 1 || b.Excluded[0].Message != ja(msgChanged) {
				t.Errorf("begin = %d %+v", code, b)
			}
			f.notRewritten()
		})
	}
}

// begunEdit is editWeb with the approval of the rewrite begun.
func begunEdit(t *testing.T) (*fixture, beginOut) {
	t.Helper()
	f := editWeb(t)
	code, b := f.begin(f.approvable(readmodel.ScreenEdit))
	if code != http.StatusOK || b.Session == "" || len(b.Items) != 1 {
		t.Fatalf("begin = %d %+v", code, b)
	}
	return f, b
}

// The proposal changed between begin and finish: not approved, nothing queued nor sent.
func TestEditProposalChangedAfterBegin(t *testing.T) {
	t.Parallel()
	f, b := begunEdit(t)
	f.proposeBody("a.go の 2 行目\nRefs: #10")
	code, out := f.finish(b)
	if code != http.StatusOK || len(out.Results) != 1 || out.Results[0].Approved ||
		out.Results[0].Message != tNotApproved.F(i18n.Ja, ja(msgChanged)) {
		t.Errorf("finish = %d %+v", code, out)
	}
	f.notRewritten()
}

// Only GitHub's text changed between begin and finish: the approval stands, as the TUI's
// (neither reads GitHub again), and the send reads GitHub first and stops, writing
// nothing. The operation stops in the same state and words as one approved in the TUI.
func TestEditGitHubChangedAfterBeginStopsTheSend(t *testing.T) {
	t.Parallel()
	stopped := func(t *testing.T, f *fixture) (state, message string) {
		t.Helper()
		if ups := f.pulls.Updates(); len(ups) != 0 {
			t.Errorf("updates = %+v", ups)
		}
		for _, o := range f.ops() {
			if o.Kind == "update_pr" {
				return o.State, o.Message.String()
			}
		}
		t.Fatalf("no update_pr in %+v", f.ops())
		return "", ""
	}

	f, b := begunEdit(t)
	f.otherText()
	code, out := f.finish(b)
	if code != http.StatusOK || len(out.Results) != 1 || !out.Results[0].Approved || out.Results[0].SentState != "stopped" {
		t.Fatalf("finish = %d %+v", code, out)
	}
	state, message := stopped(t, f)

	f = editWeb(t)
	pv, err := f.s.Publish.PrepareEdit(bg, actor.UserTUI, f.change)
	if err != nil {
		t.Fatal(err)
	}
	f.otherText()
	if _, err := f.s.Publish.ApproveEdit(bg, actor.UserTUI, pv); err != nil {
		t.Fatal(err)
	}
	res, err := f.s.Publish.Send(bg)
	if err != nil || res.Stopped == "" {
		t.Fatalf("send = %+v, %v", res, err)
	}
	if s, m := stopped(t, f); s != "held" || s != state || m == "" || m != message {
		t.Errorf("the TUI's stops %s %q, the browser's %s %q", s, m, state, message)
	}
	// The page's result ends with the TUI's words.
	if want := tSendStopped.F(i18n.Ja, res.Stopped); !strings.HasSuffix(out.Results[0].Message, want) {
		t.Errorf("result = %q, the TUI's send says %q", out.Results[0].Message, want)
	}
}

// begin compares all of a rewrite's screen but when GitHub was read (#357): with the same
// fingerprint, any other value changed leaves it out. Another kind's time is compared.
func TestEditScreenComparedButItsReadTime(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 25, 1, 2, 3, 4, time.UTC)
	base := func(in *app.WebScreenIn) {
		in.Screen.PRNumber = 3
		in.Screen.Warnings = []termsafe.Text{"w"}
		in.Screen.Sends = []readmodel.ApprovalSend{{Op: "update_pr", Author: "agent:cli", Edit: &readmodel.ApprovalEdit{SetTitle: true, SetBody: true,
			Before: &readmodel.ApprovalText{Title: "t0", Body: "b0"}, After: &readmodel.ApprovalText{Title: "t1", Body: "b1"}}}}
		in.Screen.GitHub = &readmodel.WebGitHub{PRNodeID: "PR_1", ReadAt: &at, BodyDiff: []readmodel.EditLine{{Op: "-", Text: "b0"}, {Op: "+", Text: "b1"}}}
		in.LastApproval = "apr_1"
	}
	later := func(in *app.WebScreenIn) { in.Screen.GitHub.ReadAt = new(at.Add(time.Minute)) }
	for _, tc := range []struct {
		name  string
		alter func(in *app.WebScreenIn)
		other bool // a publish_pr screen, not edit_pr
		same  bool
	}{
		{name: "nothing", alter: func(*app.WebScreenIn) {}, same: true},
		{name: "read time", alter: later, same: true},
		{name: "read time of another kind", alter: later, other: true},
		{name: "title", alter: func(in *app.WebScreenIn) { in.Screen.Sends[0].Edit.After.Title = "x" }},
		{name: "body", alter: func(in *app.WebScreenIn) { in.Screen.Sends[0].Edit.After.Body = "x" }},
		{name: "GitHub's title", alter: func(in *app.WebScreenIn) { in.Screen.Sends[0].Edit.Before.Title = "x" }},
		{name: "GitHub's body", alter: func(in *app.WebScreenIn) { in.Screen.Sends[0].Edit.Before.Body = "x" }},
		{name: "proposal's writer", alter: func(in *app.WebScreenIn) { in.Screen.Sends[0].Author = "agent:mcp:x" }},
		{name: "diff", alter: func(in *app.WebScreenIn) { in.Screen.GitHub.BodyDiff[1].Text = "x" }},
		{name: "warnings", alter: func(in *app.WebScreenIn) { in.Screen.Warnings = nil }},
		{name: "last approval", alter: func(in *app.WebScreenIn) { in.LastApproval = "apr_2" }},
		{name: "pull request's id", alter: func(in *app.WebScreenIn) { in.Screen.GitHub.PRNodeID = "PR_2" }},
		{name: "pull request's number", alter: func(in *app.WebScreenIn) { in.Screen.PRNumber = 4 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cf := newCross(t)
			pub := cf.api.pub
			pub.edit, pub.alter = !tc.other, base
			cf.open("acme/api")
			sc := cf.screenOf("acme/api")
			// The page is still told when GitHub was read.
			if g := sc.Screen.GitHub; g == nil || g.ReadAt == nil || !g.ReadAt.Equal(at) {
				t.Fatalf("the page's github = %+v", g)
			}
			pub.mu.Lock()
			pub.alter = func(in *app.WebScreenIn) { base(in); tc.alter(in) }
			pub.mu.Unlock()
			_, b := cf.begin(sc.ID)
			if tc.same {
				if b.Session == "" || len(b.Items) != 1 || len(b.Excluded) != 0 {
					t.Errorf("left out: %+v", b)
				}
				return
			}
			if b.Session != "" || len(b.Items) != 0 || len(b.Excluded) != 1 || b.Excluded[0].Message != ja(msgChanged) {
				t.Errorf("begun: %+v", b)
			}
		})
	}
}

// A rewrite in a section is approved with the section's part; one whose own repository is
// not the section's is left out (repoOf names EditPreview's).
func TestEditInASection(t *testing.T) {
	t.Parallel()
	open := func(t *testing.T) (*crossFixture, string) {
		cf := newCross(t)
		cf.api.pub.edit = true
		cf.open("acme/api")
		return cf, cf.screenOf("acme/api").ID
	}
	cf, id := open(t)
	_, b := cf.begin(id)
	if len(b.Items) != 1 || b.Items[0].Kind != readmodel.ScreenEdit {
		t.Fatalf("begin = %+v", b)
	}
	if _, out := cf.finish(b); !resultOf(t, out, "acme/api").Approved || cf.api.pub.approvedN() != 1 {
		t.Errorf("finish = %+v", out)
	}
	// The store sends elsewhere than the section, from the start: only the repositories'
	// comparison can tell (the fingerprint does not move).
	cf = newCross(t)
	cf.api.pub.edit = true
	cf.api.pub.scope = "evil/other"
	cf.open("acme/api")
	_, b = cf.begin(cf.screenOf("acme/api").ID)
	if b.Session != "" || len(b.Items) != 0 || len(b.Excluded) != 1 || b.Excluded[0].Message != ja(msgChanged) {
		t.Errorf("begin of another repository's = %+v", b)
	}
	if cf.api.pub.approvedN() != 0 {
		t.Error("approved")
	}
}

// A group with a rewrite in it is approved whole with one passkey's check.
func TestEditInAGroup(t *testing.T) {
	t.Parallel()
	f := editWeb(t)
	f.repo.Git("checkout", "-q", "main")
	f.repo.Feature("feat/y", "y.go", "y\n")
	y, err := f.s.Review.StartReview(bg, actor.AgentCLI, app.StartInput{Head: "feat/y", Title: "feat/y の題", Body: "本文"})
	if err != nil {
		t.Fatal(err)
	}
	gr, err := f.s.Review.GroupApprovals(bg, actor.AgentMCP("claude"), app.GroupInput{Reason: "2 つです", Items: []review.GroupItemIn{
		{Change: f.change, Kind: readmodel.ScreenEdit}, {Change: string(y.ID), Kind: readmodel.ScreenPublish}}})
	if err != nil {
		t.Fatal(err)
	}
	f.hcRefresh()
	g := &groupFixture{fixture: f, gid: gr.GroupID}
	code, b := g.beginGroup(g.gid, 0, f.approvable(readmodel.ScreenEdit), f.approvable(readmodel.ScreenPublish))
	if code != http.StatusOK || b.Session == "" || len(b.Items) != 2 {
		t.Fatalf("begin = %d %+v", code, b)
	}
	code, out := f.finish(b)
	if code != http.StatusOK || len(out.Results) != 2 || !out.Results[0].Approved || !out.Results[1].Approved {
		t.Fatalf("finish = %d %+v", code, out)
	}
	if len(f.pulls.Updates()) != 1 || f.createsCount() != 2 {
		t.Errorf("updates = %+v, %d created", f.pulls.Updates(), f.createsCount())
	}
}
