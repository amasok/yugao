package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/wire"
)

// cliText runs the command in the current directory and returns its output and error.
func cliText(args ...string) (string, error) {
	var out, errOut bytes.Buffer
	root := newRoot(&out, &errOut)
	root.SetArgs(args)
	err := root.Execute()
	return out.String() + errOut.String(), err
}

// The second stage with the CLI: thread addressed links a commit, review request warns of
// a trailer it cannot link, diff --range shows the fix commits and what changed since the
// last review.
func TestCLIFixCommits(t *testing.T) {
	r := gitfixture.New(t)
	r.Write("a.go", "1\n2\n3\n4\n5\n")
	r.Commit("base")
	r.Feature("feat/x", "a.go", "1\n2\nthree\n4\n5\n")
	t.Chdir(r.Dir)

	var started readmodel.ChangeResult
	cliJSON(t, "", &started, "review", "start", "--title", "三を漢字に")
	user, err := wire.Open(context.Background(), r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer user.Close()
	th, err := user.Review.AddComment(context.Background(), actor.UserTUI, app.CommentInput{Body: "四も", Path: "a.go", Line: 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := user.Review.HandOff(context.Background(), actor.UserTUI, ""); err != nil {
		t.Fatal(err)
	}
	r.Write("a.go", "1\n2\nthree\nfour\n5\n")
	fix := r.Commit("fix: four\n\nYugao-Thread: th_NOPE")

	if _, err := cliText("thread", "addressed", string(th.ID)); err == nil {
		t.Error("addressed with neither a commit nor a body")
	}
	var marked readmodel.AddressedResult
	cliJSON(t, "", &marked, "thread", "addressed", string(th.ID), "--commit", fix[:9])
	if marked.Thread.State != "addressed" || len(marked.Thread.FixCommits) != 1 || marked.Thread.FixCommits[0].OID != fix ||
		marked.Thread.FixCommits[0].Source != "explicit" || marked.NextAction == "" {
		t.Fatalf("addressed = %+v", marked)
	}
	text, err := cliText("thread", "list", "--state", "all")
	if err != nil || !strings.Contains(text, "修正コミット "+fix[:7]+" fix: four (explicit)") {
		t.Errorf("thread list = %v\n%s", err, text)
	}

	var d readmodel.Diff
	cliJSON(t, "", &d, "diff", "--range", "thread", "--thread", string(th.ID))
	if len(d.Files) != 1 || d.HeadOID != fix || d.BaseOID == "" {
		t.Fatalf("diff --range thread = %+v", d)
	}
	if text, err := cliText("diff", "--range", "thread", "--thread", string(th.ID)); err != nil || !strings.Contains(text, "# 修正コミット "+d.BaseOID+".."+fix) {
		t.Errorf("diff --range thread = %v\n%s", err, text)
	}
	if _, err := cliText("diff", "--range", "bogus"); err == nil {
		t.Error("diff --range bogus")
	}

	var req readmodel.RequestResult
	cliJSON(t, "", &req, "review", "request")
	// thread addressed read the head first; request still warns of the trailer.
	if len(req.Warnings) != 1 || !strings.Contains(req.Warnings[0].String(), "th_NOPE") {
		t.Errorf("warnings = %q", req.Warnings)
	}
	cliJSON(t, "", &d, "diff", "--range", "since_review")
	if d.Range != "since_review" || d.BaseOID != started.Change.HeadOID || len(d.Files) != 1 {
		t.Fatalf("diff --range since_review = %+v", d)
	}
}
