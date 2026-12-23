package archtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The agents' entry points neither read nor change the user's setting [review]
// approve_proposal (#303, openspec/changes/archive/2026-12-23-approve-proposal design.md 1・5 章): their code
// does not name it, nor why it is not used, nor that a screen's kind is an agent's.
func TestAgentEntryPointsNeverNameApproveProposal(t *testing.T) {
	seen := 0
	for _, dir := range agentEntryPoints {
		entries, err := os.ReadDir(filepath.Join(moduleRoot, dir))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			n := e.Name()
			if !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
				continue
			}
			b, err := os.ReadFile(filepath.Join(moduleRoot, dir, n))
			if err != nil {
				t.Fatal(err)
			}
			seen++
			for _, w := range []string{"approve_proposal", "ApproveProposal", "FromProposal"} {
				if strings.Contains(string(b), w) {
					t.Errorf("%s/%s names %s", dir, n, w)
				}
			}
		}
	}
	if seen == 0 {
		t.Fatal("no file was looked at")
	}
}
