//go:build !windows

package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The Book (#146): its kept Load is read again when the registration's files change,
// whoever changes them, and its own changes are seen at once.
func TestBookSeesChanges(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	b := NewBook(x.r, nil)
	if es, err := b.Load(); err != nil || len(es.Repos) != 0 {
		t.Fatalf("empty: %+v %v", es, err)
	}
	if err := b.Add(Entry{GitHub: "acme/one"}); err != nil {
		t.Fatal(err)
	}
	if e, ok := b.Lookup("acme/one"); !ok || e.GitHub != "acme/one" {
		t.Fatalf("Lookup after Add = %+v %v", e, ok)
	}
	// Another process (another Registry) adds an entry: the file's size changes.
	if err := NewRegistry(x.cfg, "").Add(Entry{GitHub: "acme/two"}, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Lookup("acme/two"); !ok {
		t.Fatal("an entry written by another process is not seen")
	}
	if err := b.Remove("acme/one"); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Lookup("acme/one"); ok {
		t.Fatal("a removed entry is still seen")
	}
	if err := b.SetWorktrees(".worktrees"); err != nil {
		t.Fatal(err)
	}
	if es, _ := b.Load(); es.Planned != ".worktrees" {
		t.Fatalf("Planned = %q", es.Planned)
	}
}

// A refused repos.toml is not kept: once it is mended, the next Load reads it.
func TestBookDoesNotKeepRefused(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	b := NewBook(x.r, nil)
	if err := b.Add(Entry{GitHub: "acme/one"}); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(x.cfg, ReposFile)
	good, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("not = [toml"), 0o600); err != nil {
		t.Fatal(err)
	}
	if es, err := b.Load(); err != nil || es.Refused == "" {
		t.Fatalf("broken repos.toml: %+v %v", es, err)
	}
	if _, ok := b.Lookup("acme/one"); ok {
		t.Fatal("Lookup in a refused registration")
	}
	if err := os.WriteFile(p, good, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Lookup("acme/one"); !ok {
		t.Fatal("the mended repos.toml is not read")
	}
}

// Looking up each entry of a full registration is not N times N checks of the paths:
// every Lookup used to check every kept path for the settings' folder (#146).
func TestBookLookupEachOfFullRegistry(t *testing.T) {
	// Not parallel: it measures time (archtest serialTests).
	x := newReg(t)
	b := NewBook(x.r, nil)
	if err := b.Add(Entry{GitHub: "acme/first"}); err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	sb.WriteString("version = 1\n")
	var keys []string
	for i := 0; i < MaxRegistry; i++ {
		p := filepath.Join(x.base, "missing", "a", "b", "c", fmt.Sprintf("r%04d", i))
		keys = append(keys, p)
		fmt.Fprintf(&sb, "[[repo]]\npath = %q\n", p)
	}
	if err := os.WriteFile(filepath.Join(x.cfg, ReposFile), []byte(sb.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if es, err := b.Load(); err != nil || es.Refused != "" || len(es.Repos) != MaxRegistry {
		t.Fatalf("Load: refused %q, %d repos, %v", es.Refused, len(es.Repos), err)
	}
	start := time.Now()
	for _, k := range keys {
		if _, ok := b.Lookup(k); !ok {
			t.Fatalf("Lookup(%q)", k)
		}
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("Lookup of %d entries took %v", MaxRegistry, d)
	}
}

// One of several registered paths, a link retargeted over the settings' folder: Lookup
// of that entry from the kept registration and Load both refuse, as Registry.Load does.
func TestBookRetargetedLinkAmongOthers(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	good := filepath.Join(x.base, "good")
	if err := os.Mkdir(good, 0o755); err != nil {
		t.Fatal(err)
	}
	lnk := filepath.Join(x.base, "lnk")
	if err := os.Symlink(good, lnk); err != nil {
		t.Fatal(err)
	}
	b := NewBook(x.r, nil)
	for _, e := range []Entry{{GitHub: "acme/one"}, {Path: lnk}, {GitHub: "acme/two"}} {
		if err := b.Add(e); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := b.Lookup(lnk); !ok {
		t.Fatal("Lookup")
	}
	if err := os.Remove(lnk); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(x.base, lnk); err != nil {
		t.Fatal(err)
	}
	if _, ok := b.Lookup(lnk); ok {
		t.Error("Lookup of the path covering the settings' folder answered from the kept registration")
	}
	if es, _ := b.Load(); es.Refused == "" {
		t.Errorf("Load: a path covering the settings' folder is used: %+v", es)
	}
}

// With no launched folder, Scan is refused and Folder is "".
func TestBookWithoutFolder(t *testing.T) {
	t.Parallel()
	b := NewBook(newReg(t).r, nil)
	if b.Folder() != "" {
		t.Errorf("Folder = %q", b.Folder())
	}
	if _, err := b.Scan(); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("Scan = %v", err)
	}
}

// With a launched folder, Scan reads what is right under it.
func TestBookScan(t *testing.T) {
	t.Parallel()
	x := newReg(t)
	dir := x.folder(t, "work", "")
	f, err := New(x.cfg, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "web", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	b := NewBook(x.r, f)
	if b.Folder() != f.Path() {
		t.Errorf("Folder = %q, want %q", b.Folder(), f.Path())
	}
	s, err := b.Scan()
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Candidates) != 1 || s.Candidates[0].Name != "web" {
		t.Errorf("Scan = %+v", s)
	}
}
