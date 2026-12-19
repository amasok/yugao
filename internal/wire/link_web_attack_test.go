package wire

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on link_pr in the browser (#169 d, openspec/changes/archive/2026-12-15-link-own-pr design.md 5.4・
// 5.5, design-ui.md 2 章・6 章): the whole way from the MCP server's start_review to a reply
// sent, and what must not be approved or read.

// webApprovalCount is the number of rows of web_approvals.
func (f *pubFixture) webApprovalCount(t *testing.T) int {
	t.Helper()
	var n int
	if err := f.rawDB(t).QueryRow(`SELECT count(*) FROM web_approvals`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// notLinked checks nothing was linked, signed or recorded of change id.
func (f *pubFixture) notLinked(t *testing.T, id review.ChangeID) {
	t.Helper()
	p, c := f.proposalOf(t, id)
	if c.State != review.StateOpen || c.PRNumber != 0 || p.Approved() || p.ApprovalID != "" {
		t.Errorf("linked or signed: change %+v, proposal %+v", c, p)
	}
	if n := f.webApprovalCount(t); n != 0 {
		t.Errorf("web_approvals has %d rows", n)
	}
	// Neither schema version says the proposal was approved.
	for _, v := range []int{1, 2} {
		s, err := OpenApproval(ctx, f.repo.Dir, WithEnv(tenv(t)))
		if err != nil {
			t.Fatal(err)
		}
		a, err := s.ShowAt(ctx, string(id), v)
		if err != nil {
			t.Fatal(err)
		}
		if a.Recorded != nil && a.Recorded.Kind == readmodel.ScreenLink {
			t.Errorf("version %d records link_pr: %+v", v, a.Recorded)
		}
	}
}

// start_review {pr} of the user's own pull request by the MCP server, the browser's
// approval of the link, the sync after it, and the agent's way on: request_review opens
// respond_pr, the browser approves it, and the reply reaches GitHub.
func TestLinkWebAcceptance(t *testing.T) {
	t.Parallel()
	w, id := proposed(t)
	f := w.pubFixture
	gitRun(t, f.repo.Dir, "push", "-q", f.bare, "feat/x")
	// A reviewer's thread on the user's pull request, which the sync after the link reads.
	w.pulls.EditReview(3, func(r *fakegithub.ReviewData) {
		r.Threads = append(r.Threads, fakegithub.Thread{Path: "a.go", Line: 2,
			Comments: []fakegithub.Comment{{Author: "rev", Association: "MEMBER", Body: "two より 2 のほうがよい"}}})
		r.Latest = []fakegithub.Review{{Author: "rev", Association: "MEMBER", State: "CHANGES_REQUESTED"}}
	})
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})

	_, pv := webLinkScreen(t, f, id)
	proof, _ := webApprove(t, f, newSoftKey(t), pv.Repo, pv)
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); err != nil {
		t.Fatalf("approve link: %v", err)
	}
	// Linked: the screen is gone, and nothing was sent to GitHub.
	if got := screensOf(t, f, readmodel.ScreenLink); len(got) != 0 {
		t.Errorf("link_pr after the approval = %+v", got)
	}
	if len(f.pulls.Writes()) != 0 {
		t.Errorf("writes = %s", writeOps(f.pulls.Writes()))
	}
	if _, err := f.s.Publish.SyncLinked(ctx, web, string(id)); err != nil {
		t.Fatalf("sync linked: %v", err)
	}
	if _, err := f.s.Review.HandOff(ctx, user, string(id)); err != nil {
		t.Fatalf("hand off: %v", err)
	}
	ths := f.agentThreads(t, mcp, app.ThreadFilter{State: "all", Origin: "github"})
	if len(ths) != 1 {
		t.Fatalf("the agent sees %d GitHub threads", len(ths))
	}
	th := ths[0]
	if _, err := f.s.Review.DraftReply(ctx, mcp, th.ID, "2 にしました"); err != nil {
		t.Fatalf("draft: %v", err)
	}
	if _, _, err := f.s.Review.RequestReview(ctx, mcp, "", string(id), "直しました"); err != nil {
		t.Fatalf("request review: %v", err)
	}
	if _, err := f.s.Review.PickReply(ctx, user, th.ID, true); err != nil {
		t.Fatalf("pick: %v", err)
	}
	got := screensOf(t, f, readmodel.ScreenRespond)
	if len(got) != 1 || got[0].Change != string(id) || !got[0].Screen.Opens {
		t.Fatalf("respond_pr screens = %+v", got)
	}
	rv, err := f.s.Publish.PrepareRespond(ctx, web, string(id), false)
	if err != nil {
		t.Fatalf("prepare respond: %v", err)
	}
	if len(rv.Replies) != 1 || !rv.Replies[0].Selected || rv.Replies[0].ThreadID != th.ID {
		t.Fatalf("replies = %+v", rv.Replies)
	}
	rproof, _ := webApprove(t, f, newSoftKey(t), rv.Repo, rv)
	if _, err := f.s.Publish.ApproveVerified(ctx, web, rv, rproof); err != nil {
		t.Fatalf("approve respond: %v", err)
	}
	f.send(t)
	var replied bool
	for _, wr := range f.pulls.Writes() {
		if wr.Op == "AddThreadReply" || wr.Op == "AddPullRequestReviewThreadReply" {
			replied = true
		}
	}
	if !replied {
		t.Fatalf("no reply reached GitHub: %s", writeOps(f.pulls.Writes()))
	}
}

// A sync after the link that fails (GitHub's 500): the link, the signature and the
// proposal's approval stand, and the error says the sync failed.
func TestLinkWebSyncFailureKeepsTheLink(t *testing.T) {
	t.Parallel()
	w, id := proposed(t)
	f := w.pubFixture
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	_, pv := webLinkScreen(t, f, id)
	proof, _ := webApprove(t, f, newSoftKey(t), pv.Repo, pv)
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); err != nil {
		t.Fatal(err)
	}
	w.fake.Fail("PullRequestReview", 500, "boom gho_test")
	_, err := f.s.Publish.SyncLinked(ctx, web, string(id))
	var ls *app.LinkedSyncError
	if !errors.As(err, &ls) {
		t.Fatalf("err = %v, want *LinkedSyncError", err)
	}
	if strings.Contains(err.Error(), "gho_test") {
		t.Errorf("the token is in the error: %v", err)
	}
	p, c := f.proposalOf(t, id)
	if c.State != review.StatePublished || c.PRNumber != 3 || !p.Approved() {
		t.Fatalf("change %+v proposal %+v", c, p)
	}
	if _, err := f.s.Sync.LinkedPR(ctx, id); err != nil {
		t.Errorf("the link does not check out: %v", err)
	}
	if row, ok := webApprovalRow(t, f, p.ApprovalID); !ok || row.Fingerprint != pv.Fingerprint {
		t.Errorf("web_approvals = %+v, %v", row, ok)
	}
	// SyncLinked is the same again once GitHub answers.
	w.fake.Fail("PullRequestReview", 0, "")
}

// The viewer or the author changed since the screen: nothing is approved or written.
func TestLinkWebRefusesAnotherViewerOrAuthor(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(w *theirsFixture){
		"another viewer": func(w *theirsFixture) { w.pulls.SetViewer("U_other", "other") },
		"another author": func(w *theirsFixture) { w.pulls.SetAuthor(3, "octocat") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, id := proposed(t)
			f := w.pubFixture
			webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
			_, pv := webLinkScreen(t, f, id)
			proof, _ := webApprove(t, f, newSoftKey(t), pv.Repo, pv)
			change(w)
			if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); err == nil {
				t.Fatal("approved")
			}
			f.notLinked(t, id)
			// The screen is made again: it does not open.
			if again, err := f.s.Publish.WebScreenAgain(ctx, web, string(id), readmodel.ScreenLink, app.WebPicks{}); err == nil && again.Screen.Opens {
				t.Errorf("the screen still opens: %+v", again.Screen)
			}
			noMutation(t, w.fake)
		})
	}
}

// repo_meta rewritten to another repository (and the proposal with it), as a sandbox could:
// the browser's list does not read GitHub for it, and no screen opens.
func TestLinkWebListReadsOnlyTheRegistered(t *testing.T) {
	t.Parallel()
	w, id := proposed(t)
	f := w.pubFixture
	db := f.rawDB(t)
	if _, err := db.Exec(`UPDATE repo_meta SET owner='octo', name='other'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE link_proposals SET repo='octo/other'`); err != nil {
		t.Fatal(err)
	}
	n := len(w.fake.Queries())
	for _, s := range screensOf(t, f, readmodel.ScreenLink) {
		if s.Screen.Opens {
			t.Errorf("a screen opens on another repository: %+v", s)
		}
	}
	if _, err := f.s.Publish.WebScreenAgain(ctx, web, string(id), readmodel.ScreenLink, app.WebPicks{}); err == nil {
		// not an error: a screen that does not open
		if again, _ := f.s.Publish.WebScreenAgain(ctx, web, string(id), readmodel.ScreenLink, app.WebPicks{}); again.Screen.Opens {
			t.Errorf("opens: %+v", again.Screen)
		}
	}
	if got := len(w.fake.Queries()); got != n {
		t.Errorf("GitHub was asked %d times", got-n)
	}
}

// The cross-repo web's section reads GitHub of its scope (WithScope of the Sync): the
// link_pr screen opens through it, and what it asked GitHub is of that repository alone.
func TestLinkCrossWebScreenReadsTheScope(t *testing.T) {
	t.Parallel()
	w, id := proposed(t)
	f := w.pubFixture
	f.quiesce(t)
	webKeyReady(t)
	cw, err := OpenCrossWeb(ctx, WithEnv(tenv(t)), f.client())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cw.Close)
	r, err := cw.Open(ctx, "octo/hello")
	if err != nil {
		t.Fatal(err)
	}
	set, err := r.Publish().WebScreens(ctx, web)
	if err != nil {
		t.Fatal(err)
	}
	var link []app.WebScreenIn
	for _, s := range set.Screens {
		if s.Kind == readmodel.ScreenLink {
			link = append(link, s)
		}
	}
	if len(link) != 1 || link[0].Change != string(id) || !link[0].Screen.Opens {
		t.Fatalf("link_pr screens = %+v", set.Screens)
	}
	if pv, ok := link[0].Preview.(readmodel.LinkPreview); !ok || !strings.EqualFold(pv.Repo, r.Scope()) {
		t.Errorf("preview = %+v", link[0].Preview)
	}
	for _, q := range w.fake.Queries() {
		if strings.Contains(q.Query, "octo/other") {
			t.Errorf("another repository was asked: %s", q.Operation)
		}
	}
}

// The section's Sync reads of the scope it was opened for, not of the registration the
// store's folder is found under now: with the folder registered as another repository
// after the section opened, link_pr still reads octo/hello (web_cross.go's
// s.Sync.WithScope; without it the screen would read octo/other).
func TestLinkCrossWebSyncIsWiredToTheScope(t *testing.T) {
	t.Parallel()
	w, id := proposed(t)
	f := w.pubFixture
	f.quiesce(t)
	webKeyReady(t)
	cw, err := OpenCrossWeb(ctx, WithEnv(tenv(t)), f.client())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cw.Close)
	r, err := cw.Open(ctx, "octo/hello")
	if err != nil {
		t.Fatal(err)
	}
	fo := registration(t, filepath.Dir(f.repo.Dir))
	if err := fo.Remove(filepath.Base(f.repo.Dir)); err != nil {
		t.Fatal(err)
	}
	f.register(t, "octo/other")
	n := len(w.fake.Queries())
	set, err := r.Publish().WebScreens(ctx, web)
	if err != nil {
		t.Fatal(err)
	}
	var link []app.WebScreenIn
	for _, s := range set.Screens {
		if s.Kind == readmodel.ScreenLink {
			link = append(link, s)
		}
	}
	if len(link) != 1 || link[0].Change != string(id) || !link[0].Screen.Opens {
		t.Fatalf("link_pr screens = %+v", set.Screens)
	}
	if pv, ok := link[0].Preview.(readmodel.LinkPreview); !ok || pv.Repo != "octo/hello" {
		t.Errorf("preview = %+v", link[0].Preview)
	}
	for _, q := range w.fake.Queries()[n:] {
		if strings.Contains(q.Query, "octo/other") {
			t.Errorf("the registration's repository was asked: %s", q.Operation)
		}
	}
}

// A proof of another scope (repository) than the screen's is not the screen's.
func TestLinkWebRefusesAnotherScopesChallenge(t *testing.T) {
	t.Parallel()
	w, id := proposed(t)
	f := w.pubFixture
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	_, pv := webLinkScreen(t, f, id)
	proof, _ := webApprove(t, f, newSoftKey(t), "octo/other", pv)
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); err == nil {
		t.Fatal("approved with a challenge of another repository")
	}
	f.notLinked(t, id)
}

// The proposal's number rewritten in the store: the screen made again does not open, and a
// proof of the old screen approves nothing.
func TestLinkWebRefusesARewrittenNumber(t *testing.T) {
	t.Parallel()
	w, id := proposed(t)
	f := w.pubFixture
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	_, pv := webLinkScreen(t, f, id)
	proof, _ := webApprove(t, f, newSoftKey(t), pv.Repo, pv)
	w.pulls.Add(fakegithub.PR{Number: 4, Head: "feat/y", Base: "main", Title: "Other"})
	if _, err := f.rawDB(t).Exec(`UPDATE link_proposals SET pr_number=4`); err != nil {
		t.Fatal(err)
	}
	if again, err := f.s.Publish.WebScreenAgain(ctx, web, string(id), readmodel.ScreenLink, app.WebPicks{}); err == nil && again.Screen.Opens {
		t.Errorf("the screen opens on a rewritten number: %+v", again.Screen)
	}
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); err == nil {
		t.Error("approved a rewritten proposal with the old proof")
	}
	if p, c := f.proposalOf(t, id); c.State != review.StateOpen || p.Approved() {
		t.Errorf("change %+v proposal %+v", c, p)
	}
	noMutation(t, w.fake)
}
