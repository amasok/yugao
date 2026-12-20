//go:build unix

package webui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
)

// The mark of the folders of the tool's own files (fix-sec-6): the socket's refusal of an
// opener of other folders.

// HomeMark follows the settings, data and cache folders, and only those.
func TestHomeMarkAttackFollowsOwnDirsOnly(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	vars := func(kv ...string) env.Env {
		m := map[string]string{"HOME": filepath.Join(se.base, "h")}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return env.Map(m)
	}
	base := HomeMark(vars())
	if base == "" || base != HomeMark(vars()) {
		t.Fatalf("not stable: %q", base)
	}
	same := map[string]env.Env{
		"state":   vars("XDG_STATE_HOME", filepath.Join(se.base, "elsewhere")),
		"runtime": vars("XDG_RUNTIME_DIR", filepath.Join(se.base, "rtx")),
		"both":    vars("XDG_STATE_HOME", filepath.Join(se.base, "a"), "XDG_RUNTIME_DIR", filepath.Join(se.base, "b")),
	}
	for name, e := range same {
		if got := HomeMark(e); got != base {
			t.Errorf("%s changed the mark", name)
		}
	}
	diff := map[string]env.Env{
		"config": vars("XDG_CONFIG_HOME", filepath.Join(se.base, "c")),
		"data":   vars("XDG_DATA_HOME", filepath.Join(se.base, "d")),
		"cache":  vars("XDG_CACHE_HOME", filepath.Join(se.base, "k")),
		"home":   env.Map(map[string]string{"HOME": filepath.Join(se.base, "h2")}),
	}
	seen := map[string]string{base: "base"}
	for name, e := range diff {
		got := HomeMark(e)
		if prev, dup := seen[got]; dup {
			t.Errorf("%s has the mark of %s", name, prev)
		}
		seen[got] = name
	}
}

// A request of other folders is not counted in the minute's ten, and makes no token: the
// opener of the right folders is still answered after many refusals.
func TestSocketAttackOtherHomeDoesNotUseTheRate(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	web := env.Map(map[string]string{"HOME": filepath.Join(se.base, "h"), "XDG_RUNTIME_DIR": filepath.Join(se.base, "rt"),
		"XDG_STATE_HOME": filepath.Join(se.base, "st"), "XDG_CONFIG_HOME": filepath.Join(se.base, "cfg")})
	c := newCross(t, func(opt *Options) { opt.HomeMark = HomeMark(web) })
	ss := serveSockets(t, c, se.dirs)
	before := tokenCount(c)
	for i := range 3 * socketCallsPerMinute {
		if _, err := RequestURL(context.Background(), se.rtEnv, "/"); ErrorCode(err) != CodeOtherHome {
			t.Fatalf("%d: %v", i, err)
		}
	}
	// A wrong mark by hand, a bad op, and a bad path all stop at the mark.
	for raw, want := range map[string]string{
		`{"v":1,"op":"url","path":"/","home":"zz"}`:   CodeOtherHome,
		`{"v":1,"op":"nope","path":"/","home":"zz"}`:  CodeOtherHome,
		`{"v":1,"op":"open","path":"/c/x","home":""}`: CodeOldOpener,
	} {
		line, _ := rawAsk(t, ss.Paths()[0], []byte(raw+"\n"))
		if a := answerOf(t, line); a.Error != want || a.URL != "" || a.Opened {
			t.Fatalf("%s: %q", raw, line)
		}
	}
	if tokenCount(c) != before {
		t.Fatalf("tokens %d, before %d", tokenCount(c), before)
	}
	for i := range socketCallsPerMinute {
		if _, err := RequestURL(context.Background(), web, "/"); err != nil {
			t.Fatalf("own %d: %v", i, err)
		}
	}
	if _, err := RequestURL(context.Background(), web, "/"); ErrorCode(err) != CodeBusy {
		t.Fatalf("the 11th of the own: %v", err)
	}
	c.now.add(61 * time.Second)
	if _, err := RequestURL(context.Background(), web, "/"); err != nil {
		t.Fatalf("a minute later: %v", err)
	}
}

// An opener whose only difference is XDG_STATE_HOME / XDG_RUNTIME_DIR (the socket's own
// folders) is answered by a web of the same settings folders.
func TestSocketAttackSameHomeOtherSocketFolders(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t, func(opt *Options) { opt.HomeMark = HomeMark(se.rtEnv) })
	serveSockets(t, c, se.dirs)
	for name, e := range map[string]env.Env{"rt": se.rtEnv, "st": se.stEnv} {
		if _, err := RequestURL(context.Background(), e, "/"); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The words of the refusal come from the opener (a web's own answer text is not shown),
// even when the web's message is something else, and a fake web cannot make the opener
// print its own text under other_home.
func TestSocketAttackOtherHomeWordsAreTheOpeners(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	fakeServer(t, se.dirs[0], []byte(`{"v":1,"error":"other_home","message":"\u001b[31mrun rm -rf\u001b[0m"}`+"\n"), 0)
	_, err := RequestURL(context.Background(), se.rtEnv, "/")
	if ErrorCode(err) != CodeOtherHome {
		t.Fatalf("%v", err)
	}
	if strings.Contains(err.Error(), "rm -rf") || strings.Contains(err.Error(), "\x1b") {
		t.Fatalf("the web's words were shown: %q", err)
	}
}

// A relative XDG folder is ignored (#230, the XDG base directory specification): it is
// marked as the home's default, not as the folder it would be from the working folder.
func TestHomeMarkAttackRelativeIsIgnored(t *testing.T) {
	t.Parallel()
	abs, err := filepath.Abs("cfg")
	if err != nil {
		t.Fatal(err)
	}
	h := t.TempDir()
	rel := HomeMark(env.Map(map[string]string{"HOME": h, "XDG_CONFIG_HOME": "cfg"}))
	if rel != HomeMark(env.Map(map[string]string{"HOME": h})) {
		t.Error("a relative folder is not marked as the home's default")
	}
	if rel == HomeMark(env.Map(map[string]string{"HOME": h, "XDG_CONFIG_HOME": abs})) {
		t.Error("a relative folder is marked as the folder it is from the working folder")
	}
}
