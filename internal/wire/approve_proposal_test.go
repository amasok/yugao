//go:build unix

package wire

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// [review] approve_proposal through the real config.toml, registration and store (#303,
// openspec/changes/archive/2026-12-23-approve-proposal design.md 1・5 章).

const approveOn = "[review]\napprove_proposal = true\n"

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := xdg.ConfigFile(tenv(t))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// linkConfig moves config.toml to real and leaves a link to it.
func linkConfig(t *testing.T, real string) {
	t.Helper()
	path := xdg.ConfigFile(tenv(t))
	if err := os.MkdirAll(filepath.Dir(real), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, path); err != nil {
		t.Fatal(err)
	}
}

// settingOf is the setting as read for the repository dir is in.
func settingOf(t *testing.T, dir string) (bool, string) {
	t.Helper()
	s, err := Open(ctx, dir, WithEnv(tenv(t)))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	o := newOptions([]Option{WithEnv(tenv(t))})
	reg, err := o.registry()
	if err != nil {
		t.Fatal(err)
	}
	return approveProposal(registeredRepo{common: s.common, top: s.top, reg: reg, env: o.env}, o.home)()
}

func TestApproveProposalSetting(t *testing.T) {
	t.Parallel()
	base := realTemp(t)
	dir := filepath.Join(base, "api")
	mkRepo(t, dir)
	if on, why := settingOf(t, dir); on || why != "" {
		t.Errorf("no file: %v %q", on, why)
	}
	writeConfig(t, approveOn)
	if on, why := settingOf(t, dir); !on || why != "" {
		t.Errorf("on: %v %q", on, why)
	}
	// Registered or not, a dotfiles folder in no repository is fine.
	registerMCP(t, workspace.Entry{GitHub: "acme/api", Path: dir})
	linkConfig(t, filepath.Join(base, "dots", "config.toml"))
	if on, why := settingOf(t, dir); !on || why != "" {
		t.Errorf("linked: %v %q", on, why)
	}
	// Not set: nothing is said of it, whatever is wrong with the file.
	for _, body := range []string{"[review]\napprove_proposal = false\n", "[ui\n", "[ui]\ntheme = \"pink\"\n"} {
		writeConfig(t, body)
		if on, why := settingOf(t, dir); on || why != "" {
			t.Errorf("%q: %v %q", body, on, why)
		}
	}
}

// What a sandbox could have written never turns the setting on, and why is said without a
// path.
func TestAttackApproveProposalSetting(t *testing.T) {
	t.Parallel()
	many := "[mcp]\nrepos = [" + strings.Repeat(`"acme/x",`, 101) + "]\n"
	for name, prepare := range map[string]func(t *testing.T, base, api string) (dir string){
		"in this repository": func(t *testing.T, _, api string) string {
			linkConfig(t, filepath.Join(api, "dots", "config.toml"))
			return api
		},
		"in this repository's .git": func(t *testing.T, _, api string) string {
			linkConfig(t, filepath.Join(api, ".git", "config.toml"))
			return api
		},
		"in the main work tree of a linked one": func(t *testing.T, base, api string) string {
			linkConfig(t, filepath.Join(api, "config.toml"))
			wt := filepath.Join(base, "wt")
			gitRun(t, api, "worktree", "add", "-q", "-b", "side", wt)
			return wt
		},
		"in a linked work tree": func(t *testing.T, base, api string) string {
			wt := filepath.Join(base, "wt")
			gitRun(t, api, "worktree", "add", "-q", "-b", "side", wt)
			linkConfig(t, filepath.Join(wt, "config.toml"))
			return api
		},
		"in a registered repository": func(t *testing.T, base, api string) string {
			web := filepath.Join(base, "web")
			mkRepo(t, web)
			registerMCP(t, workspace.Entry{GitHub: "acme/web", Path: web})
			linkConfig(t, filepath.Join(web, "config.toml"))
			return api
		},
		"in a linked work tree of a registered repository": func(t *testing.T, base, api string) string {
			web, wt := filepath.Join(base, "web"), filepath.Join(base, "web-wt")
			mkRepo(t, web)
			gitRun(t, web, "worktree", "add", "-q", "-b", "side", wt)
			registerMCP(t, workspace.Entry{GitHub: "acme/web", Path: web})
			linkConfig(t, filepath.Join(wt, "config.toml"))
			return api
		},
		"a registered repository that cannot be looked at": func(t *testing.T, base, api string) string {
			web := filepath.Join(base, "web")
			mkRepo(t, web)
			registerMCP(t, workspace.Entry{GitHub: "acme/web", Path: web})
			if err := os.Chmod(filepath.Join(web, ".git"), 0o770); err != nil {
				t.Fatal(err)
			}
			return api
		},
		"a record of a work tree that is a link": func(t *testing.T, base, api string) string {
			gitRun(t, api, "worktree", "add", "-q", "-b", "side", filepath.Join(base, "wt"))
			rec, moved := filepath.Join(api, ".git", "worktrees", "wt"), filepath.Join(base, "rec")
			if err := os.Rename(rec, moved); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(moved, rec); err != nil {
				t.Fatal(err)
			}
			return api
		},
		"in a registered place of worktrees": func(t *testing.T, base, api string) string {
			web := filepath.Join(base, "web")
			mkRepo(t, web)
			registerMCP(t, workspace.Entry{GitHub: "acme/web", Path: web, Worktrees: workspace.Places{filepath.Join(base, "trees")}})
			linkConfig(t, filepath.Join(base, "trees", "config.toml"))
			return api
		},
		"a way through a repository": func(t *testing.T, base, api string) string {
			linkConfig(t, filepath.Join(base, "dots", "config.toml"))
			// config.toml → api/hop → dots/config.toml
			hop := filepath.Join(api, "hop")
			if err := os.Symlink(filepath.Join(base, "dots", "config.toml"), hop); err != nil {
				t.Fatal(err)
			}
			path := xdg.ConfigFile(tenv(t))
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(hop, path); err != nil {
				t.Fatal(err)
			}
			return api
		},
		"beside a refused [mcp] repos": func(t *testing.T, _, api string) string {
			writeConfig(t, approveOn+many)
			linkConfig(t, filepath.Join(api, "config.toml"))
			return api
		},
		"writable by others": func(t *testing.T, _, api string) string {
			if err := os.Chmod(xdg.ConfigFile(tenv(t)), 0o620); err != nil {
				t.Fatal(err)
			}
			return api
		},
		"not TOML": func(t *testing.T, _, api string) string {
			writeConfig(t, approveOn+"[ui\n")
			return api
		},
		"a mistake elsewhere": func(t *testing.T, _, api string) string {
			writeConfig(t, approveOn+"[ui]\ntheme = \"pink\"\n")
			return api
		},
		"a broken registration": func(t *testing.T, _, api string) string {
			if err := os.WriteFile(filepath.Join(xdg.ConfigDir(tenv(t)), workspace.ReposFile), []byte("[["), 0o600); err != nil {
				t.Fatal(err)
			}
			return api
		},
		"an entry left out of the registration": func(t *testing.T, _, api string) string {
			if err := os.WriteFile(filepath.Join(xdg.ConfigDir(tenv(t)), workspace.ReposFile),
				[]byte("version = 1\n[[repo]]\ngithub = \"acme/web\"\npath = \"not/absolute\"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			return api
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			base := realTemp(t)
			api := filepath.Join(base, "api")
			mkRepo(t, api)
			writeConfig(t, approveOn)
			dir := prepare(t, base, api)
			on, why := settingOf(t, dir)
			if on || why == "" {
				t.Fatalf("on %v, why %q", on, why)
			}
			if strings.Contains(why, base) || strings.Contains(why, xdg.ConfigDir(tenv(t))) {
				t.Errorf("a path in %q", why)
			}
		})
	}
}

// A place of worktrees that holds the way to config.toml turns [mcp] repos off only when
// [mcp] repos is used: approve_proposal alone, which reads the way too, says nothing of it.
func TestApproveProposalAloneIsNotMCPOff(t *testing.T) {
	t.Parallel()
	base := realTemp(t)
	writeConfig(t, approveOn)
	linkConfig(t, filepath.Join(base, "dots", "config.toml"))
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	pc := &placeChecker{o: newOptions([]Option{WithEnv(tenv(t))})}
	c, err := pc.check(workspace.Entry{Path: b.Dir}, []string{filepath.Join(base, "dots")})
	if err != nil || c.MCPOff {
		t.Errorf("%+v, %v", c, err)
	}
}

// Through the TUI's use cases and the agent's: the same first choice, the setting followed
// with no restart, an approval as proposed refused once it is off, and nothing of the
// setting in what the agent gets.
func TestApproveProposalThroughTheEntries(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	m := w.openMCP(t)
	cs := connectMCP(t, &mcpserver.Server{Agent: m.Agent(), Approval: m.Approval, Version: "test"})
	call := func(name string, args map[string]any) string {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: name, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		var sb strings.Builder
		for _, c := range res.Content {
			if tc, ok := c.(*mcpsdk.TextContent); ok {
				sb.WriteString(tc.Text)
			}
		}
		if res.IsError {
			t.Fatalf("%s: %s", name, sb.String())
		}
		return sb.String()
	}
	propose := func() string {
		t.Helper()
		var v map[string]any
		if err := json.Unmarshal([]byte(call("propose_review", map[string]any{"change": "pr:2", "event": "APPROVE", "reason": "直っている"})), &v); err != nil {
			t.Fatal(err)
		}
		delete(v["proposal"].(map[string]any), "proposed_at")
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	agentSees := func() (string, string) {
		t.Helper()
		raw := call("get_approval", map[string]any{"change": "pr:2"})
		var a readmodel.Approval
		if err := json.Unmarshal([]byte(raw), &a); err != nil {
			t.Fatal(err)
		}
		for _, s := range a.Screens {
			for _, x := range s.Sends {
				if x.Op == "submit_review" {
					return x.Event, raw
				}
			}
		}
		t.Fatalf("no submit_review: %s", raw)
		return "", ""
	}

	off := propose()
	if pv := w.prepareReview(t, id); pv.Event != readmodel.ReviewComment || pv.FromProposal {
		t.Errorf("no setting: %q %v", pv.Event, pv.FromProposal)
	}
	if e, _ := agentSees(); e != readmodel.ReviewComment {
		t.Errorf("no setting: the agent sees %q", e)
	}

	path := writeConfig(t, approveOn)
	if on := propose(); on != off {
		t.Errorf("propose_review tells the setting:\noff %s\non  %s", off, on)
	}
	pv := w.prepareReview(t, id)
	if pv.Event != readmodel.ReviewApprove || !pv.FromProposal {
		t.Fatalf("on: %q %v", pv.Event, pv.FromProposal)
	}
	if e, _ := agentSees(); e != readmodel.ReviewApprove {
		t.Errorf("on: the agent sees %q", e)
	}

	// Others can write the file: Comment, and why, but not to the agent.
	if err := os.Chmod(path, 0o620); err != nil {
		t.Fatal(err)
	}
	refused := w.prepareReview(t, id)
	if refused.Event != readmodel.ReviewComment || refused.ApproveProposalRefused == "" {
		t.Errorf("g+w: %q, why %q", refused.Event, refused.ApproveProposalRefused)
	}
	if e, raw := agentSees(); e != readmodel.ReviewComment || strings.Contains(raw, "approve_proposal") ||
		strings.Contains(raw, refused.ApproveProposalRefused) {
		t.Errorf("g+w: the agent sees %q in %s", e, raw)
	}
	// The screen opened before is not approved as proposed any more.
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); !errors.Is(err, app.ErrChanged) {
		t.Errorf("approve after g+w: %v", err)
	}
	if ws := w.pulls.ReviewWrites(); len(ws) != 0 {
		t.Fatalf("GitHub got %+v", ws)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	w.send(t)
	if ws := w.pulls.ReviewWrites(); len(ws) != 1 || ws[0].Event != "APPROVE" {
		t.Errorf("writes = %+v", ws)
	}
}

// The browser: between the check's challenge (begin) and the approval (finish) the
// proposal is rewritten; the proof does not approve it.
func TestAttackApproveProposalRewrittenAfterTheProof(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	writeConfig(t, approveOn)
	if _, err := w.runReviewCLI(t, "propose", "pr:2", "--event", "APPROVE", "--reason", "直っている"); err != nil {
		t.Fatal(err)
	}
	webCreds(w.s.Publish, &memCreds{counts: map[string]uint32{}})
	pv, err := w.s.Publish.PrepareReview(ctx, web, id, false)
	if err != nil || !pv.FromProposal {
		t.Fatalf("from the proposal %v, %v", pv.FromProposal, err)
	}
	proof, _ := webApprove(t, w.pubFixture, newSoftKey(t), pv.Repo, pv)
	if _, err := w.rawDB(t).Exec(`UPDATE review_proposals SET reason = 'すり替え' WHERE change_id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Publish.ApproveVerified(ctx, web, pv, proof); !errors.Is(err, app.ErrChanged) {
		t.Errorf("approve: %v", err)
	}
	w.send(t)
	if ws := w.pulls.ReviewWrites(); len(ws) != 0 {
		t.Errorf("GitHub got %+v", ws)
	}
}
