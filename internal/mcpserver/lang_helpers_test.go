package mcpserver

import (
	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The helpers of the tests written before the texts took the server's language
// (openspec/changes/archive/2026-12-20-i18n/design.md 4.2): they use Japanese, the language the tests run in
// (testguard).

// cutMark ends a line cut because it is too long for any page, in Japanese.
var cutMark = tCutMark.In(i18n.Ja)

// instructions are the server's instructions without the paragraph on repo, in Japanese,
// with every group listed.
var instructions = (&Server{Lang: i18n.Ja}).instructions()

// page is pageIn in Japanese.
func page(files []readmodel.DiffFile, start pos, budget int) ([]readmodel.DiffFile, *pos) {
	return pageIn(i18n.Ja, files, start, budget)
}

// cutLine is cutLineIn in Japanese.
func cutLine(l readmodel.DiffLine) readmodel.DiffLine { return cutLineIn(i18n.Ja, l) }

// fitWait is fitWaitIn in Japanese.
func fitWait(res readmodel.WaitResult) readmodel.WaitResult { return fitWaitIn(i18n.Ja, res) }

// askPromptText is the prompt's words in Japanese, of the server's own repository, with
// no tool prefix.
func askPromptText(question string, p app.AskPoint) string {
	return askPromptTextIn(i18n.Ja, ToolPrefix{}, question, "", p)
}
