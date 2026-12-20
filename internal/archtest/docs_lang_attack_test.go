package archtest

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// helpEntries must not drop an entry of the key list silently: every segment (split at 2
// spaces) of the English texts of the key list is an entry, so a key it does not know as a
// key is not left out of the check of docs/en/tui.md.
func TestHelpEntriesDropNothing(t *testing.T) {
	english := helpEnglish(t, filepath.Join(moduleRoot, "internal", "tui", "help_text.go"), helpKeyTexts)
	for _, name := range helpKeyTexts {
		var segs int
		for _, s := range regexp.MustCompile(`\s{2,}`).Split(strings.TrimSpace(english[name]), -1) {
			if strings.TrimSpace(s) != "" {
				segs++
			}
		}
		if got := len(helpEntries(english[name])); got != segs {
			t.Errorf("%s: %d entries of %d segments in %q", name, got, segs, english[name])
		}
	}
}

// The English document check catches Japanese anywhere in a line, not only at its start,
// and a word that is allowed does not let the rest of its line through.
func TestJapaneseLinesAttack(t *testing.T) {
	allowed := []string{"バイト", "「」"}
	for line, want := range map[string]bool{
		"plain English":              false,
		"size in バイト":                false,
		"size in バイト and 数":          true,
		"`「」` replaces no name":      false,
		"x 「あ」":                      true,
		"全角　space":                   true,
		"[日本語](../a.md) is the link": false,
		"[日本語](../a.md) and 日本語":     true,
		"ｶﾀｶﾅ half width":            true,
	} {
		got := len(japaneseLines(line, allowed)) > 0
		if got != want {
			t.Errorf("japaneseLines(%q) found = %v, want %v", line, got, want)
		}
	}
}
