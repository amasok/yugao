package mcpserver

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// open_in_tui's web: true refuses a change of a bare repository (its rows have no
// web_path: detail no_web_path), and never asks the web.
func TestReposBareAttackOpenPageRefused(t *testing.T) {
	t.Parallel()
	f := newReposFix(t, `"acme/infra"`)
	b := gitfixture.NewBare(t, gitfixture.FormDotGit)
	b.Feature.Write("a.go", "1\n2\nthree\n")
	b.Feature.Commit("change a.go")
	reg := workspace.NewRegistry(xdg.ConfigDir(f.e), env.Get(f.e, "HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "acme/infra", Path: b.Dir}, false); err != nil {
		t.Fatal(err)
	}
	srv := f.server(t, f.book(t, f.home))
	opened := false
	srv.OpenPage = func(context.Context, string) error { opened = true; return nil }
	cs := connect(t, srv, "c")
	var started readmodel.ChangeResult
	mustCall(t, cs, "start_review", map[string]any{"repo": "acme/infra", "head": "feat/x", "title": "X"}, &started)
	var out readmodel.TUIOpened
	mustCall(t, cs, "open_in_tui", map[string]any{"repo": "acme/infra", "web": true, "target": "acme/infra:" + started.Change.ID}, &out)
	if out.Delivered || out.Reason != "refused" || out.Detail != "no_web_path" || out.Via != "web" {
		t.Errorf("%+v", out)
	}
	if opened {
		t.Error("the web was asked to open a bare repository's page")
	}
}
