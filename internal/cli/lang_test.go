package cli

import (
	"testing"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/i18n"
)

// withLang runs the rest of the test with i18n's default language l and YUGAO_LANG set to
// it (what cmd/yugao's root decides from), and puts the default back to Japanese after it.
// Give the same l to the root with SetLang. Not with t.Parallel (t.Setenv forbids it): the
// default is the process's.
func withLang(t *testing.T, l i18n.Lang) {
	t.Helper()
	t.Setenv("YUGAO_LANG", l.String())
	i18n.SetDefault(l)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
}

// The language SetLang puts on the root is every command's under it; a command whose root
// has none (made in a test) is in Japanese.
func TestSetLang(t *testing.T) {
	withLang(t, i18n.En)
	root := &cobra.Command{Use: "yugao"}
	cmds := Commands(nil)
	root.AddCommand(cmds...)
	if Lang(root) != i18n.Ja || Lang(cmds[0]) != i18n.Ja {
		t.Errorf("without SetLang: %v, %v; want ja", Lang(root), Lang(cmds[0]))
	}
	SetLang(root, i18n.En)
	sub, _, err := root.Find([]string{"thread", "list"})
	if err != nil || sub == root {
		t.Fatalf("no thread list: %v", err)
	}
	for _, c := range []*cobra.Command{root, cmds[0], sub} {
		if Lang(c) != i18n.En {
			t.Errorf("%s: %v, want en", c.CommandPath(), Lang(c))
		}
	}
	SetLang(root, i18n.Ja)
	if Lang(sub) != i18n.Ja {
		t.Errorf("SetLang ja: %v", Lang(sub))
	}
	if Lang(nil) != i18n.Ja {
		t.Error("Lang(nil) is not ja")
	}
}
