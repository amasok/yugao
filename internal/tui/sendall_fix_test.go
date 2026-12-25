package tui

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The accepted fix (@f) on the confirmation to send (openspec/changes/archive/2026-12-17-tui-redesign
// design-send.md 2.3, R6-1c): under the push, its worktree, files, changes not committed
// and the agent's word; its marks first among the warnings; d shows its diff.

// fixDiffs is Options.Publish reading the fix's diff only.
type fixDiffs struct {
	Publisher
	mu    sync.Mutex
	asked []string
}

func (p *fixDiffs) FixDiff(_ context.Context, id string) (readmodel.Diff, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked = append(p.asked, id)
	return readmodel.Diff{BaseOID: strings.Repeat("1", 40), HeadOID: strings.Repeat("2", 40),
		Files: []readmodel.DiffFile{sampleFile()}}, nil
}

func TestSendAllShowsTheFix(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.Update(winSize(140, 50))
	p := &fixDiffs{}
	m.opt.Publish = p
	head, fix := strings.Repeat("1", 40), strings.Repeat("2", 40)
	pv := readmodel.RespondPreview{ChangeID: "c1", Repo: "o/r", Number: 61, Viewer: "me", Head: "feat/x", LocalOID: fix,
		GitHubOID: head, Push: true, Commits: []readmodel.PublishCommit{{OID: fix, Subject: "Cap the backoff"}},
		Warnings: []termsafe.Text{"⚠ @f の修正が .github/ の下を変えます: .github/workflows/ci.yml"},
		Fix: &readmodel.RespondFix{Request: "req_1", Worktree: termsafe.PathText("/w/r/.worktrees/yugao-fix-o-r-61"),
			Branch: "yugao/fix-61", HeadOID: head, OID: fix, Dirty: true, Note: termsafe.TextOf("テストは通った"),
			Files: []readmodel.FixFile{{Path: termsafe.PathText("a.go"), Status: "M", Added: 3, Deleted: 1},
				{Path: termsafe.PathText(".github/workflows/ci.yml"), Status: "M", Added: 1, Deleted: 0}}}}
	m.pushView(respSend(pv))
	s := screenOf(m)
	for _, want := range []string{"@f の修正: /w/r/.worktrees/yugao-fix-o-r-61 (yugao/fix-61) ・ 1111111 → 2222222",
		"M  a.go  +3 −1", "書きかけがあります", "agent の申告 (yugao は確かめていません)「テストは通った」",
		"d で修正の差分の全文", ".github/workflows/ci.yml"} {
		if !strings.Contains(s, want) {
			t.Errorf("screen lacks %q:\n%s", want, s)
		}
	}
	press(m, "d")
	cmd := m.top().(*sendAllView)
	if !cmd.showDiff {
		t.Fatal("d did not show the diff")
	}
}

// The fix's diff is read with FixDiff (not the unreviewed commits'), even with none
// unreviewed.
func TestSendAllFixDiffRead(t *testing.T) {
	t.Parallel()
	m := diffModel([]readmodel.DiffFile{sampleFile()})
	m.Update(winSize(120, 40))
	p := &fixDiffs{}
	m.opt.Publish = p
	pv := readmodel.RespondPreview{ChangeID: "c1", Push: true, Fix: &readmodel.RespondFix{Request: "req_1", HeadOID: strings.Repeat("1", 40), OID: strings.Repeat("2", 40)}}
	ss := respSend(pv)
	m.pushView(ss)
	cmd := ss.key(m, "d")
	if cmd == nil {
		t.Fatal("d read nothing")
	}
	m.Update(cmd())
	if len(p.asked) != 1 || p.asked[0] != "c1" || ss.diff == nil {
		t.Fatalf("asked %v, diff %v", p.asked, ss.diff)
	}
	if s := screenOf(m); !strings.Contains(s, "未レビューの差分 (1111111 から)") {
		t.Errorf("screen:\n%s", s)
	}
}
