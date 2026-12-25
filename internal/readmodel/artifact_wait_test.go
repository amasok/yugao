package readmodel

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// The artifacts to put on a change's pull request, among the approvals waiting of the
// dashboard (#387, openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 7 章).

func TestDashApprovalsHaveArtifacts(t *testing.T) {
	t.Parallel()
	row := func(id, mark string, a CrossArtifacts) CrossRow {
		return CrossRow{Repo: "api", ChangeID: id, State: "published", PRNumber: 7, Title: "t", Mark: mark, Artifacts: a}
	}
	api := CrossRepo{Key: "api", Name: "api", Status: CrossOK, Rows: []CrossRow{
		row("chg_draft", MarkAgent, CrossArtifacts{Drafts: 1}),
		row("chg_held", MarkAgent, CrossArtifacts{Held: 1}),
		row("chg_failed", MarkAgent, CrossArtifacts{Failed: 1}),
		row("chg_waiting", MarkAgent, CrossArtifacts{Waiting: 1}), // on its way: nothing to do
		row("chg_none", MarkAgent, CrossArtifacts{}),
	}}
	var got []string
	for _, r := range DashRows([]CrossRepo{api}, nil, nil, nil)[DashApprovals] {
		got = append(got, r.ChangeID)
	}
	slices.Sort(got)
	if want := []string{"chg_draft", "chg_failed", "chg_held"}; !slices.Equal(got, want) {
		t.Errorf("the approvals = %v, want %v", got, want)
	}
	// The counts are the TUI's: --json's shape is as before.
	b, err := json.Marshal(api.Rows[0])
	if err != nil || strings.Contains(strings.ToLower(string(b)), "artifact") {
		t.Errorf("json = %s, %v", b, err)
	}
}

// An approval thrown away by aligning the base is named to the browser, an artifact's too;
// a kind of no list is not.
func TestAlignNamesTheArtifactDropped(t *testing.T) {
	t.Parallel()
	w := webAlign(&AlignBasePreview{Dropped: []string{ScreenArtifact, ScreenRespond, "\x1b[2J"}})
	if want := []string{ScreenArtifact, ScreenRespond, "?"}; !slices.Equal(w.Dropped, want) {
		t.Errorf("dropped = %q, want %q", w.Dropped, want)
	}
}
