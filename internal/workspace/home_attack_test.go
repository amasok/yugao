package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

// Without a home folder ("": the Env had no HOME) nothing is taken for it, and no path is
// refused as it (isHome, ValidEntryWorktrees); with one, it, its spellings and a link to it
// are.
func TestAttackNoHomeRefusesNothingAsHome(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "home")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{home, link, home + string(filepath.Separator), "/", "", "."} {
		if isHome(p, "") {
			t.Errorf("isHome(%q, none) = true", p)
		}
	}
	if !ValidEntryWorktrees(home, "") {
		t.Errorf("the folder is refused without a home")
	}
	if ValidEntryWorktrees(home, home) {
		t.Errorf("the home folder was accepted as an entry's place")
	}
	if ValidEntryWorktrees(link, home) {
		t.Errorf("a link to the home folder was accepted")
	}
	if !isHome(link, home) || !isHome(home, link) {
		t.Errorf("a link to the home is not the home")
	}
	// The registry of a home-less Env still works.
	r := NewRegistry(filepath.Join(base, "cfg"), "")
	if _, err := r.Load(); err != nil {
		t.Errorf("Load: %v", err)
	}
}
