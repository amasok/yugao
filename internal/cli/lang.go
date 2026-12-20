package cli

import (
	"github.com/amasok/yugao/internal/i18n"
	"github.com/spf13/cobra"
)

// langAnnotation is where SetLang keeps the language on the root command.
const langAnnotation = "yugao.lang"

// SetLang makes l the display language of root and of every command under it (cmd/yugao's
// decideLang calls it once, before the commands run: openspec/changes/archive/2026-12-20-i18n/
// design-mechanism.md 2 章).
func SetLang(root *cobra.Command, l i18n.Lang) {
	if root.Annotations == nil {
		root.Annotations = map[string]string{}
	}
	root.Annotations[langAnnotation] = l.String()
}

// Lang is the display language of cmd: what SetLang put on its root, Japanese when nothing
// did (a command made in a test).
func Lang(cmd *cobra.Command) i18n.Lang {
	if cmd == nil {
		return i18n.Ja
	}
	if cmd.Root().Annotations[langAnnotation] == i18n.En.String() {
		return i18n.En
	}
	return i18n.Ja
}
