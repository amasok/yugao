package repopath

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

func TestResolveFollowsLinks(t *testing.T) {
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	c, err := ResolveCommon(link)
	if err != nil || c.String() != real || !c.Resolved() || c.IsZero() {
		t.Fatalf("ResolveCommon = %q %v %v", c.String(), c.Resolved(), err)
	}
	top, err := ResolveTop(link)
	if err != nil || top.String() != real || top.IsZero() {
		t.Fatalf("ResolveTop = %q %v", top.String(), err)
	}
}

func TestFoundCommonKeepsThePath(t *testing.T) {
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	c, err := FoundCommon(link)
	if err != nil || c.String() != link || c.Resolved() {
		t.Fatalf("FoundCommon = %q %v %v", c.String(), c.Resolved(), err)
	}
	if _, err := FoundCommon(""); !errors.Is(err, fs.ErrInvalid) {
		t.Errorf("FoundCommon(\"\") = %v", err)
	}
}

func TestRelativeOrMissingIsRefused(t *testing.T) {
	for _, p := range []string{"", "rel", "./a/.git"} {
		if _, err := ResolveCommon(p); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("ResolveCommon(%q) = %v", p, err)
		}
		if _, err := ResolveTop(p); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("ResolveTop(%q) = %v", p, err)
		}
	}
	missing := filepath.Join(t.TempDir(), "missing")
	if _, err := ResolveCommon(missing); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("ResolveCommon(missing) = %v", err)
	}
	if (Common{}).String() != "" || !(Common{}).IsZero() || !(Top{}).IsZero() {
		t.Error("zero values")
	}
}
