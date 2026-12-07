package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
)

// main's openStatus gives the reader of the reviews only with --reviews: in a registered
// repository, with no `gh` to borrow a token from (an empty PATH, so no real GitHub), the
// reviews' reason is the reader's own with --reviews and "not registered" without a reader.
func TestAttackStatusReviewsMainOpensReaderOnlyWithFlag(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	r := gitfixture.New(t)
	cs, err := wire.OpenCross(context.Background(), filepath.Dir(r.Dir))
	if err != nil {
		t.Fatal(err)
	}
	if err := cs.Cross.Register(context.Background(), actor.UserTUI, []app.RegisteredRepo{{Name: "repo", GitHub: "octo/hello"}}); err != nil {
		t.Fatal(err)
	}
	t.Chdir(r.Dir)
	// A PATH with git only: no gh, so the reader cannot borrow a token for a real GitHub.
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	if err := os.Symlink(gitPath, filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	var out, errOut bytes.Buffer
	root := newRoot(&out, &errOut)
	root.SetArgs([]string{"status", "--reviews", "--json"})
	if err := root.Execute(); err != nil {
		t.Fatalf("%v\n%s", err, errOut.String())
	}
	var st readmodel.Status
	if err := json.Unmarshal(out.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Reviews == nil || st.Reviews.Reason == app.ErrNoReviewRepo.Error() {
		t.Fatalf("with --reviews the reader was not given: %+v", st.Reviews)
	}
	if st.Reviews.State == readmodel.ReviewsOK {
		t.Fatalf("read without a token: %+v", st.Reviews)
	}
	_ = state
}
