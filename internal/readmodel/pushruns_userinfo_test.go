package readmodel

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// The confirmation screen shows a setting's value without the user and password in it:
// a URL's, and a proxy's with a scheme or without, spaces and control characters in it
// too (#62). Ordinary values, names and files with an @ in them are kept.
func TestPushRunsHideUserinfo(t *testing.T) {
	cases := []struct {
		name, value, want string
	}{
		{"http.proxy", "user:s3cret@proxy.example:8080", "***@proxy.example:8080"},
		{"http.proxy", "s3cret@proxy.example:8080", "***@proxy.example:8080"},
		{"http.proxy", "user:pa s3cret@proxy:8080", "***@proxy:8080"},
		{"http.proxy", "user:pa\ts3cret@proxy:8080", "***@proxy:8080"},
		{"http.proxy", "user:pa/s3cret@proxy:8080", "***@proxy:8080"},
		{"http.proxy", "http://user:pa s3cret@proxy:8080", "http://***@proxy:8080"},
		{"http.proxy", "u:p@ss:s3cret@proxy:8080", "***@proxy:8080"},
		{"http.proxy", "user:s3cr\ret@proxy:8080", ""},
		{"http.proxy", "proxy.example:8080", "proxy.example:8080"},
		{"HTTP.https://github.com/.Proxy", "socks5://s3cret@proxy:1080", "socks5://***@proxy:1080"},
		{"remote.origin.proxy", "s3cret@proxy:3128", "***@proxy:3128"},
		{"remote.origin.pushurl", "https://x-token:s3cret@github.com/o/r.git", "https://***@github.com/o/r.git"},
		{"remote.origin.pushurl", "https://x-token:s3cr\ret@github.com/o/r.git", ""},
		{"remote.origin.url", "git@github.com:o/r.git", "git@github.com:o/r.git"},
		{"remote.origin.push", "HEAD:refs/heads/me@feature", "HEAD:refs/heads/me@feature"},
		{"core.sshcommand", "ssh -i ~/.ssh/k -o ProxyCommand=nc", "ssh -i ~/.ssh/k -o ProxyCommand=nc"},
		{"url.https://a:s3cret@ghe.example/.insteadof", "https://ghe/", "https://ghe/"},
	}
	for _, c := range cases {
		runs, _ := FromPushRuns([]outbox.PushRun{{Kind: outbox.RunConfig, Name: c.name, Value: c.value,
			Scope: "global", Origin: "file:https://o:s3cret@x/y"}}, "", "", "")
		if len(runs) != 1 {
			t.Fatalf("%s: runs = %v", c.name, runs)
		}
		r := runs[0]
		for _, s := range []string{string(r.Name), string(r.Value), string(r.Origin)} {
			if strings.Contains(s, "s3cr") {
				t.Errorf("%s = %q: a secret shown in %q", c.name, c.value, s)
			}
		}
		if c.want != "" && string(r.Value) != c.want {
			t.Errorf("%s = %q: value %q, want %q", c.name, c.value, r.Value, c.want)
		}
	}
}

// Names and the files that set them keep an @ that is not in a URL's userinfo.
func TestPushRunsKeepAt(t *testing.T) {
	name := "includeIf.hasconfig:remote.*.url:git@github.com:org/**.path"
	origin := "file:~/Library/CloudStorage/GoogleDrive-me@example.com/My Drive/repo/.git/config"
	runs, _ := FromPushRuns([]outbox.PushRun{{Kind: outbox.RunConfig, Name: name, Value: "~/x", Scope: "local", Origin: origin}}, "", "", "")
	if len(runs) != 1 || string(runs[0].Name) != name || string(runs[0].Origin) != origin {
		t.Errorf("runs = %+v", runs)
	}
}
