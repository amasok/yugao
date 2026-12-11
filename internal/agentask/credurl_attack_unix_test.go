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

// The JSON escape of "@" is read as "@" (issue #93); what is not user information stays
// kept, and "%40" (not the "@" that ends user information) is not read.
func TestCredentialURLJSONEscapedAt(t *testing.T) {
	uAt := bs + "u0040"
	cases := []struct {
		name, v string
		want    bool
	}{
		{"user name", "https://tok" + uAt + "github.com", true},
		{"password", "postgres://u:p" + uAt + "db/x", true},
		{"slashes escaped too", "https:" + bs + "/" + bs + "/tok" + uAt + "h", true},
		{"in a JSON value", `{"url":"https:` + uSlashLow + uSlashLow + "tok" + uAt + `h"}`, true},
		{"escaped twice", "https://tok" + bs + uAt + "h", true},
		{"at in path", "https://example.com/a" + uAt + "b", false},
		{"at in query", "https://example.com/?u=a:b" + uAt + "c", false},
		{"mail address only", `{"mail":"a` + uAt + `example.com"}`, false},
		{"mail beside a URL", `{"mail":"a` + uAt + `example.com","url":"https://example.com/x"}`, false},
		{"other escape", "https://tok" + bs + "u0041h", false},
		{"cut short", "https://tok" + bs + "u004", false},
		{"percent 40", "https://tok%40github.com", false},
		{"percent 40 in path", "https://example.com/a%40b", false},
		{"percent 40 in user", "https://a%40b:p@h", true},
	}
	for _, c := range cases {
		if got := hasCredentialURL(c.v); got != c.want {
			t.Errorf("%s: hasCredentialURL(%q) = %v, want %v", c.name, c.v, got, c.want)
		}
	}
	// And env drops it whatever the name.
	if got := childEnv([]string{"MY_URL=https://tok" + uAt + "github.com", "KEEP=1"}, "/d"); strings.Join(got, " ") != "KEEP=1 PWD=/d" {
		t.Errorf("env = %q", got)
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
