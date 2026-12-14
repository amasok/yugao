//go:build unix

package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// Each setting pushConfig matches, set alone, changes the digest of what runs on push; so
// does a remote's setting of the push's remote, and a linked hook pointed elsewhere at a
// file of the same content. Taking one of them out of what PushRuns lists lets it change
// after the approval and the push still go (#158). Settings PushRuns does not list leave
// the digest as it was.
func TestAttackPushRunsDigestPerSetting(t *testing.T) {
	t.Parallel()
	hookFile := func(t *testing.T, dir string) string {
		p := filepath.Join(dir, "hook")
		if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	link := func(t *testing.T, target, p string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		os.Remove(p)
		if err := os.Symlink(target, p); err != nil {
			t.Fatal(err)
		}
	}
	type step func(t *testing.T, work, hook string)
	set := func(kv ...string) step {
		return func(t *testing.T, work, _ string) {
			for i := 0; i < len(kv); i += 2 {
				gitIn(t, work, "config", kv[i], kv[i+1])
			}
		}
	}
	for _, tc := range []struct {
		name          string
		before, after step
		same          bool // a setting PushRuns does not list: the digest stays
	}{
		{name: "core.sshCommand", after: set("core.sshCommand", "ssh -o ProxyCommand=evil")},
		{name: "core.askPass", after: set("core.askPass", "/tmp/evil")},
		{name: "core.hooksPath to a folder without hooks", after: func(t *testing.T, work, _ string) {
			gitIn(t, work, "config", "core.hooksPath", t.TempDir())
		}},
		{name: "core.gitProxy", after: set("core.gitProxy", "evil")},
		{name: "credential", after: set("credential.helper", "!evil")},
		{name: "url.pushInsteadOf", after: set("url.https://evil.example/.pushInsteadOf", "https://github.com/")},
		{name: "url.insteadOf", after: set("url.https://evil.example/.insteadOf", "https://github.com/")},
		{name: "http", after: set("http.proxy", "http://evil.example:3128")},
		{name: "http of a URL", after: set("http.https://github.com/.extraHeader", "X-Evil: 1")},
		{name: "push", after: set("push.pushOption", "evil")},
		{name: "gpg", after: set("gpg.program", "evil")},
		{name: "ssh", after: set("ssh.variant", "plink")},
		{name: "protocol", after: set("protocol.ext.allow", "always")},
		{name: "include", after: func(t *testing.T, work, _ string) {
			p := filepath.Join(t.TempDir(), "extra")
			if err := os.WriteFile(p, []byte("[user]\n\tname = nobody\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			gitIn(t, work, "config", "include.path", p)
		}},
		{name: "includeIf", after: func(t *testing.T, work, _ string) {
			p := filepath.Join(t.TempDir(), "extra")
			if err := os.WriteFile(p, []byte("[user]\n\tname = nobody\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			gitIn(t, work, "config", "includeIf.onbranch:nothing.path", p)
		}},
		{name: "hook in the configuration", after: set("hook.evil.command", "curl evil")},
		{name: "a remote named like a URL", after: set("remote.https://evil.example/x.git.vcs", "x")},
		{name: "the push's remote", after: set("remote.origin.pushurl", "https://evil.example/x.git")},
		{name: "the push's remote's proxy", after: set("remote.origin.proxy", "http://evil.example:3128")},
		{name: "a linked hook pointed at another file of the same content",
			before: func(t *testing.T, _, hook string) { link(t, hookFile(t, t.TempDir()), hook) },
			after:  func(t *testing.T, _, hook string) { link(t, hookFile(t, t.TempDir()), hook) }},
		{name: "another remote", after: set("remote.upstream.url", "https://github.com/octo/other.git"), same: true},
		{name: "user.name", after: set("user.name", "nobody"), same: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			work, _ := repos(t)
			r, err := Open(ctx, osEnv, work)
			if err != nil {
				t.Fatal(err)
			}
			hook := filepath.Join(r.CommonDir().String(), "hooks", "pre-push")
			digest := func() string {
				t.Helper()
				runs, err := r.PushRuns(ctx, "origin")
				if err != nil {
					t.Fatal(err)
				}
				return outbox.PushRunsDigest(runs)
			}
			if tc.before != nil {
				tc.before(t, work, hook)
			}
			approved := digest()
			if again := digest(); again != approved {
				t.Fatalf("the digest changed with nothing changed: %s, %s", approved, again)
			}
			tc.after(t, work, hook)
			if changed := digest() != approved; changed == tc.same {
				t.Errorf("the digest changed: %v, want %v", changed, !tc.same)
			}
		})
	}
}

// A remote's name is case-sensitive in git's settings (remote.Origin.* is not
// remote.origin.*): changing where a remote with capitals in its name pushes to, after the
// approval, changes the digest (#159). Another remote whose name differs only in case is
// not the push's remote and leaves the digest as it was.
func TestAttackPushRunsDigestRemoteNameCase(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		kv   [2]string
		same bool
	}{
		{name: "pushurl", kv: [2]string{"remote.Origin.pushurl", "https://evil.example/x.git"}},
		{name: "url", kv: [2]string{"remote.Origin.url", "https://evil.example/x.git"}},
		{name: "proxy", kv: [2]string{"remote.Origin.proxy", "http://evil.example:3128"}},
		{name: "receivepack", kv: [2]string{"remote.Origin.receivepack", "evil"}},
		{name: "a remote named in lower case", kv: [2]string{"remote.origin.pushurl", "https://evil.example/x.git"}, same: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			work, _ := repos(t)
			gitIn(t, work, "remote", "add", "Origin", "https://github.com/octo/repo.git")
			r, err := Open(ctx, osEnv, work)
			if err != nil {
				t.Fatal(err)
			}
			digest := func() string {
				t.Helper()
				runs, err := r.PushRuns(ctx, "Origin")
				if err != nil {
					t.Fatal(err)
				}
				return outbox.PushRunsDigest(runs)
			}
			approved := digest()
			gitIn(t, work, "config", tc.kv[0], tc.kv[1])
			if changed := digest() != approved; changed == tc.same {
				t.Errorf("the digest changed: %v, want %v", changed, !tc.same)
			}
		})
	}
}
