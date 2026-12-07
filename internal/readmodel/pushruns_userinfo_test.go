package readmodel

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// The confirmation screen shows a setting's value without the user and password in it,
// with a scheme or without (a proxy), in its value, name and origin alike (#62).
func TestPushRunsHideUserinfo(t *testing.T) {
	cases := []struct {
		name, value, want string
	}{
		{"http.proxy", "user:s3cret@proxy.example:8080", "***@proxy.example:8080"},
		{"https.proxy", "http://user:s3cret@proxy.example:8080", "http://***@proxy.example:8080"},
		{"http.https://github.com.proxy", "socks5://s3cret@proxy:1080", "socks5://***@proxy:1080"},
		{"http.proxy", "u:p@ss:s3cret@proxy:8080", "***@proxy:8080"},
		{"http.proxy", "user:s3cr\vet@proxy:8080", ""},
		{"remote.origin.pushurl", "https://x-token:s3cret@github.com/o/r.git", "https://***@github.com/o/r.git"},
		{"remote.origin.url", "git@github.com:o/r.git", "git@github.com:o/r.git"},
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
		for _, s := range []string{r.Name, r.Value, r.Origin} {
			if strings.Contains(s, "s3cret") || strings.Contains(s, "s3cr") {
				t.Errorf("%s = %q: a secret shown in %q", c.name, c.value, s)
			}
		}
		if c.want != "" && r.Value != c.want {
			t.Errorf("%s = %q: value %q, want %q", c.name, c.value, r.Value, c.want)
		}
	}
}
