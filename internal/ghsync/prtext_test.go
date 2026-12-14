package ghsync

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/github"
)

// The reading keeps the pull request's title and body exactly as GitHub gave them (#166,
// openspec/changes/archive/2026-12-15-pr-edit design.md 3.3・4.1): not cut, not made safe, \r\n kept; the
// sync copies them, the rewrite's screen compares them.
func TestCheckReadKeepsTheRawTitleAndBody(t *testing.T) {
	got := branchCases()[0]
	got.PR.ID = "PR_1"
	got.PR.State = "OPEN"
	got.PR.HeadRefOID = strings.Repeat("a", 40)
	got.Viewer = github.Viewer{ID: "U_kgDOAAAAAQ", Login: "me"}
	title := "  題‮\t "
	body := "本文\r\n\x1b[31m" + strings.Repeat("a", 70000)
	got.PR.Title, got.PR.Body = title, body
	read, err := checkRead(got, branchLink)
	if err != nil {
		t.Fatal(err)
	}
	if read.RawTitle != title || read.RawBody != body {
		t.Errorf("not kept as GitHub's: %q, %d bytes", read.RawTitle, len(read.RawBody))
	}
	if read.Snapshot.Title != "" || read.Snapshot.Body != "" || read.Snapshot.TextRead {
		t.Errorf("the reading's snapshot has text before the sync copies it: %+v", read.Snapshot)
	}
}
