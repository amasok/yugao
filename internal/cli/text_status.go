package cli

import (
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The texts status and approval show print (Issue #46, openspec/changes/archive/2026-12-20-i18n/tasks.md 段
// 12), in the command's language.
var (
	// status.go: the rows' marks, as the cross-repo view shows them.
	tMarkFailed   = i18n.New("✗ 失敗", "✗ failed")
	tMarkHeld     = i18n.New("⏸ 保留", "⏸ held")
	tMarkSending  = i18n.New("⇡ 送り出し中", "⇡ sending")
	tMarkUser     = i18n.New("● あなたの番", "● your turn")
	tMarkAgent    = i18n.New("◆ エージェント", "◆ agent")
	tMarkPRClosed = i18n.New("✗ PR 閉じた", "✗ PR closed")
	markTexts     = map[string]i18n.Text{
		readmodel.MarkFailed:   tMarkFailed,
		readmodel.MarkHeld:     tMarkHeld,
		readmodel.MarkSending:  tMarkSending,
		readmodel.MarkUser:     tMarkUser,
		readmodel.MarkAgent:    tMarkAgent,
		readmodel.MarkPRClosed: tMarkPRClosed,
	}

	tRowAwaiting    = i18n.New("返事がまだ %d", "awaiting reply %d")
	tRowBaseMoved   = i18n.New("⚠ base が %s に変わった", "⚠ base changed to %s")
	tRowUnresolved  = i18n.New("未解決 %d", "open %d")
	tRowMore        = i18n.New("ほか %d 件", "%d more")
	tStatusTotals   = i18n.New("あなたの番・保留・失敗 %d 件 (エージェント %d・送り出し中 %d)。承認は yugao (TUI) で開きます", "Your turn, held or failed: %d (agent %d, sending %d). Approvals open in yugao (the TUI)")
	tPlannedNotRead = i18n.New("PR 予定: %s", "Planned PRs: %s")
	tPlannedHead    = i18n.New("PR 予定 (worktree・yugao の変更なし)", "Planned PRs (worktrees with no yugao change)")
	tPlannedNone    = i18n.New("  PR 予定のブランチはありません", "  No planned branches")
	tPlannedExcl    = i18n.New("対象外 %d", "excluded %d")
	tPlannedNoBr    = i18n.New("ブランチなし %d", "no branch %d")
	tReviewsDirect  = i18n.New("あなたに依頼", "Asked of you")
	tReviewsTeam    = i18n.New("チームに依頼", "Asked of a team")
	tReviewsNone    = i18n.New("指定なし・見るだけ", "Not requested (just looking)")
	tReviewsNotRead = i18n.New("レビューを頼まれた PR: %s", "Pull requests to review: %s")
	tReviewsRetry   = i18n.New(" (%d 秒後に読めます)", " (readable in %d seconds)")
	tReviewsHead    = i18n.New("レビューを頼まれた PR (%s に読みました)", "Pull requests to review (read at %s)")
	tReviewsOver    = i18n.New("  ほか %d 件 (検索の件数を超えました)", "  %d more (over the search's count)")
	tReviewsEmpty   = i18n.New("  なし", "  none")
	tReviewDraft    = i18n.New("下書き", "draft")
	tReviewing      = i18n.New("▸ レビュー中", "▸ reviewing")
	tReviewAnswered = i18n.New("・返事あり %d", ", answered %d")
	tReviewTeamQ    = i18n.New("チーム?", "team?")

	// approval.go
	tSendReply     = i18n.New("返信", "reply")
	tSendComment   = i18n.New("コメント", "comment")
	tSendResolve   = i18n.New("解決", "resolve")
	tSendReviewers = i18n.New("レビューの依頼", "review request")
	tSendReview    = i18n.New("レビュー", "review")
	tSendLine      = i18n.New("行のコメント", "line comment")
	tSendBody      = i18n.New("本文", "body")
	tSendEdit      = i18n.New("書き換え", "rewrite")
	tSendPush      = i18n.New("push", "push")
	tSendPR        = i18n.New("PR", "PR")
	tSendMerge     = i18n.New("merge", "merge")
	tSendDelete    = i18n.New("GitHub のブランチの削除", "deletion of GitHub's branch")
	tSendArtifact  = i18n.New("artifact", "artifact")
	sendNames      = map[string]i18n.Text{
		"put_artifact":    tSendArtifact,
		"push_branch":     tSendPush,
		"create_pr":       tSendPR,
		"reply_thread":    tSendReply,
		"comment_pr":      tSendComment,
		"resolve_thread":  tSendResolve,
		"request_reviews": tSendReviewers,
		"merge_pr":        tSendMerge,
		"delete_branch":   tSendDelete,
		"submit_review":   tSendReview,
		"review_thread":   tSendLine,
		"review_body":     tSendBody,
		"update_pr":       tSendEdit,
	}
	tStateHeld    = i18n.New("保留", "held")
	tStateFailed  = i18n.New("失敗", "failed")
	tStatePending = i18n.New("送る前", "pending")
	tStateSending = i18n.New("送り中", "sending")
	tStateWaiting = i18n.New("GitHub が merge 中", "GitHub is merging")
	tStateDone    = i18n.New("済み", "done")
	// stateNames are the states counted on the record's line.
	stateNames = []struct {
		state string
		name  i18n.Text
	}{
		{"held", tStateHeld}, {"failed", tStateFailed}, {"pending", tStatePending}, {"sending", tStateSending},
		{"waiting", tStateWaiting}, {"done", tStateDone},
	}

	tShowNoScreens  = i18n.New("いま承認できるものはありません", "Nothing can be approved now")
	tShowNotOpen    = i18n.New("%s %s  開けません: %s", "%s %s  does not open: %s")
	tShowWhySep     = i18n.New("。", "; ")
	tShowReapprove  = i18n.New("承認し直す", "approve again")
	tShowProposalAt = i18n.New("%s の案の値で", "with the values proposed at %s")
	tShowSyncedAt   = i18n.New("%s に取り込んだ値で", "with the values synced at %s")
	tShowLink       = i18n.New("  PR #%d %s → %s %s (%s、案: %s)", "  PR #%d %s → %s %s (%s, proposed by %s)")
	tShowHidden     = i18n.New("  ほかに TUI でだけ見える項目 %d 件", "  %d more items seen only in the TUI")
	tShowLast       = i18n.New("最後の承認 (%s、%s)", "Last approval (%s, %s)")
	tShowPrint      = i18n.New("  指紋 %s (署名は TUI が確かめます)", "  fingerprint %s (the TUI checks the signature)")
	tShowFoot       = i18n.New("承認は yugao (TUI) の S で送るもの (マージは M) でします。GitHub の値は開くときに確かめ、TUI の画面が正です", "Approve them with S, what to send (the merge: M), in yugao (the TUI). GitHub's values are checked when it opens, and the TUI's screen is what counts")
	tShowBodyInTUI  = i18n.New("(本文は TUI で)", "(body in the TUI)")
	tShowCannotSend = i18n.New("(送れません: %s)", "(cannot send: %s)")
	tShowNotPicked  = i18n.New("(選ばない)", "(not picked)")
)
