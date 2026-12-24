//go:build unix

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/testguard"
)

// The real start of a web (design-open.md 4 章): this test binary is started as the web
// by startServe, and tells on its ready pipe what it sees of itself.

const helperVar = "YUGAO_TEST_WEB_HELPER"

// TestHelperWebServe is the started process; it does nothing in a plain run.
func TestHelperWebServe(t *testing.T) {
	if os.Getenv(helperVar) != "1" {
		t.Skip("only as the started web")
	}
	w := readyWriter(env.Map(map[string]string{readyVar: os.Getenv(readyVar)}))
	if w == nil {
		os.Exit(3)
	}
	// Its own session (startServe sets Setsid): the session leader, not only the leader of
	// a process group.
	s, err := getsid()
	sid := err == nil && s == os.Getpid()
	null := true
	dn, err := os.Stat(os.DevNull)
	for _, f := range []*os.File{os.Stdin, os.Stdout, os.Stderr} {
		fi, ferr := f.Stat()
		if err != nil || ferr != nil || !os.SameFile(fi, dn) {
			null = false
		}
	}
	wd, _ := os.Getwd()
	fmt.Fprintf(w, "sid=%t null=%t dir=%s\n", sid, null, filepath.Base(wd))
	w.Close()
	os.Exit(0)
}

func TestStartServeProcess(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state")
	// With testguard's directory (found in os.TempDir, so TMPDIR too) the started test binary
	// does not run `go env`, whose telemetry goes on writing under HOME after it ended, while
	// the test removes that folder.
	e := env.Map(map[string]string{
		"PATH":           "/usr/bin:/bin",
		"HOME":           t.TempDir(),
		"TMPDIR":         os.TempDir(),
		"XDG_STATE_HOME": state,
		testguard.EnvDir: testguard.Dir(),
		helperVar:        "1",
	})
	start := time.Now()
	line, err := startServe(e, os.Args[0], "-test.run=^TestHelperWebServe$")
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if line != "sid=true null=true dir=yugao" {
		t.Errorf("the started web saw %q", line)
	}
	if time.Since(start) > webStartWait {
		t.Errorf("took %v", time.Since(start))
	}
	if fi, err := os.Stat(filepath.Join(state, "yugao")); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("state folder: %v %v", fi, err)
	}
}

// Without the mark in its environment, fd 3 is not taken as the pipe.
func TestReadyWriterNeedsTheMark(t *testing.T) {
	if w := readyWriter(env.Map(nil)); w != nil {
		t.Error("fd 3 taken without the mark")
	}
	if w := readyWriter(env.Map(map[string]string{readyVar: "4"})); w != nil {
		t.Error("fd 3 taken with another mark")
	}
}
