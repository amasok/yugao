package readmodel

import (
	"encoding/json"
	"strings"
	"testing"
)

// A commit's plans in an approval (openspec/changes/local-canvas design-publish.md 1.1):
// those of the threads every agent may read, left out when there are none.
func TestApprovalCommitPlans(t *testing.T) {
	t.Parallel()
	in := ApprovalScreenIn{Kind: ScreenPublish, AsOf: approvalAt, Publish: &PublishPreview{Repo: "octo/api", Commits: []PublishCommit{
		{OID: strings.Repeat("a", 40), Subject: "one", Plans: []CommitPlan{{Thread: "t_hidden", Version: 2}, {Thread: "t_seen", Version: 3}}},
		{OID: strings.Repeat("b", 40), Subject: "two", Plans: []CommitPlan{{Thread: "t_hidden", Version: 1}}},
		{OID: strings.Repeat("c", 40), Subject: "three"},
	}}}
	a := ApprovalOf(approvalAt, mine(), []ApprovalScreenIn{in}, map[string]bool{"t_seen": true}, nil, ApprovalSchemaVersion)
	b, err := json.Marshal(a.Screens[0].Push.Commits)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"oid":"` + strings.Repeat("a", 40) + `","subject":"one","unreviewed":false,"plans":[{"thread":"t_seen","version":3}]},` +
		`{"oid":"` + strings.Repeat("b", 40) + `","subject":"two","unreviewed":false},` +
		`{"oid":"` + strings.Repeat("c", 40) + `","subject":"three","unreviewed":false}]`
	if string(b) != want {
		t.Errorf("commits = %s\nwant %s", b, want)
	}

	// The browser's screen, which does not draw them and is what its approval is bound to, has
	// none.
	w, err := json.Marshal(WebScreenOf(in, map[string]bool{"t_seen": true}))
	if err != nil {
		t.Fatal(err)
	}
	if s := string(w); !strings.Contains(s, `"subject":"one"`) || strings.Contains(s, `"plans"`) {
		t.Errorf("web screen = %s", s)
	}

	// The JSON from before the plans reads as commits with none.
	var old ApprovalCommit
	if err := json.Unmarshal([]byte(`{"oid":"abc","subject":"s","unreviewed":true}`), &old); err != nil || old.Plans != nil || !old.Unreviewed {
		t.Errorf("old = %+v, %v", old, err)
	}
}
