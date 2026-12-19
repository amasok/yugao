//go:build unix

package main

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/i18n"
)

// The refusal of --lane beside a place to open is told in the user's language (#221).
func TestWebOpenLaneWithArgumentLanguage(t *testing.T) {
	for _, c := range []struct {
		lang, want, not string
	}{
		{"ja", "--lane は開く先の引数と一緒に使えません", "cannot be given"},
		{"en", "--lane cannot be given with a place to open", "一緒に"},
	} {
		t.Run(c.lang, func(t *testing.T) {
			openEnv(t)
			t.Setenv("YUGAO_LANE", "")
			t.Setenv("YUGAO_LANG", c.lang)
			i18n.SetDefaultForTests(t, i18n.Ja)
			out, errOut, err := run(t, "web", "open", "--lane", "prj-a", "/l/prj-a", "--print-url")
			if cli.ExitCode(err) != 2 || out != "" || !strings.Contains(errOut, c.want) || strings.Contains(errOut, c.not) {
				t.Errorf("code %d (%v), out %q, err %q", cli.ExitCode(err), err, out, errOut)
			}
		})
	}
}
