package app

import "github.com/amasok/yugao/internal/i18n"

// The words of the list of approvals (openspec/changes/archive/2026-12-14-approval-list design-output.md 3 章).
var (
	tScopeDuplicated = i18n.New("登録が重なっています", "the registration is duplicated")
	tListTimedOut    = i18n.New("時間が足りず読みませんでした。もう一度読んでください", "not read for lack of time; read again")
	tListUnreadable  = i18n.New("読めませんでした。TUI で開いてください", "could not be read; open it in the TUI")
)
