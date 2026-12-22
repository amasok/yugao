//go:build linux || darwin

package main

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/tuiopen"
)

// What `yugao tui open --tab agent` says of a TUI too old to know --tab: one line on the
// standard error naming the TUI and what to do, in both languages; nothing on the standard
// output. Not parallel: the root sets i18n's default.
func TestTUIOpenOldTUILine(t *testing.T) {
	pid := strconv.Itoa(os.Getpid())
	for _, tc := range []struct {
		lang       i18n.Lang
		lane, want string
	}{
		{i18n.Ja, "", "yugao tui (pid " + pid + ", /tmp) は --tab を知りません (古い版)。yugao tui を始め直してください\n"},
		{i18n.Ja, "prj", "yugao tui (prj, pid " + pid + ") は --tab を知りません (古い版)。yugao tui を始め直してください\n"},
		{i18n.En, "", "yugao tui (pid " + pid + ", /tmp) does not know --tab (an older version): start yugao tui again\n"},
		{i18n.En, "prj", "yugao tui (prj, pid " + pid + ") does not know --tab (an older version): start yugao tui again\n"},
	} {
		i18n.SetDefaultForTests(t, tc.lang) // (put back at the end)
		vars := map[string]string{}
		for _, kv := range tuiOpenEnv(t).Environ() {
			k, v, _ := strings.Cut(kv, "=")
			vars[k] = v
		}
		vars["YUGAO_LANG"] = tc.lang.String()
		e := env.Map(vars)
		runningTUI(t, e, tc.lane, openDesk{refusal: tuiopen.RefBadRequest})
		args := []string{"--tab", "agent", "acme/api:x"}
		if tc.lane != "" {
			args = append([]string{"--lane", tc.lane}, args...)
		}
		out, errOut, code := runTUIOpen(t, e, args...)
		if code != 2 || out != "" || errOut != tc.want {
			t.Errorf("%v %q: %d %q\n got %q\nwant %q", tc.lang, tc.lane, code, out, errOut, tc.want)
		}
	}
}
