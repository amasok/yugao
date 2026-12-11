//go:build unix

package agentask

import (
	"strings"
	"testing"
	"time"
)

// More edges of hasCredentialURL (the authority's "@" against a path's or a query's) and of
// the names env drops (upper-cased, _PASS), on top of env_attack_unix_test.go.

func TestAttackCredentialURLAuthorityEdges(t *testing.T) {
	for _, c := range []struct {
		name string
		v    string
		want bool
	}{
		// the "@" is in the authority: user information
		{"user in json string", `{"u":"https://ghp_x@github.com/o/r"}`, true}, // quotes cut the run: the URL is whole
		{"user after equals", "REMOTE=https://ghp_x@github.com", true},
		{"user in a git config line", "url=https://tok@h/x", true},
		{"user then colon port", "https://tok@host:443", true},
		{"two urls, only the second has a user", "https://a.example/p https://tok@b.example", true},
		{"first has a user, second does not", "https://tok@a.example https://b.example/p", true},
		{"nested after a path at", "https://a.example/p@q?next=https://tok@h", true},
		{"nested in a fragment", "https://a.example/#https://tok@h", true},
		{"nested in a query, no path", "https://a.example?u=https://tok@h", true},
		{"scheme with digits and dots", "a1.b-c+d://tok@h", true},
		{"upper-case scheme", "HTTPS://TOK@HOST", true},
		{"user with percent escapes", "https://a%40b@host", true},
		{"user is an at", "https://@host", true},
		{"two ats before the path", "https://a@b@host/p", true},
		{"url after a comma list", "https://a.example,https://tok@b.example", true},
		{"url after a parenthesis", "(https://tok@h)", true},
		{"url in markdown", "[x](https://tok@h/y)", true},
		{"git url with a user and a path colon", "ssh://git@host:org/repo", true},

		// the "@" is not in the authority
		{"path at", "https://example.com/@user", false},
		{"path at, many", "https://example.com/@a/@b/@c", false},
		{"query at only", "https://example.com?mail=a@b.c", false},
		{"fragment at only", "https://example.com#@x", false},
		{"path at then nested url without user", "https://a.example/p@q?next=https://b.example/x", false},
		{"colon port then path at", "https://example.com:8080/p@q", true}, // as documented: told from postgres://u:pa/ss@h
		{"no scheme, an at", "tok@host", false},
		{"scheme-less double slash", "//tok@host", false},
		{"only a colon slash", ":/tok@h", false},
		{"slashes without a colon", "https//tok@h", false},
		{"a space after the scheme", "https:// tok@h", false},
		{"a newline after the scheme", "https://\ntok@h", false},
		{"the at after a space", "https://host tok@h", false},
	} {
		if got := hasCredentialURL(c.v); got != c.want {
			t.Errorf("%s: hasCredentialURL(%q) = %v, want %v", c.name, c.v, got, c.want)
		}
	}
}

// A value that looks like a URL's user information but is only the end of a longer run is
// still found when a later "://" starts a new URL.
func TestAttackCredentialURLManyRunsLinear(t *testing.T) {
	for name, v := range map[string]string{
		"many urls without a user":      strings.Repeat("https://host/p ", 1<<16),
		"many urls with a path at":      strings.Repeat("https://host/@p ", 1<<16),
		"one run of urls":               strings.Repeat("https://host/p,", 1<<16),
		"nested urls in a query":        strings.Repeat("https://h?x=", 1<<16),
		"nested urls, an at at the end": strings.Repeat("https://h?x=", 1<<16) + "@",
		"scheme runs then an at":        strings.Repeat("a://", 1<<17) + "@",
		"colons then an at":             "https://" + strings.Repeat(":", 1<<20) + "@",
		"slashes then an at":            "https://" + strings.Repeat("/", 1<<20) + "@",
		"queries then an at":            strings.Repeat("://?", 1<<17) + "@",
		"ats only":                      strings.Repeat("@", 1<<21),
		"user then many more":           "https://u@" + strings.Repeat("https://", 1<<17),
	} {
		start := time.Now()
		got := hasCredentialURL(v)
		if d := time.Since(start); d > 500*time.Millisecond {
			t.Errorf("%s: %d bytes took %v", name, len(v), d)
		}
		// the answers that matter for a leak: a user right after "://" is found
		if name == "user then many more" && !got {
			t.Errorf("%s: not found", name)
		}
		if name == "nested urls, an at at the end" && got {
			// the last "://" ... "?x=@" has the "@" after a "?": not an authority's, and
			// the first ":" comes after the "?": no password either
			t.Errorf("%s: found in a query", name)
		}
	}
}

// _PASS ends a name that holds a password; a name that only has "PASS" in it does not.
func TestAttackDropEnvPassSuffix(t *testing.T) {
	for _, n := range []string{"DB_PASS", "db_pass", "Db_Pass", "MYSQL_ROOT_PASS", "_PASS", "PASS", "pass", "X_Y_Z_PASS", "FTP_PASS"} {
		if !dropEnv(n) {
			t.Errorf("dropEnv(%q) = false", n)
		}
	}
	for _, n := range []string{
		"COMPASS", "COMPASS_DIR", "BYPASS", "PASSAGE", "PASS_THROUGH", "PASSENGER", "PASSWORDLESS", "SURPASS",
		"PASS_", "PASS1", "MY_PASSWORDS", "SPASS", "TRESPASS", "ENCOMPASS_HOME", "PATH_PASS_DIR", "LESS_PASSTHRU",
	} {
		if dropEnv(n) {
			t.Errorf("dropEnv(%q) = true", n)
		}
	}
}

// env keeps what is not secret and drops, by name or by value, what is, whatever the case
// of the name; the order is kept and PWD is last.
func TestAttackEnvByNameAndValue(t *testing.T) {
	in := []string{
		"github_token=ghp_a",
		"Gh_Token=ghp_b",
		"db_pass=hunter2",
		"MYSQL_PASS=hunter2",
		"REMOTE=https://ghp_x@github.com/o/r.git",
		"remote2=https://github.com/o/r.git",
		"COMPASS=north",
		"LANG=ja_JP.UTF-8",
		"HTTPS_PROXY=http://proxy:3128",
		"http_proxy=http://u@proxy:3128",
		"NOTE=mail me@example.com",
	}
	out := childEnv(in, "/w")
	want := []string{"remote2=https://github.com/o/r.git", "COMPASS=north", "LANG=ja_JP.UTF-8", "HTTPS_PROXY=http://proxy:3128", "NOTE=mail me@example.com", "PWD=/w"}
	if strings.Join(out, "\n") != strings.Join(want, "\n") {
		t.Errorf("env = %q\nwant %q", out, want)
	}
}
