//go:build unix

package main

import (
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/cli"
)

// Attacks on `yugao web open --lane` (#221 openspec/changes/archive/2026-12-19-approval-lane design-ui.md
// 3.2): a lane not of its form or given with a place to open is refused with exit code 2
// and nothing on the standard output, before anything runs; YUGAO_LANE is not read.

func TestWebOpenLaneAttackBadForms(t *testing.T) {
	openEnv(t)
	t.Setenv("YUGAO_LANE", "")
	for _, bad := range []string{
		strings.Repeat("a", 65), "a b", " a", "a ", "a\n", "-x", "_x", ".", "..", "a/b", "a%2Fb", "%2e", "a?x=1", "a#f",
		"/l/a", "\x1b[31m", "ｐｒｊ", "a\x00b", "*",
	} {
		for _, args := range [][]string{
			{"web", "open", "--lane", bad, "--print-url"},
			{"web", "open", "--lane=" + bad, "--print-url"},
			{"web", "open", "--lane", bad},
		} {
			out, errOut, err := run(t, args...)
			if cli.ExitCode(err) != 2 || out != "" {
				t.Errorf("%q: code %d (%v), out %q, err %q", args, cli.ExitCode(err), err, out, errOut)
			}
		}
	}
}

// Even a good lane is refused beside any place to open, in either order, and nothing is
// printed; the same for a bad argument (still 2).
func TestWebOpenLaneAttackWithAnArgument(t *testing.T) {
	openEnv(t)
	t.Setenv("YUGAO_LANE", "")
	for _, args := range [][]string{
		{"web", "open", "--lane", "prj-a", "acme/api:chg_01HZZZZZZZZZZZZZZZZZZZZZZZ", "--print-url"},
		{"web", "open", "acme/api:chg_01HZZZZZZZZZZZZZZZZZZZZZZZ", "--lane", "prj-a", "--print-url"},
		{"web", "open", "--print-url", "--lane=prj-a", "/c/acme%2Fapi/chg_01HZZZZZZZZZZZZZZZZZZZZZZZ"},
		{"web", "open", "--print-url", "--lane", "prj-a", "/l/prj-a"},
		{"web", "open", "--print-url", "--lane", "prj-a", "/"},
		{"web", "open", "--print-url", "--lane", "prj-a", "x"},
	} {
		out, _, err := run(t, args...)
		if cli.ExitCode(err) != 2 || out != "" {
			t.Errorf("%q: code %d (%v), out %q", args, cli.ExitCode(err), err, out)
		}
	}
}

// The opened URL is of /l/<lane> with no escape, the last --lane wins, YUGAO_LANE (even
// a bad one) is not read, and --lane "" is the whole list.
func TestWebOpenLaneAttackEnvAndRepeat(t *testing.T) {
	openEnv(t)
	srv := serveInProcess(t)
	t.Setenv("YUGAO_LANE", "from-env")
	out, _, err := run(t, "web", "open", "--print-url")
	if pu, perr := url.Parse(strings.TrimSpace(out)); err != nil || perr != nil || pu.Path != "/" {
		t.Fatalf("env read: %v %q", err, out)
	}
	t.Setenv("YUGAO_LANE", "bad lane/..")
	out, _, err = run(t, "web", "open", "--print-url")
	if pu, perr := url.Parse(strings.TrimSpace(out)); err != nil || perr != nil || pu.Path != "/" {
		t.Fatalf("a bad env made it fail: %v %q", err, out)
	}
	out, _, err = run(t, "web", "open", "--lane", "one", "--lane", "two", "--print-url")
	pu, perr := url.Parse(strings.TrimSpace(out))
	if err != nil || perr != nil || pu.Path != "/l/two" || pu.RawPath != "" || pu.Host != "localhost:"+strconv.Itoa(srv.Port()) {
		t.Errorf("last --lane: %v %q", err, out)
	}
	for _, l := range []string{"A.b_c-9", strings.Repeat("z", 64)} {
		out, _, err = run(t, "web", "open", "--lane", l, "--print-url")
		if pu, perr := url.Parse(strings.TrimSpace(out)); err != nil || perr != nil || pu.Path != "/l/"+l {
			t.Errorf("--lane %q: %v %q", l, err, out)
		}
	}
}
