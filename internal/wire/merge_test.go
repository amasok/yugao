package wire

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Merging the pull request (openspec/changes/archive/2026-12-04-review-response design.md 5.5, 6.6, 10 章の
// 「merge」, tasks 4.1〜4.4), through the fake GitHub.

// mergeable is a published change whose pull request GitHub says may be merged: approved
// by rev, its checks passed, its head the local one.
func mergeable(t *testing.T) *pubFixture {
	t.Helper()
	f := published(t)
	head := f.repo.OID("feat/x")
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.HeadOID = head
		r.ReviewDecision = "APPROVED"
		r.ChecksState = "SUCCESS"
		r.Latest = []fakegithub.Review{{Author: "rev", Association: "MEMBER", State: "APPROVED"}}
	})
	return f
}

func (f *pubFixture) prepareMerge(t *testing.T) readmodel.MergePreview {
	t.Helper()
	pv, err := f.s.Publish.PrepareMerge(ctx, user, f.change)
	if err != nil {
		t.Fatalf("prepare merge: %v", err)
	}
	return pv
}

func (f *pubFixture) approveMerge(t *testing.T, method string) readmodel.MergePreview {
	t.Helper()
	pv := f.prepareMerge(t)
	if method != "" {
		pv.Method = method
	}
	if _, err := f.s.Publish.ApproveMerge(ctx, user, pv); err != nil {
		t.Fatalf("approve merge: %v", err)
	}
	return pv
}

// blockedBy is why the merge screen does not open.
func (f *pubFixture) blockedBy(t *testing.T) string {
	t.Helper()
	_, err := f.s.Publish.PrepareMerge(ctx, user, f.change)
	var be *app.MergeBlockedError
	if !errors.As(err, &be) {
		t.Fatalf("prepare merge = %v, want it blocked", err)
	}
	return strings.Join(be.Reasons, " / ")
}

// Approved and the checks passed: squash at first, the merge goes with the approved head,
// and the change is closed; a second send sends nothing more.
func TestMergeRoundTrip(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	head := f.repo.OID("feat/x")
	pv := f.prepareMerge(t)
	if pv.Method != "SQUASH" || strings.Join(pv.Methods, ",") != "MERGE,SQUASH,REBASE" || pv.HeadOID != head ||
		pv.Base != "main" || pv.BaseRepo != "octo/hello" || len(pv.Approvers) != 1 || pv.Approvers[0] != "rev" {
		t.Fatalf("preview = %+v", pv)
	}
	if _, err := f.s.Publish.ApproveMerge(ctx, agent, pv); !errors.Is(err, actor.ErrUserOnly) {
		t.Fatalf("an agent approved: %v", err)
	}
	if _, err := f.s.Publish.ApproveMerge(ctx, user, pv); err != nil {
		t.Fatalf("approve: %v", err)
	}
	res := f.send(t)
	if len(res.Merged) != 1 || res.Merged[0] != f.change || res.Stopped != "" {
		t.Fatalf("send = %+v (%s)", res, f.states(t))
	}
	ms := f.pulls.Merges()
	if len(ms) != 1 || ms[0].PRID != "PR_1" || ms[0].HeadOID != head || ms[0].Method != "SQUASH" {
		t.Fatalf("merges = %+v", ms)
	}
	if c := f.changeState(t); c.State != "closed" {
		t.Errorf("change = %s, want closed", c.State)
	}
	f.send(t)
	if n := len(f.pulls.Merges()); n != 1 {
		t.Errorf("%d merges after a second send", n)
	}
}

// GitHub refusing the merge (a protection rule): failed, with GitHub's words without their
// control characters (an OSC 52, a color, a direction change); closed: failed.
func TestMergeRefused(t *testing.T) {
	t.Parallel()
	t.Run("protection", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		f.pulls.EditReview(1, func(r *fakegithub.ReviewData) {
			r.MergeRefusal = "Required status check \"ci\" is expected.\x1b]52;c;aGk=\x07\x1b[31m‮"
		})
		f.send(t)
		s, m := f.held(t)
		if s != "failed" || !strings.Contains(m, "Required status check") || strings.ContainsAny(m, "\x1b\x07‮") {
			t.Fatalf("ops = %s (%q)", s, m)
		}
		if c := f.changeState(t); c.State != "published" {
			t.Errorf("change = %s", c.State)
		}
	})
	t.Run("closed", func(t *testing.T) {
		f := mergeable(t)
		f.approveMerge(t, "")
		f.pulls.SetState(1, "CLOSED")
		f.send(t)
		if s, m := f.held(t); s != "failed" || !strings.Contains(m, "PR は閉じられています") {
			t.Fatalf("ops = %s (%s)", s, m)
		}
		if n := len(f.pulls.Merges()); n != 0 {
			t.Errorf("%d merges sent", n)
		}
	})
}
