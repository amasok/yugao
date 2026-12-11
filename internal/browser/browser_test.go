package browser

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
)

// Only https URLs reach `open` / xdg-open (nothing is started for the refused ones).
func TestOpenRefusesNonHTTPS(t *testing.T) {
	for _, u := range []string{
		"file:///Applications/Calculator.app", "/etc/passwd", "http://github.com/amasok/yugao/pull/1",
		"x-apple.systempreferences:com.apple.preference.security", "javascript:alert(1)", "https://", "",
	} {
		if err := Open(env.Map(nil), u); err == nil || !strings.Contains(err.Error(), "https 以外") {
			t.Errorf("Open(%q) = %v", u, err)
		}
	}
}
