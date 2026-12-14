package mcpserver

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/wire"
	"github.com/amasok/yugao/internal/workspace"
	"github.com/amasok/yugao/internal/xdg"
)

// open_approval_page (openspec/changes/archive/2026-12-15-web-anywhere design-open.md 5 章): it asks the web to
// open a screen's web_path of the server's repository (the socket's open only), returns
// {"opened": true} and nothing of the URL, once a minute, only for a change waiting.

type pageSpy struct {
	mu    sync.Mutex
	paths []string
	err   error
}

func (p *pageSpy) open(_ context.Context, path string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.paths = append(p.paths, path)
	return p.err
}

func (p *pageSpy) got() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.paths...)
}

func TestOpenApprovalPage(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	reg := workspace.NewRegistry(xdg.ConfigDir(f.env), env.Get(f.env, "HOME"))
	if err := reg.Add(workspace.Entry{GitHub: "acme/api", Path: f.repo.Dir}, false); err != nil {
		t.Fatal(err)
	}
	s, err := wire.OpenMCP(context.Background(), f.repo.Dir, wire.WithEnv(f.env))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	now := time.Now()
	var mu sync.Mutex
	f.srv.ApprovalList = s.ApprovalList
	f.srv.Now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	spy := &pageSpy{}
	f.srv.OpenPage = spy.open
	cs := connect(t, f.srv, "claude-code")

	// Not a change waiting: refused, nothing asked.
	for _, ch := range []string{"", "chg_01HYYYYYYYYYYYYYYYYYYYYYYY", "../x", "/c/acme%2Fapi/" + id} {
		if res := call(t, cs, "open_approval_page", map[string]any{"change": ch}, nil); !res.IsError {
			t.Errorf("%q: %s", ch, text(res))
		}
	}
	if len(spy.got()) != 0 {
		t.Fatalf("asked %q", spy.got())
	}

	res := call(t, cs, "open_approval_page", map[string]any{"change": id}, nil)
	if res.IsError || strings.TrimSpace(text(res)) != `{"opened":true}` {
		t.Fatalf("open: %s", text(res))
	}
	if got := spy.got(); len(got) != 1 || got[0] != "/c/acme%2Fapi/"+id {
		t.Fatalf("asked %q", got)
	}
	// A second within the minute: refused, not asked.
	if res := call(t, cs, "open_approval_page", map[string]any{"change": id}, nil); !res.IsError {
		t.Errorf("second: %s", text(res))
	}
	if len(spy.got()) != 1 {
		t.Errorf("asked %q", spy.got())
	}
	mu.Lock()
	now = now.Add(OpenPageGap)
	mu.Unlock()
	// The web refuses (not running): its words, and nothing of a URL.
	spy.err = errors.New("yugao web が動いていません。利用者に yugao web を起動してもらってください")
	res = call(t, cs, "open_approval_page", map[string]any{"change": id}, nil)
	if !res.IsError || !strings.Contains(text(res), "動いていません") || strings.Contains(text(res), "http") || strings.Contains(text(res), "?t=") {
		t.Errorf("not running: %s", text(res))
	}
	// Other inputs than the change are refused by the schema.
	if res := call(t, cs, "open_approval_page", map[string]any{"change": id, "path": "/"}, nil); !res.IsError {
		t.Errorf("path accepted: %s", text(res))
	}
}

// Without [web_approval] enabled (no OpenPage), the tool refuses.
func TestOpenApprovalPageDisabled(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "claude-code", "1\n2\nthree\n4\n5\n")
	id := f.start(t)
	if res := call(t, f.cs, "open_approval_page", map[string]any{"change": id}, nil); !res.IsError {
		t.Errorf("%s", text(res))
	}
}
