//go:build linux || darwin

package tuiopen

import (
	"testing"
	"time"

	"github.com/amasok/yugao/internal/localsock"
)

// How a request and an answer are read, and the opens counted (#354).

func TestDecodeRequestForms(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]bool{
		`{"v":1,"op":"info"}`:             true,
		" {\"v\":1,\"op\":\"info\"} \n":   true,
		`{"V":1,"OP":"info"}`:             true, // (encoding/json's names of any case)
		`{"v":1,"op":"x","op":"info"}`:    true, // (the last of a key twice)
		`{"v":1,"op":"info","x":1}`:       false,
		`{"v":1,"op":"info"}{}`:           false,
		`{"v":1,"op":"info"}}`:            false,
		`{"v":1,"op":"info"`:              false,
		`{"v":"1","op":"info"}`:           false,
		`{"v":1,"op":"status","until":1}`: false,
		``:                                false,
	} {
		if _, ok := decodeRequest([]byte(in)); ok != want {
			t.Errorf("%s = %v", in, ok)
		}
	}
}

// The answer to an op of before is refused with a key not known; status's and quit's is
// read without it.
func TestAnswerForms(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		op, say string
		ok      bool
	}{
		{"info", `{"state":"x"}`, true},
		{"info", `{"STATE":"x"}`, true},
		{"info", `{"state":"x","new":1}`, false},
		{"info", `{"state":"x"`, false},
		{"info", `{"state":1}`, false},
		{"status", `{"state":"x","new":1}`, true},
		{"quit", `{"state":"x","new":1}`, true},
		{"status", `{"state":1}`, false},
		{"info", `{"state":"x"} `, true},
		{"info", `{"state":"x"}{}`, false},
		{"status", `{"state":"x"} x`, false},
	} {
		dir := sockDir(t)
		atListen(t, dir, laneSock(dir, "prj"), atSay(c.say+"\n"))
		conn, err := localsock.Dial(t.Context(), dir, laneSock(dir, "prj"), dialWait)
		if err != nil {
			t.Fatal(err)
		}
		a, err := exchange(t.Context(), conn, request{V: 1, Op: c.op, Home: testHome}, 5*time.Second)
		conn.Close()
		if (err == nil) != c.ok || c.ok && a.State != "x" {
			t.Errorf("%s %s = %+v %v", c.op, c.say, a, err)
		}
	}
}

// A clock set back: the opens of before still count.
func TestRateWithTheClockSetBack(t *testing.T) {
	t.Parallel()
	clock := &atClock{}
	clock.set(time.Unix(1_800_000_000, 0))
	tm := defaultTiming
	tm.now = clock.now
	srv := startServer(t, sockDir(t), self(""), &fakeDesk{}, tm)
	open := func() string { return raw(t, srv.path, openLine("cli", "acme/api#1"), true) }
	for i := range openRate {
		if got := open(); got != `{"state":"opened"}` {
			t.Fatalf("open %d = %s", i, got)
		}
	}
	for _, by := range []time.Duration{-time.Nanosecond, -time.Hour, time.Hour + openWindow} {
		clock.add(by)
		if got := open(); got != `{"error":"too many"}` {
			t.Errorf("one more after %s = %s", by, got)
		}
	}
	clock.add(time.Nanosecond)
	if got := open(); got != `{"state":"opened"}` {
		t.Errorf("a minute after = %s", got)
	}
}
