package readmodel

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// approval show says which steps a merge was approved with, never what they are on; and a
// preview's JSON has nothing of the plan (#258).
func TestRecordedCleanupHasNoPaths(t *testing.T) {
	ops := []outbox.Op{{ID: "op_1", ApprovalID: "ap_1", ApprovalKind: outbox.ApprovalMerge, Kind: outbox.KindMerge, State: outbox.Done,
		Merge: &outbox.MergePayload{Branch: "feat/x", Cleanup: &outbox.MergeCleanup{
			Fix:      &outbox.CleanupTree{Path: "/home/me/secret-fix", Branch: "yugao/fix-1"},
			Worktree: &outbox.CleanupTree{Path: "/home/me/secret-tree", Branch: "feat/x"}, Branch: "feat/x"}}}}
	r := recordedOf(ops, nil, RecordedPlace{}, 2)
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"cleanup":["fix","worktree","branch"]`) || strings.Contains(string(b), "secret") || strings.Contains(string(b), "feat/x") {
		t.Errorf("recorded = %s", b)
	}
	b, err = json.Marshal(MergePreview{Cleanup: &CleanupPlan{Items: []CleanupItem{{Path: "/home/me/secret-tree"}}}})
	if err != nil || strings.Contains(string(b), "secret") {
		t.Errorf("preview = %s, %v", b, err)
	}
}

// GitHub's branch comes first, then the rest of its change, named without their places when
// there are many.
func TestCleanupResultLine(t *testing.T) {
	done := func(s review.CleanupStep, shown string) CleanupDone {
		return CleanupDone{Step: s, State: review.CleanupDone, Shown: vis(shown)}
	}
	gh := []CleanupChange{{ChangeID: "c1", Number: 31, Steps: []CleanupDone{done(review.CleanupGHBranch, "feat/a")}}}
	here := CleanupResult{Changes: []CleanupChange{{ChangeID: "c2", Number: 32, Steps: []CleanupDone{done(review.CleanupBranch, "feat/b")}},
		{ChangeID: "c1", Number: 31, Steps: []CleanupDone{done(review.CleanupBase, "main"), done(review.CleanupWorktree, "~/w"), done(review.CleanupBranch, "feat/a")}}}}
	kept := CleanupResult{Changes: []CleanupChange{{ChangeID: "c1", Number: 31, Steps: []CleanupDone{
		{Step: review.CleanupBase, State: review.CleanupKept, Shown: "main", Why: "dirty"},
		{Step: review.CleanupGHBranch, State: review.CleanupFailed, Reason: review.KeptProtected, Shown: "feat/a", Why: "protected"}}}}}
	for _, c := range []struct {
		res    CleanupResult
		ja, en string
		bad    bool
	}{
		{here.WithBranches(gh), "#31 の片付け: GitHub のブランチ ✓ → main を早送り ✓ → worktree ✓ → ローカルのブランチ ✓ ・ #32 の片付け: ローカルのブランチ ✓ feat/b",
			"#31 cleaned up: GitHub's branch ✓ → main fast-forwarded ✓ → worktree ✓ → local branch ✓ · #32 cleaned up: local branch ✓ feat/b", false},
		{CleanupResult{}.WithBranches(gh), "#31 の片付け: GitHub のブランチ ✓ feat/a", "#31 cleaned up: GitHub's branch ✓ feat/a", false},
		{kept, "#31 の片付け: ⚠ main を早送りしませんでした: dirty → ⚠ GitHub のブランチ を消せませんでした: protected",
			"#31 cleaned up: ⚠ did not fast-forward main: dirty → ⚠ could not remove the GitHub's branch: protected", true},
		{CleanupResult{}, "", "", false},
	} {
		ja, bad := c.res.Line(i18n.Ja)
		en, _ := c.res.Line(i18n.En)
		if ja != c.ja || en != c.en || bad != c.bad {
			t.Errorf("got  %q (%v)\nwant %q\ngot  %q\nwant %q", ja, bad, c.ja, en, c.en)
		}
	}
	if len(here.Changes[1].Steps) != 3 || here.Changes[0].ChangeID != "c2" {
		t.Error("WithBranches changed what it was called on")
	}
}

// The browser's screen says selected what the approval signs, and why a row is not.
func TestWebCleanup(t *testing.T) {
	p := &CleanupPlan{Items: []CleanupItem{
		{Step: review.CleanupWorktree, Path: "/home/me/w", Shown: "~/w", Branch: "feat/a", Can: true},
		{Step: review.CleanupBranch, Shown: "feat/a", Branch: "feat/a\x1b[31m", Can: true, On: true},
		{Step: review.CleanupFix, None: true, Branch: "yugao/fix-1"}}}
	got, _ := webCleanup(p)
	if got[0].Selected || !got[0].CanPick || got[0].Place != "~/w" || got[1].Selected || got[1].CanPick || got[1].Why == "" ||
		strings.Contains(got[1].Branch.String(), "\x1b") || !got[2].None || got[2].CanPick {
		t.Errorf("rows = %+v", got)
	}
	p.Items[0].On = true
	if got, _ := webCleanup(p); !got[0].Selected || !got[1].Selected || got[1].Why != "" {
		t.Errorf("with the worktree: %+v", got)
	}
}

// Every reason has words of its own in both languages, and a file's name is made safe.
func TestCleanupWhy(t *testing.T) {
	seen := map[string]review.CleanupReason{}
	for _, r := range []review.CleanupReason{review.KeptOutside, review.KeptUnpushed, review.KeptDirty, review.KeptIgnored, review.KeptLocked,
		review.KeptBusy, review.KeptSettings, review.KeptMoved, review.KeptBaseBranch, review.KeptBaseDirty, review.KeptBaseNotFF,
		review.KeptBaseMoved, review.KeptOtherPR, review.KeptProtected, review.KeptFork, review.KeptGHAuto, review.FailedStep} {
		for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
			s := string(CleanupWhy(l, r, review.WorktreeCheck{}))
			if o, ok := seen[s]; s == "" || ok {
				t.Errorf("%s: %q, as %s", r, s, o)
			}
			seen[s] = r
		}
	}
	s := string(CleanupWhy(i18n.Ja, review.KeptDirty, review.WorktreeCheck{Names: []string{"a\x1b[31m\nb"}, Count: 2}))
	if strings.ContainsAny(s, "\x1b\n") || !strings.Contains(s, "2 ファイル") {
		t.Errorf("dirty = %q", s)
	}
}
