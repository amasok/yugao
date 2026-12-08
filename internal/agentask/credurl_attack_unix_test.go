//go:build !windows

package agentask

import (
	"strings"
	"testing"
	"time"
)

// The JSON escapes of "/" are built here with their backslash spelled out, so that no
// tool can turn them into a plain "/" on the way.
var (
	bs        = "\\"
	uSlashLow = bs + "u002f"
	uSlashUp  = bs + "u002F"
)

// A URL whose slashes are JSON escapes is read the same as a plain one.
func TestAttackCredentialURLJSONEscapes(t *testing.T) {
	cases := []struct {
		name, v string
		want    bool
	}{
		{"backslash slash", "https:" + bs + "/" + bs + "/tok@h", true},
		{"u002f lower", "https:" + uSlashLow + uSlashLow + "tok@h", true},
		{"u002F upper", "https:" + uSlashUp + uSlashUp + "tok@h", true},
		{"mixed", "https:" + bs + "/" + uSlashLow + "u:p@h" + bs + "/x", true},
		{"at in path", "https:" + bs + "/" + bs + "/example.com" + bs + "/a@b", false},
		{"at in path u002f", "https:" + uSlashLow + uSlashLow + "example.com" + uSlashLow + "a@b", false},
		{"no scheme", "tok@h" + bs + "/x", false},
	}
	for _, c := range cases {
		if got := hasCredentialURL(c.v); got != c.want {
			t.Errorf("%s: hasCredentialURL(%q) = %v, want %v", c.name, c.v, got, c.want)
		}
	}
}

// Long and confusing inputs take time linear in their length.
func TestAttackCredentialURLLongInputsAreFast(t *testing.T) {
	n := 1 << 20
	inputs := map[string]string{
		"backslashes":     strings.Repeat(bs, n),
		"backslash-slash": strings.Repeat(bs+"/", n/2),
		"u002f run":       strings.Repeat(uSlashLow, n/6),
		"u00 prefix":      strings.Repeat(bs+"u00", n/4),
		"colon at":        "https://" + strings.Repeat("a:", n/2) + "@",
		"many schemes":    strings.Repeat("http:"+bs+"/"+bs+"/x ", n/12),
		"at signs":        "https://" + strings.Repeat("@", n),
	}
	for name, v := range inputs {
		start := time.Now()
		hasCredentialURL(v)
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("%s: %v for %d bytes", name, d, len(v))
		}
	}
}
