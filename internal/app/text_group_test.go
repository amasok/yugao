package app

import (
	"regexp"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// group_approvals' next_action names open_in_tui's web: true, not the retired
// open_approval_page (openspec/changes/archive/2026-12-21-mcp-tool-groups design-text.md 1.4).
func TestGroupNextNamesOpenInTUI(t *testing.T) {
	t.Parallel()
	word := regexp.MustCompile(`\bopen_approval_page\b`)
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		s := tGroupNext.In(l)
		if word.MatchString(s) || !strings.Contains(s, "open_in_tui") || !strings.Contains(s, "web: true") {
			t.Errorf("%v: %q", l, s)
		}
	}
}
