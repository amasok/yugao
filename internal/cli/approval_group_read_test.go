package cli

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/i18n"
)

// How `yugao approval group --file -` reads its JSON, which people write by hand (#354):
// what is taken, and the words of what is refused.
func TestGroupFileForms(t *testing.T) {
	const item = `{"change":"chg_1","kind":"publish","group":"a"}`
	read := func(in string) (string, error) {
		cmd := &cobra.Command{}
		cmd.SetIn(strings.NewReader(in))
		g, err := readGroupFile(cmd, "-")
		if err != nil {
			return "", err
		}
		var b strings.Builder
		for _, it := range g.Items {
			b.WriteString(it.Change + " " + it.Kind + " " + it.Label + ";")
		}
		return b.String() + g.Reason, nil
	}
	whole := `{"items":[` + item + `],"reason":"r"}`
	for in, want := range map[string]string{
		whole:                "chg_1 publish a;r",
		" " + whole + " \n ": "chg_1 publish a;r",
		`{"Items":[{"Change":"chg_1","KIND":"publish","group":"a"}],"REASON":"r"}`: "chg_1 publish a;r",
		`{"items":[],"reason":"q","reason":"r"}`:                                   "r",
		`{}`:                                                                       "",
		whole + strings.Repeat(" ", maxGroupFile-len(whole)):                       "chg_1 publish a;r",
	} {
		if got, err := read(in); err != nil || got != want {
			t.Errorf("%.80q = %q %v", in, got, err)
		}
	}
	form := func(why i18n.Text, args ...any) string {
		return i18n.Message(i18n.En, i18n.Errorf(tGroupFileJSON, i18n.Errorf(why, args...)))
	}
	for in, want := range map[string]string{
		``:                      form(tJSONCut),
		`{"items":[`:            form(tJSONCut),
		`{"items":[],"x":1}`:    form(tJSONUnknown),
		`{"items":[{"x":1}]}`:   form(tJSONUnknown),
		`{"items":1}`:           form(tJSONType, "items"),
		`{"items":x}`:           form(tJSONSyntax, 10),
		whole + `{}`:            form(tJSONTrailing),
		whole + `]`:             form(tJSONTrailing),
		whole + ` x`:            form(tJSONTrailing),
		"{\"reason\":\"\xff\"}": form(tJSONBadUTF8),
		whole + strings.Repeat(" ", maxGroupFile-len(whole)+1): i18n.Message(i18n.En, i18n.Errorf(tGroupFileLarge, maxGroupFile)),
	} {
		if _, err := read(in); err == nil || i18n.Message(i18n.En, err) != want {
			t.Errorf("%.80q: %v, want %q", in, err, want)
		}
	}
}
