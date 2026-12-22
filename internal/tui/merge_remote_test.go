package tui

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// GitHub's branch and the base's fast-forward on the screens (#258, openspec/changes/
// archive/2026-12-23-pr-followup design-merge.md 2・3.6・4 章).

// mergeCleaningAll is the screen to merge with every row of the cleanup.
func mergeCleaningAll(id string, edit func(gh, base *readmodel.CleanupItem)) *mergeView {
	ms := mergeCleaning(id, nil)
	gh := readmodel.CleanupItem{Step: review.CleanupGHBranch, Shown: "feat/due-date", Branch: "feat/due-date", Can: true, On: true}
	base := readmodel.CleanupItem{Step: review.CleanupBase, Path: "/home/me/src/tasknote", Shown: "~/src/tasknote", Branch: "main", Can: true, On: true,
		URL: "git@github.com:acme/tasknote.git", Runs: []readmodel.FFRun{{PushRun: readmodel.PushRun{Kind: outbox.RunConfig,
			Name: "credential.helper", Value: "osxkeychain", Origin: "~/.gitconfig", Command: true}}}}
	if edit != nil {
		edit(&gh, &base)
	}
	ms.pv.Cleanup.Items = slices.Insert(ms.pv.Cleanup.Items, 2, gh, base)
	return ms
}

func TestMergeRemoteRows(t *testing.T) {
	t.Parallel()
	keep := func(it *readmodel.CleanupItem, r review.CleanupReason) {
		it.Can, it.On, it.Why = false, false, readmodel.StepWhy(i18n.Ja, it.Step, r, review.WorktreeCheck{})
	}
	for name, tc := range map[string]struct {
		edit      func(gh, base *readmodel.CleanupItem)
		has, lack []string
	}{
		"all may go": {nil, []string{
			"[✓] GitHub のブランチを消す   feat/due-date (リポジトリの設定: 自動では消さない)",
			"[✓] main を早送りする         ~/src/tasknote (main を開いている所、きれい)",
			"取り先 git@github.com:acme/tasknote.git ・ merge のコミットまで ・ フックは動かしません",
			"credential.helper = osxkeychain",
		}, []string{"[-]"}},
		"kept": {func(gh, base *readmodel.CleanupItem) {
			keep(gh, review.KeptGHAuto)
			keep(base, review.KeptBaseDirty)
		}, []string{
			"[-] GitHub のブランチを消す   feat/due-date", "GitHub が消します (リポジトリの設定)",
			"[-] main を早送りする         ~/src/tasknote", "開いている作業ツリーがきれいでないか、動かせない状態です",
		}, []string{"自動では消さない"}},
		"not checked out, and gone": {func(gh, base *readmodel.CleanupItem) {
			gh.None, gh.Can, base.Path, base.Shown = true, false, "", ""
		}, []string{
			"[ ] GitHub のブランチを消す   ─ ありません",
			"[✓] main を早送りする         (開いている作業ツリーなし。ブランチだけ進めます)",
		}, nil},
		"a long base": {func(_, base *readmodel.CleanupItem) { base.Branch = "release/2026-12-maintenance" }, []string{
			"[✓] base を早送りする         ~/src/tasknote (release/2026-12-maintenance を開いている所、きれい)",
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := viewModel(t, nil)
			m.width, m.height = 120, 34
			m.pushView(mergeCleaningAll(m.changeID, tc.edit))
			s := ansi.Strip(m.render())
			t.Logf("\n%s", s)
			at := -1
			for _, x := range []string{"worktree を消す", "ローカルのブランチを消す", "GitHub のブランチを消す", "を早送りする", "@f の worktree を消す"} {
				i := strings.Index(s, x)
				if i <= at {
					t.Errorf("%q is out of order", x)
				}
				at = i
			}
			for _, x := range tc.has {
				if !strings.Contains(s, x) {
					t.Errorf("lacks %q", x)
				}
			}
			for _, x := range tc.lack {
				if strings.Contains(s, x) {
					t.Errorf("has %q", x)
				}
			}
		})
	}
}

// space reaches GitHub's branch and the base, and y approves what is left in.
func TestMergeRemoteKeys(t *testing.T) {
	t.Parallel()
	p := &fakeMerger{}
	m, c := viewModel(t, func(o *Options) { o.Publish = p })
	m.pushView(mergeCleaningAll(c.ov.ID, nil))
	for _, k := range []string{"j", "j", "space", "j", "space"} {
		keyCmd(m, k)
	}
	keyCmd(m, "y")()
	got := p.approved[0].Cleanup
	if !got.Chosen(0) || !got.Chosen(1) || got.Chosen(2) || got.Chosen(3) {
		t.Errorf("approved %+v", got.Items)
	}
}

// How GitHub's branch went is said with the rest, in the order done; alone when sent again.
func TestRemoteCleanupSaid(t *testing.T) {
	t.Parallel()
	cl := &fakeCleaner{}
	m, _ := viewModel(t, func(o *Options) { o.Cleanup = cl })
	id := review.ChangeID(m.changeID)
	gh := func(s review.CleanupState, r review.CleanupReason) []readmodel.CleanupChange {
		return []readmodel.CleanupChange{{ChangeID: id, Number: 31, Steps: []readmodel.CleanupDone{{Step: review.CleanupGHBranch, State: s, Reason: r,
			Shown: "feat/due-date", Why: readmodel.StepWhy(i18n.Ja, review.CleanupGHBranch, r, review.WorktreeCheck{})}}}}
	}
	run := func(branches []readmodel.CleanupChange, steps ...readmodel.CleanupDone) string {
		var res readmodel.CleanupResult
		if len(steps) > 0 {
			res.Changes = []readmodel.CleanupChange{{ChangeID: id, Number: 31, Steps: steps}}
		}
		m.gotSend(sendMsg{res: readmodel.SendResult{Merged: []string{m.changeID}, Branches: branches, Stopped: "x"}})
		m.gotCleaned(cleanedMsg{res: res})
		return m.status
	}
	base := readmodel.CleanupDone{Step: review.CleanupBase, State: review.CleanupDone, Shown: "main"}
	here := cleanedResult().Changes[0].Steps
	if got := run(gh(review.CleanupDone, ""), append([]readmodel.CleanupDone{base}, here...)...); m.isErr ||
		got != "#31 の片付け: GitHub のブランチ ✓ → main を早送り ✓ → worktree ✓ → ローカルのブランチ ✓" {
		t.Errorf("all: %q", got)
	}
	if got := run(gh(review.CleanupFailed, review.KeptProtected)); !m.isErr ||
		got != "#31 の片付け: ⚠ GitHub のブランチ を消せませんでした: GitHub の保護のルールがあります" {
		t.Errorf("refused: %q", got)
	}
	base.State, base.Why = review.CleanupKept, "わけ"
	if got := run(gh(review.CleanupKept, review.KeptOtherPR), base); !m.isErr ||
		got != "#31 の片付け: ⚠ GitHub のブランチ を残しました: ほかの開いた PR が使っています → ⚠ main を早送りしませんでした: わけ" {
		t.Errorf("kept: %q", got)
	}
	if got := run(nil); got != "x" {
		t.Errorf("said twice: %q", got)
	}
	m.gotSend(sendMsg{res: readmodel.SendResult{Branches: gh(review.CleanupDone, "")}})
	if m.isErr || m.status != "#31 の片付け: GitHub のブランチ ✓ feat/due-date" {
		t.Errorf("sent again: %q", m.status)
	}
}

// A merged change whose GitHub branch was not deleted: the overview says so, and r and x
// work on it.
func TestStuckBranchOnAClosedChange(t *testing.T) {
	t.Parallel()
	p := &fakeMerger{}
	m, _ := viewModel(t, func(o *Options) { o.Publish = p })
	m.ov.State = "closed"
	ap := string(outbox.ApprovalMerge)
	m.ov.Outbox = []readmodel.PublishOp{{ID: "a", Approval: ap, Kind: "merge_pr", State: "done"},
		{ID: "b", Approval: ap, Kind: "delete_branch", State: "failed", Message: "GitHub が断りました"}}
	s := ansi.Strip(strings.Join(m.overviewOutbox(120), "\n"))
	for _, want := range []string{"merge ✓ → GitHub のブランチを消す", "GitHub が断りました", "r もう一度 (失敗したとき)  x 捨てる (merge はそのままです)"} {
		if !strings.Contains(s, want) {
			t.Errorf("lacks %q in\n%s", want, s)
		}
	}
	if strings.Contains(s, "承認し直す") {
		t.Errorf("offers a screen that does not open:\n%s", s)
	}
	if _, ok := m.publishOverviewKey("x"); !ok || m.confirm == nil {
		t.Error("x does not ask")
	}
}
