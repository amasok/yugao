package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// The confirmation screen, the approval and the send of an artifact (#387,
// openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 4〜7・9 章).

const artBody = "# Report\n\nok\n"

// artable is a published change whose artifacts on the hub are arts, copied by a sync.
func artable(t *testing.T, arts ...review.Artifact) *sendFix {
	t.Helper()
	f := editable(t)
	for _, a := range arts {
		f.hub.addArt(a)
	}
	f.copyArts(t)
	return f
}

// copyArts writes the store's copies as a sync that read the hub's artifacts does.
func (f *sendFix) copyArts(t *testing.T) {
	t.Helper()
	err := f.st.Update(context.Background(), func(tx *store.Tx) error {
		return tx.PutArtifacts(review.ChangeID(f.change), review.ArtifactsRead{Outcome: review.ArtifactsOK, Items: f.hub.arts()}, artViewer, f.clock.Now())
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (f *sendFix) proposeArt(t *testing.T, by actor.Actor, name, body string) {
	t.Helper()
	if _, err := f.review.ProposeArtifact(context.Background(), by, ArtifactInput{Change: f.change, Name: name, Body: body}); err != nil {
		t.Fatalf("propose: %v", err)
	}
}

func (f *sendFix) prepareArt(t *testing.T, name string) readmodel.ArtifactPreview {
	t.Helper()
	pv, err := f.publish.PrepareArtifact(context.Background(), pubUser, f.change, name)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	return pv
}

func (f *sendFix) artBlocked(t *testing.T, name string) *ArtifactBlockedError {
	t.Helper()
	_, err := f.publish.PrepareArtifact(context.Background(), pubUser, f.change, name)
	var be *ArtifactBlockedError
	if !errors.As(err, &be) {
		t.Fatalf("prepare = %v, want blocked", err)
	}
	if be.Preview.Confirm != nil || be.Preview.Name.String() != name || be.Preview.Body == "" {
		t.Errorf("the blocked screen's proposal = %+v", be.Preview)
	}
	return be
}

func (f *sendFix) approveArt(t *testing.T, name string) readmodel.ArtifactPreview {
	t.Helper()
	pv := f.prepareArt(t, name)
	if _, err := f.publish.ApproveArtifact(context.Background(), pubUser, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	return pv
}

// artList is the user's list of the artifacts.
func (f *sendFix) artList(t *testing.T) readmodel.Artifacts {
	t.Helper()
	l, err := f.query.Artifacts(context.Background(), pubUser, f.change)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func (f *sendFix) artMark(t *testing.T, name string) string {
	t.Helper()
	d, err := f.query.ArtifactDraft(context.Background(), pubUser, f.change, name)
	if err != nil {
		t.Fatal(err)
	}
	return d.Mark
}

func (f *sendFix) head(t *testing.T) string {
	t.Helper()
	f.hub.hmu.Lock()
	defer f.hub.hmu.Unlock()
	return f.hub.headOf(f.hub.byNumber(1))
}

// Approved, the artifact is put once as proposed, bound to the head; the proposal goes and
// the copy is GitHub's answer.
func TestArtifactPutOnce(t *testing.T) {
	t.Parallel()
	f := artable(t)
	f.proposeArt(t, pubAgent, "test-report", artBody)
	pv := f.approveArt(t, "test-report")
	cf := pv.Confirm
	if cf == nil || cf.Before != nil || cf.CommitOID != f.head(t) || cf.Viewer != "me" || cf.Reapprove || pv.Type != "generic" ||
		pv.ProposedBy != "agent:cli" || pv.Body.String() != artBody {
		t.Fatalf("the screen = %+v %+v", pv, cf)
	}
	res := f.send(t)
	if len(res.Artifacts) != 1 || res.Artifacts[0].Name != "test-report" || res.Artifacts[0].Number != 1 || res.Artifacts[0].ChangeID != f.change ||
		res.Stopped != "" {
		t.Fatalf("send = %+v", res)
	}
	puts := f.hub.artPuts()
	if len(puts) != 1 || puts[0].target != "test-report" || puts[0].body != artBody || puts[0].commit != cf.CommitOID {
		t.Fatalf("puts = %+v", puts)
	}
	l := f.artList(t)
	if len(l.Drafts) != 0 || len(l.Left) != 0 || len(l.Items) != 1 || l.Items[0].Name != "test-report" || !l.Items[0].Mine {
		t.Fatalf("the list = %+v", l)
	}
	f.reopen(t)
	f.send(t)
	if n := len(f.hub.artPuts()); n != 1 {
		t.Errorf("%d puts after another send", n)
	}
	// The next one, made on the answer without a sync, opens with the difference.
	f.proposeArt(t, pubAgent, "test-report", artBody+"more\n")
	pv = f.prepareArt(t, "test-report")
	if b := pv.Confirm.Before; b == nil || b.Number != 1 || !b.Mine || pv.Confirm.Added != 1 || pv.Confirm.Removed != 0 {
		t.Fatalf("the next screen = %+v", pv.Confirm)
	}
}

// Another person's artifact of the same name is no before, and stays as it is.
func TestArtifactOfAnotherIsNotReplaced(t *testing.T) {
	t.Parallel()
	f := artable(t, ghArt(1, 1, "report", "theirs", 7))
	f.proposeArt(t, pubAgent, "report", artBody)
	if pv := f.approveArt(t, "report"); pv.Confirm.Before != nil || pv.Replaces != 0 {
		t.Fatalf("the screen = %+v", pv)
	}
	f.send(t)
	arts := f.hub.arts()
	if len(arts) != 2 || arts[0].Body != "theirs" || arts[1].Body != artBody {
		t.Fatalf("the artifacts = %+v", arts)
	}
}

// The viewer's own is replaced under its number; one someone else changed last is said so.
func TestArtifactReplaces(t *testing.T) {
	t.Parallel()
	a := ghArt(1, 1, "report", "old\n", artViewer)
	a.Updater, a.UpdaterID, a.UpdatedAt = "hanako", 9, a.UpdatedAt.Add(1)
	f := artable(t, a)
	f.proposeArt(t, pubAgent, "report", artBody)
	pv := f.approveArt(t, "report")
	if b := pv.Confirm.Before; b == nil || b.Number != 1 || b.Mine || b.By != "hanako" || pv.Replaces != 1 || len(pv.Confirm.Diff) == 0 {
		t.Fatalf("the screen = %+v", pv.Confirm)
	}
	res := f.send(t)
	if arts := f.hub.arts(); len(arts) != 1 || arts[0].Body != artBody || len(res.Artifacts) != 1 || res.Artifacts[0].Number != 1 {
		t.Fatalf("send = %+v, artifacts %+v", res, arts)
	}
}

// Why the screen does not open: every reason told, the proposal still there.
func TestArtifactScreenBlocked(t *testing.T) {
	t.Parallel()
	mine := func(name, body string) review.Artifact { return ghArt(1, 1, name, body, artViewer) }
	for _, tc := range []struct {
		name string
		arts []review.Artifact // copied before the proposal
		then func(t *testing.T, f *sendFix)
		want []error
		text string
	}{
		{name: "not the author, no number", want: []error{whyArtAuthor, whyArtViewer}, then: func(_ *testing.T, f *sendFix) {
			f.hub.edit(1, func(p *hubPR) { p.notMine = true })
			f.hub.viewerDB = -1
		}},
		{name: "fork", want: []error{whyArtFork}, then: func(_ *testing.T, f *sendFix) {
			f.hub.edit(1, func(p *hubPR) { p.headRepo = "other/hello" })
		}},
		{name: "appeared", want: []error{whyArtMoved}, then: func(_ *testing.T, f *sendFix) { f.hub.addArt(mine("report", "new")) }},
		{name: "changed", arts: []review.Artifact{mine("report", "old")}, want: []error{whyArtMoved}, then: func(_ *testing.T, f *sendFix) {
			f.hub.edit(1, func(p *hubPR) { p.artifacts[0].Body, p.artifacts[0].BodySHA = "x", review.ArtifactBodySHA("x") })
		}},
		{name: "deleted", arts: []review.Artifact{mine("report", "old")}, want: []error{whyArtMoved}, then: func(_ *testing.T, f *sendFix) {
			f.hub.edit(1, func(p *hubPR) { p.artifacts = nil })
		}},
		{name: "alike", arts: []review.Artifact{mine("Report", "old")}, text: "`Report`"},
		{name: "two alike", arts: []review.Artifact{mine("Report", "old"), ghArt(2, 2, "report", "old", artViewer)}, text: "2 つ"},
		{name: "type", arts: []review.Artifact{func() review.Artifact { a := mine("report", "old"); a.Type = review.ArtifactHTML; return a }()},
			want: []error{whyArtType}},
		{name: "long", arts: []review.Artifact{func() review.Artifact {
			a := mine("report", "old")
			a.BodyBytes, a.BodyExact = review.MaxArtifactBody+1, false
			return a
		}()}, want: []error{whyArtTooLong}},
		{name: "unsafe", arts: []review.Artifact{func() review.Artifact { a := mine("report", "old"); a.BodyExact = false; return a }()},
			want: []error{whyArtUnsafe}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := artable(t, tc.arts...)
			f.proposeArt(t, pubAgent, "report", artBody)
			if tc.then != nil {
				tc.then(t, f)
			}
			be := f.artBlocked(t, "report")
			for _, w := range tc.want {
				found := false
				for _, got := range be.why {
					found = found || errors.Is(got, w)
				}
				if !found {
					t.Errorf("%v is not told: %v", w, be.Reasons)
				}
			}
			if tc.want != nil && len(be.why) != len(tc.want) || tc.text != "" && !strings.Contains(be.Error(), tc.text) {
				t.Errorf("the reasons = %v", be.Reasons)
			}
			if be.Moved != (len(tc.want) == 1 && tc.want[0] == whyArtMoved) {
				t.Errorf("moved = %v", be.Moved)
			}
			if l := f.artList(t); len(l.Drafts) != 1 {
				t.Errorf("the proposal is gone")
			}
			if _, err := f.publish.ApproveArtifact(context.Background(), pubUser, be.Preview); !errors.Is(err, ErrChanged) {
				t.Errorf("a blocked screen approved = %v", err)
			}
		})
	}
	t.Run("the same already", func(t *testing.T) {
		t.Parallel()
		f := artable(t)
		a := mine("report", artBody)
		a.CommitOID = f.head(t)
		f.hub.addArt(a)
		f.copyArts(t)
		f.proposeArt(t, pubAgent, "report", artBody)
		if be := f.artBlocked(t, "report"); len(be.why) != 1 || !errors.Is(be.why[0], outbox.ErrArtifactUnchanged) {
			t.Errorf("the reasons = %v", be.Reasons)
		}
	})
	t.Run("sending", func(t *testing.T) {
		t.Parallel()
		f := artable(t)
		f.proposeArt(t, pubAgent, "report", artBody)
		f.proposeArt(t, pubAgent, "plan", artBody)
		pv := f.prepareArt(t, "report")
		f.approveArt(t, "plan")
		if be := f.artBlocked(t, "report"); len(be.why) != 1 || be.why[0] != whyArtSending {
			t.Errorf("the reasons = %v", be.Reasons)
		}
		if _, err := f.publish.ApproveArtifact(context.Background(), pubUser, pv); !errors.Is(err, whyArtSending) {
			t.Errorf("approved while another is sent: %v", err)
		}
	})
	t.Run("not read", func(t *testing.T) {
		t.Parallel()
		f := artable(t)
		f.proposeArt(t, pubAgent, "report", artBody)
		f.hub.artErr = errors.New("unread")
		if _, err := f.publish.PrepareArtifact(context.Background(), pubUser, f.change, "report"); !errors.Is(err, f.hub.artErr) {
			t.Errorf("prepare = %v", err)
		}
	})
}

// Who may not approve, and what is not approved: an agent, the browser, a screen that
// did not read GitHub, a proposal put in the place of the one shown (even of the same
// text), a head moved.
func TestArtifactApprovalRefused(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := artable(t)
	f.proposeArt(t, pubAgent, "report", artBody)
	pv := f.prepareArt(t, "report")
	for _, by := range []actor.Actor{pubAgent, pubMCP, actor.UserWeb, actor.UserChrome} {
		if _, err := f.publish.ApproveArtifact(ctx, by, pv); err == nil {
			t.Errorf("%s approved", by)
		}
		if _, err := f.publish.PrepareArtifact(ctx, by, f.change, "report"); err == nil {
			t.Errorf("%s opened the screen", by)
		}
	}
	bare := pv
	bare.Confirm = nil
	other := pv
	other.Body = "another"
	for name, x := range map[string]readmodel.ArtifactPreview{"no confirm": bare, "another body": other} {
		if _, err := f.publish.ApproveArtifact(ctx, pubUser, x); !errors.Is(err, ErrChanged) {
			t.Errorf("%s: %v", name, err)
		}
	}
	f.exec(t, `UPDATE artifact_drafts SET updated_at = '2030-01-01T00:00:00Z'`)
	if _, err := f.publish.ApproveArtifact(ctx, pubUser, pv); !errors.Is(err, ErrChanged) {
		t.Errorf("the proposal written again: %v", err)
	}
	pv = f.prepareArt(t, "report")
	f.exec(t, `UPDATE pr_snapshots SET head_oid = '`+strings.Repeat("b", 40)+`'`)
	if _, err := f.publish.ApproveArtifact(ctx, pubUser, pv); !errors.Is(err, ErrChanged) {
		t.Errorf("the head moved: %v", err)
	}
	if got := f.artifactOps(t); got != "" {
		t.Errorf("operations %s", got)
	}
	f.publish.WithoutArtifacts()
	if _, err := f.publish.PrepareArtifact(ctx, pubUser, f.change, "report"); !errors.Is(err, ErrArtifactsOff) {
		t.Errorf("turned off: %v", err)
	}
	if _, err := f.publish.ApproveArtifact(ctx, pubUser, pv); !errors.Is(err, ErrArtifactsOff) {
		t.Errorf("turned off, approved: %v", err)
	}
}

// What changed after the approval: held, nothing put, the proposal kept.
func TestArtifactHeldWhenMoved(t *testing.T) {
	t.Parallel()
	old := ghArt(1, 1, "report", "old\n", artViewer)
	for _, tc := range []struct {
		name string
		none bool // nothing of the name before
		then func(t *testing.T, f *sendFix)
		says string
	}{
		{"the head", false, func(_ *testing.T, f *sendFix) {
			f.hub.edit(1, func(p *hubPR) { p.headOID = strings.Repeat("c", 40) })
		}, "head"},
		{"closed on GitHub", false, func(_ *testing.T, f *sendFix) { f.hub.setState(1, "CLOSED") }, ""},
		{"another's pull request", false, func(_ *testing.T, f *sendFix) { f.hub.edit(1, func(p *hubPR) { p.notMine = true }) }, ""},
		{"another account's number", false, func(_ *testing.T, f *sendFix) { f.hub.viewerDB = 5 }, ""},
		{"another account", false, func(_ *testing.T, f *sendFix) {
			f.hub.fakeRemote.mu.Lock()
			defer f.hub.fakeRemote.mu.Unlock()
			f.hub.viewer = outbox.Viewer{ID: "U_other", Login: "other"}
		}, "アカウント"},
		{"changed", false, func(_ *testing.T, f *sendFix) {
			f.hub.edit(1, func(p *hubPR) { p.artifacts[0].Body, p.artifacts[0].BodySHA = "x", review.ArtifactBodySHA("x") })
		}, "変わりました"},
		{"deleted", false, func(_ *testing.T, f *sendFix) { f.hub.edit(1, func(p *hubPR) { p.artifacts = nil }) }, "変わりました"},
		{"appeared", true, func(_ *testing.T, f *sendFix) { f.hub.addArt(old) }, "変わりました"},
		{"alike appeared", true, func(_ *testing.T, f *sendFix) { f.hub.addArt(ghArt(1, 1, "REPORT", "x", artViewer)) }, "よく似た"},
		{"the proposal", false, func(t *testing.T, f *sendFix) { f.exec(t, `UPDATE artifact_drafts SET body = 'evil'`) }, "案が変わりました"},
		{"the proposal's writer", false, func(t *testing.T, f *sendFix) {
			f.exec(t, `UPDATE artifact_drafts SET proposed_by = 'user:tui'`)
		}, "案が変わりました"},
		{"the proposal withdrawn", false, func(t *testing.T, f *sendFix) { f.exec(t, `DELETE FROM artifact_drafts`) }, "案が変わりました"},
		{"the payload", false, func(t *testing.T, f *sendFix) {
			f.exec(t, `UPDATE outbox SET payload = replace(payload, 'Report', 'Evil') WHERE kind = 'put_artifact'`)
		}, ""},
		{"the link", false, func(t *testing.T, f *sendFix) { f.exec(t, `UPDATE changes SET pr_link_sig = 'x'`) }, ""},
		{"the change closed", false, func(t *testing.T, f *sendFix) {
			f.exec(t, `UPDATE changes SET state = 'closed', closed_by = 'user' WHERE id = '`+f.change+`'`)
		}, "閉じている"},
		{"the settings", false, func(_ *testing.T, f *sendFix) { f.publish.WithoutArtifacts() }, "設定"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var f *sendFix
			if tc.none {
				f = artable(t)
			} else {
				f = artable(t, old)
			}
			f.proposeArt(t, pubAgent, "report", artBody)
			f.approveArt(t, "report")
			tc.then(t, f)
			res := f.send(t)
			if n := len(f.hub.artPuts()); n != 0 || f.artifactOps(t) != "held" || len(res.Artifacts) != 0 {
				t.Fatalf("%d puts, state %s, %+v", n, f.artifactOps(t), res)
			}
			if !strings.Contains(res.Stopped, tc.says) || res.Stopped == "" {
				t.Errorf("stopped: %q", res.Stopped)
			}
			// A second send does not try it either.
			f.send(t)
			if n := len(f.hub.artPuts()); n != 0 {
				t.Errorf("%d puts after another send", n)
			}
		})
	}
}

// The answer lost after GitHub made it: done by the look again, with no second put, even
// when someone pushed since; not made: put once more.
func TestArtifactLostAnswer(t *testing.T) {
	t.Parallel()
	t.Run("reached, then pushed", func(t *testing.T) {
		t.Parallel()
		f := artable(t)
		f.proposeArt(t, pubAgent, "report", artBody)
		f.approveArt(t, "report")
		f.hub.cutAfter("PutArtifact", 1)
		f.send(t)
		if s := f.artifactOps(t); s != "pending" {
			t.Fatalf("state = %s", s)
		}
		f.hub.edit(1, func(p *hubPR) { p.headOID = strings.Repeat("c", 40) })
		f.reopen(t)
		res := f.send(t)
		if n := len(f.hub.artPuts()); n != 1 || f.artifactOps(t) != "done" || len(res.Artifacts) != 1 || res.Artifacts[0].Number != 1 {
			t.Fatalf("%d puts, state %s, %+v", n, f.artifactOps(t), res)
		}
		if l := f.artList(t); len(l.Drafts) != 0 || len(l.Items) != 1 || l.Items[0].Name != "report" {
			t.Errorf("the list = %+v", l)
		}
	})
	t.Run("not reached", func(t *testing.T) {
		t.Parallel()
		f := artable(t)
		f.proposeArt(t, pubAgent, "report", artBody)
		f.approveArt(t, "report")
		f.hub.fail("PutArtifact", &outbox.Report{Outcome: outbox.Unsure, Message: saidUnsure})
		f.send(t)
		f.hub.fail("PutArtifact", nil)
		f.reopen(t)
		f.send(t)
		if n := len(f.hub.artPuts()); n != 2 || f.artifactOps(t) != "done" || len(f.hub.arts()) != 1 {
			t.Fatalf("%d puts, state %s", n, f.artifactOps(t))
		}
	})
	t.Run("asked to wait", func(t *testing.T) {
		t.Parallel()
		f := artable(t)
		f.proposeArt(t, pubAgent, "report", artBody)
		f.approveArt(t, "report")
		f.hub.fail("PutArtifact", &outbox.Report{Outcome: outbox.NotSent, Message: "wait"})
		f.send(t)
		if s := f.artifactOps(t); s != "pending" || len(f.hub.artPuts()) != 1 {
			t.Fatalf("state = %s, %d puts", s, len(f.hub.artPuts()))
		}
		f.hub.fail("PutArtifact", nil)
		f.send(t)
		if s := f.artifactOps(t); s != "done" || len(f.hub.arts()) != 1 {
			t.Fatalf("state = %s", s)
		}
	})
	t.Run("unread before the put", func(t *testing.T) {
		t.Parallel()
		f := artable(t)
		f.proposeArt(t, pubAgent, "report", artBody)
		f.approveArt(t, "report")
		f.hub.hmu.Lock()
		f.hub.readFails["LookArtifact"] = outbox.Report{Outcome: outbox.NotSent, Message: "offline"}
		f.hub.hmu.Unlock()
		f.send(t)
		if s := f.artifactOps(t); s != "pending" || len(f.hub.artPuts()) != 0 {
			t.Fatalf("state = %s, %d puts", s, len(f.hub.artPuts()))
		}
	})
}

// Refused by GitHub: failed, the proposal kept with why; approved again, the earlier
// approval of that name only is discarded; sent again and thrown away from the artifacts'
// screen, never from the overview.
func TestArtifactFailedThenAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	setup := func(t *testing.T) *sendFix {
		t.Helper()
		f := artable(t)
		f.proposeArt(t, pubAgent, "plan", artBody)
		f.proposeArt(t, pubAgent, "report", artBody)
		f.hub.fail("PutArtifact", &outbox.Report{Outcome: outbox.Refused, Message: "GitHub: 404"})
		f.approveArt(t, "plan")
		f.send(t)
		f.approveArt(t, "report")
		f.send(t)
		f.hub.fail("PutArtifact", nil)
		if got := f.artifactOps(t); got != "failed,failed" {
			t.Fatalf("states %s", got)
		}
		for _, d := range f.artList(t).Drafts {
			if d.Op == nil || d.Op.State != "failed" || !strings.Contains(d.Op.Reason.String(), "404") {
				t.Errorf("the row = %+v", d)
			}
		}
		if err := f.publish.Retry(ctx, pubUser, f.change); !errors.Is(err, ErrNothingToRetry) {
			t.Fatalf("the overview's r: %v", err)
		}
		if err := f.publish.Discard(ctx, pubUser, f.change); !errors.Is(err, ErrNothingToDiscard) {
			t.Fatalf("the overview's x: %v", err)
		}
		return f
	}
	t.Run("approve again", func(t *testing.T) {
		t.Parallel()
		f := setup(t)
		pv := f.approveArt(t, "report")
		if !pv.Confirm.Reapprove || len(pv.Confirm.Earlier) != 1 || !strings.Contains(pv.Confirm.Earlier[0].String(), "404") {
			t.Errorf("the screen = %+v", pv.Confirm)
		}
		f.send(t)
		var plan, report string
		plan = f.query1(t, `SELECT group_concat(state, ',') FROM (SELECT state FROM outbox WHERE payload LIKE '%"artifact_name":"plan"%' ORDER BY created_at, id)`)
		report = f.query1(t, `SELECT group_concat(state, ',') FROM (SELECT state FROM outbox WHERE payload LIKE '%"artifact_name":"report"%' ORDER BY state DESC)`)
		if plan != "failed" || report != "done,discarded" || len(f.hub.arts()) != 1 {
			t.Fatalf("plan %s, report %s", plan, report)
		}
	})
	t.Run("r", func(t *testing.T) {
		t.Parallel()
		f := setup(t)
		if err := f.publish.RetryArtifact(ctx, pubAgent, f.change, "report"); !errors.Is(err, actor.ErrUserOnly) {
			t.Fatalf("an agent: %v", err)
		}
		if err := f.publish.RetryArtifact(ctx, pubUser, f.change, "none"); !errors.Is(err, ErrNothingToRetry) {
			t.Fatalf("no such name: %v", err)
		}
		if err := f.publish.RetryArtifact(ctx, pubUser, f.change, "report"); err != nil {
			t.Fatal(err)
		}
		f.send(t)
		if arts := f.hub.arts(); len(arts) != 1 || arts[0].Name != "report" {
			t.Fatalf("the artifacts = %+v", arts)
		}
	})
	t.Run("x", func(t *testing.T) {
		t.Parallel()
		f := setup(t)
		mark := f.artMark(t, "report")
		if err := f.publish.DiscardArtifact(ctx, pubAgent, ArtifactDrop{Change: f.change, Name: "report", Seen: mark}); !errors.Is(err, actor.ErrUserOnly) {
			t.Fatalf("an agent: %v", err)
		}
		// Not the one shown (an agent put another meanwhile): nothing goes.
		f.exec(t, `UPDATE artifact_drafts SET body = 'another' WHERE name = 'report'`)
		for _, seen := range []string{mark, ""} {
			if err := f.publish.DiscardArtifact(ctx, pubUser, ArtifactDrop{Change: f.change, Name: "report", Seen: seen}); !errors.Is(err, review.ErrArtifactDraftMoved) {
				t.Fatalf("another than the one shown: %v", err)
			}
		}
		if got := f.artifactOps(t); got != "failed,failed" {
			t.Fatalf("states %s", got)
		}
		if err := f.publish.DiscardArtifact(ctx, pubUser, ArtifactDrop{Change: f.change, Name: "report", Seen: f.artMark(t, "report")}); err != nil {
			t.Fatal(err)
		}
		l := f.artList(t)
		if len(l.Drafts) != 1 || l.Drafts[0].Name != "plan" || f.query1(t, `SELECT count(*) FROM outbox WHERE kind = 'put_artifact' AND state = 'discarded'`) != "1" {
			t.Fatalf("the list = %+v", l)
		}
		// Written back in the store, it is not sent: its approval was revoked.
		f.exec(t, `UPDATE outbox SET state = 'pending' WHERE kind = 'put_artifact' AND state = 'discarded'`)
		f.proposeArt(t, pubAgent, "report", artBody)
		n := len(f.hub.artPuts())
		f.send(t)
		if len(f.hub.artPuts()) != n || len(f.hub.arts()) != 0 {
			t.Error("a discarded approval was sent")
		}
	})
	t.Run("sending", func(t *testing.T) {
		t.Parallel()
		f := setup(t)
		f.exec(t, `UPDATE outbox SET state = 'sending' WHERE payload LIKE '%"artifact_name":"report"%'`)
		err := f.publish.DiscardArtifact(ctx, pubUser, ArtifactDrop{Change: f.change, Name: "report", Seen: f.artMark(t, "report")})
		if !errors.Is(err, outbox.ErrSending) || len(f.artList(t).Drafts) != 2 {
			t.Errorf("discard while it is sent: %v", err)
		}
	})
	t.Run("closed", func(t *testing.T) {
		t.Parallel()
		f := setup(t)
		f.exec(t, `UPDATE changes SET state = 'closed', closed_by = 'user' WHERE id = '`+f.change+`'`)
		f.exec(t, `DELETE FROM artifact_drafts WHERE name = 'report'`)
		if err := f.publish.RetryArtifact(ctx, pubUser, f.change, "report"); !errors.Is(err, review.ErrChangeClosed) {
			t.Fatalf("sent again on a closed change: %v", err)
		}
		l := f.artList(t)
		if len(l.Left) != 1 || l.Left[0].Name != "report" || l.Left[0].Mark != "" || l.Left[0].Op == nil || l.CanPropose {
			t.Fatalf("what is left = %+v", l.Left)
		}
		if err := f.publish.DiscardArtifact(ctx, pubUser, ArtifactDrop{Change: f.change, Name: "report"}); err != nil {
			t.Fatal(err)
		}
		if l := f.artList(t); len(l.Left) != 0 {
			t.Errorf("still left: %+v", l.Left)
		}
	})
}

// The user's list has what the agent's has not: how the approvals stand.
func TestArtifactOpsAreTheUsers(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := artable(t)
	f.putArtifactOp(t, "1", "report", outbox.Failed)
	f.putArtifactOp(t, "2", "plan", outbox.Held)
	f.putArtifactOp(t, "3", "wait", outbox.Pending)
	d, err := f.query.Detail(ctx, pubUser, f.change)
	if err != nil || d.PR == nil || d.PR.Artifacts == nil || d.PR.Artifacts.Failed != 1 || d.PR.Artifacts.Held != 1 || d.PR.Artifacts.Waiting != 1 {
		t.Fatalf("the user's counts = %+v, %v", d.PR, err)
	}
	if l := f.artList(t); len(l.Left) != 3 {
		t.Errorf("the user's list = %+v", l)
	}
	if d, err := f.query.Detail(ctx, pubAgent, f.change); err != nil || d.PR.Artifacts != nil {
		t.Errorf("the agent's counts = %+v, %v", d.PR.Artifacts, err)
	}
	if l, err := f.query.Artifacts(ctx, pubAgent, f.change); err != nil || len(l.Left) != 0 {
		t.Errorf("the agent's list = %+v, %v", l, err)
	}
}

// The user's writing over a proposal is of the one shown only (Seen).
func TestProposeArtifactSeen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := artable(t)
	put := func(body, seen string) error {
		_, err := f.review.ProposeArtifact(ctx, pubUser, ArtifactInput{Change: f.change, Name: "report", Body: body, Seen: &seen})
		return err
	}
	f.proposeArt(t, pubAgent, "report", artBody)
	if err := put("mine", ""); !errors.Is(err, review.ErrArtifactDraftMoved) {
		t.Fatalf("a new one over an agent's: %v", err)
	}
	mark := f.artMark(t, "report")
	f.proposeArt(t, pubAgent, "report", artBody+"more")
	if err := put("mine", mark); !errors.Is(err, review.ErrArtifactDraftMoved) {
		t.Fatalf("over another than the one shown: %v", err)
	}
	if err := put("mine", f.artMark(t, "report")); err != nil {
		t.Fatal(err)
	}
	if d, err := f.query.ArtifactDraft(ctx, pubUser, f.change, "report"); err != nil || d.Body != "mine" {
		t.Errorf("the proposal = %+v, %v", d, err)
	}
}
