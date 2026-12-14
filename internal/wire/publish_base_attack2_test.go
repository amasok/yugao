package wire

import (
	"bytes"
	"compress/zlib"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
)

// forgeObject rewrites the loose object oid in gitDir with content (the oid stays).
func forgeObject(t *testing.T, gitDir, oid, typ, content string) {
	t.Helper()
	p := filepath.Join(gitDir, "objects", oid[:2], oid[2:])
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("%s is not a loose object: %v", oid, err)
	}
	var b bytes.Buffer
	w := zlib.NewWriter(&b)
	_, _ = w.Write([]byte(typ + " " + strconv.Itoa(len(content)) + "\x00" + content))
	_ = w.Close()
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b.Bytes(), 0o444); err != nil {
		t.Fatal(err)
	}
}

// A false history: GitHub's base commit is rewritten locally (the oid kept) to claim the
// local base as its parent, so the local base looks like one of GitHub's ancestors. Whether
// the screen opens or not, the local base's commit never reaches the remote through the
// push, and nothing it would carry is accepted.
func TestBarePublishAttackForgedHistoryClaimsBase(t *testing.T) {
	t.Parallel()
	g := newBareGH(t)
	b := g.b
	githubMain := gitRun(t, g.remote, "rev-parse", "refs/heads/main")
	b.Main.Write("base.go", "not on GitHub\n")
	extra := b.Main.Commit("local base commit")
	gitRun(t, b.Feature.Dir, "rebase", "-q", "main")
	b.Feature.Write("a.go", "feature\n")
	b.Feature.Commit("feature work")

	orig := gitRun(t, b.Main.Dir, "cat-file", "commit", githubMain)
	forged := strings.Replace(orig, "\nauthor ", "\nparent "+extra+"\nauthor ", 1)
	forgeObject(t, b.Common, githubMain, "commit", forged)

	s := g.open(t, b.Feature.Dir, WithPRLinks(fakeLinks{link: app.PRLink{Owner: "octo", Name: "hello", Number: 1}}))
	c, err := s.Review.StartReview(ctx, agent, app.StartInput{Head: "feat/x", Title: "T", Body: "B"})
	if err != nil {
		return // refused already: nothing reaches the remote
	}
	p, err := s.Publish.Prepare(ctx, user, string(c.ID), false)
	t.Logf("prepare: %v", err)
	if err == nil {
		if _, err := s.Publish.Approve(ctx, user, approveInput(p)); err == nil {
			res, err := s.Publish.Send(ctx)
			t.Logf("send: %+v, %v", res, err)
		}
	}
	if gitErr(g.remote, "cat-file", "-e", extra+"^{commit}") == nil {
		t.Error("the local base's commit reached the remote")
	}
	if got := gitRun(t, g.remote, "rev-parse", "refs/heads/main"); got != githubMain {
		t.Errorf("remote main = %s", got)
	}
}
