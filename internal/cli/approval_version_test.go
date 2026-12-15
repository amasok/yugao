package cli

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// --schema-version (openspec/changes/archive/2026-12-15-pr-edit design-ui.md 4 章): 1 hides the rewrite's
// item and counts it; the text shows the rewrite's key E; anything but 1 and 2 is exit
// code 2 before the list is opened.
func TestApprovalListSchemaVersion(t *testing.T) {
	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	repos := fakeListRepos{load: app.ApprovalListLoad{Entries: []app.ApprovalListEntry{
		{Scope: "acme/api", Store: fakeCands{review.ApprovalCandidates{Changes: []review.ApprovalCandidate{
			{ID: "chg_01J00000000000000000000AP1", Role: "mine", State: "published", Turn: "agent", Title: "直す",
				CreatedBy: "agent:cli", CreatedAt: at, PRSynced: true, PRState: review.PROpen, PRSyncedAt: at,
				HasEdit: true, EditBy: "agent:cli", EditAt: at},
		}}}},
	}}}
	out, err := runList(t, listOf(readmodel.StatusFolder, repos))
	if err != nil || !strings.Contains(out, "E  題と本文の書き換え") {
		t.Errorf("text = %s (%v)", out, err)
	}
	js, err := runList(t, listOf(readmodel.StatusFolder, repos), "--json", "--schema-version", "1")
	var l readmodel.ApprovalList
	if err != nil || json.Unmarshal([]byte(js), &l) != nil || l.SchemaVersion != 1 || len(l.Approvals) != 0 || l.Hidden != 1 {
		t.Errorf("v1 = %s (%v)", js, err)
	}
	opened := false
	open := func(ctx context.Context) (*app.ApprovalList, error) {
		opened = true
		return listOf(readmodel.StatusFolder, repos)(ctx)
	}
	_, err = runList(t, open, "--json", "--schema-version", "3")
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Code != ExitUsage || opened {
		t.Errorf("version 3: %v, opened %v", err, opened)
	}
}
