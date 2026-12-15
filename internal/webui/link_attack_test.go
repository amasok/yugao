package webui

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// link_pr in the browser (#169 d, openspec/changes/archive/2026-12-15-link-own-pr design.md 5.4): the screen is
// approved and synced, never sent; whatever the sync does, the link stands and the result
// says it in words.

// linkApprove opens acme/api (whose screen is link_pr), approves it and gives its result.
func linkApprove(t *testing.T, syncErr error) (*crossFixture, result) {
	t.Helper()
	cf := newCross(t)
	cf.api.pub.link = true
	cf.api.pub.syncErr = syncErr
	cf.open("acme/api")
	id := cf.screenOf("acme/api").ID
	code, b := cf.begin(id)
	if code != 200 || len(b.Items) != 1 || b.Items[0].Kind != readmodel.ScreenLink {
		t.Fatalf("begin = %d %+v", code, b)
	}
	code, out := cf.finish(b)
	if code != 200 {
		t.Fatalf("finish = %d %+v", code, out)
	}
	return cf, resultOf(t, out, "acme/api")
}

func TestLinkApproveIsSyncedNotSent(t *testing.T) {
	t.Parallel()
	cf, r := linkApprove(t, nil)
	if !r.Approved || r.Kind != readmodel.ScreenLink || r.Message != "結びました → 取り込みました" || r.SentState != "" {
		t.Errorf("result = %+v", r)
	}
	if cf.api.pub.approvedN() != 1 || cf.api.pub.synced != 1 || cf.api.pub.sends != 0 {
		t.Errorf("approved %d, synced %d, sends %d", cf.api.pub.approvedN(), cf.api.pub.synced, cf.api.pub.sends)
	}
}

// The sync after the link fails: still approved (the link stands), and the words say so.
func TestLinkApproveSyncFailureKeepsTheApproval(t *testing.T) {
	t.Parallel()
	cf, r := linkApprove(t, &app.LinkedSyncError{Err: errors.New("GitHub 500 \x1b[31mboom")})
	if !r.Approved {
		t.Errorf("not approved: %+v", r)
	}
	if !strings.HasPrefix(r.Message, "結びました。取り込みに失敗しました") || strings.Contains(r.Message, "\x1b") {
		t.Errorf("message = %q", r.Message)
	}
	if cf.api.pub.sends != 0 {
		t.Errorf("sent %d times", cf.api.pub.sends)
	}
	// Another kind of error (the sync refused before it ran) is not the failed sync's words.
	_, r = linkApprove(t, app.ErrNotLinkedByProposal)
	if !r.Approved || strings.HasPrefix(r.Message, "結びました。取り込みに失敗しました") || !strings.HasPrefix(r.Message, "結びました。取り込んでいません") {
		t.Errorf("message = %q", r.Message)
	}
}

// A link_pr screen whose own repository is not its section's scope is not bound into a
// challenge (repoOf names LinkPreview's).
func TestLinkScreenOfAnotherRepositoryIsExcluded(t *testing.T) {
	t.Parallel()
	cf := newCross(t)
	cf.api.pub.link = true
	cf.open("acme/api")
	id := cf.screenOf("acme/api").ID
	cf.api.pub.scope = "acme/other" // the screen made again names another repository
	_, b := cf.begin(id)
	if len(b.Items) != 0 || len(b.Excluded) != 1 {
		t.Fatalf("begin = %+v", b)
	}
	if cf.api.pub.approvedN() != 0 || cf.api.pub.synced != 0 {
		t.Errorf("approved %d, synced %d", cf.api.pub.approvedN(), cf.api.pub.synced)
	}
}
