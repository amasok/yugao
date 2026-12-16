package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// What an agent makes up about its fix (paths, note, branch) is not drawn as controls on
// the confirmation to send, whatever the width and the number of files.
func TestSendAllFixAttackDrawsNoControls(t *testing.T) {
	t.Parallel()
	evil := "\x1b[2J\x1b]0;pwned\x07‮"
	head, fix := strings.Repeat("1", 40), strings.Repeat("2", 40)
	var files []readmodel.FixFile
	for i := 0; i < 250; i++ {
		files = append(files, readmodel.FixFile{Path: termsafe.PathText(fmt.Sprintf("d%d/%s%s.go", i, evil, strings.Repeat("x", 300))),
			Status: "M", Added: i, Deleted: -1})
	}
	for _, w := range []int{20, 60, 140} {
		m := diffModel([]readmodel.DiffFile{sampleFile()})
		m.Update(winSize(w, 30))
		pv := readmodel.RespondPreview{ChangeID: "c1", Repo: "o/r", Number: 61, Viewer: "me", Head: "feat/x", LocalOID: fix,
			GitHubOID: head, Push: true,
			Fix: &readmodel.RespondFix{Request: "req_1", Worktree: termsafe.PathText("/w/" + evil), Branch: "yugao/fix-61",
				HeadOID: head, OID: fix, Dirty: true, Note: termsafe.TextOf(evil + strings.Repeat("あ", 3000)), Files: files}}
		m.pushView(respSend(pv))
		s := screenOf(m)
		for _, bad := range []string{"\x1b[2J", "\x1b]0;", "\x07", "‮"} {
			if strings.Contains(s, bad) {
				t.Errorf("width %d: %q was drawn", w, bad)
			}
		}
		press(m, "d", "j", "k", "esc")
	}
}
