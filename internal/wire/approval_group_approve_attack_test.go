package wire

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Approving an agent's group in the browser and link_pr's items in a group, through the
// real wiring (#213 1c, openspec/changes/archive/2026-12-19-approval-groups design-approve.md 2〜4 章).

// nothingApproved checks that no group item, outbox row or web_approvals row was written.
func (f *pubFixture) nothingApproved(t *testing.T, what string) {
	t.Helper()
	for _, q := range []string{
		`SELECT count(*) FROM approval_group_items WHERE approved_at IS NOT NULL OR approval_id IS NOT NULL`,
		`SELECT count(*) FROM outbox`, `SELECT count(*) FROM web_approvals`,
		`SELECT count(*) FROM approval_groups WHERE rev <> 0`,
	} {
		if n := f.count(t, q); n != 0 {
			t.Errorf("%s: %s = %d", what, q, n)
		}
	}
}

// webGroup is a group of the publish of the change and a review of another person's.
func webGroup(t *testing.T) (*theirsFixture, string, string, readmodel.PublishPreview, readmodel.ReviewPreview) {
	t.Helper()
	w, _ := drafted(t)
	id := w.reviewID(t)
	webCreds(w.s.Publish, &memCreds{counts: map[string]uint32{}})
	out, err := w.s.Review.GroupApprovals(ctx, agent, app.GroupInput{Items: []review.GroupItemIn{
		{Change: w.change, Kind: readmodel.ScreenPublish}, {Change: id, Kind: readmodel.ScreenReview}}})
	if err != nil {
		t.Fatalf("group: %v", err)
	}
	pv, err := w.s.Publish.Prepare(ctx, web, w.change, false)
	if err != nil {
		t.Fatal(err)
	}
	rpv, err := w.s.Publish.PrepareReview(ctx, web, id, false)
	if err != nil {
		t.Fatal(err)
	}
	rpv.Lines[0].Selected = true
	return w, id, out.GroupID, pv, rpv
}

func TestAttackWebApproveGroup(t *testing.T) {
	t.Parallel()
	w, _, gid, pv, rpv := webGroup(t)
	key := newSoftKey(t)
	both := []readmodel.Screen{pv, rpv}
	// 1. Alone, a screen that waits in a group is refused.
	proof, _ := webApprove(t, w.pubFixture, key, pv.Repo, pv)
	if _, err := w.s.Publish.ApproveVerified(ctx, web, pv, proof); !errors.Is(err, review.ErrInGroup) || !strings.Contains(err.Error(), gid) {
		t.Fatalf("alone in a group: %v", err)
	}
	w.nothingApproved(t, "alone")
	// 2. Refusals approve nothing.
	fresh := func() *app.WebProof { p, _ := webApprove(t, w.pubFixture, key, pv.Repo, pv, rpv); return p }
	for name, call := range map[string]func() error{
		"old rev": func() error { _, err := w.s.Publish.ApproveVerifiedGroup(ctx, web, gid, 1, both, fresh()); return err },
		"one fewer": func() error {
			_, err := w.s.Publish.ApproveVerifiedGroup(ctx, web, gid, 0, []readmodel.Screen{pv}, fresh())
			return err
		},
		"twice": func() error {
			_, err := w.s.Publish.ApproveVerifiedGroup(ctx, web, gid, 0, []readmodel.Screen{pv, pv}, fresh())
			return err
		},
		"proof of a part": func() error {
			p, _ := webApprove(t, w.pubFixture, key, pv.Repo, pv)
			_, err := w.s.Publish.ApproveVerifiedGroup(ctx, web, gid, 0, both, p)
			return err
		},
		"no proof": func() error { _, err := w.s.Publish.ApproveVerifiedGroup(ctx, web, gid, 0, both, nil); return err },
		"tui":      func() error { _, err := w.s.Publish.ApproveVerifiedGroup(ctx, user, gid, 0, both, fresh()); return err },
		"agent": func() error {
			_, err := w.s.Publish.ApproveVerifiedGroup(ctx, agent, gid, 0, both, fresh())
			return err
		},
		"mcp": func() error {
			_, err := w.s.Publish.ApproveVerifiedGroup(ctx, actor.AgentMCP("claude"), gid, 0, both, fresh())
			return err
		},
		"fake web": func() error {
			_, err := w.s.Publish.ApproveVerifiedGroup(ctx, "user:web2", gid, 0, both, fresh())
			return err
		},
	} {
		if err := call(); err == nil {
			t.Errorf("%s: approved", name)
		}
		w.nothingApproved(t, name)
	}
	// 3. The TUI's approval refuses the browser, and the agent.
	sel := app.SendSelection{Screens: both, GroupID: gid}
	if _, err := w.s.Publish.ApproveAll(ctx, web, sel); !errors.Is(err, actor.ErrTUIOnly) {
		t.Errorf("the browser approved with the TUI's: %v", err)
	}
	if _, err := w.s.Publish.ApproveAll(ctx, agent, sel); !errors.Is(err, actor.ErrUserOnly) {
		t.Errorf("an agent approved")
	}
	w.nothingApproved(t, "TUI's")
	// 4. What changed after the passkey's check approves nothing.
	p := fresh()
	title := "別の題"
	if _, err := w.s.Review.UpdateDescription(ctx, actor.AgentCLI, "", w.change, &title, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Publish.ApproveVerifiedGroup(ctx, web, gid, 0, both, p); err == nil {
		t.Errorf("approved what changed since the proof")
	}
}

func TestAttackWebApproveGroupRecords(t *testing.T) {
	t.Parallel()
	w, id, gid, pv, rpv := webGroup(t)
	proof, items := webApprove(t, w.pubFixture, newSoftKey(t), pv.Repo, pv, rpv)
	ops, err := w.s.Publish.ApproveVerifiedGroup(ctx, web, gid, 0, []readmodel.Screen{rpv, pv}, proof)
	if err != nil {
		t.Fatalf("approve verified group: %v", err)
	}
	seen := map[string]bool{}
	for _, o := range ops {
		if o.ApprovedBy != actor.UserWeb || o.Signature == "" {
			t.Errorf("op %s by %q", o.Kind, o.ApprovedBy)
		}
		seen[o.ChangeID] = true
		if _, ok := webApprovalRow(t, w.pubFixture, o.ApprovalID); !ok {
			t.Errorf("no web_approvals row of %s", o.ApprovalID)
		}
	}
	if !seen[w.change] || !seen[id] || len(items) != 2 {
		t.Errorf("changes approved: %v", seen)
	}
	if n := w.count(t, `SELECT count(*) FROM web_approvals`); n != 2 {
		t.Errorf("web_approvals rows = %d, want one for each item", n)
	}
	if n := w.count(t, `SELECT count(*) FROM approval_group_items WHERE approval_id IS NOT NULL AND approved_at IS NOT NULL`); n != 2 {
		t.Errorf("items approved = %d", n)
	}
	if n := w.count(t, `SELECT count(*) FROM approval_groups WHERE rev = 1`); n != 1 {
		t.Errorf("the group's rev not raised")
	}
	// The proof is used up.
	if _, err := w.s.Publish.ApproveVerifiedGroup(ctx, web, gid, 1, []readmodel.Screen{rpv, pv}, proof); err == nil {
		t.Errorf("approved twice with one proof")
	}
	// Each approval is sent (the HMAC checks).
	w.send(t)
	if len(w.pulls.Creates()) != 1 {
		t.Errorf("creates = %d", len(w.pulls.Creates()))
	}
}

// linkGroup is a group of the link_pr of the proposal and a review of another person's
// (pull request #2).
func linkGroup(t *testing.T) (*theirsFixture, review.ChangeID, string, string) {
	t.Helper()
	w, c := proposed(t)
	id := string(w.start(t).ID) // pull request #2, closed by readyForMCP, taken again
	giveTheirs(t, w, id)
	if _, _, err := w.s.Review.DraftReplyAt(ctx, agent, app.DraftAtInput{Change: id, Path: "b.go", Line: 1, Body: "名前が分かりにくい"}); err != nil {
		t.Fatalf("draft: %v", err)
	}
	if _, _, err := w.s.Review.RequestReview(ctx, agent, "", id, "読みました"); err != nil {
		t.Fatal(err)
	}
	out, err := w.s.Review.GroupApprovals(ctx, agent, app.GroupInput{Items: []review.GroupItemIn{
		{Change: string(c), Kind: readmodel.ScreenLink}, {Change: id, Kind: readmodel.ScreenReview}}})
	if err != nil {
		t.Fatalf("group: %v", err)
	}
	return w, c, id, out.GroupID
}

// link_pr in a group: alone it is refused (the TUI's and the browser's); in the group it is
// linked and the change synced; and a link refused takes the review with it.
func TestAttackLinkInGroup(t *testing.T) {
	t.Parallel()
	w, c, id, gid := linkGroup(t)
	lpv, err := w.s.Sync.PrepareLink(ctx, user, string(c))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Sync.ApproveLink(ctx, user, lpv); !errors.Is(err, review.ErrInGroup) || !strings.Contains(err.Error(), gid) {
		t.Fatalf("link alone in a group: %v", err)
	}
	webCreds(w.s.Publish, &memCreds{counts: map[string]uint32{}})
	_, wpv := webLinkScreen(t, w.pubFixture, c)
	proof, _ := webApprove(t, w.pubFixture, newSoftKey(t), wpv.Repo, wpv)
	if _, err := w.s.Publish.ApproveVerified(ctx, web, wpv, proof); !errors.Is(err, review.ErrInGroup) {
		t.Fatalf("link alone in a group, browser: %v", err)
	}
	if p, ch := w.proposalOf(t, c); p.Approved() || ch.PRNumber != 0 {
		t.Fatalf("linked alone: %+v %+v", p, ch)
	}
	// The TUI's list, opened at either, has both; the review once it was seen, the link once
	// the user puts it in.
	list := func() app.SendSelection {
		t.Helper()
		got, err := w.s.Publish.SendTogether(ctx, user, id, "")
		if err != nil || got.Group == nil || len(got.Lists) != 2 || got.Lists[0].ChangeID != string(c) || got.Lists[1].ChangeID != id {
			t.Fatalf("the lists: %+v, %v", got, err)
		}
		sel := app.SendSelection{GroupID: got.Group.ID, GroupRev: got.Group.Rev}
		for _, l := range got.Lists {
			for i := range l.Rows {
				if r := &l.Rows[i]; r.Kind == readmodel.SendRowLink && r.Why == nil {
					if r.Picked {
						t.Error("the link is in before the user put it in")
					}
					r.Picked = true
				}
			}
			sel.Screens = append(sel.Screens, l.Screens()...)
		}
		return sel
	}
	if sel := list(); len(sel.Screens) != 1 {
		got, _ := w.s.Publish.SendTogether(ctx, user, id, "")
		t.Fatalf("before anything was seen: %d screens, of %+v", len(sel.Screens), got.Lists[0])
	}
	got, err := w.s.Publish.SendTogether(ctx, user, id, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range got.Lists[1].Rows {
		if r.Item != "" {
			if err := w.s.Review.MarkSendSeen(ctx, user, id, r.Item, r.Digest); err != nil {
				t.Fatal(err)
			}
		}
	}
	// GitHub's head moves after the screen: the link is refused, and nothing is approved.
	sel := list()
	if len(sel.Screens) != 2 {
		t.Fatalf("screens: %+v", sel.Screens)
	}
	w.pulls.EditReview(3, func(r *fakegithub.ReviewData) { r.HeadOID = w.repo.OID("main") })
	if _, err := w.s.Publish.ApproveAll(ctx, user, sel); err == nil {
		t.Fatalf("approved with the link refused")
	}
	if p, ch := w.proposalOf(t, c); p.Approved() || ch.PRNumber != 0 {
		t.Errorf("the link stands: %+v %+v", p, ch)
	}
	w.nothingApproved(t, "link refused")
	// GitHub as it was: the group is approved, the change linked and synced.
	w.pulls.EditReview(3, func(r *fakegithub.ReviewData) { r.HeadOID = w.repo.OID("feat/x") })
	ops, err := w.s.Publish.ApproveAll(ctx, user, list())
	if err != nil {
		t.Fatalf("approve group: %v", err)
	}
	for _, o := range ops {
		if o.ChangeID == string(c) {
			t.Errorf("link_pr queued an operation: %+v", o)
		}
	}
	p, ch := w.proposalOf(t, c)
	if ch.State != review.StatePublished || ch.PRNumber != 3 || !p.Approved() || p.ApprovedBy != user {
		t.Fatalf("change %+v proposal %+v", ch, p)
	}
	if _, err := w.s.Sync.LinkedPR(ctx, c); err != nil {
		t.Errorf("the link does not check out: %v", err)
	}
	if n := w.count(t, `SELECT count(*) FROM approval_group_items WHERE approved_at IS NOT NULL`); n != 2 {
		t.Errorf("items approved = %d", n)
	}
}
