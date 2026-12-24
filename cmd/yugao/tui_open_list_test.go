//go:build linux || darwin

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/localsock"
	"github.com/amasok/yugao/internal/settings"
	"github.com/amasok/yugao/internal/tuiopen"
	"github.com/amasok/yugao/internal/xdg"
)

// The version and the activity of `yugao tui open --list --json` (#309, tui-quit design.md
// 1.2).

// listed is --list --json's rows, their keys as they came.
func listed(t *testing.T, e env.Env) []map[string]any {
	t.Helper()
	out, errOut, code := runTUIOpen(t, e, "--list", "--json")
	var got struct {
		TUIs []map[string]any `json:"tuis"`
	}
	if err := json.Unmarshal([]byte(out), &got); code != 0 || err != nil {
		t.Fatalf("--list --json: %d %q %q %v", code, out, errOut, err)
	}
	return got.TUIs
}

func keysOf(m map[string]any) []string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

// The socket cmd/yugao makes says the build's version, and busy till the view runs; the
// answer to an open has neither.
func TestTUIOpenList(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	_, srv, _, err := serveRemote(context.Background(), e, settings.Config{}, i18n.Ja, "", "/tmp")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	runningTUI(t, e, "prj", openDesk{state: tuiopen.StateOpened})
	rows := listed(t, e)
	if len(rows) != 2 {
		t.Fatalf("rows = %v", rows)
	}
	v, _, _ := buildVersion()
	for _, r := range rows {
		switch r["lane"] {
		case "":
			if r["version"] != v || r["activity"] != "busy" {
				t.Errorf("its own: %v, want %s busy", r, v)
			}
		default: // (its Self has no version: only that field is left out)
			if _, ok := r["version"]; ok || r["activity"] != "writing" {
				t.Errorf("prj: %v", r)
			}
		}
	}
	// In words: as before.
	if out, _, code := runTUIOpen(t, e, "--list"); code != 0 || strings.Contains(out, "writing") || strings.Contains(out, "busy") {
		t.Errorf("--list: %d %q", code, out)
	}
	out, _, code := runTUIOpen(t, e, "--lane", "prj", "--json", "acme/api:x")
	if code != 0 || !strings.Contains(out, `"tui":{`) || strings.Contains(out, "activity") || strings.Contains(out, "version") {
		t.Errorf("open --json: %d %s", code, out)
	}
}

// A TUI of a former version refuses status: it is listed with the keys of before.
func TestTUIOpenListOldTUI(t *testing.T) {
	t.Parallel()
	e := tuiOpenEnv(t)
	dir := tuiopen.Dir(xdg.StateDir(e))
	if err := tuiopen.EnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	ln, err := localsock.Listen(dir, filepath.Join(dir, fmt.Sprintf("%d.sock", os.Getpid())))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(-time.Minute).Format(time.RFC3339)
	info := fmt.Sprintf(`{"info":{"pid":%d,"ppid":%d,"lane":"","accepts":true,"home":%q,"inside":false,"scope":"","started_at":%q,"folder":"/tmp","last_input_at":%q}}`,
		os.Getpid(), os.Getppid(), localsock.HomeMark(e), now, now)
	socks := localsock.Serve(context.Background(), []*localsock.Listener{ln}, 4, func(c *net.UnixConn) {
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		line, _ := bufio.NewReader(c).ReadString('\n')
		a := `{"error":"bad request"}`
		if strings.Contains(line, `"op":"info"`) {
			a = info
		}
		_, _ = c.Write([]byte(a + "\n"))
	})
	t.Cleanup(socks.Close)
	rows := listed(t, e)
	want := []string{"folder", "lane", "last_input_at", "pid", "ppid", "scope", "started_at"}
	if len(rows) != 1 || !slices.Equal(keysOf(rows[0]), want) {
		t.Errorf("rows = %v, want the keys %v", rows, want)
	}
}
