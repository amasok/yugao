package readmodel

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

func usualCfg(name, value string, inRepo bool) outbox.PushRun {
	scope := "global"
	if inRepo {
		scope = "local"
	}
	return outbox.PushRun{Kind: outbox.RunConfig, Name: name, Value: value, Scope: scope, InRepo: inRepo}
}

// No way to be called usual that a sandboxed agent could use to hide a warning.
func TestAttackUsualLoopholes(t *testing.T) {
	const push = "https://github.com/o/n.git"
	const fetch = "+refs/heads/*:refs/remotes/origin/*"
	for _, tc := range []struct {
		name string
		run  outbox.PushRun
		rem  string
		url  string
		want bool
	}{
		{"url = push url", usualCfg("remote.origin.url", push, true), "origin", push, true},
		{"url with a trailing slash", usualCfg("remote.origin.url", push+"/", true), "origin", push, false},
		{"url with a space", usualCfg("remote.origin.url", push+" ", true), "origin", push, false},
		{"url upper case", usualCfg("remote.origin.url", strings.ToUpper(push), true), "origin", push, false},
		{"url when push url empty", usualCfg("remote.origin.url", "", true), "origin", "", false},
		{"url of another remote", usualCfg("remote.upstream.url", push, true), "origin", push, false},
		{"remote name case", usualCfg("remote.ORIGIN.url", push, true), "origin", push, false},
		{"pushurl", usualCfg("remote.origin.pushurl", push, true), "origin", push, false},
		{"fetch default", usualCfg("remote.origin.fetch", fetch, true), "origin", push, true},
		{"fetch another remote's tracking", usualCfg("remote.origin.fetch", "+refs/heads/*:refs/remotes/evil/*", true), "origin", push, false},
		{"fetch without plus", usualCfg("remote.origin.fetch", fetch[1:], true), "origin", push, false},
		{"fetch trailing space", usualCfg("remote.origin.fetch", fetch+" ", true), "origin", push, false},
		{"fetch other glob", usualCfg("remote.origin.fetch", "+refs/*:refs/*", true), "origin", push, false},
		{"fetch of remote with other name", usualCfg("remote.origin.fetch", "+refs/heads/*:refs/remotes/o/*", true), "origin", push, false},
		{"include outside", usualCfg("include.path", "x", false), "origin", push, true},
		{"include upper outside", usualCfg("INCLUDE.path", "x", false), "origin", push, true},
		{"include in repo", usualCfg("include.path", "../x", true), "origin", push, false},
		{"includeif in repo", usualCfg("includeif.gitdir:/.path", "x", true), "origin", push, false},
		{"includeif outside", usualCfg("includeif.gitdir:/.path", "x", false), "origin", push, true},
		{"includes lookalike outside", usualCfg("includes.path", "x", false), "origin", push, false},
		{"include without dot", usualCfg("includex", "x", false), "origin", push, false},
		{"hook is never usual", outbox.PushRun{Kind: outbox.RunHook, Name: "include.path", Value: "x"}, "origin", push, false},
	} {
		got, _ := FromPushRuns([]outbox.PushRun{tc.run}, "", tc.rem, tc.url)
		if got[0].Usual != tc.want {
			t.Errorf("%s: usual = %v, want %v", tc.name, got[0].Usual, tc.want)
		}
	}
}

// A usual-looking name never hides a command: nothing usual is marked as running one,
// and a usual run is shown whole (not cut or hidden) with what it is.
func TestAttackUsualNeverCommand(t *testing.T) {
	got, _ := FromPushRuns([]outbox.PushRun{
		usualCfg("remote.origin.url", "u", true),
		usualCfg("remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*", true),
		usualCfg("include.path", "x", false),
	}, "", "origin", "u")
	for _, p := range got {
		if !p.Usual || p.Command {
			t.Errorf("%+v", p)
		}
	}
}

// The cap and the order: with more than 200 runs the repository's marked ones are shown
// first whatever order they came in, and the usual ones are the first to fall off.
func TestAttackUsualCapAndOrder(t *testing.T) {
	const push = "u"
	var runs []outbox.PushRun
	// Usual runs first in git's order, then 150 other outside ones, then 100 in the repository.
	for i := 0; i < 5; i++ {
		runs = append(runs, usualCfg("include.path", fmt.Sprint(i), false))
	}
	runs = append(runs, usualCfg("remote.origin.url", push, true))
	for i := 0; i < 100; i++ {
		runs = append(runs, usualCfg(fmt.Sprint("x.", i), "v", false))
	}
	for i := 0; i < 100; i++ {
		runs = append(runs, usualCfg(fmt.Sprint("core.hookspath", i), "v", true))
	}
	got, more := FromPushRuns(runs, "", "origin", push)
	if len(got) != MaxPushRuns || more != len(runs)-MaxPushRuns {
		t.Fatalf("%d shown, %d more", len(got), more)
	}
	for i, p := range got[:100] {
		if !p.InRepo || p.Usual {
			t.Fatalf("%d is not the repository's: %+v", i, p)
		}
	}
	for _, p := range got {
		if p.Usual {
			t.Errorf("a usual run is shown over one that is not: %+v", p)
		}
	}
}

// Showing is not approving: the digest does not depend on how the runs are shown, and any
// change to a usual run changes it.
func TestAttackUsualDigest(t *testing.T) {
	const push = "u"
	runs := []outbox.PushRun{
		usualCfg("remote.origin.url", push, true),
		usualCfg("remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*", true),
		usualCfg("include.path", "x", false),
	}
	base := outbox.PushRunsDigest(runs)
	FromPushRuns(runs, "", "origin", push)
	if outbox.PushRunsDigest(runs) != base {
		t.Error("showing changed the runs")
	}
	for i := range runs {
		c := append([]outbox.PushRun(nil), runs...)
		c[i].Value += "x"
		if outbox.PushRunsDigest(c) == base {
			t.Errorf("a changed usual run %d has the same digest", i)
		}
	}
	for i := range runs {
		c := append([]outbox.PushRun(nil), runs...)
		c[i].InRepo = !c[i].InRepo
		if outbox.PushRunsDigest(c) == base {
			t.Errorf("a run %d moved in or out of the repository has the same digest", i)
		}
	}
}
