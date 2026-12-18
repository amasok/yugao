//go:build unix

package localsock

import (
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/env"
)

// shortDir is a folder of the test's own, 0700, short enough for a socket's path (the
// system's temporary folder is too deep on macOS).
func shortDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "ls")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	if err := os.Chmod(d, 0o700); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestCheckDir(t *testing.T) {
	base := shortDir(t)
	ok := filepath.Join(base, "ok")
	open := filepath.Join(base, "open")
	for _, d := range []string{ok, open} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(open, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(ok, link); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(base, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CheckDir(ok); err != nil {
		t.Errorf("0700: %v", err)
	}
	for _, d := range []string{open, link, file} {
		if err := CheckDir(d); !errors.Is(err, ErrUnsafeDir) {
			t.Errorf("%s: %v", filepath.Base(d), err)
		}
	}
	if err := CheckDir(filepath.Join(base, "none")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("none: %v", err)
	}
}

func TestPathOK(t *testing.T) {
	if !PathOK(strings.Repeat("a", MaxPath)) || PathOK(strings.Repeat("a", MaxPath+1)) {
		t.Errorf("the edge is not %d bytes", MaxPath)
	}
}

func TestOwnSocket(t *testing.T) {
	d := shortDir(t)
	p := filepath.Join(d, "s")
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: p, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	fi, err := os.Lstat(p)
	if err != nil || !OwnSocket(fi) {
		t.Errorf("own socket: %v", err)
	}
	f := filepath.Join(d, "f")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(d, "l")
	if err := os.Symlink(p, link); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{f, link, d} {
		if fi, err := os.Lstat(q); err != nil || OwnSocket(fi) {
			t.Errorf("%s is taken as a socket: %v", q, err)
		}
	}
}

func TestHomeMark(t *testing.T) {
	a := env.Map(map[string]string{"HOME": "/h", "XDG_CONFIG_HOME": "/c", "XDG_DATA_HOME": "/d", "XDG_STATE_HOME": "/s"})
	b := env.Map(map[string]string{"HOME": "/h", "XDG_CONFIG_HOME": "/c2", "XDG_DATA_HOME": "/d", "XDG_STATE_HOME": "/s"})
	if HomeMark(a) != HomeMark(a) || HomeMark(a) == HomeMark(b) || len(HomeMark(a)) != 32 {
		t.Errorf("marks %q %q", HomeMark(a), HomeMark(b))
	}
}
