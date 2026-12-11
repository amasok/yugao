package wire

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/env"
)

// ghEnv is the process's environment with a fake gh first in PATH: it writes its mark to
// $YUGAO_GH_MARK and prints no token (a space in it), so that nothing is sent anywhere.
// The process's PATH keeps git; another gh further on is never reached.
func ghEnv(t *testing.T) (env.Env, func() bool) {
	t.Helper()
	bin := t.TempDir()
	mark := filepath.Join(t.TempDir(), "gh-ran")
	script := "#!/bin/sh\n: > \"$YUGAO_GH_MARK\"\necho 'not a token'\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	m := map[string]string{}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok {
			m[k] = v
		}
	}
	m["PATH"] = bin + string(os.PathListSeparator) + m["PATH"]
	m["YUGAO_GH_MARK"] = mark
	ran := func() bool {
		_, err := os.Stat(mark)
		if err == nil {
			_ = os.Remove(mark)
		}
		return err == nil
	}
	return env.Map(m), ran
}

// Without WithGitHubClient, every place that makes a GitHub reader or sender gets the gh
// of the Env given (design.md 2 章, the ghsync row): Open's sync, the cross-repo view's
// reading of the others' pull requests, and status --reviews. (The name keeps it with the
// tests of the shared registration.)
func TestCrossAndStatusRunTheEnvsGH(t *testing.T) {
	f := published(t)
	f.folderRegistered(t, "repo")
	e, ran := ghEnv(t)

	s, err := Open(ctx, f.repo.Dir, WithEnv(e))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{}); err == nil {
		t.Error("Open: SyncPR went on without a token")
	}
	if !ran() {
		t.Error("Open: SyncPR did not run the Env's gh")
	}

	cs, err := OpenCross(ctx, filepath.Dir(f.repo.Dir), WithEnv(e))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = cs.Cross.Others(ctx)
	if !ran() {
		t.Error("OpenCross: Others did not run the Env's gh")
	}

	st, err := OpenStatus(ctx, f.repo.Dir, WithEnv(e), WithStatusReviews(),
		func(o *options) { o.stateDir = filepath.Join(t.TempDir(), "yugao") })
	if err != nil {
		t.Fatal(err)
	}
	_, _ = st.ReadWithReviews(ctx)
	if !ran() {
		t.Error("OpenStatus(WithStatusReviews): the reading did not run the Env's gh")
	}
}
