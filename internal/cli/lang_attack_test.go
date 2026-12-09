package cli

import (
	"testing"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/i18n"
)

// SetLang keeps the root's other annotations, only an exact "en" is English, a command with
// no root annotations is Japanese, and withLang puts the default back.
func TestLangAttack(t *testing.T) {
	root := &cobra.Command{Use: "yugao", Annotations: map[string]string{"keep": "me"}}
	sub := &cobra.Command{Use: "x"}
	root.AddCommand(sub)
	SetLang(root, i18n.En)
	if root.Annotations["keep"] != "me" || Lang(sub) != i18n.En {
		t.Errorf("annotations %v, sub %v", root.Annotations, Lang(sub))
	}
	for _, v := range []string{"EN", " en", "en ", "", "english", "ja", "\x00en"} {
		root.Annotations[langAnnotation] = v
		if Lang(sub) != i18n.Ja {
			t.Errorf("annotation %q read as %v, want ja", v, Lang(sub))
		}
	}
	delete(root.Annotations, langAnnotation)
	if Lang(sub) != i18n.Ja {
		t.Error("no annotation is not ja")
	}
	// a command nested deep, and one added after SetLang, follow the root
	SetLang(root, i18n.En)
	deep := &cobra.Command{Use: "deep"}
	sub.AddCommand(deep)
	if Lang(deep) != i18n.En {
		t.Error("a command added after SetLang is not English")
	}
}

func TestWithLangRestores(t *testing.T) {
	t.Run("en", func(t *testing.T) { withLang(t, i18n.En) })
	if i18n.Default() != i18n.Ja {
		t.Errorf("the default stayed %v", i18n.Default())
	}
}
