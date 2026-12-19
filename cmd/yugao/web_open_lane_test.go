//go:build unix

package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/cli"
)

// `yugao web open --lane <lane>` opens the list narrowed to the lane (#221
// openspec/changes/archive/2026-12-19-approval-lane design-ui.md 3.2): its one-time URL is of /l/<lane> and
// works there only. With an argument to open, or a lane not of its form, it is refused
// with exit code 2 before anything is asked.
func TestWebOpenLane(t *testing.T) {
	openEnv(t)
	srv := serveInProcess(t)
	out, errOut, err := run(t, "web", "open", "--lane", "prj-a", "--print-url")
	if err != nil || errOut != "" || strings.Count(out, "\n") != 1 {
		t.Fatalf("print-url: %v %q %q", err, out, errOut)
	}
	u := strings.TrimSpace(out)
	pu, err := url.Parse(u)
	if err != nil || pu.Port() != strconv.Itoa(srv.Port()) || pu.Path != "/l/prj-a" || pu.RawPath != "" ||
		!strings.HasPrefix(pu.RawQuery, "t=") {
		t.Fatalf("url %s", u)
	}
	// The token is of /l/prj-a only: on / it is refused (and gone).
	if code := useURL(t, srv.Origin()+"/?"+pu.RawQuery); code != http.StatusForbidden {
		t.Errorf("used on / = %d", code)
	}
	out, _, err = run(t, "web", "open", "--lane", "prj-a", "--print-url")
	if err != nil {
		t.Fatal(err)
	}
	if code := useURL(t, strings.TrimSpace(out)); code != http.StatusOK {
		t.Errorf("used on its path = %d", code)
	}
	for _, args := range [][]string{
		{"web", "open", "--lane", "prj-a", "acme/api:chg_01HZZZZZZZZZZZZZZZZZZZZZZZ"},
		{"web", "open", "--lane", "prj-a", "--print-url", "/c/acme%2Fapi/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ"},
		{"web", "open", "--lane", "../x", "--print-url"},
		{"web", "open", "--lane", "a/b", "--print-url"},
	} {
		out, errOut, err := run(t, args...)
		if cli.ExitCode(err) != 2 || out != "" || strings.Count(errOut, "\n") != 1 {
			t.Errorf("%v: code %d (%v), out %q, err %q", args, cli.ExitCode(err), err, out, errOut)
		}
	}
	// --lane "" is no lane: the whole list.
	out, _, err = run(t, "web", "open", "--lane", "", "--print-url")
	if pu, perr := url.Parse(strings.TrimSpace(out)); err != nil || perr != nil || pu.Path != "/" {
		t.Errorf("--lane \"\": %v %q", err, out)
	}
}
