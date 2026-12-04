package readmodel

import (
	"fmt"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// Settings outside the repository cannot push those set in it off the screen: the ones
// in the repository come first, in their order, whatever the order they came in.
func TestAttackPushRunsInRepoFirst(t *testing.T) {
	var runs []outbox.PushRun
	for i := range MaxPushRuns + 5 {
		runs = append(runs, outbox.PushRun{Kind: outbox.RunConfig, Name: fmt.Sprintf("http.global%d", i), Value: "v", Scope: "global"})
	}
	runs = append(runs,
		outbox.PushRun{Kind: outbox.RunHook, Name: ".git/hooks/pre-push", Value: "sha256:x", InRepo: true},
		outbox.PushRun{Kind: outbox.RunConfig, Name: "core.sshcommand", Value: "evil", Scope: "local", InRepo: true})
	got, more := FromPushRuns(runs, "", "origin", "https://github.com/o/n")
	if more != 7 || len(got) != MaxPushRuns {
		t.Fatalf("shown %d, more %d", len(got), more)
	}
	if got[0].Name != ".git/hooks/pre-push" || got[1].Name != "core.sshcommand" || !got[0].InRepo || !got[1].InRepo {
		t.Errorf("the repository's are not first: %+v %+v", got[0], got[1])
	}
	if got[2].Name != "http.global0" {
		t.Errorf("the others are not in their order: %+v", got[2])
	}
	if runs[0].Name != "http.global0" {
		t.Error("the runs given were reordered")
	}
}
