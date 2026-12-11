package ghsync

import (
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// The usual settings are only shown differently: changing one of them (even to another
// usual-looking value) still changes the digest, so the push is held (issue #14 item 6).
func TestAttackUsualSettingsStillHold(t *testing.T) {
	repo := gitfixture.New(t)
	repo.Git("remote", "add", "origin", "https://github.com/octo/hello.git")
	r, err := gitrepo.Open(ctx, env.OS(), repo.Dir)
	if err != nil {
		t.Fatal(err)
	}
	s := New(r)
	runs, err := r.PushRuns(ctx, "origin")
	if err != nil {
		t.Fatal(err)
	}
	var sawUsual bool
	for _, x := range runs {
		sawUsual = sawUsual || x.Name == "remote.origin.fetch" || x.Name == "remote.origin.url"
	}
	if !sawUsual {
		t.Fatalf("the usual settings left the list: %+v", runs)
	}
	p := outbox.PushPayload{Remote: "origin", PushRuns: outbox.PushRunsDigest(runs)}
	if _, _, moved := s.runsMoved(ctx, p); moved {
		t.Fatal("held before any change")
	}
	for name, change := range map[string][]string{
		"extra fetch":  {"config", "--add", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*"},
		"fetch edited": {"config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/x/*"},
		"url edited":   {"config", "remote.origin.url", "https://github.com/octo/hello2.git"},
		"include":      {"config", "include.path", "evil"},
	} {
		repo.Git("config", "--unset-all", "remote.origin.fetch")
		repo.Git("config", "--add", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
		repo.Git("config", "remote.origin.url", "https://github.com/octo/hello.git")
		repo.TryGit("config", "--unset-all", "include.path")
		repo.Git(change...)
		if _, _, moved := s.runsMoved(ctx, p); !moved {
			t.Errorf("%s: not held", name)
		}
	}
}
