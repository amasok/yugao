package ghsync

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// Sender.Create formats the Asana task line in the approval's Lang (never i18n.Default()),
// and refuses any value other than "" and "ja" as Moved without calling GitHub.
func TestSenderCreateBodyLang(t *testing.T) {
	setup := func(t *testing.T) (*Sender, *fakegithub.Pulls, string) {
		t.Helper()
		repo := gitfixture.New(t)
		repo.Write("a.go", "1\n")
		repo.Commit("base")
		head := repo.Feature("feat/x", "a.go", "2\n")
		bare := filepath.Join(t.TempDir(), "remote.git")
		if out, err := exec.Command("git", "init", "-q", "--bare", bare).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		repo.Git("remote", "add", "origin", "https://github.com/octo/hello.git")
		repo.Git("push", "-q", bare, "feat/x:refs/heads/feat/x")
		gitrepo.RedirectRepoForTests(t, repo.Dir, "https://github.com/octo/hello.git", bare)
		gr, err := gitrepo.Open(ctx, env.OS(), repo.Dir)
		if err != nil {
			t.Fatal(err)
		}
		f := fakegithub.New(t)
		p := f.ServePulls("octo", "hello")
		s := New(gr, WithClient(func(context.Context) (*github.Client, error) {
			return github.New("gho_test", github.WithEndpoint(f.URL+"/graphql"), github.WithHTTPClient(f.Client()))
		}))
		return s, p, head
	}

	link := outbox.TaskURL("12345")
	for _, tc := range []struct {
		name     string
		defLang  i18n.Lang
		bodyLang string
		wantLine string
	}{
		{"ja payload under en process", i18n.En, "ja", "\n\nAsana のタスク: " + link + "\n\n"},
		{"en payload under ja process", i18n.Ja, "", "\n\nAsana: " + link + "\n\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			i18n.SetDefaultForTests(t, tc.defLang)
			s, p, head := setup(t)
			op := createOp()
			op.Create.PushURL = "https://github.com/octo/hello.git"
			op.Create.HeadOID = head
			op.Create.Title = "PR title"
			op.Create.Body = "PR body"
			op.Create.TaskLink = link
			op.Create.Lang = tc.bodyLang
			r := s.Create(ctx, vf(t, op), []string{tok})
			if r.Outcome != outbox.Sent {
				t.Fatalf("Create = %+v", r)
			}
			cs := p.Creates()
			if len(cs) != 1 || !strings.Contains(cs[0].Body, tc.wantLine) {
				t.Fatalf("creates = %+v, want %q", cs, tc.wantLine)
			}
		})
	}

	for _, bad := range []string{"fr", "en", "JA", "ja-JP"} {
		t.Run("bad_"+bad, func(t *testing.T) {
			s, p, head := setup(t)
			op := createOp()
			op.Create.PushURL = "https://github.com/octo/hello.git"
			op.Create.HeadOID = head
			op.Create.Title = "PR title"
			op.Create.Body = "PR body"
			op.Create.TaskLink = link
			op.Create.Lang = bad
			r := s.Create(ctx, vf(t, op), []string{tok})
			if r.Outcome != outbox.Moved {
				t.Errorf("Create(%q) = %+v, want Moved", bad, r)
			}
			if len(p.Creates()) != 0 {
				t.Errorf("sent with bad lang %q: %+v", bad, p.Creates())
			}
		})
	}
}
