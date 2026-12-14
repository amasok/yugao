package readmodel

import (
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// MessageText is err worded in l (i18n.Message) as a termsafe.Text, "" for nil: the exit
// where an error shown to a person (the CLI, the MCP tools, the TUI, the Web) goes through
// termsafe, once (Issue #155 段 c). The text inside an error is not made safe where the
// error is made; it is here.
func MessageText(l i18n.Lang, err error) termsafe.Text {
	if err == nil {
		return ""
	}
	return termsafe.TextOf(i18n.Message(l, err))
}
