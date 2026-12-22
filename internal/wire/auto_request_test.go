package wire

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/xdg"
)

// [agent] auto_request through the real store, config.toml and state folder (#257,
// openspec/changes/archive/2026-12-23-pr-followup design-respond.md 2 章).

func writeAutoRequest(t *testing.T, mode string) {
	t.Helper()
	path := xdg.ConfigFile(tenv(t))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[agent]\nauto_request = \""+mode+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func autoAsked(t *testing.T, f *pubFixture, s *Services) []readmodel.Request {
	t.Helper()
	rs, err := s.Query.Requests(ctx, mcp, f.change)
	if err != nil {
		t.Fatal(err)
	}
	return rs.Requests
}

// The setting is read at each sync: a running TUI follows it with no restart, and turning it
// off forgets since when it was on.
func TestAutoRequestSettingAtEachSync(t *testing.T) {
	t.Parallel()
	f := published(t)
	f.reviewed(t)
	since := filepath.Join(xdg.StateDir(tenv(t)), approvalkey.AutoRequestFile)
	s := f.s
	sync := func() {
		t.Helper()
		if _, err := s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{Force: true}); err != nil {
			t.Fatal(err)
		}
	}
	sync()
	if n := len(autoAsked(t, f, s)); n != 0 {
		t.Fatalf("asked %d with no setting", n)
	}
	// On: what was here before is not asked about.
	writeAutoRequest(t, "reply")
	sync()
	if n := len(autoAsked(t, f, s)); n != 0 {
		t.Errorf("asked %d about what was here before", n)
	}
	kept := func() bool {
		b, err := os.ReadFile(since)
		return err == nil && strings.Contains(string(b), `"`+approvalkey.AutoRequestKey+`"`)
	}
	if !kept() {
		t.Error("since when it is on is not kept")
	}
	writeAutoRequest(t, "off")
	sync()
	if kept() {
		t.Error("since when it was on is kept after it was turned off")
	}
}

// A state file that is broken is made anew before the sync reads GitHub, so that what it
// brings is asked about; off, whatever the file is, there is nothing to warn of.
func TestAutoRequestStateFileBroken(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"reply", "off"} {
		t.Run(mode, func(t *testing.T) {
			f := published(t)
			writeAutoRequest(t, mode)
			path := filepath.Join(xdg.StateDir(tenv(t)), approvalkey.AutoRequestFile)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			perm := os.FileMode(0o600)
			if mode == "off" {
				perm = 0o644 // refused, not only broken
			}
			if err := os.WriteFile(path, []byte("{"), perm); err != nil {
				t.Fatal(err)
			}
			f.reviewed(t)
			s := f.open(t)
			res, err := s.Sync.SyncPR(ctx, user, f.change, app.SyncOptions{})
			if err != nil || len(res.Warnings) != 0 {
				t.Errorf("sync = %q, %v", res.Warnings, err)
			}
			want := 0
			if mode == "reply" {
				want = 1
			}
			if n := len(autoAsked(t, f, s)); n != want {
				t.Errorf("asked %d, want %d", n, want)
			}
		})
	}
}

// The MCP server's and the registry's syncs ask too, and the request says who asked.
func TestAutoRequestFromEverySync(t *testing.T) {
	t.Parallel()
	for name, sync := range map[string]func(t *testing.T, f *pubFixture){
		"tui": func(t *testing.T, f *pubFixture) {
			if _, err := f.open(t).Sync.SyncPR(ctx, user, f.change, app.SyncOptions{}); err != nil {
				t.Fatal(err)
			}
		},
		"mcp": func(t *testing.T, f *pubFixture) {
			if _, err := f.openMCP(t).Sync.SyncPR(ctx, mcp, f.change, app.SyncOptions{}); err != nil {
				t.Fatal(err)
			}
		},
		"cross": func(t *testing.T, f *pubFixture) {
			cs := f.openCross(t)
			if !cs.AutoRequest() {
				t.Error("the dashboard is told it is off")
			}
			if err := cs.Cross.Register(ctx, user, []app.RegisteredRepo{{Name: "repo", GitHub: "octo/hello"}}); err != nil {
				t.Fatal(err)
			}
			if res, err := cs.Cross.SyncOwn(ctx, user, false); err != nil || res.Synced != 1 {
				t.Fatalf("sync = %+v, %v", res, err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := published(t)
			writeAutoRequest(t, "reply")
			f.reviewed(t)
			sync(t, f)
			rs := autoAsked(t, f, f.open(t))
			if len(rs) != 1 || rs[0].Origin != readmodel.OriginAuto || rs[0].Kind != "reply" || len(rs[0].Threads) != 1 {
				t.Errorf("requests = %+v", rs)
			}
		})
	}
}
