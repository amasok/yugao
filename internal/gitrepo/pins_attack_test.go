package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func hookDir(t *testing.T, body string) (dir, marker string) {
	t.Helper()
	dir = t.TempDir()
	marker = filepath.Join(dir, "ran")
	script := "#!/bin/sh\n" + strings.ReplaceAll(body, "MARKER", marker) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "pre-push"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir, marker
}

// A hooks folder written to the repository after the pins were taken does not run: the
// pinned folder wins; and a pinned hook that refuses does refuse the push.
func TestAttackPushPinsWinOverTheRepository(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, bare := repos(t)
	good := t.TempDir()
	evil, marker := hookDir(t, "touch MARKER; exit 0")
	gitIn(t, work, "config", "core.hooksPath", evil)
	oid := commit(t, work, "a")
	if err := Push(ctx, osEnv, work, testRemote, oid, "feat/x", "core.hookspath="+good); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the repository's hook ran over the pinned folder")
	}
	// Without the pin it would have run (the test means something).
	oid2 := commit(t, work, "b")
	if err := Push(ctx, osEnv, work, testRemote, oid2, "feat/x"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Error("the repository's hook does not run without the pin: the test above shows nothing")
	}
	// A refusing hook in the pinned folder stops the push.
	refuse, _ := hookDir(t, "exit 1")
	oid3 := commit(t, work, "c")
	if err := Push(ctx, osEnv, work, testRemote, oid3, "feat/x", "core.hookspath="+refuse); err == nil {
		t.Error("pushed past a pinned hook that refuses")
	}
	if got := gitIn(t, bare, "rev-parse", "refs/heads/feat/x"); got == oid3 {
		t.Error("the remote has the commit")
	}
}

// Pins that are not the ones PushPins gives (another key, a key in capitals, an option
// smuggled in the value) are refused before git runs.
func TestAttackPinArgs(t *testing.T) {
	t.Parallel()
	for _, p := range []string{"core.fsmonitor=x", "core.sshCommand=x", "alias.x=!evil", "core.hookspath", "=x", "",
		"credential.helper=!evil", "core.pager=less", "http.proxy.x=y"} {
		if _, err := pinArgs([]string{p}); err == nil {
			t.Errorf("%q accepted", p)
		}
	}
	args, err := pinArgs([]string{"core.sshcommand=ssh -o ProxyCommand=x --upload-pack=y\n-c core.fsmonitor=z"})
	if err != nil || len(args) != 2 || args[0] != "-c" {
		t.Errorf("args = %q, %v", args, err)
	}
}

// A setting that is on without a value ("[http] sslVerify", or push.gpgSign) must not be
// pinned as an empty string, which git reads as false.
func TestAttackPushPinsOfBooleanWithoutValue(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	work, _ := repos(t)
	r, err := Open(ctx, osEnv, work)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(work, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("[http]\n\tsslVerify\n[push]\n\tgpgSign\n")
	f.Close()
	if got := gitIn(t, work, "config", "--type=bool", "http.sslverify"); got != "true" {
		t.Fatalf("setup: sslverify = %q", got)
	}
	runs, err := r.PushRuns(ctx, "origin")
	if err != nil {
		t.Fatal(err)
	}
	pins, err := r.PushPins(ctx, runs)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"http.sslverify", "push.gpgsign"} {
		if slices.Contains(pins, key+"=") {
			t.Error(key + " is on without a value, and is pinned as '" + key + "=', which git reads as false")
		}
	}
}
