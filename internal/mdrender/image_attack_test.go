//go:build unix

package mdrender

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// #232: glamour can load images, though not as yugao sets it up. An image in a body (inline,
// by reference, as raw HTML) whose source is a URL or a file is drawn as its mark and touches
// neither the network nor the file: a server that counts its requests sees none, and /dev/zero
// and a FIFO (whose opening for reading would block until a writer comes) do not stop the
// drawing.
func TestAttackImagesTouchNothing(t *testing.T) {
	t.Parallel()
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG\r\n\x1a\n"))
	}))
	defer srv.Close()
	fifo := filepath.Join(t.TempDir(), "img.png")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, src := range []string{srv.URL + "/i.png", "/dev/zero", fifo, "file:///dev/zero", "file://" + fifo} {
		for _, body := range []string{
			"![](" + src + ")",
			"![alt](" + src + ")",
			"x ![a][r] y\n\n[r]: " + src,
			"<img src=\"" + src + "\">",
			"<p><img src=\"" + src + "\"></p>",
		} {
			for _, th := range []Theme{Dark, Light} {
				done := make(chan Result, 1)
				go func() { done <- draw(body, 60, th) }()
				select {
				case res := <-done:
					if strings.Contains(body, "![") && !strings.Contains(res.Text, "⟨") {
						t.Errorf("%q drawn as %q, want the image's mark", body, res.Text)
					}
				case <-time.After(10 * time.Second):
					t.Fatalf("%q: the drawing did not end (a file was read?)", body)
				}
			}
		}
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("the image server was asked %d times, want none", n)
	}
}
