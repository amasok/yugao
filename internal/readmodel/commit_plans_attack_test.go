package readmodel

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/termsafe"
)

// Very many plans on very many commits stay within the bound of the output, and what is left
// out is counted.
func TestApprovalCommitPlansBounded(t *testing.T) {
	t.Parallel()
	visible := map[string]bool{}
	var plans []CommitPlan
	for i := range 300 {
		id := fmt.Sprintf("th_%026d", i)
		visible[id] = true
		plans = append(plans, CommitPlan{Thread: id, Version: 1})
	}
	var cs []PublishCommit
	for i := range MaxApprovalCommits + 5 {
		cs = append(cs, PublishCommit{OID: fmt.Sprintf("%040d", i), Subject: termsafe.TextOf("s"), Plans: plans})
	}
	in := ApprovalScreenIn{Kind: ScreenPublish, AsOf: approvalAt, Publish: &PublishPreview{Repo: "octo/api", Commits: cs}}
	a := ApprovalOf(approvalAt, mine(), []ApprovalScreenIn{in}, visible, nil, ApprovalSchemaVersion)
	if n := ApprovalSize(a); n > MaxApprovalOutput {
		t.Fatalf("%d bytes", n)
	}
	p := a.Screens[0].Push
	if got := len(p.Commits) + p.MoreCommits; got != len(cs) {
		t.Errorf("%d + %d commits, want %d", len(p.Commits), p.MoreCommits, len(cs))
	}
	b, err := json.Marshal(a)
	if err != nil || len(p.Commits) == 0 || !strings.Contains(string(b), `"plans"`) {
		t.Errorf("no commit left: %d %v", len(p.Commits), err)
	}
}

// A thread's id and version written from outside are washed.
func TestApprovalCommitPlansWashed(t *testing.T) {
	t.Parallel()
	evil := "th_\x1b]52;c;aGk=\x07‮x"
	in := ApprovalScreenIn{Kind: ScreenPublish, AsOf: approvalAt, Publish: &PublishPreview{Repo: "octo/api", Commits: []PublishCommit{
		{OID: strings.Repeat("a", 40), Subject: "one", Plans: []CommitPlan{{Thread: evil, Version: -3}}}}}}
	a := ApprovalOf(approvalAt, mine(), []ApprovalScreenIn{in}, map[string]bool{evil: true}, nil, ApprovalSchemaVersion)
	p := a.Screens[0].Push.Commits[0].Plans
	if len(p) != 1 || strings.ContainsAny(p[0].Thread, "\x1b\x07‮") || p[0].Version != 0 {
		t.Errorf("plans = %+v", p)
	}
}
