package wire

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Writers: only the user runs the fast-forward, and the run refuses a screen it did not
// make for that change.
func TestAttackFastForwardRunRefusals(t *testing.T) {
	t.Parallel()
	w := newFFWire(t)
	pv, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []actor.Actor{actor.AgentCLI, actor.AgentMCP("claude-code"), actor.Actor("agent:mcp:x\nuser:tui")} {
		if _, err := w.s.FastForward.RunFastForward(ctx, a, pv); err == nil {
			t.Errorf("%q ran the fast-forward", a)
		}
	}
	if w.repo.OID("feat/x") != w.local {
		t.Fatal("the branch moved for a refused writer")
	}
	bad := pv
	bad.ChangeID = "ch_other"
	if _, err := w.s.FastForward.RunFastForward(ctx, user, bad); err == nil {
		t.Error("a screen whose request is for another change ran")
	}
	bad = pv
	bad.Request.ChangeID = ""
	if _, err := w.s.FastForward.RunFastForward(ctx, user, bad); err == nil {
		t.Error("a request without change id ran")
	}
	bad = pv
	bad.MoreRuns = 1
	if _, err := w.s.FastForward.RunFastForward(ctx, user, bad); err == nil {
		t.Error("a screen with settings not shown ran")
	}
	if w.repo.OID("feat/x") != w.local {
		t.Error("the branch moved")
	}
}

// A request changed after the screen: another URL or commit is not taken in. The cases
// share one fixture: each opens its own screen (with no guide, as a fresh fixture's), and
// the screen as it was is taken in after all of them, so no case was refused for what an
// earlier one left.
func TestAttackFastForwardTamperedRequest(t *testing.T) {
	t.Parallel()
	w := newFFWire(t)
	for name, mod := range map[string]func(p *readmodel.FFPreview, w *ffWire){
		"url elsewhere": func(p *readmodel.FFPreview, w *ffWire) { p.Request.URL = "https://evil.example/octo/hello.git" },
		"url a folder":  func(p *readmodel.FFPreview, w *ffWire) { p.Request.URL = w.bare },
		"other oid": func(p *readmodel.FFPreview, w *ffWire) {
			p.Request.RemoteOID = strings.Repeat("1", 40)
		},
		"branch main": func(p *readmodel.FFPreview, w *ffWire) { p.Request.Branch = "main" },
		"local oid":   func(p *readmodel.FFPreview, w *ffWire) { p.Request.LocalOID = strings.Repeat("2", 40) },
	} {
		t.Run(name, func(t *testing.T) {
			pv, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change)
			if err != nil {
				t.Fatal(err)
			}
			if pv.Guide != nil {
				t.Fatalf("guide: %+v", pv.Guide)
			}
			mod(&pv, w)
			main := w.repo.OID("main")
			res, err := w.s.FastForward.RunFastForward(ctx, user, pv)
			if err == nil && res.Done {
				t.Error("done with a changed request")
			}
			if w.repo.OID("feat/x") != w.local || w.repo.OID("main") != main {
				t.Error("a branch moved")
			}
			if _, e := os.Stat(filepath.Join(w.repo.Dir, "b.go")); e == nil {
				t.Error("the work tree moved")
			}
		})
	}
	pv, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change)
	if err != nil {
		t.Fatal(err)
	}
	if res, err := w.s.FastForward.RunFastForward(ctx, user, pv); err != nil || !res.Done || w.repo.OID("feat/x") != w.remote {
		t.Errorf("the screen as it was after the cases: %+v, %v", res, err)
	}
}

// GitHub's answers that are not to be trusted: the screen does not open. The screen's read
// changes nothing: the cases share one fixture, each with its own answer.
func TestAttackFastForwardUntrustedAnswers(t *testing.T) {
	t.Parallel()
	w := newFFWire(t)
	t.Run("head branch of another name", func(t *testing.T) {
		w.answerRaw(t, func(pr map[string]any) { pr["headRefName"] = "feat/y" })
		if _, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change); !errors.Is(err, app.ErrHeadBranchDiffers) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("fork", func(t *testing.T) {
		w.answerRaw(t, func(pr map[string]any) { pr["headRepository"] = map[string]any{"nameWithOwner": "evil/hello"} })
		if pv, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change); err == nil {
			t.Errorf("a fork's head opened a screen: %+v", pv.Request)
		}
	})
	t.Run("merged", func(t *testing.T) {
		w.answerHead(t, "MERGED", w.remote, []string{w.local, w.remote})
		if _, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change); !errors.Is(err, app.ErrPRClosed) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("not an oid", func(t *testing.T) {
		w.answerRaw(t, func(pr map[string]any) { pr["headRefOid"] = "--upload-pack=touch x" })
		if _, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change); err == nil {
			t.Error("opened")
		}
	})
	t.Run("headline with escapes", func(t *testing.T) {
		w.answerRaw(t, func(pr map[string]any) {
			n := pr["commits"].(map[string]any)["nodes"].([]any)
			n[1].(map[string]any)["commit"].(map[string]any)["messageHeadline"] = "\x1b]0;pwn\x07fix‮\n" + strings.Repeat("x", 5000)
		})
		pv, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(pv.Commits)
		if strings.ContainsAny(string(b), "\x1b‮") || strings.Contains(string(b), `\u001b`) || strings.Contains(string(b), `‮`) {
			t.Errorf("control characters in %s", b)
		}
		if len(pv.Commits[0].Headline) > 1000 {
			t.Errorf("headline is %d bytes", len(pv.Commits[0].Headline))
		}
	})
	t.Run("PR gone", func(t *testing.T) {
		w.fake.Answer("FastForwardHead", `{"rateLimit":{"remaining":4999,"resetAt":"2030-01-01T00:00:00Z","cost":1},"repository":{"pullRequest":null}}`)
		if _, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change); err == nil {
			t.Error("opened")
		}
	})
}

// answerRaw is answerHead with the pull request's fields changed.
func (w *ffWire) answerRaw(t *testing.T, mod func(pr map[string]any)) {
	t.Helper()
	var nodes []any
	for _, c := range []string{w.local, w.remote} {
		nodes = append(nodes, map[string]any{"commit": map[string]any{"oid": c, "messageHeadline": "commit",
			"author": map[string]any{"user": map[string]any{"login": "octocat"}}}})
	}
	pr := map[string]any{"state": "OPEN", "headRefName": "feat/x", "headRefOid": w.remote,
		"headRepository": map[string]any{"nameWithOwner": "octo/hello"},
		"commits":        map[string]any{"totalCount": 2, "nodes": nodes}}
	mod(pr)
	b, _ := json.Marshal(map[string]any{
		"rateLimit":  map[string]any{"remaining": 4999, "resetAt": "2030-01-01T00:00:00Z", "cost": 1},
		"repository": map[string]any{"pullRequest": pr}})
	w.fake.Answer("FastForwardHead", string(b))
}

// After the screen, the change is closed or the user's push is waiting: not run.
func TestAttackFastForwardAfterScreen(t *testing.T) {
	t.Parallel()
	t.Run("change closed", func(t *testing.T) {
		w := newFFWire(t)
		pv, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.s.Review.Close(ctx, user, w.change); err != nil {
			t.Skipf("cannot close: %v", err)
		}
		if _, err := w.s.FastForward.RunFastForward(ctx, user, pv); !errors.Is(err, review.ErrChangeClosed) {
			t.Errorf("err = %v", err)
		}
		if w.repo.OID("feat/x") != w.local {
			t.Error("the branch moved")
		}
	})
	t.Run("work tree dirty after the screen", func(t *testing.T) {
		w := newFFWire(t)
		pv, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change)
		if err != nil {
			t.Fatal(err)
		}
		w.repo.Write("a.go", "my work\n")
		res, err := w.s.FastForward.RunFastForward(ctx, user, pv)
		if err != nil {
			t.Fatal(err)
		}
		if res.Done || res.Guide == nil {
			t.Errorf("result = %+v", res)
		}
		if b, _ := os.ReadFile(filepath.Join(w.repo.Dir, "a.go")); string(b) != "my work\n" {
			t.Errorf("a.go = %q", b)
		}
	})
	t.Run("GitHub moved on", func(t *testing.T) {
		w := newFFWire(t)
		pv, err := w.s.FastForward.PrepareFastForward(ctx, user, w.change)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(w.other, "c.go"), []byte("more\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gitRun(t, w.other, "add", "c.go")
		gitRun(t, w.other, "commit", "-q", "-m", "more")
		gitRun(t, w.other, "push", "-q", "origin", "feat/x")
		res, err := w.s.FastForward.RunFastForward(ctx, user, pv)
		if err != nil {
			t.Fatal(err)
		}
		if res.Done || res.Guide == nil || res.Guide.Reason != string(outbox.FFRemoteMoved) {
			t.Errorf("result = %+v", res)
		}
		if w.repo.OID("feat/x") != w.local {
			t.Error("the branch moved")
		}
	})
}

// A change whose operation is not finished (approved, not sent) opens no screen.
func TestAttackFastForwardUnfinishedOperation(t *testing.T) {
	t.Parallel()
	f := approved(t)
	s := f.openWithLinks(t)
	if _, err := s.FastForward.PrepareFastForward(ctx, user, f.change); err == nil {
		t.Error("opened a screen with an unfinished operation")
	}
}

func (f *pubFixture) openWithLinks(t *testing.T) *Services {
	t.Helper()
	w := &ffWire{pubFixture: f}
	return w.openWith(t, fakeLinks{link: app.PRLink{Owner: "octo", Name: "hello", Number: 1}})
}
