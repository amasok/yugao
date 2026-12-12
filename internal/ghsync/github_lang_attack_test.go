package ghsync

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/github"
	"github.com/amasok/yugao/internal/gitrepo"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

func TestAttackSenderCreateAndReplyBodyLangEdges(t *testing.T) {
	setup := func(t *testing.T, pushBranch bool) (*Sender, *fakegithub.Pulls, string) {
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
		if pushBranch {
			repo.Git("push", "-q", bare, "feat/x:refs/heads/feat/x")
		}
		gitrepo.RedirectRepoForTests(t, repo.Dir, "https://github.com/octo/hello.git", bare)
		gr, err := gitrepo.Open(ctx, env.OS(), repo.Dir)
		if err != nil {
			t.Fatal(err)
		}
		f := fakegithub.New(t)
		p := f.ServePulls("octo", "hello")
		s := New(gr, WithClient(func(context.Context) (*github.Client, error) {
			return github.New("gho_test", github.WithEndpoint(f.URL+"/graphql"), github.WithHTTPClient(f.Client()))
		}), WithWriteGap(time.Millisecond))
		return s, p, head
	}

	link := outbox.TaskURL("12345")

	// Control characters, whitespace, case mismatches, and huge strings are rejected as Moved
	// before LsRemote or GitHub are contacted.
	for _, bad := range []string{"ja\n", " ja", "ja ", "\x00", "ja\r", "a\x1b[31m", strings.Repeat("ja", 5000)} {
		t.Run("reject_before_lsremote_"+strings.ReplaceAll(bad[:min(len(bad), 8)], "\x00", "NUL"), func(t *testing.T) {
			s, p, head := setup(t, false) // branch NOT pushed; LsRemote would return Moved with branch-moved if reached
			op := createOp()
			op.Create.PushURL = "https://github.com/octo/hello.git"
			op.Create.HeadOID = head
			op.Create.Title = "PR title"
			op.Create.Body = "PR body"
			op.Create.TaskLink = link
			op.Create.Lang = bad
			r := s.Create(ctx, vf(t, op), []string{tok})
			if r.Outcome != outbox.Moved || r.Message != outbox.ErrBadLang.Error() {
				t.Errorf("Create(%q) = %+v, want Moved with ErrBadLang", bad, r)
			}
			if len(p.Creates()) != 0 {
				t.Errorf("Create called GitHub: %+v", p.Creates())
			}
		})
	}

	// Empty or whitespace-only PR body with TaskLink puts the heading first (no leading blank line).
	for _, tc := range []struct {
		name     string
		defLang  i18n.Lang
		bodyLang string
		body     string
		want     string
	}{
		{"ja empty body under en", i18n.En, "ja", "", "Asana のタスク: " + link + "\n\n" + outbox.Marker(tok)},
		{"ja ws body under en", i18n.En, "ja", " \t\r\n", "Asana のタスク: " + link + "\n\n" + outbox.Marker(tok)},
		{"en empty body under ja", i18n.Ja, "", "", "Asana: " + link + "\n\n" + outbox.Marker(tok)},
		{"en ws body under ja", i18n.Ja, "", " \t\r\n", "Asana: " + link + "\n\n" + outbox.Marker(tok)},
		{"ja without task link under en", i18n.En, "ja", "body", "body\n\n" + outbox.Marker(tok)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			i18n.SetDefaultForTests(t, tc.defLang)
			s, p, head := setup(t, true)
			op := createOp()
			op.Create.PushURL = "https://github.com/octo/hello.git"
			op.Create.HeadOID = head
			op.Create.Title = "PR title"
			op.Create.Body = tc.body
			if strings.Contains(tc.want, "Asana") {
				op.Create.TaskLink = link
			}
			op.Create.Lang = tc.bodyLang
			r := s.Create(ctx, vf(t, op), []string{tok})
			if r.Outcome != outbox.Sent {
				t.Fatalf("Create = %+v", r)
			}
			cs := p.Creates()
			if len(cs) != 1 || cs[0].Body != tc.want {
				t.Fatalf("body = %q, want %q", cs[0].Body, tc.want)
			}
		})
	}

	// Find matches an existing PR whose body has a Japanese Asana heading even when called from
	// an English process.
	t.Run("find existing PR with Japanese Asana heading under En", func(t *testing.T) {
		i18n.SetDefaultForTests(t, i18n.En)
		s, p, head := setup(t, true)
		existing := p.Add(fakegithub.PR{
			Head:  "feat/x",
			Base:  "main",
			Body:  "body\n\nAsana のタスク: " + link + "\n\n" + outbox.Marker(tok),
			State: "OPEN",
		})
		op := createOp()
		op.Create.PushURL = "https://github.com/octo/hello.git"
		op.Create.HeadOID = head
		op.Create.Title = "PR title"
		op.Create.Body = "body"
		op.Create.TaskLink = link
		op.Create.Lang = "ja"
		r := s.Create(ctx, vf(t, op), []string{tok})
		if r.Outcome != outbox.Sent || !r.Found || r.Result.Number != existing.Number {
			t.Fatalf("Create on existing = %+v, want Found PR #%d", r, existing.Number)
		}
	})

	// Reply sends p.Body verbatim with its marker, independent of i18n.Default().
	t.Run("reply preserves body heading regardless of Default", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			defLang i18n.Lang
			body    string
		}{
			{"ja reply under en", i18n.En, "直しました\n\n修正: [abcdef0](https://github.com/octo/hello/pull/1/commits/" + strings.Repeat("a", 40) + ")"},
			{"en reply under ja", i18n.Ja, "fixed\n\nFixed in [abcdef0](https://github.com/octo/hello/pull/1/commits/" + strings.Repeat("a", 40) + ")"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				i18n.SetDefaultForTests(t, tc.defLang)
				s, p, _ := setup(t, false)
				pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main", State: "OPEN"})
				th := "PRRT_1"
				p.EditReview(pr.Number, func(r *fakegithub.ReviewData) {
					r.Threads = append(r.Threads, fakegithub.Thread{ID: th, Path: "a.go", Line: 1, Comments: []fakegithub.Comment{{Author: "rev", Body: "comment"}}})
				})
				op := outbox.Op{
					Kind: outbox.KindReply, Marker: tok, Viewer: outbox.Viewer{ID: "U_me", Login: "me"},
					Respond: &outbox.RespondPayload{
						Owner: "octo", Name: "hello", Number: pr.Number, PRNodeID: pr.ID, ThreadNodeID: th, Body: tc.body,
					},
				}
				r := s.Reply(ctx, vf(t, op))
				if r.Outcome != outbox.Sent {
					t.Fatalf("Reply = %+v", r)
				}
				ws := p.Writes()
				if len(ws) != 1 || ws[0].Body != tc.body+"\n\n"+outbox.Marker(tok) {
					t.Fatalf("writes = %+v", ws)
				}
			})
		}
	})
}
