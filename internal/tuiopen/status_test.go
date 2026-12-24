//go:build linux || darwin

package tuiopen

import (
	"context"
	"encoding/json"
	"maps"
	"net"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// The version and the activity of a running TUI (#309, openspec/changes/archive/2026-12-24-tui-quit design.md
// 1.2・2・6 章).

const statusLine = `{"v":1,"op":"status","home":"` + testHome + `"}`

// status is answered with remote_open off, given to nobody, and not counted among the opens;
// its request takes home alone.
func TestStatusServer(t *testing.T) {
	t.Parallel()
	s := self("")
	s.Version, s.Accepts = "0.21.0", false
	d := &fakeDesk{doing: ActivityWriting}
	srv := startServer(t, sockDir(t), s, d, defaultTiming)
	for range openRate + 2 {
		if got := raw(t, srv.path, statusLine, true); got != `{"status":{"version":"0.21.0","activity":"writing"}}` {
			t.Fatalf("status = %s", got)
		}
	}
	if got := raw(t, srv.path, openLine("cli", "acme/api#1"), true); got != `{"error":"off"}` {
		t.Errorf("an open after them = %s (counted?)", got)
	}
	if n, _, _ := d.counts(); n != 0 {
		t.Errorf("delivered %d", n)
	}
	for _, extra := range []string{`"target":"acme/api#1"`, `"from":"cli"`, `"why":true`, `"approvals":true`, `"tab":"agent"`, `"until":1`} {
		if got := raw(t, srv.path, strings.TrimSuffix(statusLine, "}")+","+extra+"}", true); got != `{"error":"bad request"}` {
			t.Errorf("with %s: %s", extra, got)
		}
	}
	if got := raw(t, srv.path, `{"v":1,"op":"status","home":"another"}`, true); got != `{"error":"other home"}` {
		t.Errorf("other home: %s", got)
	}
	// A word that is none of the table's is not passed on.
	d.mu.Lock()
	d.doing = "acme/api is open"
	d.mu.Unlock()
	if got := raw(t, srv.path, statusLine, true); got != `{"status":{"version":"0.21.0","activity":""}}` {
		t.Errorf("no word of the table: %s", got)
	}
}

// What the caller takes of an answer to status: each field of its form, and no more.
func TestStatusAnswers(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("1", 65)
	for name, c := range map[string]struct{ says, version, activity string }{
		"good":              {`{"status":{"version":"0.21.0","activity":"idle"}}`, "0.21.0", "idle"},
		"a build's":         {`{"status":{"version":"0.0.0-20261224-abc+dirty","activity":"busy"}}`, "0.0.0-20261224-abc+dirty", "busy"},
		"64 characters":     {`{"status":{"version":"` + long[1:] + `","activity":"idle"}}`, long[1:], "idle"},
		"65 characters":     {`{"status":{"version":"` + long + `","activity":"idle"}}`, "", "idle"},
		"an escape":         {`{"status":{"version":"0.21\u001b[31m","activity":"idle"}}`, "", "idle"},
		"a line break":      {`{"status":{"version":"0.21.0\n","activity":"idle"}}`, "", "idle"},
		"no version":        {`{"status":{"activity":"idle"}}`, "", "idle"},
		"an activity known": {`{"status":{"version":"0.21.0","activity":"writing acme/api"}}`, "0.21.0", ""},
		"newer keys":        {`{"status":{"version":"0.21.0","activity":"idle","more":1},"next":{}}`, "0.21.0", "idle"},
		"another type":      {`{"status":{"version":5,"activity":"idle"}}`, "", ""},
		"former version":    {`{"error":"bad request"}`, "", ""},
		"both":              {`{"error":"off","status":{"version":"0.21.0","activity":"idle"}}`, "", ""},
		"nothing":           {`{}`, "", ""},
		"not JSON":          {`idle`, "", ""},
		"too long":          {`{"status":{"version":"0.21.0","activity":"idle","more":"` + strings.Repeat("x", maxAnswer) + `"}}`, "", ""},
	} {
		dir := sockDir(t)
		path := pidSock(dir, os.Getpid())
		atListen(t, dir, path, atSay(c.says+"\n"))
		list := []Running{atRunning(dir, path)}
		Statuses(context.Background(), list)
		if list[0].Version != c.version || list[0].Activity != c.activity {
			t.Errorf("%s: %q %q, want %q %q", name, list[0].Version, list[0].Activity, c.version, c.activity)
		}
	}
	// Another process than the one listed answers: not its status.
	dir := sockDir(t)
	path := pidSock(dir, 1)
	atListen(t, dir, path, atSay(`{"status":{"version":"0.21.0","activity":"idle"}}`+"\n"))
	r := atRunning(dir, path)
	r.PID = 1
	list := []Running{r}
	Statuses(context.Background(), list)
	if list[0].Version != "" || list[0].Activity != "" {
		t.Errorf("another process: %+v", list[0])
	}
}

// TUIs that say nothing do not hold the list: it ends within its second, they stay in it, and
// the one that answers has its fields.
func TestStatusMute(t *testing.T) {
	t.Parallel()
	dir := sockDir(t)
	good, mute := pidSock(dir, os.Getpid()), pidSock(dir, 1)
	atListen(t, dir, good, atSay(`{"status":{"version":"0.21.0","activity":"idle"}}`+"\n"))
	atListen(t, dir, mute, func(c net.Conn) { atMute(c) })
	list := []Running{atRunning(dir, good)}
	for range 3 * listAtOnce {
		list = append(list, atRunning(dir, mute))
	}
	start := time.Now()
	Statuses(context.Background(), list)
	if d := time.Since(start); d > listWait+time.Second {
		t.Errorf("took %v", d)
	}
	if len(list) != 1+3*listAtOnce || list[0].Activity != ActivityIdle || list[1].PID == 0 || list[1].Activity != "" {
		t.Errorf("list = %d, %+v, %+v", len(list), list[0], list[1])
	}
}

// The answer to info keeps the keys of before: a caller of a former version refuses it
// whole with one more (it would find no TUI at all).
func TestInfoAnswerUnchanged(t *testing.T) {
	t.Parallel()
	s := self("prj")
	s.Version = "0.21.0"
	srv := startServer(t, sockDir(t), s, &fakeDesk{doing: ActivityBusy}, defaultTiming)
	var a map[string]map[string]any
	if err := json.Unmarshal([]byte(raw(t, srv.path, infoLine, true)), &a); err != nil || len(a) != 1 {
		t.Fatalf("%v %v", a, err)
	}
	want := []string{"accepts", "folder", "home", "inside", "lane", "last_input_at", "pid", "ppid", "scope", "started_at"}
	if got := slices.Sorted(maps.Keys(a["info"])); !slices.Equal(got, want) {
		t.Errorf("info's keys = %v, want %v", got, want)
	}
	// And an answer to info with a key not known is still refused.
	dir := sockDir(t)
	path := pidSock(dir, os.Getpid())
	atListen(t, dir, path, atSay(strings.Replace(atInfoLine(atGoodInfo("")), `"pid"`, `"more":1,"pid"`, 1)))
	if list := List(context.Background(), dir, testHome); len(list) != 0 {
		t.Errorf("a key not known was taken: %+v", list)
	}
}
