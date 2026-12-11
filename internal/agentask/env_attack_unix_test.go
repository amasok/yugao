//go:build unix

package agentask

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAttackHasPasswordURLCases(t *testing.T) {
	cases := []struct {
		name string
		v    string
		want bool
	}{
		// secrets that must be found
		{"uppercase scheme", "HTTP://U:P@HOST/", true},
		{"mixed scheme", "PostGres://u:p@h/db", true},
		{"newline before", "x\nhttp://u:p@h", true},
		{"tab before", "x\thttp://u:p@h", true},
		{"newline inside list", "http://a.example/x\nhttp://u:p@h/y", true},
		{"crlf list", "http://a.example\r\nhttp://u:p@h", true},
		{"many ats", "http://u:p@a@b@host/", true},
		{"colon in later at", "http://u@x:p@host", true},
		{"password with colons", "http://u:a:b:c@host", true},
		{"empty user", "http://:p@h", true},
		{"ipv6 host", "http://u:p@[::1]:8080/", true},
		{"query url nested", "http://example.com/?next=http://u:p@h", true},
		{"fragment url nested", "http://example.com/#http://u:p@h", true},
		{"url after bare ://", "://x ://u:p@h", true},
		{"url after trailing ://", "a:// http://u:p@h", true},
		{"password then slash at end", "ssh://git:tok@host/", true},
		{"quoted single", "'http://u:p@h'", true},
		{"after comma", "a://x,b://u:p@h", true},
		{"after semicolon", "a://x;b://u:p@h", true},
		{"unicode user", "http://ユーザー:パス@host/", true},
		{"percent encoded pass", "http://u:p%40ss@host/", true},
		{"scheme with plus", "git+ssh://u:p@h/r", true},
		{"nbsp-free long", strings.Repeat("a", 1<<16) + "://u:p@h", true},
		// a user name alone: often a token
		{"user only", "https://user@host", true},
		{"token as user", "https://ghp_x@github.com/o/r.git", true},
		{"user only with port", "https://user@host:8080/p", true},
		{"ipv6 user", "http://user@[::1]:8080", true},
		{"ssh url git user", "ssh://git@github.com:22/org/repo.git", true},
		{"user then query", "https://tok@host?x=1", true},
		{"user then fragment", "https://tok@host#x", true},
		{"user at end", "https://tok@", true},
		{"nested user", "https://example.com/?next=https://tok@h", true},
		{"second url user", "https://a.example/x https://tok@h", true},

		// must be kept
		{"empty", "", false},
		{"only ://", "://", false},
		{"ends with ://", "http://", false},
		{"ends with :// twice", "a:// b://", false},
		{"at in path", "https://example.com/a@b", false},
		{"at in path after colon", "https://example.com/a:b@c", false},
		{"at in query", "https://example.com/?u=a:b@c", false},
		{"at in fragment", "https://example.com/#a:b@c", false},
		{"colon at in query no slash", "https://example.com?u=a:b@c", false},
		{"colon at in fragment no slash", "https://example.com#a:b@c", false},
		{"host:port only", "example.com:8080", false},
		{"host:port in value", "localhost:5432", false},
		{"host port url", "http://proxy:8080", false},
		{"ipv6 url", "http://[::1]:8080/x", false},
		{"scp style", "git@github.com:org/repo.git", false},
		{"at in path no user", "https://host/p@q", false},
		{"at after query", "https://host?a@b", false},
		{"at after fragment", "https://host#a@b", false},
		{"file url", "file:///a:b@c", false},
		{"email in prose", "see https://x.com: mail a:b@c", false},
		{"newline separates", "http://host\nuser:pw@elsewhere", false},
		{"tab separates", "http://host\tuser:pw@elsewhere", false},
		{"plain email", "me@example.com", false},
		{"user:pass without scheme", "u:p@h", false},
		// A URL in a JSON value, its "/" escaped (issue #83).
		{"json escaped slash user", `{"url":"https:\/\/tok@h"}`, true},
		{"json escaped slash password", `https:\/\/u:p@h\/x`, true},
		// (the \u escapes of "/": credurl_attack_unix_test.go)
		{"json in json escaped slash", `{"v":"{\"url\":\"https:\\/\\/tok@h\"}"}`, true},
		{"json escaped slash at in path", `https:\/\/example.com\/a@b`, false},
	}
	for _, c := range cases {
		if got := hasCredentialURL(c.v); got != c.want {
			t.Errorf("%s: hasCredentialURL(%q) = %v, want %v", c.name, abbrev(c.v), got, c.want)
		}
	}
}

func abbrev(s string) string {
	if len(s) > 80 {
		return s[:80] + "..."
	}
	return s
}

func TestAttackDropEnvNames(t *testing.T) {
	dropped := []string{
		"X_KEY", "x_key", "X_Key", "FOO_AUTH", "foo_auth", "Foo_Auth", "KEY", "key", "AUTH", "auth",
		"SSH_AUTH_SOCK", "Ssh_Auth_Sock", "ssh_auth_sock", "__KEY", "_KEY", "_AUTH", "A_B_C_KEY",
		"AWS_SECRET_ACCESS_KEY", "STRIPE_API_KEY", "SENDGRID_API_KEY", "GOOGLE_API_KEY", "GITHUB_TOKEN",
		"ANTHROPIC_API_KEY_2_KEY", "OPENAI_API_KEY_KEY", "HTTP_AUTH", "PROXY_AUTH",
		// lower and mixed case, and _PASS
		"github_token", "Github_Token", "gh_token", "npm_token", "aws_secret_access_key",
		"DB_PASS", "db_pass", "SMTP_PASS", "PASS", "pass",
	}
	for _, n := range dropped {
		if !dropEnv(n) {
			t.Errorf("dropEnv(%q) = false, want true", n)
		}
	}
	kept := []string{
		"KEYS", "KEYRING", "MY_KEYS", "AUTHOR", "AUTH_URL", "AUTHORITY", "OAUTH", "NOAUTH",
		"SSH_AUTH_SOCKET", "SSH_AUTH", "SSH_SOCK", "X_AUTH_SOCK", "PATH", "HOME",
		"COMPASS", "PASSAGE", "BYPASS", "PASS_THROUGH",
		"ANTHROPIC_API_KEY", "anthropic_api_key", "Anthropic_Api_Key", "ANTHROPIC_AUTH_TOKEN",
		"CLAUDE_CODE_OAUTH_TOKEN", "OPENAI_API_KEY", "GEMINI_API_KEY",
	}
	for _, n := range kept {
		want := false
		if n == "SSH_AUTH" { // ends with _AUTH
			want = true
		}
		if n == "NOAUTH" || n == "OAUTH" { // no underscore: not a suffix match
			want = false
		}
		if got := dropEnv(n); got != want {
			t.Errorf("dropEnv(%q) = %v, want %v", n, got, want)
		}
	}
}

// A name that is only the suffix, with a value that has a password URL or not, is dropped by
// name; the agent's own logins keep working even when their value looks like a URL? No: a
// login whose value holds a password URL is dropped (the value rule is whatever the name).
func TestAttackAgentCredentialWithPasswordURLValue(t *testing.T) {
	out := childEnv([]string{"ANTHROPIC_API_KEY=sk-ant-xxx", "OPENAI_API_KEY=http://u:p@h"}, "/w")
	have := strings.Join(out, "\n")
	if !strings.Contains(have, "ANTHROPIC_API_KEY=sk-ant-xxx") {
		t.Error("ANTHROPIC_API_KEY did not reach the agent")
	}
	if strings.Contains(have, "u:p@h") {
		t.Error("a password URL reached the agent through an agent credential name")
	}
}

func TestAttackEnvEdgeEntries(t *testing.T) {
	in := []string{
		"NOEQUALS",
		"=http://u:p@h",
		"=C:=C:\\x",
		"EMPTY=",
		"A=b=c",
		"URLEQ=http://h/?a=b=c",
		"PWD=/repo",
		"OLDPWD=/old",
		"SECRET_KEY=1",
		"MULTI=line1\nhttp://u:p@h\nline3",
		"NL=ok\nSECOND=http://u:p@h",
	}
	out := childEnv(in, "/w")
	have := map[string]bool{}
	for _, kv := range out {
		have[kv] = true
	}
	for _, bad := range []string{"=http://u:p@h", "SECRET_KEY=1", "OLDPWD=/old", "PWD=/repo", "MULTI=line1\nhttp://u:p@h\nline3", "NL=ok\nSECOND=http://u:p@h"} {
		if have[bad] {
			t.Errorf("%q reached the agent", bad)
		}
	}
	for _, good := range []string{"NOEQUALS", "EMPTY=", "A=b=c", "URLEQ=http://h/?a=b=c", "PWD=/w"} {
		if !have[good] {
			t.Errorf("%q did not reach the agent", good)
		}
	}
	if out[len(out)-1] != "PWD=/w" {
		t.Errorf("last = %q", out[len(out)-1])
	}
}

// A value of many "://" must not take quadratic time (an environment value can be 128 KiB).
// The time is not compared with a fixed limit, which a busy machine (-race, other tests)
// goes over (#43): a value 16 times as long must take about 16 times as long, not 256;
// the limit is 64 times. Each is timed 5 times in turn and the median kept, so that load
// slows both alike; a value read in under 50 ms is fast enough whatever the ratio (the
// clock's noise is most of it then), and a quadratic time on these is seconds.
func TestAttackHasPasswordURLPerformance(t *testing.T) {
	for _, tc := range []struct {
		name, prefix, unit string
		n                  int
	}{
		{"repeated ://", "", "://", 43000},
		{"repeated ://x", "", "://x", 32000},
		{"repeated a://b:c", "", "a://b:c", 18000},
		{"huge no terminator", "http://", "a:", 1 << 20},
		{"huge spaces", "", "http://a ", 1 << 17},
		{"huge ats", "http://", "@", 1 << 20},
		{"huge scheme-less", "", "a", 1 << 22},
		{"repeated ://@", "", "://@", 32000},
		{"repeated ://a:b@c/ ", "", "://a:b@c/ ", 1 << 15},
		{"huge escaped slashes", "http://", `@\/`, 1 << 19},
		{"huge backslashes", "", `\\\\\\\\x`, 1 << 17},
	} {
		small := tc.prefix + strings.Repeat(tc.unit, tc.n/16)
		big := tc.prefix + strings.Repeat(tc.unit, tc.n)
		timed := func(v string) time.Duration {
			start := time.Now()
			hasCredentialURL(v)
			return time.Since(start)
		}
		var ss, bs []time.Duration
		for range 5 {
			ss, bs = append(ss, timed(small)), append(bs, timed(big))
		}
		slices.Sort(ss)
		slices.Sort(bs)
		ts, tb := ss[2], bs[2]
		if tb > 50*time.Millisecond && tb > 64*ts {
			t.Errorf("%s: hasCredentialURL on %d bytes took %v, on %d bytes %v: more than linear",
				tc.name, len(small), ts, len(big), tb)
		}
	}
}

// Over-dropping check: a JSON value with a URL (no path) and an e-mail address is not a URL
// with a password.
func TestAttackJSONWithURLAndEmailIsKept(t *testing.T) {
	v := `{"url":"https://example.com","owner":"a@b.example"}`
	if hasCredentialURL(v) {
		t.Errorf("hasCredentialURL(%q) = true: a URL without a password was dropped", v)
	}
}

// Passwords written without escaping "/", "?" or "#" in them are a connection string for
// many clients; the secret must not reach the agent.
func TestAttackUnescapedSpecialCharsInPassword(t *testing.T) {
	for _, v := range []string{
		"postgres://u:pa#ss@h/db",
		"redis://:pa?ss@h:6379",
		"postgres://u:pa/ss@h/db",
	} {
		if !hasCredentialURL(v) {
			t.Errorf("hasCredentialURL(%q) = false: the password reaches the agent", v)
		}
	}
}
