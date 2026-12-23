package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The threads about the title and body on the screens approved (#253,
// openspec/changes/archive/2026-12-23-body-threads design-screens.md 4・5 章): told on every
// screen, and no part of what is approved.

const bodyNoteOne = "題・本文に未解決のスレッドが 1 件あります"

// told checks the notes of the screen kind that approval show (get_approval) and the web give.
func (f *sendFix) told(t *testing.T, kind string, in readmodel.ApprovalScreenIn, want bool) {
	t.Helper()
	a, _ := f.showAndList(t, 2)
	s := screenOf(a, kind)
	if s == nil {
		t.Fatalf("no %s screen in %+v", kind, a)
	}
	w, err := json.Marshal(readmodel.WebScreenOf(in, nil))
	if err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]string{"show": fmt.Sprint(s.Warnings), "web": string(w)} {
		if strings.Contains(got, bodyNoteOne) != want || strings.Contains(got, "c で開く") {
			t.Errorf("%s of %s: want the note %v: %s", name, kind, want, got)
		}
	}
}

func TestBodyThreadsToldBeforePublishing(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	if n := f.prepare(t).BodyThreads; n != 0 {
		t.Fatalf("%d before any", n)
	}
	id := f.aboutBody(t, 0, 1)
	pv := f.prepare(t)
	if pv.BodyThreads != 1 {
		t.Fatalf("%d, want 1", pv.BodyThreads)
	}
	f.told(t, readmodel.ScreenPublish, readmodel.ApprovalScreenIn{Kind: readmodel.ScreenPublish, Publish: &pv}, true)
	if _, err := f.review.Resolve(context.Background(), pubUser, id); err != nil {
		t.Fatal(err)
	}
	if pv = f.prepare(t); pv.BodyThreads != 0 {
		t.Fatalf("%d once resolved", pv.BodyThreads)
	}
	f.told(t, readmodel.ScreenPublish, readmodel.ApprovalScreenIn{Kind: readmodel.ScreenPublish, Publish: &pv}, false)
}

func TestBodyThreadsToldBeforeRewriting(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.proposeAdding(t, pubUser, "足した行")
	id := f.aboutBody(t, 0, 1)
	pv := f.prepareEdit(t)
	if pv.BodyThreads != 1 {
		t.Fatalf("%d, want 1", pv.BodyThreads)
	}
	f.told(t, readmodel.ScreenEdit, readmodel.ApprovalScreenIn{Kind: readmodel.ScreenEdit, Edit: &pv}, true)
	if _, err := f.review.Resolve(context.Background(), pubUser, id); err != nil {
		t.Fatal(err)
	}
	if n := f.prepareEdit(t).BodyThreads; n != 0 {
		t.Fatalf("%d once resolved", n)
	}
}

// The same approval with and without the threads: the count is not in the fingerprint, and
// a screen read before a thread was begun still approves what it shows.
func TestBodyThreadsNotInTheFingerprint(t *testing.T) {
	t.Parallel()
	f := editable(t)
	want := f.proposeAdding(t, pubUser, "足した行")
	before := f.prepareEdit(t)
	f.aboutBody(t, 0, 1)
	after := f.prepareEdit(t)
	if before.BodyThreads != 0 || after.BodyThreads != 1 {
		t.Fatalf("counts %d and %d", before.BodyThreads, after.BodyThreads)
	}
	if a, b := jsonOfEdit(t, before), jsonOfEdit(t, after); a != b {
		t.Errorf("the count is in what the screen gives out:\n%s\n%s", a, b)
	}
	if _, err := f.publish.ApproveEdit(context.Background(), pubUser, before); err != nil {
		t.Fatalf("the screen read before the thread was not approved: %v", err)
	}
	f.send(t)
	if got := review.CanonBody(f.ghBody()); got != want {
		t.Errorf("sent %q, want %q", got, want)
	}
}

func jsonOfEdit(t *testing.T, pv readmodel.EditPreview) string {
	t.Helper()
	pv.ReadAt = pv.ProposedAt
	b, err := json.Marshal(pv)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The body changed by a rewrite accepted after the screen to publish was read: the screen's
// body is not sent, nor the new one unseen.
func TestAcceptedRewriteNeedsTheNewScreen(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := rewriteFix(t)
	old := f.prepare(t)
	f.draftBody(t, id, "短くした", "一行")
	if _, err := f.review.AcceptRewrite(ctx, pubUser, "", id, f.seenRewrite(t, id)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.publish.Approve(ctx, pubUser, pubApproveInput(old)); err == nil {
		t.Fatal("the screen from before the rewrite was approved")
	}
	if n := f.countRows(t, `SELECT count(*) FROM outbox`); n != 0 {
		t.Fatalf("%d operations queued", n)
	}
	now := f.prepare(t)
	if now.Body != "一行" {
		t.Fatalf("the screen read again shows %q", now.Body)
	}
	if _, err := f.publish.Approve(ctx, pubUser, pubApproveInput(now)); err != nil {
		t.Fatal(err)
	}
	f.send(t)
	if got := review.CanonBody(f.ghBody()); got != "一行" {
		t.Errorf("GitHub got %q", got)
	}
}
