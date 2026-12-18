//go:build unix

package webui

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// The web's reading of the one line is as before the move to localsock: bytes after the
// first newline are not a second request, a CRLF is still one request, and a line with
// the newline inside the limit but a lot after it is answered once.
func TestSocketAttackLineFormsAfterTheMove(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t)
	ss := serveSockets(t, c, se.dirs[:1])
	p := ss.Paths()[0]
	good := `{"v":1,"op":"url","path":"/"}`

	t.Run("bytes after the newline", func(t *testing.T) {
		before := tokenCount(c)
		line, _ := rawAsk(t, p, []byte(good+"\n"+good+"\n"+strings.Repeat("z", 50000)))
		if a := answerOf(t, line); a.Error != "" || a.URL == "" {
			t.Fatalf("%q", line)
		}
		if got := tokenCount(c) - before; got != 1 {
			t.Errorf("%d tokens for one request", got)
		}
	})
	t.Run("crlf", func(t *testing.T) {
		line, _ := rawAsk(t, p, []byte(good+"\r\n"))
		if a := answerOf(t, line); a.Error != "" || a.URL == "" {
			t.Errorf("%q", line)
		}
	})
	t.Run("empty line", func(t *testing.T) {
		before := tokenCount(c)
		line, _ := rawAsk(t, p, []byte("\n"))
		if a := answerOf(t, line); a.Error != CodeBadRequest {
			t.Errorf("%q", line)
		}
		if tokenCount(c) != before {
			t.Error("a token was made")
		}
	})
	t.Run("a second JSON value on the line is ignored as before", func(t *testing.T) {
		line, _ := rawAsk(t, p, []byte(good+good+"\n"))
		if line == "" {
			t.Fatal("no answer")
		}
		// Whatever the answer, it is one line and not two tokens' worth.
		if strings.Count(line, "\n") != 1 {
			t.Errorf("%q", line)
		}
	})
}

// Close from many places at once, and the context ending, leave no socket and do not hang.
func TestSocketAttackCloseRacesAndContext(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t)
	ctx, cancel := context.WithCancel(context.Background())
	ss, err := ServeSockets(ctx, se.dirs, c.srv)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() { defer wg.Done(); ss.Close() }()
	}
	cancel()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close hung")
	}
	ss.Close()
	for _, p := range ss.Paths() {
		if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s left: %v", p, err)
		}
	}
}

// The context ending alone (no Close) removes the sockets.
func TestSocketAttackContextRemovesSockets(t *testing.T) {
	t.Parallel()
	se := newSockEnv(t)
	c := newCross(t)
	ctx, cancel := context.WithCancel(context.Background())
	ss, err := ServeSockets(ctx, se.dirs, c.srv)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ss.Close)
	cancel()
	deadline := time.Now().Add(3 * time.Second)
	for _, p := range ss.Paths() {
		for {
			if _, err := os.Lstat(p); errors.Is(err, fs.ErrNotExist) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s left after the context ended", p)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}
