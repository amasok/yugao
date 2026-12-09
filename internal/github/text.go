package github

import "github.com/amasok/yugao/internal/i18n"

// The reasons kept with a repository or a search that could not be read, in both languages
// (Issue #46). They are kept in the language of when they were read (design.md 4.4).
var (
	tNotFound  = i18n.New("見つかりません", "not found")
	tForbidden = i18n.New("権限がありません (%s)", "no permission (%s)")
	tUnread    = i18n.New("読めませんでした", "could not be read")
)
