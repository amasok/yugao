package app

import "github.com/amasok/yugao/internal/i18n"

// The lines put in the input box of an agent's terminal (nudge.go, #433). They hold no
// character a shell or a dialog reads as more than text (nudgeSafe), and begin with no y, n,
// number or command's name.
var (
	tNudgeReview    = i18n.New("レビューの指摘を yugao の wait_for_review で受け取って対応して: 変更 %s", "Take the review from yugao with wait_for_review and address it: change %s")
	tNudgeReviewPR  = i18n.New("レビューの指摘を yugao の wait_for_review で受け取って対応して: 変更 %s PR %d", "Take the review from yugao with wait_for_review and address it: change %s PR %d")
	tNudgeRequest   = i18n.New("頼みごとを yugao の wait_for_request で受け取って対応して: 変更 %s", "Take the request from yugao with wait_for_request and do it: change %s")
	tNudgeRequestPR = i18n.New("頼みごとを yugao の wait_for_request で受け取って対応して: 変更 %s PR %d", "Take the request from yugao with wait_for_request and do it: change %s PR %d")
)
