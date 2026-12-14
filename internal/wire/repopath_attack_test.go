//go:build unix

package wire

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/amasok/yugao/internal/repopath"
)

// The ways in refuse a common directory that is not the one git finds as before the
// types (Issue #154 段 c): compared as spelled, a resolved one and a found one alike.

func commonOf(t *testing.T) (dir, common string) {
	t.Helper()
	dir = filepath.Join(realTempDir(t), "repo")
	mkRepo(t, dir)
	return dir, filepath.Join(dir, ".git")
}

func TestAttackWithCommonDirResolvedAndFound(t *testing.T) {
	t.Parallel()
	dir, common := commonOf(t)
	// The honest one, made either way, is accepted.
	for name, cd := range map[string]repopath.Common{
		"resolved": resolvedCommon(t, common),
		"found":    foundCommon(common),
	} {
		s, err := Open(ctx, dir, WithEnv(tenv(t)), WithCommonDir(cd))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		s.Close()
	}
	// The same folder spelled through a link is not the one git names: refused as it was.
	link := filepath.Join(realTempDir(t), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	for name, cd := range map[string]repopath.Common{
		"found through a link": foundCommon(filepath.Join(link, ".git")),
	} {
		if s, err := Open(ctx, dir, WithEnv(tenv(t)), WithCommonDir(cd)); !errors.Is(err, ErrOtherCommonDir) {
			if s != nil {
				s.Close()
			}
			t.Errorf("%s: Open = %v, want ErrOtherCommonDir", name, err)
		}
	}
}

// Another repository's common directory, resolved, is refused by every way in that takes
// the option, before any store of the other is opened.
func TestAttackWithCommonDirOtherEveryWay(t *testing.T) {
	t.Parallel()
	dir, _ := commonOf(t)
	odir, ocommon := commonOf(t)
	_ = odir
	cd := resolvedCommon(t, ocommon)
	before, _ := os.ReadDir(filepath.Join(ocommon, "yugao"))
	if s, err := Open(ctx, dir, WithEnv(tenv(t)), WithCommonDir(cd)); !errors.Is(err, ErrOtherCommonDir) {
		if s != nil {
			s.Close()
		}
		t.Errorf("Open = %v", err)
	}
	// OpenStatus and OpenApproval never took WithCommonDir (as on main): they open the
	// repository git finds for dir, never the one the option names.
	if _, err := OpenStatus(ctx, dir, WithEnv(tenv(t)), WithCommonDir(cd)); err != nil {
		t.Errorf("OpenStatus = %v", err)
	}
	if _, err := OpenApproval(ctx, dir, WithEnv(tenv(t)), WithCommonDir(cd)); err != nil {
		t.Errorf("OpenApproval = %v", err)
	}
	after, _ := os.ReadDir(filepath.Join(ocommon, "yugao"))
	if len(before) != len(after) {
		t.Error("the other repository's yugao/ changed")
	}
}

// A work tree whose root cannot be resolved any more is a foreign .git, not a panic or
// an opened store: the folder given to Open is removed under a link made to it.
func TestAttackOpenDanglingTopIsForeign(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(realTempDir(t), "gone")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if s, err := Open(ctx, dir, WithEnv(tenv(t))); err == nil {
		s.Close()
		t.Error("opened a folder that is gone")
	}
}
