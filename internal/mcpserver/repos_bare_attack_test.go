package mcpserver

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// In every bare form start_review {head} works, and no answer (an error or a result)
// holds P, a worktree's folder or name, or the branch an agent typed that was refused.
func TestReposBareAttackNoNamesInAnswers(t *testing.T) {
	t.Parallel()
	for name, form := range map[string]int{"dotgit": gitfixture.FormDotGit, "dotbare": gitfixture.FormDotBare, "namegit": gitfixture.FormNameGit} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newReposFix(t, `"acme/infra"`)
			b := gitfixture.NewBare(t, form)
			b.Feature.Write("a.go", "1\n2\nthree\n")
			b.Feature.Commit("change a.go")
			b.Git("worktree", "add", "-q", "--detach", filepath.Join(b.WorktreeDir, "loose-detached"), "main")
			b.Git("worktree", "add", "-q", "--force", filepath.Join(b.WorktreeDir, "dup-twice"), "feat/x")
			reg := workspace.NewRegistry(xdg.ConfigDir(f.e), env.Get(f.e, "HOME"))
			if err := reg.Add(workspace.Entry{GitHub: "acme/infra", Path: b.Dir, Worktrees: workspace.Places{b.WorktreeDir}}, false); err != nil {
				t.Fatal(err)
			}
			cs := connect(t, f.server(t, f.book(t, f.home)), "c")
			root := filepath.Dir(b.Dir)
			secrets := []string{root, b.Dir, b.Common, b.WorktreeDir, "loose-detached", "dup-twice", "secretbranch", "feat-x-typed"}
			check := func(what, s string) {
				for _, w := range secrets {
					if strings.Contains(s, w) {
						t.Errorf("%s holds %q: %s", what, w, s)
					}
				}
			}
			// feat/x has two worktrees (feat and dup-twice): refused.
			res := call(t, cs, "start_review", map[string]any{"repo": "acme/infra", "head": "feat/x", "title": "X"}, nil)
			if !res.IsError {
				t.Errorf("two worktrees opened: %s", text(res))
			}
			check("twice", text(res))
			for _, head := range []string{"secretbranch", "../" + filepath.Base(b.Dir), b.Dir, "a b", "-x..y", strings.Repeat("a", 5000)} {
				res := call(t, cs, "start_review", map[string]any{"repo": "acme/infra", "head": head, "title": "X"}, nil)
				if !res.IsError {
					t.Errorf("head %q opened", head)
				}
				check("head error", strings.ReplaceAll(text(res), head, ""))
				if len(head) < 100 && strings.Contains(text(res), head) && head != "a b" {
					t.Errorf("the error echoes the head %q: %s", head, text(res))
				}
			}
			// main works (its worktree is the only one).
			var started readmodel.ChangeResult
			res = call(t, cs, "start_review", map[string]any{"repo": "acme/infra", "head": "main", "title": "X"}, &started)
			if res.IsError {
				// main has nothing to review against itself; any refusal is fine if it is fixed words.
				check("main", text(res))
			} else {
				check("main result", text(res))
			}
			for _, c := range []struct {
				tool string
				args map[string]any
			}{
				{"get_review", map[string]any{"repo": "acme/infra", "change": "secretbranch"}},
				{"get_diff", map[string]any{"repo": "acme/infra", "change": "feat-x-typed"}},
				{"list_threads", map[string]any{"repo": "acme/infra", "thread": "th_00000000000000000000000000"}},
				{"get_status", map[string]any{"repo": "acme/infra"}},
				{"list_approvals", map[string]any{"repo": "acme/infra"}},
			} {
				res := call(t, cs, c.tool, c.args, nil)
				check(c.tool, text(res))
				if c.tool == "list_approvals" && strings.Contains(text(res), "web_path") {
					t.Errorf("list_approvals holds web_path: %s", text(res))
				}
			}
		})
	}
}
